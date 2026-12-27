package mcpserver

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Each time tool is a replay of its REST route, with the body the panel sends.
func TestTimeToolsReplayRoutes(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")

	w := newFakeWriter()
	if e := writeTools(w).StartTimerWorkTask(ctx, "T1"); e.Error != "" {
		t.Fatalf("start: %s %s", e.Error, e.Hint)
	}
	if w.method != http.MethodPost || w.path != "/tasks/T1/time/start" || len(w.body) != 0 {
		t.Errorf("start = %s %s %v", w.method, w.path, w.body)
	}

	w = newFakeWriter()
	writeTools(w).StopTimerWorkTask(ctx, StopTimerWorkTaskIn{ID: "T1", Comment: " review ", Discard: true})
	if w.method != http.MethodPost || w.path != "/tasks/T1/time/stop" || w.body["comment"] != "review" || w.body["discard"] != true {
		t.Errorf("stop = %s %s %v", w.method, w.path, w.body)
	}
	w = newFakeWriter()
	writeTools(w).StopTimerWorkTask(ctx, StopTimerWorkTaskIn{ID: "T1"})
	if _, ok := w.body["discard"]; ok {
		t.Errorf("discard must be left out unless asked: %v", w.body)
	}

	w = newFakeWriter()
	writeTools(w).LogTimeWorkTask(ctx, LogTimeWorkTaskIn{ID: "T1", Minutes: 90, StartedAt: "2026-12-02", Comment: "x"})
	if w.method != http.MethodPost || w.path != "/tasks/T1/time" || w.body["minutes"] != 90 || w.body["comment"] != "x" {
		t.Errorf("log = %s %s %v", w.method, w.path, w.body)
	}
	// Bare date → 09:00 Kyiv (EET, UTC+2) = 07:00 UTC.
	if d, _ := w.body["startedAt"].(time.Time); !d.Equal(time.Date(2026, 12, 2, 7, 0, 0, 0, time.UTC)) {
		t.Errorf("startedAt = %v", w.body["startedAt"])
	}
	w = newFakeWriter()
	writeTools(w).LogTimeWorkTask(ctx, LogTimeWorkTaskIn{ID: "T1", Minutes: 5, StartedAt: "2026-12-02T15:30:00+02:00"})
	if d, _ := w.body["startedAt"].(time.Time); !d.Equal(time.Date(2026, 12, 2, 13, 30, 0, 0, time.UTC)) {
		t.Errorf("RFC 3339 startedAt = %v", w.body["startedAt"])
	}
	w = newFakeWriter()
	if e := writeTools(w).LogTimeWorkTask(ctx, LogTimeWorkTaskIn{ID: "T1", Minutes: 5, StartedAt: "02.12.2026"}); e.Error != ErrBadInput || w.method != "" {
		t.Errorf("bad date: %s, wrote %s", e.Error, w.method)
	}
	// Minutes are the server's to judge: an out-of-range amount still goes
	// there and comes back as its refusal.
	w = newFakeWriter()
	w.err = &WriteError{Status: 422, Code: "invalid_minutes", Message: "a single entry cannot exceed 24 hours"}
	if e := writeTools(w).LogTimeWorkTask(ctx, LogTimeWorkTaskIn{ID: "T1", Minutes: 2000}); e.Error != ErrRejected || !strings.Contains(e.Hint, "invalid_minutes") {
		t.Errorf("refusal: %s %q", e.Error, e.Hint)
	}

	w = newFakeWriter()
	writeTools(w).DeleteTimeEntryWorkTask(ctx, "T1", "tm-1")
	if w.method != http.MethodDelete || w.path != "/tasks/T1/time/tm-1" {
		t.Errorf("delete = %s %s", w.method, w.path)
	}
	w = newFakeWriter()
	if e := writeTools(w).DeleteTimeEntryWorkTask(ctx, "T1", " "); e.Error != ErrBadInput || w.method != "" {
		t.Errorf("no entry id: %s", e.Error)
	}
	w = newFakeWriter()
	w.err = &WriteError{Status: 404, Code: "not_found", Message: "time entry not found"}
	if e := writeTools(w).DeleteTimeEntryWorkTask(ctx, "T1", "tm-x"); e.Error != ErrNotFound || !strings.Contains(e.Hint, "time entry") {
		t.Errorf("missing entry: %s %q", e.Error, e.Hint)
	}
}

// A second clock is refused with the task the first one runs on, from the
// refusal's details.
func TestStartTimerNamesTheRunningTask(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := newFakeWriter()
	details, _ := json.Marshal(map[string]string{"taskId": "Tabcdef12-0000", "title": "Інша задача"})
	w.err = &WriteError{Status: 409, Code: "timer_running", Message: "you already have a running timer", Details: details}
	e := writeTools(w).StartTimerWorkTask(ctx, "T1")
	if e.Error != ErrRejected || !strings.Contains(e.Hint, "Tabcdef12-0000") || !strings.Contains(e.Hint, "Інша задача") || !strings.Contains(e.Hint, "stop_timer_work_task") {
		t.Fatalf("got %s %q", e.Error, e.Hint)
	}
	if e.Meta["runningTaskId"] != "Tabcdef12-0000" || e.Meta["runningTaskRef"] != "Tabcdef12" || e.Meta["runningTaskTitle"] != "Інша задача" {
		t.Errorf("meta = %v", e.Meta)
	}

	// The race path names only the id; the hint still says where.
	w.err = &WriteError{Status: 409, Code: "timer_running", Message: "x", Details: json.RawMessage(`{"taskId":"T1"}`)}
	e = writeTools(w).StartTimerWorkTask(ctx, "T1")
	if !strings.Contains(e.Hint, "on task T1") || e.Meta["runningTaskTitle"] != "" {
		t.Errorf("race: %q %v", e.Hint, e.Meta)
	}
}

func TestGetRunningTimer(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := newFakeWriter()
	if e := writeTools(w).GetRunningTimer(ctx); e.Error != "" || e.Meta["running"] != "false" {
		t.Fatalf("idle: %s %v", e.Error, e.Meta)
	}
	w.timer = &RunningTimer{TaskID: "Tabcdef12-0000", Title: "Бекапи", StartedAt: time.Now().Add(-30 * time.Minute)}
	e := writeTools(w).GetRunningTimer(ctx)
	if e.Meta["running"] != "true" || e.Meta["taskId"] != "Tabcdef12-0000" || e.Meta["ref"] != "Tabcdef12" ||
		e.Meta["title"] != "Бекапи" || !strings.HasSuffix(e.Meta["url"], "/task/Tabcdef12") {
		t.Errorf("meta = %v", e.Meta)
	}
	if m := e.Numbers["elapsedMinutes"]; m < 29 || m > 31 {
		t.Errorf("elapsed = %d", m)
	}
	w.err = errors.New("boom")
	if e := writeTools(w).GetRunningTimer(ctx); e.Error != ErrUnavailable {
		t.Errorf("failure: %s", e.Error)
	}
}

// get_work_task carries every time entry and the whole status history beside
// the capped list, and marks the caller's own clock.
func TestGetWorkTaskTimeAndStatus(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	started := at.Add(-2 * time.Hour)
	ended := at.Add(-time.Hour)
	task := tasks.Task{
		ID: "T9", Title: "time", Status: tasks.StatusInProgress,
		TimeEntries: []tasks.TimeEntry{
			{ID: "tm1", Author: "ops@example.com", Name: "Ops", Minutes: 600, Source: tasks.TimeSourceTimer,
				StartedAt: &started, EndedAt: &ended, At: ended, Truncated: true, MeasuredMinutes: 900, AutoStopped: tasks.TimerStopEndOfDay},
			{ID: "tm2", Author: "dev@example.com", Name: "Dev", Minutes: 30, Source: tasks.TimeSourceManual, At: at, Comment: "call"},
		},
		TimeTimers:       []tasks.TimeTimer{{Author: "OPS@example.com", StartedAt: at}},
		TimeSpentMinutes: 630,
	}
	// More moves than the list could ever hold.
	task.History = append(task.History, tasks.HistoryItem{To: tasks.StatusDraft, By: "ops@example.com", At: at.Add(-100 * time.Hour)})
	for i := 0; i < 60; i++ {
		from, to := tasks.StatusInProgress, tasks.StatusBlocked
		if i%2 == 1 {
			from, to = to, from
		}
		task.History = append(task.History, tasks.HistoryItem{From: from, To: to, By: "ops@example.com", ByName: "Ops", At: at.Add(time.Duration(i-90) * time.Hour), Reason: "r"})
	}
	src := &fakeTasks{rows: []tasks.Task{task}, visible: map[string]bool{"T9": true}}
	e := NewTools(fixtureService(), "https://ops.test").WithTasks(src).GetWorkTask(callerCtx("ops@example.com", "Ops"), "T9")
	if e.Error != "" {
		t.Fatalf("%s %s", e.Error, e.Hint)
	}

	tr := e.Sections["time"]
	if len(tr) != 2 || tr[0]["id"] != "tm1" || tr[1]["id"] != "tm2" {
		t.Fatalf("time rows = %v", tr)
	}
	if tr[0]["kind"] != "time" || tr[0]["minutes"] != 600 || tr[0]["truncated"] != true || tr[0]["measuredMinutes"] != 900 ||
		tr[0]["autoStopped"] != tasks.TimerStopEndOfDay || tr[0]["startedAt"] != started.Format(time.RFC3339) ||
		tr[0]["endedAt"] != ended.Format(time.RFC3339) || tr[0]["byEmail"] != "ops@example.com" || tr[0]["source"] != "timer" {
		t.Errorf("timer row = %v", tr[0])
	}
	if tr[1]["comment"] != "call" || tr[1]["source"] != "manual" || tr[1]["by"] != "Dev" {
		t.Errorf("manual row = %v", tr[1])
	}
	if _, ok := tr[1]["startedAt"]; ok {
		t.Errorf("manual row without a start date has none: %v", tr[1])
	}

	sr := e.Sections["status"]
	if len(sr) != 61 {
		t.Fatalf("status rows = %d, want all 61", len(sr))
	}
	if _, ok := sr[0]["from"]; ok || sr[0]["to"] != tasks.StatusDraft {
		t.Errorf("creation row = %v", sr[0])
	}
	if sr[1]["from"] != tasks.StatusInProgress || sr[1]["to"] != tasks.StatusBlocked || sr[1]["by"] != "Ops" || sr[1]["reason"] != "r" || sr[1]["kind"] != "status" {
		t.Errorf("move row = %v", sr[1])
	}
	if e.Numbers["statusMoves"] != 61 || e.Numbers["timeEntries"] != 2 || e.Numbers["timeSpentMinutes"] != 630 {
		t.Errorf("numbers = %v", e.Numbers)
	}
	if e.Meta["timerRunning"] != "true" || e.Meta["timerStartedAt"] != at.Format(time.RFC3339) {
		t.Errorf("timer meta = %v", e.Meta)
	}
	// Neither section spills into the capped list.
	for _, row := range e.List {
		if row["kind"] == "time" || row["kind"] == "status" {
			t.Fatalf("list carries %v", row)
		}
	}

	// Someone else's clock is not the caller's.
	e = NewTools(fixtureService(), "https://ops.test").WithTasks(src).GetWorkTask(callerCtx("dev@example.com", "Dev"), "T9")
	if _, ok := e.Meta["timerRunning"]; ok {
		t.Errorf("dev sees ops' timer as theirs: %v", e.Meta)
	}
}
