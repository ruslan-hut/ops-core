package notifications

import (
	"net/http"
	"strconv"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type Handler struct {
	repo *Repo
}

func NewHandler(repo *Repo) *Handler {
	return &Handler{repo: repo}
}

// Get handles GET /notifications?unreadOnly=1&limit=20. Always
// scoped to the caller — there is no recipient query param.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	if claims == nil || claims.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	unreadOnly := r.URL.Query().Get("unreadOnly") == "1"
	limit := 50
	if s := r.URL.Query().Get("limit"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			limit = n
		}
	}
	rows, err := h.repo.ListForUser(r.Context(), claims.Email, unreadOnly, limit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	unread, err := h.repo.CountUnread(r.Context(), claims.Email)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "count failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"rows":   rows,
		"unread": unread,
	})
}

// MarkRead handles POST /notifications/{id}/read. The id+caller pair
// is enforced in the repo — no extra check needed here.
func (h *Handler) MarkRead(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	if claims == nil || claims.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	id := httpx.PathParam(r, "id")
	if id == "" {
		httpx.Error(w, http.StatusBadRequest, "invalid_args", "id required", nil)
		return
	}
	if err := h.repo.MarkRead(r.Context(), id, claims.Email); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MarkAllRead handles POST /notifications/read-all. Bulk-marks every
// unread row for the caller as read, or only those named in the optional
// body's `ids`. Returns the count for the UI toast.
func (h *Handler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	if claims == nil || claims.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if r.ContentLength != 0 && !httpx.ReadJSON(w, r, &req) {
		return
	}
	n, err := h.repo.MarkAllRead(r.Context(), claims.Email, req.IDs)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"updated": n})
}
