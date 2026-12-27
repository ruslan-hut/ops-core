package playbooks

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// ── Instantiate ───────────────────────────────────────────────────────────────

// instantiateReq carries the run-launch payload. Both `defaultResponsible`
// and `assignments` are optional — when neither is set, tasks are created
// with an empty `responsible[]` (legacy M1.2 behaviour preserved for
// callers that don't yet send assignments).
//
// Resolution order per step:
//  1. assignments[step.roleKey()] — when the step names a 1C position (or a
//     legacy role code) and the launcher picked someone for it.
//  2. defaultResponsible — fallback that applies to every otherwise-unmapped
//     step. Useful for playbooks where steps have no role set.
//  3. nothing — task is created without a responsible (current behaviour).
type instantiateReq struct {
	Name               string                  `json:"name"`
	StartDate          time.Time               `json:"startDate"`
	DefaultResponsible *tasks.Person           `json:"defaultResponsible"`
	Assignments        map[string]tasks.Person `json:"assignments"`
}

// Instantiate creates a PlaybookRun and one task per PlaybookStep.
// Each task deadline = startDate + step.OffsetDays + step.DurationDays.
//
// Best-effort atomic: on any task-insert failure, previously inserted tasks
// and the run document are rolled back. This avoids requiring a Mongo
// replica set for dev. When rs0 is mandated for production, swap the
// rollback for a session.WithTransaction call.
//
// Broadcast: a single run.created event. Per-task task.created is
// intentionally suppressed — the client refetches tasks on run.created
// (spec §3.3, §8 risk table).
func (h *Handler) Instantiate(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireManager(w, r)
	if !ok {
		return
	}
	id := httpx.PathParam(r, "id")

	p, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "playbook") {
		return
	}
	if p.Archived {
		httpx.Error(w, http.StatusUnprocessableEntity, "archived", "cannot instantiate an archived playbook", nil)
		return
	}

	var req instantiateReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_name", "name required", nil)
		return
	}
	if req.StartDate.IsZero() {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_start_date", "startDate required", nil)
		return
	}
	// Reject obviously broken assignments early — an empty email in any
	// supplied person is a frontend bug, not a "no responsible".
	if req.DefaultResponsible != nil && req.DefaultResponsible.Email == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_assignment",
			"defaultResponsible.email is empty", nil)
		return
	}
	for role, p := range req.Assignments {
		if p.Email == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_assignment",
				"assignments["+role+"].email is empty", nil)
			return
		}
	}

	// A run files a task per step on the people named: the same gate as
	// creating each task by hand (tasks.AssignableTask).
	var named []tasks.Person
	for _, step := range p.Steps {
		named = append(named, resolveResponsible(step, req.Assignments, req.DefaultResponsible)...)
	}
	var org tasks.UnitLookup
	if h.org != nil {
		org = h.org
	}
	if !tasks.AssignableTask(claims, org, named, nil, nil) {
		httpx.Error(w, http.StatusForbidden, "assign_forbidden",
			"a person named is not in the org structure: only an admin can put a task on them", nil)
		return
	}

	ctx := r.Context()
	now := time.Now().UTC()
	startDate := req.StartDate.UTC().Truncate(24 * time.Hour)

	run := PlaybookRun{
		ID:           "run" + uuid.NewString(),
		PlaybookID:   p.ID,
		PlaybookName: p.Name,
		Name:         req.Name,
		StartDate:    startDate,
		Status:       RunStatusActive,
		TaskCount:    len(p.Steps),
		CreatedBy:    claims.Email,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := h.runs.Insert(ctx, run); err != nil {
		slog.Error("playbooks.instantiate.run", "playbook", id, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "create run failed", nil)
		return
	}

	insertedTaskIDs := make([]string, 0, len(p.Steps))
	for _, step := range p.Steps {
		deadlineDay := startDate.AddDate(0, 0, step.OffsetDays+step.DurationDays)
		why := step.Description
		if why == "" {
			why = "Playbook step: " + step.Title
		}
		priority := step.Priority
		if priority == "" {
			priority = tasks.PriorityMedium
		}
		responsible := resolveResponsible(step, req.Assignments, req.DefaultResponsible)
		t := tasks.Task{
			ID:              h.tasks.NewID(ctx),
			Title:           step.Title,
			Why:             why,
			SuccessCriteria: "Step completed as defined in playbook",
			Status:          tasks.StatusDraft,
			Priority:        priority,
			Deadline:        &deadlineDay,
			UnitID:          h.taskUnitFor(step),
			LinkedRunID:     run.ID,
			StepID:          step.ID,
			Responsible:     responsible,
			Watchers:        []tasks.Person{},
			Reviewer:        tasks.DefaultReviewer(claims.Email, claims.Name, nil, responsible, h.reviewerOrg(claims)),
			Steps:           []tasks.Step{},
			Checkins:        []tasks.Checkin{},
			Escalations:     []tasks.Escalation{},
			Comments:        []tasks.Comment{},
			History:         []tasks.HistoryItem{{To: tasks.StatusDraft, By: claims.Email, ByName: claims.Name, At: now}},
			CreatedBy:       claims.Email,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := h.tasks.Insert(ctx, t); err != nil {
			slog.Error("playbooks.instantiate.task",
				"run", run.ID, "step", step.ID,
				"inserted", len(insertedTaskIDs), "err", err)
			h.rollbackInstantiate(ctx, run.ID, insertedTaskIDs)
			httpx.Error(w, http.StatusInternalServerError, "db_error", "create task failed", nil)
			return
		}
		insertedTaskIDs = append(insertedTaskIDs, t.ID)
	}

	h.broadcast(realtime.EventRunCreated, run)
	httpx.JSON(w, http.StatusCreated, run)
}

// rollbackInstantiate removes the run + every successfully inserted task.
// Errors during rollback are logged but not surfaced — the original error
// is what the client needs to see.
func (h *Handler) rollbackInstantiate(ctx context.Context, runID string, taskIDs []string) {
	for _, id := range taskIDs {
		if err := h.tasks.Delete(ctx, id); err != nil {
			slog.Error("playbooks.instantiate.rollback.task", "task", id, "err", err)
		}
	}
	if err := h.runs.Delete(ctx, runID); err != nil {
		slog.Error("playbooks.instantiate.rollback.run", "runID", runID, "err", err)
	}
}

// ── Run management ────────────────────────────────────────────────────────────

func (h *Handler) ListRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rq := RunQuery{
		PlaybookID: q.Get("playbookId"),
		Status:     q.Get("status"),
	}
	if rq.Status != "" && !validRunStatus(rq.Status) {
		httpx.Error(w, http.StatusBadRequest, "invalid_status", "bad status filter", nil)
		return
	}
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			rq.Limit = n
		}
	}
	if v := q.Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			rq.Offset = n
		}
	}
	list, err := h.runs.List(r.Context(), rq)
	if err != nil {
		slog.Error("playbooks.list_runs", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, list)
}

// runTaskRef is the per-task snapshot inside RunDetail.
type runTaskRef struct {
	ID               string  `json:"id"`
	Status           string  `json:"status"`
	ResponsibleEmail string  `json:"responsibleEmail,omitempty"`
	Deadline         *string `json:"deadline,omitempty"`
}

type runDepInfo struct {
	StepID     string `json:"stepId"`
	TaskStatus string `json:"taskStatus,omitempty"`
}

type runStepInfo struct {
	StepID       string       `json:"stepId"`
	StepTitle    string       `json:"stepTitle"`
	OffsetDays   int          `json:"offsetDays"`
	DurationDays int          `json:"durationDays"`
	OwnerRole    string       `json:"ownerRole,omitempty"`
	OwnerUnitID  string       `json:"ownerUnitId,omitempty"`
	Task         *runTaskRef  `json:"task,omitempty"`
	DependsOn    []runDepInfo `json:"dependsOn"`
}

type runSummary struct {
	Total           int            `json:"total"`
	ByStatus        map[string]int `json:"byStatus"`
	OverdueCount    int            `json:"overdueCount"`
	BlockedCount    int            `json:"blockedCount"`
	CompletionPct   float64        `json:"completionPct"`
	NearestDeadline *time.Time     `json:"nearestDeadline,omitempty"`
}

type runDetail struct {
	Run      PlaybookRun   `json:"run"`
	Playbook playbookRef   `json:"playbook"`
	Summary  runSummary    `json:"summary"`
	Steps    []runStepInfo `json:"steps"`
}

type playbookRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (h *Handler) GetRun(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	run, err := h.runs.Get(r.Context(), id)
	if errors.Is(err, ErrRunNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "run not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "get failed", nil)
		return
	}

	pb, pbErr := h.repo.Get(r.Context(), run.PlaybookID)
	pbRef := playbookRef{ID: run.PlaybookID, Name: run.PlaybookName}
	if pbErr == nil {
		pbRef.Name = pb.Name
	}

	runTasks, err := h.tasks.ListByRunID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list tasks failed", nil)
		return
	}
	// Runs are open to everyone; their tasks are not (tasks.CanView). A step
	// whose task the caller can't read shows as having none.
	claims, _ := httpx.FromContext(r.Context())
	taskList := make([]tasks.Task, 0, len(runTasks))
	for _, t := range runTasks {
		if tasks.CanView(claims, t) {
			taskList = append(taskList, t)
		}
	}

	// stepID → task map
	stepTask := map[string]*runTaskRef{}
	now := time.Now().UTC()
	summary := runSummary{ByStatus: map[string]int{}}
	summary.Total = len(taskList)
	var nearest *time.Time

	for i := range taskList {
		t := &taskList[i]
		summary.ByStatus[t.Status]++
		if t.Status == tasks.StatusBlocked {
			summary.BlockedCount++
		}
		isDone := t.Status == tasks.StatusClosed || t.Status == tasks.StatusArchived
		if isDone {
			summary.CompletionPct++
		}
		if t.OverdueForDoer(now) {
			summary.OverdueCount++
		}
		if t.DeadlineOnDoer() && t.Deadline != nil {
			if nearest == nil || t.Deadline.Before(*nearest) {
				d := *t.Deadline
				nearest = &d
			}
		}

		ref := &runTaskRef{ID: t.ID, Status: t.Status}
		if len(t.Responsible) > 0 {
			ref.ResponsibleEmail = t.Responsible[0].Email
		}
		if t.Deadline != nil {
			ds := t.Deadline.Format(time.RFC3339)
			ref.Deadline = &ds
		}
		if t.StepID != "" {
			stepTask[t.StepID] = ref
		}
	}

	summary.NearestDeadline = nearest
	if summary.Total > 0 {
		summary.CompletionPct = summary.CompletionPct / float64(summary.Total) * 100
	}

	// Build steps using the playbook definition (or raw task data if playbook gone)
	var steps []runStepInfo
	if pbErr == nil {
		for _, s := range pb.Steps {
			deps := make([]runDepInfo, 0, len(s.DependsOn))
			for _, depID := range s.DependsOn {
				di := runDepInfo{StepID: depID}
				if dt, ok := stepTask[depID]; ok {
					di.TaskStatus = dt.Status
				}
				deps = append(deps, di)
			}
			steps = append(steps, runStepInfo{
				StepID:       s.ID,
				StepTitle:    s.Title,
				OffsetDays:   s.OffsetDays,
				DurationDays: s.DurationDays,
				OwnerRole:    s.OwnerRole,
				OwnerUnitID:  s.OwnerUnitID,
				Task:         stepTask[s.ID],
				DependsOn:    deps,
			})
		}
	} else {
		// Fallback: one entry per task. No OwnerRole here — it belongs to the
		// playbook step definition, which is exactly what's missing on this
		// branch. The task used to carry a copy of it; that copy is gone.
		for i := range taskList {
			t := &taskList[i]
			steps = append(steps, runStepInfo{
				StepID:    t.StepID,
				StepTitle: t.Title,
				Task:      stepTask[t.StepID],
				DependsOn: []runDepInfo{},
			})
		}
	}
	if steps == nil {
		steps = []runStepInfo{}
	}

	httpx.JSON(w, http.StatusOK, runDetail{
		Run:      run,
		Playbook: pbRef,
		Summary:  summary,
		Steps:    steps,
	})
}

type rescheduleReq struct {
	StartDate time.Time `json:"startDate"`
}

// Reschedule shifts all run tasks' deadlines by the whole-day difference
// between the old and new start dates, then updates the run's StartDate.
// Done/archived tasks are not touched (see tasks.Repo.ShiftDeadlinesByRunID).
func (h *Handler) Reschedule(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireManager(w, r)
	if !ok {
		return
	}
	id := httpx.PathParam(r, "id")

	run, err := h.runs.Get(r.Context(), id)
	if errors.Is(err, ErrRunNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "run not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "get failed", nil)
		return
	}
	if run.Status != RunStatusActive {
		httpx.Error(w, http.StatusUnprocessableEntity, "not_active", "only active runs can be rescheduled", nil)
		return
	}

	if !auth.CanDeleteOwnedArtifact(claims, run.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only creator or admin can reschedule", nil)
		return
	}

	var req rescheduleReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.StartDate.IsZero() {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_start_date", "startDate required", nil)
		return
	}

	newStart := req.StartDate.UTC().Truncate(24 * time.Hour)
	if newStart.Equal(run.StartDate) {
		httpx.JSON(w, http.StatusOK, run)
		return
	}
	// Whole-day delta — both dates are midnight UTC, so this is exact.
	deltaDays := int(newStart.Sub(run.StartDate) / (24 * time.Hour))

	if err := h.tasks.ShiftDeadlinesByRunID(r.Context(), run.ID, deltaDays); err != nil {
		slog.Error("playbooks.reschedule.shift", "run", run.ID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "shift deadlines failed", nil)
		return
	}
	now := time.Now().UTC()
	if err := h.runs.Update(r.Context(), id, bson.M{
		"start_date": newStart,
		"updated_at": now,
	}); err != nil {
		slog.Error("playbooks.reschedule.update", "run", run.ID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update run failed", nil)
		return
	}
	run.StartDate = newStart
	run.UpdatedAt = now
	h.broadcast(realtime.EventRunRescheduled, run)
	httpx.JSON(w, http.StatusOK, run)
}

// CancelRun cancels an active run and archives all its non-done tasks.
// Each archived task gets a history entry attributing the change to the
// canceller, and a tasks.reload event is broadcast so connected clients
// refresh any task views looking at this run.
func (h *Handler) CancelRun(w http.ResponseWriter, r *http.Request) {
	claims, ok := requireManager(w, r)
	if !ok {
		return
	}
	id := httpx.PathParam(r, "id")

	run, err := h.runs.Get(r.Context(), id)
	if errors.Is(err, ErrRunNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "run not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "get failed", nil)
		return
	}
	if run.Status != RunStatusActive {
		httpx.Error(w, http.StatusUnprocessableEntity, "not_active", "only active runs can be cancelled", nil)
		return
	}

	if !auth.CanDeleteOwnedArtifact(claims, run.CreatedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only creator or admin can cancel", nil)
		return
	}

	if err := h.tasks.ArchiveByRunID(r.Context(), run.ID, claims.Email); err != nil {
		slog.Error("playbooks.cancel.archive", "run", run.ID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "archive tasks failed", nil)
		return
	}
	if err := h.runs.Update(r.Context(), id, bson.M{
		"status":     RunStatusCancelled,
		"updated_at": time.Now().UTC(),
	}); err != nil {
		slog.Error("playbooks.cancel.update", "run", run.ID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update run failed", nil)
		return
	}
	h.broadcast(realtime.EventRunCancelled, map[string]string{"id": id})
	// Tasks moved to archived — connected task views need to refresh.
	h.broadcast(realtime.EventTasksReload, nil)
	w.WriteHeader(http.StatusNoContent)
}

// DeleteRun permanently removes a run and every task it spawned, in any
// status — active runs included. Unlike CancelRun nothing is left behind:
// the tasks go through the same purge cascade as the admin task hard
// delete (inbox rows, files, bonus records). The route sits in the
// system-admin group; this is a cleanup tool, not part of the everyday
// flow, which is CancelRun.
//
// Tasks go first, the run document last, so a failure part-way leaves
// the run visible and a retry finishes the job.
func (h *Handler) DeleteRun(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	if h.purge == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "unavailable", "task purge not configured", nil)
		return
	}

	run, err := h.runs.Get(r.Context(), id)
	if errors.Is(err, ErrRunNotFound) {
		httpx.Error(w, http.StatusNotFound, "not_found", "run not found", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "get failed", nil)
		return
	}

	taskList, err := h.tasks.ListByRunID(r.Context(), run.ID)
	if err != nil {
		slog.Error("playbooks.delete_run.list", "run", run.ID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list tasks failed", nil)
		return
	}
	if len(taskList) > 0 {
		ids := make([]string, len(taskList))
		for i := range taskList {
			ids[i] = taskList[i].ID
		}
		if _, err := h.purge(r.Context(), ids); err != nil {
			slog.Error("playbooks.delete_run.purge", "run", run.ID, "err", err)
			httpx.Error(w, http.StatusInternalServerError, "db_error", "delete tasks failed", nil)
			return
		}
	}
	if err := h.runs.Delete(r.Context(), run.ID); err != nil {
		slog.Error("playbooks.delete_run.run", "run", run.ID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete run failed", nil)
		return
	}
	h.broadcast(realtime.EventRunDeleted, map[string]string{"id": run.ID})
	w.WriteHeader(http.StatusNoContent)
}

func validRunStatus(s string) bool {
	switch s {
	case RunStatusActive, RunStatusCompleted, RunStatusCancelled:
		return true
	}
	return false
}
