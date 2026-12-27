package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Time tracking through MCP: the stopwatch and the hand-entered amount, each
// a replay of the REST route the task panel's clock bar uses
// (internal/tasks/handler_time.go). Minutes, dates in the future, one clock
// per person and who may delete an entry are the server's rules; nothing here
// checks them a second time.

// StopTimerWorkTaskIn is the stop_timer_work_task input.
type StopTimerWorkTaskIn struct {
	ID      string
	Comment string
	Discard bool
}

// LogTimeWorkTaskIn is the log_time_work_task input.
type LogTimeWorkTaskIn struct {
	ID        string
	Minutes   int
	StartedAt string
	Comment   string
}

func timePath(id string) string { return "/tasks/" + url.PathEscape(id) + "/time" }

// StartTimerWorkTask is start_timer_work_task. A caller whose clock already
// runs is refused by the server with the other task in its details; the reply
// names it, so the agent can stop that one first.
func (t *Tools) StartTimerWorkTask(ctx context.Context, id string) Envelope {
	id, claims, e, ok := t.writer(ctx, strings.TrimSpace(id))
	if !ok {
		return e
	}
	path := timePath(id) + "/start"
	task, err := t.taskWriter.Do(ctx, claims, http.MethodPost, path, map[string]any{})
	var we *WriteError
	if errors.As(err, &we) && we.Code == "timer_running" {
		var other struct {
			TaskID string `json:"taskId"`
			Title  string `json:"title"`
		}
		_ = json.Unmarshal(we.Details, &other)
		hint := "timer_running: your timer is already running"
		if other.TaskID != "" {
			e.Meta["runningTaskId"] = other.TaskID
			e.Meta["runningTaskRef"] = tasks.ShortTaskRef(other.TaskID)
			hint += " on task " + other.TaskID
			if other.Title != "" {
				e.Meta["runningTaskTitle"] = other.Title
				hint += " «" + other.Title + "»"
			}
		}
		e.Fail(ErrRejected, hint+"; one clock per person — stop it with stop_timer_work_task first")
		return e
	}
	return t.writeResult(ctx, claims, e, http.MethodPost, path, task, err)
}

// StopTimerWorkTask is stop_timer_work_task: the elapsed span becomes a time
// entry, or with discard nothing is recorded.
func (t *Tools) StopTimerWorkTask(ctx context.Context, in StopTimerWorkTaskIn) Envelope {
	id, claims, e, ok := t.writer(ctx, strings.TrimSpace(in.ID))
	if !ok {
		return e
	}
	body := map[string]any{}
	putStr(body, "comment", in.Comment)
	if in.Discard {
		body["discard"] = true
	}
	return t.write(ctx, claims, e, http.MethodPost, timePath(id)+"/stop", body)
}

// LogTimeWorkTask is log_time_work_task: an amount typed in, optionally
// back-dated. A bare date is read as 09:00 OpsCore time — the start of that
// working day.
func (t *Tools) LogTimeWorkTask(ctx context.Context, in LogTimeWorkTaskIn) Envelope {
	id, claims, e, ok := t.writer(ctx, strings.TrimSpace(in.ID))
	if !ok {
		return e
	}
	body := map[string]any{"minutes": in.Minutes}
	if !t.putDate(&e, body, "startedAt", in.StartedAt, startHour) {
		return e
	}
	putStr(body, "comment", in.Comment)
	return t.write(ctx, claims, e, http.MethodPost, timePath(id), body)
}

// DeleteTimeEntryWorkTask is delete_time_entry_work_task.
func (t *Tools) DeleteTimeEntryWorkTask(ctx context.Context, id, entryID string) Envelope {
	id, claims, e, ok := t.writer(ctx, strings.TrimSpace(id))
	if !ok {
		return e
	}
	entryID = strings.TrimSpace(entryID)
	if entryID == "" {
		e.Fail(ErrBadInput, "entryId is required; entry ids come from get_work_task (sections.time)")
		return e
	}
	path := timePath(id) + "/" + url.PathEscape(entryID)
	task, err := t.taskWriter.Do(ctx, claims, http.MethodDelete, path, map[string]any{})
	// The route answers 404 for a missing entry too; that one isn't "no task".
	var we *WriteError
	if errors.As(err, &we) && we.Status == http.StatusNotFound && strings.Contains(we.Message, "time entry") {
		e.Fail(ErrNotFound, "no time entry with this id on the task; entry ids come from get_work_task (sections.time)")
		return e
	}
	return t.writeResult(ctx, claims, e, http.MethodDelete, path, task, err)
}

// GetRunningTimer is get_running_timer: where the caller's own clock runs.
func (t *Tools) GetRunningTimer(ctx context.Context) Envelope {
	claims, e, ok := t.writeCaller(ctx, "timer")
	if !ok {
		return e
	}
	rt, err := t.taskWriter.RunningTimer(ctx, claims)
	if err != nil {
		slog.Error("mcp.work_tasks.running_timer", "err", err, "caller", claims.Email)
		e.Fail(ErrUnavailable, "timer lookup failed")
		return e
	}
	if rt == nil {
		e.Meta["running"] = "false"
		return e
	}
	e.Meta["running"] = "true"
	e.Meta["taskId"] = rt.TaskID
	e.Meta["ref"] = tasks.ShortTaskRef(rt.TaskID)
	e.Meta["url"] = t.workTaskURL(rt.TaskID)
	e.Meta["startedAt"] = rt.StartedAt.UTC().Format(time.RFC3339)
	if rt.Title != "" {
		e.Meta["title"] = rt.Title
	}
	e.Numbers["elapsedMinutes"] = int(time.Since(rt.StartedAt).Minutes())
	return e
}

// timeRows are a task's time entries as get_work_task lists them, in the
// order they were written — every one, since the agent needs each id to
// delete it or to see what is already logged before topping a day up.
func timeRows(entries []tasks.TimeEntry) []map[string]any {
	rows := make([]map[string]any, 0, len(entries))
	for _, x := range entries {
		row := map[string]any{
			"kind": "time", "id": x.ID, "by": x.Name, "byEmail": x.Author,
			"minutes": x.Minutes, "source": x.Source, "at": x.At.UTC().Format(time.RFC3339),
		}
		if x.StartedAt != nil {
			row["startedAt"] = x.StartedAt.UTC().Format(time.RFC3339)
		}
		if x.EndedAt != nil {
			row["endedAt"] = x.EndedAt.UTC().Format(time.RFC3339)
		}
		if c := strings.TrimSpace(x.Comment); c != "" {
			row["comment"] = truncate(c, maxTextLen)
		}
		if x.Truncated {
			row["truncated"] = true
			row["measuredMinutes"] = x.MeasuredMinutes
		}
		if x.AutoStopped != "" {
			row["autoStopped"] = x.AutoStopped
		}
		rows = append(rows, row)
	}
	return rows
}

// statusRows are a task's status history, oldest first and never cut: the
// spans a task spent in each status are rebuilt from it. The creation row has
// no from; a row with from == to is a blocked reason rewritten in place.
func statusRows(history []tasks.HistoryItem) []map[string]any {
	rows := make([]map[string]any, 0, len(history))
	for _, h := range history {
		row := map[string]any{
			"kind": "status", "to": h.To, "byEmail": h.By, "at": h.At.UTC().Format(time.RFC3339),
		}
		if h.From != "" {
			row["from"] = h.From
		}
		if h.ByName != "" {
			row["by"] = h.ByName
		}
		if r := strings.TrimSpace(h.Reason); r != "" {
			row["reason"] = truncate(plainText(r), maxTextLen)
		}
		rows = append(rows, row)
	}
	return rows
}

// putTimerMeta marks the caller's own clock on this task.
func putTimerMeta(meta map[string]string, c *httpx.Claims, timers []tasks.TimeTimer) {
	if c == nil {
		return
	}
	for _, tm := range timers {
		if strings.EqualFold(strings.TrimSpace(tm.Author), strings.TrimSpace(c.Email)) {
			meta["timerRunning"] = "true"
			meta["timerStartedAt"] = tm.StartedAt.UTC().Format(time.RFC3339)
			return
		}
	}
}
