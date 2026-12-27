package reports

import (
	"bytes"
	"fmt"
	"net/http"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler exposes the meeting-protocol PDF download. The signature is kept
// minimal so future report types (CSV exports, monthly summaries) can hang
// off the same package without expanding this handler in incompatible ways.
type Handler struct {
	svc *Service
	tz  *time.Location
}

func NewHandler(svc *Service, tz *time.Location) *Handler {
	if tz == nil {
		tz = time.UTC
	}
	return &Handler{svc: svc, tz: tz}
}

type protocolReq struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// MeetingProtocol renders the weekly protocol as a PDF blob. Accepts ISO-8601
// dates or full RFC3339 timestamps in `from` / `to`. Bare dates are
// interpreted in the server's configured timezone — that's what the team
// actually meant when they typed "2026-04-26".
func (h *Handler) MeetingProtocol(w http.ResponseWriter, r *http.Request) {
	var req protocolReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.From == "" || req.To == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_fields", "from and to required", nil)
		return
	}
	from, err := parseRange(req.From, h.tz, false)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_from", err.Error(), nil)
		return
	}
	to, err := parseRange(req.To, h.tz, true)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_to", err.Error(), nil)
		return
	}

	claims, _ := httpx.FromContext(r.Context())
	p, err := h.svc.MeetingProtocol(r.Context(), claims, from, to)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_range", err.Error(), nil)
		return
	}

	// Render into a buffer first so a render error returns JSON cleanly
	// instead of a half-streamed PDF.
	var buf bytes.Buffer
	if err := RenderProtocol(&buf, p, h.tz); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "render_error", err.Error(), nil)
		return
	}

	filename := fmt.Sprintf("opscore-meeting-%s_%s.pdf",
		from.In(h.tz).Format("2006-01-02"),
		to.Add(-time.Second).In(h.tz).Format("2006-01-02"))

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", buf.Len()))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// parseRange accepts either a YYYY-MM-DD calendar date (interpreted in tz)
// or a full RFC3339 timestamp. When `endOfDay` is true and the input was a
// bare date, the returned time is bumped to the start of the next day so
// callers can pass [from, to) inclusive ranges naturally.
func parseRange(s string, tz *time.Location, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, tz)
	if err != nil {
		return time.Time{}, fmt.Errorf("expected YYYY-MM-DD or RFC3339, got %q", s)
	}
	if endOfDay {
		t = t.Add(24 * time.Hour)
	}
	return t, nil
}
