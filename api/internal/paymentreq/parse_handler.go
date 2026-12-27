package paymentreq

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// parseDeadline bounds one parse: reading a few pages is quick, the model
// call is what takes time (ai's own call timeout is 90 s). The route is
// exempt from the router's 30 s ceiling for this reason.
const parseDeadline = 110 * time.Second

// WithParser turns on POST /payment-request-drafts/{id}/parse.
func (h *DraftHandler) WithParser(p *DocParser, files draftFileSource) *DraftHandler {
	h.parser, h.parseFiles = p, files
	return h
}

// parseBody names the files to read; none means all of the draft's.
type parseBody struct {
	FileIDs []string `json:"fileIds"`
}

// ParseDocument reads the payment details off the draft's attached document
// for the form to propose. It fills none of the draft's fields — nor anything
// in 1C — but keeps the reading on the draft (Draft.Parse), and marks the
// draft as filled from a document once anything was read, so Send asks for
// the confirmations.
func (h *DraftHandler) ParseDocument(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.writer(w, r)
	if !ok {
		return
	}
	if h.parser == nil || h.parseFiles == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "parse_off", "document parsing is not configured", nil)
		return
	}
	d, ok := h.own(w, r, c)
	if !ok {
		return
	}
	var body parseBody
	if r.ContentLength != 0 {
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body)
		if err != nil && !errors.Is(err, io.EOF) {
			httpx.Error(w, http.StatusBadRequest, "bad_json", "invalid body", nil)
			return
		}
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(parseDeadline + 10*time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), parseDeadline)
	defer cancel()

	all, err := h.parseFiles.DraftFiles(ctx, d.ID)
	var limit *FilesLimitError
	if errors.As(err, &limit) {
		httpx.Error(w, http.StatusUnprocessableEntity, limit.Code, "the draft's files break the limits", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	files := pickFiles(withoutArchives(all), body.FileIDs)
	if len(files) == 0 {
		httpx.Error(w, http.StatusUnprocessableEntity, "no_files", "the draft has none of these files", nil)
		return
	}
	res, err := h.parser.Parse(ctx, files, c.Email, d.ID)
	if errors.Is(err, ErrBusy) {
		httpx.Error(w, http.StatusServiceUnavailable, "parse_busy", "the parser is busy, try again", nil)
		return
	}
	if errors.Is(err, ErrNoDocument) {
		httpx.Error(w, http.StatusUnprocessableEntity, "unreadable_document", "no PDF or picture to read among the files", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "parse_failed", "parse failed", nil)
		return
	}
	if d.Editable() {
		if err := h.store.SaveParse(r.Context(), d.ID, res); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "write failed", nil)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, res)
}

// pickFiles keeps the named files in the order named; none named keeps all.
// withoutArchives drops the draft's ZIP archives: their files are laid out
// and read one by one by ArchiveService, never as the one invoice.
func withoutArchives(all []DraftFile) []DraftFile {
	out := all[:0:0]
	for _, f := range all {
		if !files.PaymentArchive(bytes.NewReader(f.Data), int64(len(f.Data))) {
			out = append(out, f)
		}
	}
	return out
}

func pickFiles(all []DraftFile, ids []string) []DraftFile {
	if len(ids) == 0 {
		return all
	}
	byID := make(map[string]DraftFile, len(all))
	for _, f := range all {
		byID[f.ID] = f
	}
	var out []DraftFile
	seen := map[string]bool{}
	for _, id := range ids {
		if f, ok := byID[id]; ok && !seen[id] {
			out = append(out, f)
			seen[id] = true
		}
	}
	return out
}
