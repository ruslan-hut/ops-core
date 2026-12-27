package onec

import (
	"errors"
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// maxUploadBytes caps the 1C CSV upload. 5 MiB is generous — a
// typical 1C export of a chart of accounts or a single year of
// movements lands well under 1 MiB; the cap defends against a
// runaway client streaming megabytes per row.
const maxUploadBytes = int64(5 << 20)

type Handler struct {
	importer *Importer
}

func NewHandler(i *Importer) *Handler { return &Handler{importer: i} }

// Status — operator-visible snapshot. Mirrors sheets.Status / mailer
// shape so the same /health/* convention applies.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{
		"enabled":  h.importer.cfg.OneC.Enabled,
		"encoding": h.importer.cfg.OneC.Encoding,
		"maxBytes": maxUploadBytes,
	})
}

// Import handles POST /admin/onec/import. Accepts a multipart upload
// with a single `file` field. Returns the parsed-row count + any
// per-row errors. Loopback-only at Stage-1.
func (h *Handler) Import(w http.ResponseWriter, r *http.Request) {
	// Bound the body before parsing so a malicious operator (or a
	// disk-fueled `curl --data-binary @huge.csv`) can't drag the
	// process around.
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large",
			"upload exceeded 5 MiB cap or could not be parsed as multipart", nil)
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "missing_file",
			"multipart field 'file' is required", nil)
		return
	}
	defer file.Close()

	stats, err := h.importer.Import(r.Context(), file)
	switch {
	case err == nil:
		stats.Errors = append(stats.Errors,
			"filename: "+hdr.Filename)
		httpx.JSON(w, http.StatusOK, stats)
	case errors.Is(err, ErrDisabled):
		httpx.Error(w, http.StatusServiceUnavailable, "onec_disabled",
			"1C import disabled — set OPSCORE_ONEC_ENABLED=true to allow", nil)
	case errors.Is(err, ErrEmpty):
		httpx.Error(w, http.StatusUnprocessableEntity, "empty_csv",
			"uploaded CSV has no data rows past the header", nil)
	default:
		httpx.Error(w, http.StatusInternalServerError, "onec_error", err.Error(), nil)
	}
}
