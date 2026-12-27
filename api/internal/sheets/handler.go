package sheets

import (
	"errors"
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler exposes Push / Pull over HTTP. Stage-1 wiring points it at
// the loopback-only admin route group so non-operator callers can't
// trigger a sync. When the real integration lands we may relax to a
// system-admin gate so the UI can drive it without server access.
type Handler struct {
	svc *Service
}

func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

// Status mirrors /health/mailer — operator-visible snapshot of the
// integration's wiring. Loopback only.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, h.svc.Status())
}

// Push handles POST /admin/sheets/push.
func (h *Handler) Push(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.Push(r.Context())
	h.respond(w, stats, err)
}

// Pull handles POST /admin/sheets/pull.
func (h *Handler) Pull(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.Pull(r.Context())
	h.respond(w, stats, err)
}

// respond maps the package's sentinel errors to operator-facing
// HTTP codes:
//   - nil          → 200 with stats
//   - NotConfigured→ 503 (integration disabled / missing creds)
//   - NotImplemented→ 501 (config is fine, real client not landed)
//   - anything else → 500 with the message
func (h *Handler) respond(w http.ResponseWriter, stats SyncStats, err error) {
	switch {
	case err == nil:
		httpx.JSON(w, http.StatusOK, stats)
	case errors.Is(err, ErrNotConfigured):
		httpx.Error(w, http.StatusServiceUnavailable, "sheets_disabled",
			"sheets integration is disabled — set OPSCORE_SHEETS_ENABLED=true and supply credentials", nil)
	case errors.Is(err, ErrNotImplemented):
		httpx.Error(w, http.StatusNotImplemented, "sheets_stub",
			"sheets sync skeleton in place; real Push/Pull client not yet wired", nil)
	default:
		httpx.Error(w, http.StatusInternalServerError, "sheets_error", err.Error(), nil)
	}
}
