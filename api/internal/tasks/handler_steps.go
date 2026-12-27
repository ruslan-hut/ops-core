package tasks

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// maxStepsPerTask caps a single task's steps[] so a malicious or
// runaway client can't blow up the document. 200 is more than enough —
// the methodology favours small, focused tasks; if a checklist hits 200
// items, the work probably wants splitting into subtasks instead.
const maxStepsPerTask = 200

// ---------- Add ----------

type addStepReq struct {
	Title string `json:"title"`
}

// AddStep appends a new unchecked step to the task. Gated by
// auth.CanProgressTask — the checklist is how the assignee tracks their own
// work, so responsible / owner_email qualify alongside the creator, a chief
// over the unit, and system admins.
//
// Progress rather than manage is the point: the assignee can no longer move
// the deadline, but they must still be able to run their own checklist.
// Participants are excluded (elevated watchers, not authority).
func (h *Handler) AddStep(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req addStepReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_title", "title required", nil)
		return
	}
	t, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanProgressTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible, the owner, the chief over this unit or an admin can edit the checklist", nil)
		return
	}
	if len(t.Steps) >= maxStepsPerTask {
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_steps",
			"checklist is full — split into subtasks instead", nil)
		return
	}

	step := Step{ID: "s" + uuid.NewString(), Title: title, Done: false}
	now := nowUTC()
	if err := h.repo.Update(r.Context(), id,
		bson.M{"updated_at": now},
		bson.M{"steps": step}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t2, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	httpx.JSON(w, http.StatusCreated, t2)
}

// ---------- Patch ----------

// patchStepReq accepts the editable subset of a step. Both fields are
// pointers so a caller can ask for a pure done-toggle (title=nil) or a
// pure rename (done=nil) without clobbering the unspecified field.
type patchStepReq struct {
	Title *string `json:"title"`
	Done  *bool   `json:"done"`
}

// PatchStep updates a step's title and / or done state. When done
// transitions to true, stamps doneBy + doneAt; when done transitions
// to false, clears both. Same auth gate as AddStep.
func (h *Handler) PatchStep(w http.ResponseWriter, r *http.Request) {
	taskID := httpx.PathParam(r, "id")
	stepID := httpx.PathParam(r, "stepId")
	var req patchStepReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Title == nil && req.Done == nil {
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	t, err := h.repo.Get(r.Context(), taskID)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanProgressTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible, the owner, the chief over this unit or an admin can edit the checklist", nil)
		return
	}
	// Locate the step so we can build a delta that respects done-state
	// transitions (only stamp doneBy / doneAt when it actually flips).
	var cur *Step
	for i := range t.Steps {
		if t.Steps[i].ID == stepID {
			cur = &t.Steps[i]
			break
		}
	}
	if cur == nil {
		httpx.Error(w, http.StatusNotFound, "step_not_found", "step not found", nil)
		return
	}

	set := bson.M{}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_title", "title required", nil)
			return
		}
		set["title"] = title
	}
	if req.Done != nil && *req.Done != cur.Done {
		set["done"] = *req.Done
		if *req.Done {
			now := nowUTC()
			set["done_by"] = claims.Email
			set["done_at"] = now
		} else {
			set["done_by"] = ""
			set["done_at"] = nil
		}
	}
	if len(set) == 0 {
		// Done flag matched current state and no title change — no-op,
		// but still return the task so the client stays in sync.
		httpx.JSON(w, http.StatusOK, t)
		return
	}
	if err := h.repo.UpdateStep(r.Context(), taskID, stepID, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	if done, _ := set["done"].(bool); done {
		h.clearAutoEscalations(r.Context(), t, newActivity(activityStep, claims.Name, claims.Email, nowUTC()))
	}
	t2, err := h.repo.Get(r.Context(), taskID)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	httpx.JSON(w, http.StatusOK, t2)
}

// ---------- Delete ----------

// DeleteStep removes a single step from the checklist. Idempotent —
// removing a missing step returns the unchanged task (no 404).
// Same auth gate as AddStep.
func (h *Handler) DeleteStep(w http.ResponseWriter, r *http.Request) {
	taskID := httpx.PathParam(r, "id")
	stepID := httpx.PathParam(r, "stepId")
	t, err := h.repo.Get(r.Context(), taskID)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanProgressTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible, the owner, the chief over this unit or an admin can edit the checklist", nil)
		return
	}
	if err := h.repo.DeleteStep(r.Context(), taskID, stepID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t2, err := h.repo.Get(r.Context(), taskID)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	httpx.JSON(w, http.StatusOK, t2)
}

// ---------- Reorder ----------

type reorderStepsReq struct {
	StepIDs []string `json:"stepIds"`
}

// ReorderSteps writes a new ordering of the steps slice. Step IDs in
// the request that don't match existing steps are skipped silently;
// step IDs that exist but are omitted from the request are appended
// to the end in their original order — defensive against a malformed
// reorder so data isn't lost. Auth gate matches AddStep.
func (h *Handler) ReorderSteps(w http.ResponseWriter, r *http.Request) {
	taskID := httpx.PathParam(r, "id")
	var req reorderStepsReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	t, err := h.repo.Get(r.Context(), taskID)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	if !auth.CanProgressTask(claims, taskZone(t)) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible, the owner, the chief over this unit or an admin can edit the checklist", nil)
		return
	}
	if len(req.StepIDs) == 0 {
		httpx.Error(w, http.StatusBadRequest, "invalid_args", "stepIds required", nil)
		return
	}

	existing := make(map[string]Step, len(t.Steps))
	for _, s := range t.Steps {
		existing[s.ID] = s
	}
	seen := map[string]bool{}
	out := make([]Step, 0, len(t.Steps))
	for _, sid := range req.StepIDs {
		if seen[sid] {
			continue
		}
		if s, ok := existing[sid]; ok {
			out = append(out, s)
			seen[sid] = true
		}
	}
	// Append any steps the request forgot at the end in original order
	// (data preservation over strict ordering — better to keep all the
	// items than to silently drop a step on a buggy drag-drop).
	for _, s := range t.Steps {
		if !seen[s.ID] {
			out = append(out, s)
		}
	}

	if err := h.repo.SetSteps(r.Context(), taskID, out); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	t2, err := h.repo.Get(r.Context(), taskID)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t2)
	httpx.JSON(w, http.StatusOK, t2)
}
