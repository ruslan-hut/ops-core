package tasks

import (
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// ---------- BP-linked tasks ----------

// ListByBP returns tasks linked to the given BP id. Wired at /bp/{id}/tasks
// purely for URL discoverability — same data is reachable via
// /tasks?linked_bp_id=…, but the BP-scoped URL reads better in client code.
func (h *Handler) ListByBP(w http.ResponseWriter, r *http.Request) {
	bpID := httpx.PathParam(r, "id")
	if bpID == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_id", "bp id required", nil)
		return
	}
	c, _ := httpx.FromContext(r.Context())
	ts, err := h.repo.List(r.Context(), Query{
		LinkedBpID: bpID,
		Limit:      maxListLimit,
		// Same scoping as GET /tasks. The URL is documented as an alias for
		// /tasks?linked_bp_id=..., so it must not be a way around the filter.
		Visibility: h.visibilityFor(c),
	})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, ts)
}
