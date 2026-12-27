package tasks

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// Time tracking — the stopwatch and the hand-entered amount.
//
// Authority follows the check-in rule rather than the manage rule: recording
// the time you spent is a progress report on work in flight, so whoever may
// move the work along (auth.CanProgressTask) may log against it. Deleting is
// narrower — your own entry, or anyone who manages the task, because a total
// that anybody could quietly shrink is not worth keeping.

// loadForProgress fetches the task and checks the caller may record progress
// on it. Every handler here starts the same way; the 404-vs-403 split matches
// Get: an invisible task must not be distinguishable from a missing one.
func (h *Handler) loadForProgress(w http.ResponseWriter, r *http.Request, id string) (Task, *httpx.Claims, bool) {
	t, err := h.repo.Get(r.Context(), id)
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
			"only someone working on this task can log time", nil)
		return Task{}, nil, false
	}
	return t, claims, true
}

// reloadAndBroadcast re-reads the task after a mutation and publishes it.
// The reload error is a 500 on purpose — returning the stale in-scope copy
// would hand the client a document that no longer matches the database.
func (h *Handler) reloadAndBroadcast(w http.ResponseWriter, r *http.Request, id string, status int) {
	t, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastTask(realtime.EventTaskUpdated, t)
	httpx.JSON(w, status, t)
}

// runningTimerResp is the shell's floating stopwatch indicator: the task the
// caller's clock is on, and when it started. Deliberately not the whole Task —
// three fields are all the pill renders, and it deep-links by id for the rest.
type runningTimerResp struct {
	TaskID    string    `json:"taskId"`
	Title     string    `json:"title"`
	StartedAt time.Time `json:"startedAt"`
}

// RunningTimer answers "is the caller's clock running, and where" — 204 when
// it isn't.
//
// The indicator sits in the shell and must be right after a hard reload on any
// screen, including the ones that never load the task list, so it cannot be
// derived client-side from loaded tasks. This is a single indexed read
// (time_timers_author), which is why it can be asked on every app boot.
//
// No view gate: the caller's own stopwatch is on a task they were allowed to
// record progress on, and the response says nothing they didn't already write.
func (h *Handler) RunningTimer(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	t, err := h.repo.FindRunningTimer(r.Context(), claims.Email)
	switch {
	case errors.Is(err, ErrNotFound):
		w.WriteHeader(http.StatusNoContent)
		return
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	for _, tm := range t.TimeTimers {
		if strings.EqualFold(tm.Author, claims.Email) {
			httpx.JSON(w, http.StatusOK, runningTimerResp{
				TaskID: t.ID, Title: timerTitle(claims, t), StartedAt: tm.StartedAt,
			})
			return
		}
	}
	// The query matched on author, so getting here means the row was pulled
	// between the read and this loop — same answer as having no timer.
	w.WriteHeader(http.StatusNoContent)
}

// timerTitle names the task a clock runs on, unless the person has since lost
// sight of it: the clock is still theirs, the title no longer is.
func timerTitle(c *httpx.Claims, t Task) string {
	if !CanView(c, t) {
		return ""
	}
	return t.Title
}

// StartTimer begins a stopwatch for the caller on this task.
//
// Refuses when the caller already has one running anywhere — including on
// this same task. One clock per person is the whole point: two running timers
// would double-count the same hour, and nobody is doing two things at once.
// The error names the other task so the UI can offer to stop it.
func (h *Handler) StartTimer(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	_, claims, ok := h.loadForProgress(w, r, id)
	if !ok {
		return
	}

	running, err := h.repo.FindRunningTimer(r.Context(), claims.Email)
	switch {
	case err == nil:
		httpx.Error(w, http.StatusConflict, "timer_running",
			"you already have a running timer", map[string]string{
				"taskId": running.ID, "title": timerTitle(claims, running),
			})
		return
	case !errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}

	tm := TimeTimer{Author: claims.Email, Name: claims.Name, StartedAt: nowUTC()}
	switch err := h.repo.StartTimer(r.Context(), id, tm); {
	case errors.Is(err, ErrTimerAlreadyRunning):
		// Lost the race against the caller's own second click. Same answer
		// as above; the lookup just had not seen it yet.
		httpx.Error(w, http.StatusConflict, "timer_running",
			"you already have a running timer", map[string]string{"taskId": id})
		return
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.reloadAndBroadcast(w, r, id, http.StatusCreated)
}

type stopTimerReq struct {
	Comment string `json:"comment"`
	// Discard drops the span instead of recording it — the "I forgot to
	// stop this yesterday" escape hatch. Without it the only way out of a
	// mis-started timer would be to record a wrong number and then delete
	// the entry.
	Discard bool `json:"discard"`
}

// StopTimer ends the caller's stopwatch and records the elapsed span.
func (h *Handler) StopTimer(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req stopTimerReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	t, claims, ok := h.loadForProgress(w, r, id)
	if !ok {
		return
	}

	var startedAt time.Time
	for _, tm := range t.TimeTimers {
		if strings.EqualFold(tm.Author, claims.Email) {
			startedAt = tm.StartedAt
			break
		}
	}
	if startedAt.IsZero() {
		httpx.Error(w, http.StatusConflict, "no_timer",
			"no running timer on this task", nil)
		return
	}

	if req.Discard {
		if err := h.repo.CancelTimer(r.Context(), id, claims.Email); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
		h.reloadAndBroadcast(w, r, id, http.StatusOK)
		return
	}

	// A span longer than the cap is recorded as the cap, marked Truncated with
	// the measured amount beside it — the returned task carries the entry, and
	// that is what the client warns from.
	now := nowUTC()
	e := timerEntry(claims.Email, claims.Name, req.Comment, startedAt, now, now, h.timerCap())
	switch err := h.repo.StopTimer(r.Context(), id, claims.Email, startedAt, e); {
	case errors.Is(err, ErrNoTimer):
		httpx.Error(w, http.StatusConflict, "no_timer", "no running timer on this task", nil)
		return
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.reloadAndBroadcast(w, r, id, http.StatusCreated)
}

type timeEntryReq struct {
	Minutes int    `json:"minutes"`
	Comment string `json:"comment"`
	// StartedAt back-dates the entry ("3 hours, last Tuesday"). Optional;
	// defaults to now. A future date is rejected — you cannot have spent
	// time you have not spent yet.
	StartedAt *time.Time `json:"startedAt"`
}

// AddTimeEntry records an amount the caller types in, with no stopwatch.
func (h *Handler) AddTimeEntry(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req timeEntryReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if req.Minutes <= 0 {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_minutes",
			"minutes must be greater than zero", nil)
		return
	}
	if req.Minutes > MaxTimeEntryMinutes {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_minutes",
			"a single entry cannot exceed 24 hours", map[string]int{"max": MaxTimeEntryMinutes})
		return
	}
	now := nowUTC()
	if req.StartedAt != nil && req.StartedAt.After(now) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_started_at",
			"startedAt cannot be in the future", nil)
		return
	}
	if _, _, ok := h.loadForProgress(w, r, id); !ok {
		return
	}

	claims, _ := httpx.FromContext(r.Context())
	e := TimeEntry{
		ID: "tm" + uuid.NewString(), Author: claims.Email, Name: claims.Name,
		Minutes: req.Minutes, Comment: strings.TrimSpace(req.Comment),
		Source: TimeSourceManual, StartedAt: req.StartedAt, At: now,
	}
	if err := h.repo.AddTimeEntry(r.Context(), id, e); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.reloadAndBroadcast(w, r, id, http.StatusCreated)
}

// loadEntryForAmend fetches the task, finds the entry and checks the caller
// may change it. Shared by the two handlers that reach into an existing row,
// so the 404-vs-403 split can't drift between them: an invisible task is a
// 404 like everywhere else, and a missing entry is a 404 rather than a
// forbidden, because "which ids exist" is not something to leak either.
func (h *Handler) loadEntryForAmend(w http.ResponseWriter, r *http.Request, id, entryID string) (TimeEntry, bool) {
	t, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "task") {
		return TimeEntry{}, false
	}
	claims, _ := httpx.FromContext(r.Context())
	if !CanView(claims, t) {
		httpx.Error(w, http.StatusNotFound, "not_found", "task not found", nil)
		return TimeEntry{}, false
	}

	var entry *TimeEntry
	for i := range t.TimeEntries {
		if t.TimeEntries[i].ID == entryID {
			entry = &t.TimeEntries[i]
			break
		}
	}
	if entry == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "time entry not found", nil)
		return TimeEntry{}, false
	}
	if !canAmendTimeEntry(claims, taskZone(t), *entry) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the author or a task owner can change a time entry", nil)
		return TimeEntry{}, false
	}
	return *entry, true
}

type patchTimeEntryReq struct {
	Comment string `json:"comment"`
}

// PatchTimeEntry rewrites one entry's note.
//
// The note is the only editable part — see Repo.UpdateTimeEntryComment for
// why the amount is not. Clearing it is allowed: a note written in haste that
// says the wrong thing is worse than no note.
func (h *Handler) PatchTimeEntry(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	entryID := httpx.PathParam(r, "entryId")

	var req patchTimeEntryReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if _, ok := h.loadEntryForAmend(w, r, id, entryID); !ok {
		return
	}

	switch err := h.repo.UpdateTimeEntryComment(r.Context(), id, entryID, strings.TrimSpace(req.Comment)); {
	case errors.Is(err, ErrNoTimeEntry):
		httpx.Error(w, http.StatusNotFound, "not_found", "time entry not found", nil)
		return
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.reloadAndBroadcast(w, r, id, http.StatusOK)
}

// DeleteTimeEntry removes one row from the log.
//
// Author-or-manager: you may take back what you logged, and whoever owns the
// commitment may correct the record. Being merely responsible is not enough
// to delete someone else's entry.
func (h *Handler) DeleteTimeEntry(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	entryID := httpx.PathParam(r, "entryId")

	entry, ok := h.loadEntryForAmend(w, r, id, entryID)
	if !ok {
		return
	}

	switch err := h.repo.DeleteTimeEntry(r.Context(), id, entryID, entry.Minutes); {
	case errors.Is(err, ErrNoTimeEntry):
		httpx.Error(w, http.StatusNotFound, "not_found", "time entry not found", nil)
		return
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.reloadAndBroadcast(w, r, id, http.StatusOK)
}

// canAmendTimeEntry decides who may change a row in the log after the fact —
// rewrite its note, or take it out altogether.
//
// Deliberately narrower than the gate that writes one. Logging time is a
// progress report, so anyone working the task may add to it; but a total that
// every collaborator could quietly shrink is not a record of anything. So:
// your own entry, or whoever manages the task (auth.CanManageTask).
//
// A pure function of claims so it can be tested without a database, matching
// the convention in auth/perm.go.
func canAmendTimeEntry(c *httpx.Claims, z auth.TaskZone, e TimeEntry) bool {
	if c == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(e.Author), strings.TrimSpace(c.Email)) {
		return true
	}
	return auth.CanManageTask(c, z)
}

// elapsedMinutes rounds a span to the nearest minute, with a floor of 1.
//
// The floor matters: a 40-second fix that records zero looks like the timer
// was broken. A clock skew that would make the span negative also lands on 1
// rather than corrupting the running total with a negative number.
func elapsedMinutes(from, to time.Time) int {
	d := to.Sub(from)
	if d <= 0 {
		return 1
	}
	m := int(math.Round(d.Minutes()))
	if m < 1 {
		return 1
	}
	return m
}
