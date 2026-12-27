package paymentreq

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// ArchiveFileView is a laid-out file as the form lists it.
type ArchiveFileView struct {
	AutoFile
	// Label names the document («Чек №12 від 03.12.2026»), "" when unread.
	Label string `json:"label,omitempty"`
	// Check is what to look at (DocCheck*).
	Check string `json:"check,omitempty"`
	// DuplicateOf is the SHA-256 of the file of the same receipt read first.
	DuplicateOf string `json:"duplicateOf,omitempty"`
	// Total is the document's total as the list counts it.
	Total string `json:"total,omitempty"`
}

// ArchiveProgress counts the files by state.
type ArchiveProgress struct {
	Total   int `json:"total"`
	Done    int `json:"done"`
	Failed  int `json:"failed"`
	Pending int `json:"pending"`
}

// ArchiveView is a request's files and list as the form and the page show
// them. Files with origin manual are the ones a person attached; Sellers
// counts the laid-out ones only.
type ArchiveView struct {
	Zips     []ArchiveZip      `json:"zips"`
	Files    []ArchiveFileView `json:"files"`
	Skipped  []SkippedEntry    `json:"skipped"`
	Items    []ItemRow         `json:"items"`
	Totals   []CurrencyTotal   `json:"totals"`
	Sellers  int               `json:"sellers"`
	Busy     bool              `json:"busy"`
	Progress ArchiveProgress   `json:"progress"`
	Delivery *Delivery         `json:"delivery,omitempty"`
	List     *Delivery         `json:"list,omitempty"`
	FromOneC bool              `json:"fromOneC,omitempty"`
	// Amount is what a draft's amount becomes by its archives (owner,
	// 2026-12-21): only once every file is read, and only when the total is
	// in one currency, the request's. Never on a request made in 1C, nor by
	// attached files alone: their amount is the invoice parser's.
	Amount string `json:"amount,omitempty"`

	manualOnly bool
}

// draftAmount is the request's amount by the archives for a request in
// currency (1C's name or code; empty is the hryvnia), "" when it is not one.
func (v ArchiveView) draftAmount(currency string) string {
	if v.Busy || v.FromOneC || v.manualOnly || len(v.Totals) != 1 || v.Totals[0].Currency != CurrencyCode(currencyOrBase(currency)) {
		return ""
	}
	if kop, ok := parseKop(v.Totals[0].Amount); !ok || kop <= 0 {
		return ""
	}
	return v.Totals[0].Amount
}

// ViewOf builds the view of an archive.
func ViewOf(a Archive) ArchiveView {
	sum := Summarize(a.Files)
	v := ArchiveView{
		Zips: a.Zips, Skipped: a.Skipped, Items: sum.Items, Totals: sum.Totals, Sellers: sum.Sellers,
		Busy: a.Busy(), Delivery: a.Delivery, List: a.List, FromOneC: a.FromOneC,
		Files:      make([]ArchiveFileView, 0, len(a.Files)),
		manualOnly: !slices.ContainsFunc(a.Files, func(f AutoFile) bool { return !f.manual() && f.counted() }),
	}
	if v.Zips == nil {
		v.Zips = []ArchiveZip{}
	}
	if v.Skipped == nil {
		v.Skipped = []SkippedEntry{}
	}
	if v.Items == nil {
		v.Items = []ItemRow{}
	}
	if v.Totals == nil {
		v.Totals = []CurrencyTotal{}
	}
	for _, f := range a.Files {
		fv := ArchiveFileView{AutoFile: f}
		if f.Doc != nil && f.Doc.IsDocument {
			fv.Label = docLabel(*f.Doc, f.Name)
		}
		if verdict, ok := sum.Verdict[f.SHA256]; ok {
			fv.Check, fv.DuplicateOf = verdict.Check, verdict.DuplicateOf
			if verdict.Check != DocCheckNoAmount {
				fv.Total = formatKop(verdict.Total)
			}
		}
		v.Files = append(v.Files, fv)
		v.Progress.Total++
		switch f.State {
		case AutoDone:
			v.Progress.Done++
		case AutoFailed:
			v.Progress.Failed++
		default:
			v.Progress.Pending++
		}
	}
	return v
}

// archiveErrors is what a draft's archives stand in the way of Send with: a
// supplier is paid for one supplier's documents (owner, 2026-12-21); for an
// expense the documents may name any number of sellers.
func archiveErrors(f DraftFields, a Archive) []FieldError {
	if f.Operation == OperationSupplier && Summarize(a.Files).Sellers > 1 {
		return []FieldError{{Field: "files", Message: "several_suppliers"}}
	}
	return nil
}

// ItemsFor is the list a draft's request goes to 1C with; nil when the draft
// has no ZIP archive — Send does not wait for its files to be read, and their
// list follows on its own.
func (s *ArchiveService) ItemsFor(ctx context.Context, draftID string) ([]Item, error) {
	a, err := s.store.Get(ctx, draftID)
	if errors.Is(err, ErrArchiveNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(a.Zips) == 0 || len(a.Files) == 0 || a.Busy() {
		return nil, nil
	}
	return Summarize(a.Files).OneCItems(), nil
}

// WithArchives turns on the draft's archive routes.
func (h *DraftHandler) WithArchives(a *ArchiveService) *DraftHandler {
	h.archives = a
	return h
}

// draftArchive loads the caller's draft's archive; false means answered.
func (h *DraftHandler) draftArchive(w http.ResponseWriter, r *http.Request) (Draft, Archive, bool) {
	c, _, ok := h.writer(w, r)
	if !ok {
		return Draft{}, Archive{}, false
	}
	d, ok := h.own(w, r, c)
	if !ok {
		return Draft{}, Archive{}, false
	}
	if h.archives == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "no archive", nil)
		return Draft{}, Archive{}, false
	}
	if d.Editable() {
		h.archives.SyncDraft(r.Context(), d.ID)
	}
	a, err := h.archives.Draft(r.Context(), d.ID)
	if errors.Is(err, ErrArchiveNotFound) {
		a = Archive{ID: d.ID}
	} else if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return Draft{}, Archive{}, false
	}
	return d, a, true
}

// DraftArchive answers what the draft's archives were laid out and read into
// (GET /payment-request-drafts/{id}/archive?currency=). The form polls it
// while Busy, and takes Amount into the request's amount.
func (h *DraftHandler) DraftArchive(w http.ResponseWriter, r *http.Request) {
	if _, a, ok := h.draftArchive(w, r); ok {
		v := ViewOf(a)
		v.Amount = v.draftAmount(r.URL.Query().Get("currency"))
		httpx.JSON(w, http.StatusOK, v)
	}
}

// RetryArchive reads again the files whose reading failed
// (POST /payment-request-drafts/{id}/archive/retry).
func (h *DraftHandler) RetryArchive(w http.ResponseWriter, r *http.Request) {
	d, _, ok := h.draftArchive(w, r)
	if !ok {
		return
	}
	if !d.Editable() {
		httpx.Error(w, http.StatusConflict, "locked", "draft already sent", nil)
		return
	}
	a, err := h.archives.Retry(r.Context(), d.ID)
	if err != nil && !errors.Is(err, ErrArchiveNotFound) {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, ViewOf(a))
}

// DraftArchiveFile sends one laid-out file
// (GET /payment-request-drafts/{id}/archive/files/{sha}), inline; ?download=1
// asks for the save dialog.
func (h *DraftHandler) DraftArchiveFile(w http.ResponseWriter, r *http.Request) {
	_, a, ok := h.draftArchive(w, r)
	if !ok {
		return
	}
	serveAutoFile(w, r, h.archives, a, httpx.PathParam(r, "sha"))
}

// WithArchives serves the archives of the requests.
func (h *Handler) WithArchives(a *ArchiveService) *Handler {
	h.archives = a
	return h
}

// RequestArchive answers the archive of a request (GET /payment-requests/{ref}/archive):
// what OpsCore laid out and read, and how the files went to 1C. 404 when the
// request has none.
func (h *Handler) RequestArchive(w http.ResponseWriter, r *http.Request) {
	_, q, ok := h.visible(w, r)
	if !ok {
		return
	}
	if h.archives == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "no archive", nil)
		return
	}
	a, err := h.archives.ByRef(r.Context(), q.Ref)
	switch {
	case errors.Is(err, ErrArchiveNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "no archive", nil)
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
	default:
		httpx.JSON(w, http.StatusOK, ViewOf(a))
	}
}

// RequestArchiveFile sends one file laid out of the request's archive
// (GET /payment-requests/{ref}/archive/files/{sha}).
func (h *Handler) RequestArchiveFile(w http.ResponseWriter, r *http.Request) {
	_, q, ok := h.visible(w, r)
	if !ok {
		return
	}
	if h.archives == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
		return
	}
	a, err := h.archives.ByRef(r.Context(), q.Ref)
	switch {
	case errors.Is(err, ErrArchiveNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
	default:
		serveAutoFile(w, r, h.archives, a, httpx.PathParam(r, "sha"))
	}
}

func serveAutoFile(w http.ResponseWriter, r *http.Request, s *ArchiveService, a Archive, sha string) {
	sha = strings.ToLower(sha)
	for _, f := range a.Files {
		if f.SHA256 != sha {
			continue
		}
		var body bytes.Buffer
		if err := s.Blob(r.Context(), f, &body); err != nil {
			if errors.Is(err, files.ErrNotFound) {
				httpx.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
				return
			}
			slog.Warn("paymentreq.archive_stream_failed", "archive", a.ID, "file", f.FileID, "err", err)
			httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
			return
		}
		disposition := "inline"
		if r.URL.Query().Get("download") == "1" || !docViewable(f.Mime) {
			disposition = "attachment"
		}
		w.Header().Set("Content-Type", f.Mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Length", strconv.Itoa(body.Len()))
		w.Header().Set("Content-Disposition", files.ContentDisposition(disposition, f.Name))
		w.Header().Set("Cache-Control", "private, no-cache")
		_, _ = w.Write(body.Bytes())
		return
	}
	httpx.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
}
