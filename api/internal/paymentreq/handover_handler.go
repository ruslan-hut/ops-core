package paymentreq

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// HandoverHandler serves 1C's «Передати в банк» (T1bb59f66) under the 1C
// integration key: whether a request may go, and handing it over. Nil p
// answers 503: the check or the bank is not configured.
type HandoverHandler struct {
	p *Pipeline
}

// NewHandoverHandler wires the handler; p nil switches it off.
func NewHandoverHandler(p *Pipeline) *HandoverHandler {
	return &HandoverHandler{p: p}
}

// Ready answers whether the request may be handed over now, and why not.
func (h *HandoverHandler) Ready(w http.ResponseWriter, r *http.Request) {
	if !h.on(w) {
		return
	}
	ans, err := h.p.Readiness(r.Context(), httpx.PathParam(r, "ref"))
	if !h.found(w, err) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, ans)
}

// Hand hands the request over to the bank, if it still may go.
func (h *HandoverHandler) Hand(w http.ResponseWriter, r *http.Request) {
	if !h.on(w) {
		return
	}
	// Lenient on purpose: 1C may send more of the request than is read here.
	var in HandoverRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, httpx.MaxJSONBodyBytes)).Decode(&in); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "invalid body", nil)
		return
	}
	in.User, in.EmployeeRef = strings.TrimSpace(in.User), strings.TrimSpace(in.EmployeeRef)
	if in.User == "" || in.EmployeeRef == "" {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Пользователь and Сотрудник_Key are required", nil)
		return
	}
	ans, end, err := h.p.Handover(r.Context(), httpx.PathParam(r, "ref"), in)
	if !h.found(w, err) {
		return
	}
	status := http.StatusOK
	switch end {
	case HandoverRefused:
		status = http.StatusConflict
	case HandoverUnavailable:
		status = http.StatusServiceUnavailable
	case HandoverBankRefused:
		status = http.StatusBadGateway
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, status, ans)
}

func (h *HandoverHandler) on(w http.ResponseWriter) bool {
	if h.p == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "handover_off", "the check or the bank is not configured", nil)
		return false
	}
	return true
}

// found writes the error answer, if any, and reports whether there was none.
func (h *HandoverHandler) found(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "payment request not found", nil)
	default:
		slog.Error("paymentreq.handover_failed", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "hand-over failed", nil)
	}
	return false
}
