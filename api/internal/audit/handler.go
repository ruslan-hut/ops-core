package audit

import (
	"net/http"
	"strconv"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

const (
	defaultLimit = 100
	maxLimit     = 500
)

// Handler serves the journal to the admin console.
type Handler struct{ repo *Repo }

// NewHandler returns the journal handler.
func NewHandler(repo *Repo) *Handler { return &Handler{repo: repo} }

// List is GET /admin/audit?before=&actor=&limit=: entries newest first.
// `before` (an entry id) pages back from the oldest entry already shown.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var before bson.ObjectID
	if s := q.Get("before"); s != "" {
		id, err := bson.ObjectIDFromHex(s)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "bad_param", "before must be an entry id", nil)
			return
		}
		before = id
	}
	limit := defaultLimit
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.Error(w, http.StatusBadRequest, "bad_param", "limit must be a positive integer", nil)
			return
		}
		limit = min(n, maxLimit)
	}
	entries, err := h.repo.List(r.Context(), before, q.Get("actor"), int64(limit))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "journal read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"entries": entries, "more": len(entries) == limit})
}
