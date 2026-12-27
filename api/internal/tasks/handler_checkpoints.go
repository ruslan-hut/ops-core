package tasks

import (
	"net/http"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// ---------- Checkpoint done / undone ----------

type checkpointReq struct {
	Done *bool `json:"done"`
}

// SetCheckpoint ticks or unticks one checkpoint. Checkpoints are laid out at
// unpack by whoever manages the task, but reaching one is progress on the
// work — so, like a check-in, it belongs to CanProgressTask. Before this the
// only writer of done_at was the unpack form, which the assignee cannot open,
// so a checkpoint could be seen but never reached.
func (h *Handler) SetCheckpoint(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	cpID := httpx.PathParam(r, "cpId")
	var req checkpointReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Done == nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_fields", "done required", nil)
		return
	}
	cur, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanProgressTask(claims, taskZone(cur)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only someone working on this task can mark checkpoints", nil)
		return
	}
	var doneAt *time.Time
	if *req.Done {
		now := nowUTC()
		doneAt = &now
	}
	found, err := h.repo.SetCheckpointDone(r.Context(), id, cpID, doneAt, claims.Email, claims.Name)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	if !found {
		httpx.Error(w, http.StatusNotFound, "not_found", "checkpoint not found", nil)
		return
	}
	if doneAt != nil {
		h.clearAutoEscalations(r.Context(), cur, newActivity(activityCheckpoint, claims.Name, claims.Email, *doneAt))
	}
	t, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t)
	httpx.JSON(w, http.StatusOK, t)
}
