package tasks

import (
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// snoozeReq is the body of POST /tasks/{id}/snooze.
type snoozeReq struct {
	Until  *time.Time `json:"until"`
	Reason string     `json:"reason"`
}

// Snooze defers a task until a date: POST /tasks/{id}/snooze.
//
// Gated on CanProgressTask for the same reason a check-in is — deciding to
// come back to this on Thursday is a statement about work in flight, so it
// belongs to the people doing it (and to whoever manages the task, which
// CanProgressTask already covers). Re-snoozing a sleeping task is an
// ordinary call, not an error: moving the date is how "one more day" works.
//
// Nothing else about the task changes. It keeps its status, its deadline and
// its place in every list; what the snooze buys is being left out of the
// attention buckets until SnoozeSweeper wakes it.
func (h *Handler) Snooze(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req snoozeReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Until == nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_until",
			"until required", nil)
		return
	}
	t, claims, ok := h.snoozeTarget(w, r, "defer")
	if !ok {
		return
	}
	// A finished task has no attention left to defer, and waking it later
	// would surface work nobody is doing.
	if t.Status == StatusClosed || t.Status == StatusArchived {
		httpx.Error(w, http.StatusUnprocessableEntity, "task_finished",
			"a finished task cannot be deferred", nil)
		return
	}
	now := nowUTC()
	until := req.Until.UTC()
	if !until.After(now) {
		httpx.Error(w, http.StatusUnprocessableEntity, "snooze_in_past",
			"until must be in the future", nil)
		return
	}
	reason := strings.TrimSpace(req.Reason)
	ev := SnoozeEvent{
		Until: &until, Reason: reason,
		By: claims.Email, ByName: claims.Name, At: now, Via: SnoozeViaSet,
	}
	set := bson.M{
		"snoozed_until": until,
		"snooze_reason": reason,
		"snoozed_by":    claims.Email,
		// Re-arm: a task put off again is asleep, not waiting to be picked
		// up, so it leaves the "came back" bucket. This is also the path
		// "one more day" takes.
		"snooze_woke_at": nil,
		"updated_at":     now,
	}
	if err := h.repo.Update(r.Context(), id, set, bson.M{"snooze_log": ev}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t2, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	httpx.JSON(w, http.StatusOK, t2)
}

// Unsnooze wakes a task by hand: DELETE /tasks/{id}/snooze. Same gate as
// Snooze. It is both "never mind, I'm on it now" and the acknowledgement of
// a reminder that has already gone off — either way the task stops being
// deferred and goes back to being ordinary open work.
//
// A task that was never deferred answers 200 with the task unchanged: the
// caller asked for it to be awake and it is, and a 422 would only make the
// client check first.
func (h *Handler) Unsnooze(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	t, claims, ok := h.snoozeTarget(w, r, "wake")
	if !ok {
		return
	}
	if t.SnoozedUntil == nil {
		httpx.JSON(w, http.StatusOK, t)
		return
	}
	now := nowUTC()
	ev := SnoozeEvent{
		Until: t.SnoozedUntil, Reason: t.SnoozeReason,
		By: claims.Email, ByName: claims.Name, At: now, Via: SnoozeViaCancel,
	}
	if err := h.repo.Update(r.Context(), id, clearSnooze(now), bson.M{"snooze_log": ev}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t2, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	httpx.JSON(w, http.StatusOK, t2)
}

// snoozeTarget loads the task for a snooze change and checks the caller may
// make it. A task they can't see answers 404, exactly as GET /tasks/{id}
// does, so the two agree and the snooze routes can't be used to find out
// which ids exist; one they can see but aren't working on answers 403.
func (h *Handler) snoozeTarget(w http.ResponseWriter, r *http.Request, verb string) (Task, *httpx.Claims, bool) {
	t, err := h.repo.Get(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return Task{}, nil, false
	}
	claims, _ := httpx.FromContext(r.Context())
	if !CanView(claims, t) {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return Task{}, nil, false
	}
	if !auth.CanProgressTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only someone working on this task can "+verb+" it", nil)
		return Task{}, nil, false
	}
	return t, claims, true
}

// clearSnooze is the $set that takes a task out of being deferred
// altogether. Written to nil rather than $unset so the sweeper's
// "snoozed_until != nil" filter reads the same on a task that has slept
// before and one that never has.
func clearSnooze(now time.Time) bson.M {
	return bson.M{
		"snoozed_until":  nil,
		"snooze_reason":  "",
		"snoozed_by":     "",
		"snooze_woke_at": nil,
		"updated_at":     now,
	}
}
