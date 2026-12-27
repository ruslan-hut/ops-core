package guide

import (
	"net/http"
	"strconv"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler serves the request registry to administrators (graph spec 6 §3, §5:
// admin and data owner only; a plain user never sees it aggregated).
// Mount under RequireSystemAdmin.
type Handler struct {
	repo *Repo
	now  func() time.Time
}

func NewHandler(repo *Repo) *Handler { return &Handler{repo: repo, now: time.Now} }

// Requests — GET /guide/requests?email=&offset=&limit= (newest first).
func (h *Handler) Requests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, total, err := h.repo.ListRequests(r.Context(), q.Get("email"), offset, limit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not list requests", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"requests": rows, "total": total, "offset": offset})
}

// Stats — GET /guide/stats?days=7: counts by kind, distinct askers and the
// share of requests the rules left to the model that it could not answer
// (the "unclassified" threshold graph spec 3 watches — a rising share means the
// recognition rules or the prompt need work, not the graph).
func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 365 {
		days = 7
	}
	since := h.now().Add(-time.Duration(days) * 24 * time.Hour)
	kinds, askers, err := h.repo.Stats(r.Context(), since)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not aggregate requests", nil)
		return
	}
	var total, unresolved int64
	for _, k := range kinds {
		total += k.Count
		switch k.Kind {
		case KindTruncated, KindError, KindUnavailable, KindRefused:
			unresolved += k.Count
		}
	}
	share := 0.0
	if total > 0 {
		share = float64(unresolved) / float64(total)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"since": since, "days": days, "total": total, "askers": askers,
		"byKind": kinds, "unresolved": unresolved, "unresolvedShare": share,
	})
}
