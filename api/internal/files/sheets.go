package files

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// What a workbook preview reads. It is a look at the data, so it stops early
// rather than making anyone wait: PreviewMaxBytes is the largest file it opens
// at all (web/src/ui/file-view.ts mirrors it to skip the round trip), the rest
// cap the answer.
const (
	PreviewMaxBytes int64 = 25 * 1024 * 1024

	previewUnzipLimit int64 = 512 * 1024 * 1024 // a small zip can unpack to anything
	previewMaxSheets        = 50
	previewMaxRows          = 2000
	previewMaxCols          = 100
	previewMaxBytes         = 8 * 1024 * 1024 // cell text across the whole answer
	previewSlots            = 2               // opening a workbook or a document is the costly part
)

// ErrUnreadableWorkbook — the bytes passed the upload check but the workbook
// doesn't open (corrupt, or it unpacks past previewUnzipLimit).
var ErrUnreadableWorkbook = errors.New("unreadable workbook")

// WorkbookPreview is the body of GET /files/{id}/sheets. Truncated means there
// are more sheets than listed.
type WorkbookPreview struct {
	Sheets    []SheetPreview `json:"sheets"`
	Truncated bool           `json:"truncated"`
}

// SheetPreview holds a sheet's cell text as Excel displays it: number formats
// applied, formulas as their last saved result. Rows may differ in length and
// have no trailing blanks. Truncated means the sheet goes on past these rows
// or columns.
type SheetPreview struct {
	Name      string     `json:"name"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated"`
}

// ParseWorkbook reads a workbook's visible sheets. A sheet that can't be read
// as cells (a chart sheet) comes back empty rather than failing the workbook.
func ParseWorkbook(data []byte) (WorkbookPreview, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
		UnzipSizeLimit: previewUnzipLimit,
		// Excel's "short date" follows the reader's locale; the library would
		// fall back to US month-first, which here reads as a different day.
		ShortDatePattern: "dd.mm.yyyy",
	})
	if err != nil {
		return WorkbookPreview{}, ErrUnreadableWorkbook
	}
	defer f.Close()

	out := WorkbookPreview{Sheets: []SheetPreview{}}
	budget := previewMaxBytes
	for _, name := range f.GetSheetList() {
		if visible, err := f.GetSheetVisible(name); err == nil && !visible {
			continue
		}
		if len(out.Sheets) == previewMaxSheets {
			out.Truncated = true
			break
		}
		out.Sheets = append(out.Sheets, readSheet(f, name, &budget))
	}
	return out, nil
}

func readSheet(f *excelize.File, name string, budget *int) SheetPreview {
	s := SheetPreview{Name: name, Rows: [][]string{}}
	rows, err := f.Rows(name)
	if err != nil {
		return s
	}
	defer rows.Close()
	for rows.Next() {
		if len(s.Rows) == previewMaxRows || *budget <= 0 {
			s.Truncated = true
			break
		}
		cols, err := rows.Columns()
		if err != nil {
			break
		}
		if len(cols) > previewMaxCols {
			cols = cols[:previewMaxCols]
			s.Truncated = true
		}
		cols = trimBlankTail(cols)
		for _, c := range cols {
			*budget -= len(c)
		}
		s.Rows = append(s.Rows, cols)
	}
	for len(s.Rows) > 0 && len(s.Rows[len(s.Rows)-1]) == 0 {
		s.Rows = s.Rows[:len(s.Rows)-1]
	}
	return s
}

// trimBlankTail drops trailing blank cells; never nil, so a blank row encodes
// as [] rather than null.
func trimBlankTail(cols []string) []string {
	n := len(cols)
	for n > 0 && strings.TrimSpace(cols[n-1]) == "" {
		n--
	}
	if n == 0 {
		return []string{}
	}
	return cols[:n]
}

// Sheets handles GET /files/{id}/sheets: a workbook's cells as JSON, for the
// file viewer. The same read gate as Download; files never change after upload,
// so the answer caches like the file does.
func (h *Handler) Sheets(w http.ResponseWriter, r *http.Request) {
	data, ok := h.previewBytes(w, r, IsWorkbookMime, "not_a_workbook", "file is not a workbook")
	if !ok {
		return
	}
	defer h.releasePreview()
	preview, err := ParseWorkbook(data)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "unreadable_workbook", "could not read the workbook", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	httpx.JSON(w, http.StatusOK, preview)
}

// previewBytes is what every preview shares: the read gate of Download, the
// type the preview reads, PreviewMaxBytes, a preview slot held until the
// caller gives back with releasePreview, and the file's bytes. False means the
// answer is written and no slot is held.
func (h *Handler) previewBytes(w http.ResponseWriter, r *http.Request, readable func(string) bool, code, msg string) ([]byte, bool) {
	claims, _ := httpx.FromContext(r.Context())
	f, err := h.repo.Get(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "file") {
		return nil, false
	}
	if !h.resolver.CanReadParent(r.Context(), claims, f.Scope, f.ScopeRef) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "cannot access this file", nil)
		return nil, false
	}
	if !readable(f.MimeType) {
		httpx.Error(w, http.StatusUnsupportedMediaType, code, msg, nil)
		return nil, false
	}
	if f.SizeBytes > PreviewMaxBytes {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large_to_preview",
			"file is too large to preview", nil)
		return nil, false
	}

	select {
	case h.previews <- struct{}{}:
	case <-r.Context().Done():
		return nil, false // the viewer was closed while this waited
	}
	held := false // the slot goes to the caller only with the bytes, panics included
	defer func() {
		if !held {
			h.releasePreview()
		}
	}()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))

	var buf bytes.Buffer
	buf.Grow(int(f.SizeBytes))
	if err := h.repo.StreamTo(r.Context(), f, &buf); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return nil, false
	}
	held = true
	return buf.Bytes(), true
}

func (h *Handler) releasePreview() { <-h.previews }
