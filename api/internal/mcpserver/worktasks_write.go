package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// TaskWriter performs work-task writes as the caller. Implementations must
// go through the same code path as the REST API (validation, permissions,
// history, notifications, realtime) — the MCP layer adds no rules of its
// own. Satisfied by mcpTaskWriter in main.go, which replays each call
// through the tasks handlers in-process.
type TaskWriter interface {
	// Do sends body as JSON to the REST route method+path (e.g. POST
	// /tasks/{id}/move) and decodes the task it answers with. A refused
	// call is a *WriteError.
	Do(ctx context.Context, c *httpx.Claims, method, path string, body any) (tasks.Task, error)
	// People resolves emails to active accounts; unknown lists the emails
	// that match none.
	People(ctx context.Context, emails []string) (found []tasks.Person, unknown []string, err error)
	// RunningTimer answers GET /tasks/time/running as the caller: where
	// their stopwatch runs, nil when it runs nowhere.
	RunningTimer(ctx context.Context, c *httpx.Claims) (*RunningTimer, error)
}

// RunningTimer is the caller's stopwatch as GET /tasks/time/running gives it.
// Title is empty when the caller can no longer see the task.
type RunningTimer struct {
	TaskID    string    `json:"taskId"`
	Title     string    `json:"title"`
	StartedAt time.Time `json:"startedAt"`
}

// WriteError is a REST refusal: HTTP status plus the API's error code,
// message and details (raw JSON, nil when the refusal carried none).
type WriteError struct {
	Status  int
	Code    string
	Message string
	Details json.RawMessage
}

func (e *WriteError) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// CreateWorkTaskIn is the create_work_task input.
type CreateWorkTaskIn struct {
	Title           string
	Responsible     []string
	Deadline        string
	StartDate       string
	Priority        string
	Tags            []string
	Description     string
	Why             string
	SuccessCriteria string
	Steps           []string
	ParentID        string
	Restricted      bool
	Visibility      string
	Reviewer        string
	Project         string
	DependsOn       []string
}

// UpdateWorkTaskIn is the update_work_task input: empty / nil = unchanged.
type UpdateWorkTaskIn struct {
	ID              string
	Title           string
	Description     string
	Why             string
	SuccessCriteria string
	Priority        string
	Deadline        string
	StartDate       string
	Tags            []string
	Responsible     []string
	Restricted      *bool
	Visibility      string
	Reviewer        string
	Project         string
	DependsOn       []string
}

// CheckinWorkTaskIn is the checkin_work_task input.
type CheckinWorkTaskIn struct {
	ID       string
	Progress string
	NextStep string
	Metric   string
	Blockers string
}

// MoveWorkTaskIn is the move_work_task input.
type MoveWorkTaskIn struct {
	ID           string
	Status       string
	Reason       string
	LearningNote string
}

// CreateWorkTask is create_work_task.
func (t *Tools) CreateWorkTask(ctx context.Context, in CreateWorkTaskIn) Envelope {
	claims, e, ok := t.writeCaller(ctx, "new")
	if !ok {
		return e
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		e.Fail(ErrBadInput, "title is required")
		return e
	}
	body := map[string]any{
		"title": title,
		"tags":  in.Tags,
	}
	// None named: the server takes the project's, else the caller.
	if len(in.Responsible) > 0 {
		people, ok := t.people(ctx, &e, in.Responsible)
		if !ok {
			return e
		}
		body["responsible"] = people
	}
	if !t.putDate(&e, body, "deadline", in.Deadline, deadlineHour) || !t.putDate(&e, body, "startDate", in.StartDate, startHour) {
		return e
	}
	putStr(body, "priority", in.Priority)
	putStr(body, "why", in.Why)
	putStr(body, "successCriteria", in.SuccessCriteria)
	putStr(body, "parentId", in.ParentID)
	if in.DependsOn != nil {
		ids, ok := t.dependencyIDs(ctx, claims, &e, in.DependsOn)
		if !ok {
			return e
		}
		body["dependsOn"] = ids
	}
	if d := strings.TrimSpace(in.Description); d != "" {
		body["description"] = textToHTML(d)
	}
	if len(in.Steps) > 0 {
		body["steps"] = in.Steps
	}
	if in.Restricted {
		body["restricted"] = true
	}
	putStr(body, "visibility", in.Visibility)
	if !t.putReviewer(ctx, &e, body, in.Reviewer) {
		return e
	}
	if !t.putProject(ctx, &e, body, in.Project) {
		return e
	}
	// A closed project already protects the task. Closing it as well would hide
	// it from the project's own people, which is never what a default should do.
	if t.createsInClosedProject(ctx, claims, body) {
		delete(body, "restricted")
	}
	return t.write(ctx, claims, e, http.MethodPost, "/tasks", body)
}

// createsInClosedProject reports whether a create body lands in a closed project,
// named or followed from the parent. A parent that can't be read says no: the
// server answers for that one.
func (t *Tools) createsInClosedProject(ctx context.Context, c *httpx.Claims, body map[string]any) bool {
	if id, _ := body["linkedProjectId"].(string); id != "" {
		return t.projectClosed(ctx, id)
	}
	parentID, _ := body["parentId"].(string)
	if parentID == "" || t.tasks == nil {
		return false
	}
	parent, err := t.tasks.GetTask(ctx, c, parentID)
	return err == nil && parent.ProjectRestricted
}

// UpdateWorkTask is update_work_task.
func (t *Tools) UpdateWorkTask(ctx context.Context, in UpdateWorkTaskIn) Envelope {
	id := strings.TrimSpace(in.ID)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	body := map[string]any{}
	putStr(body, "title", in.Title)
	putStr(body, "why", in.Why)
	putStr(body, "successCriteria", in.SuccessCriteria)
	if d := strings.TrimSpace(in.Description); d != "" {
		body["description"] = textToHTML(d)
	}
	putStr(body, "priority", in.Priority)
	if !t.putDate(&e, body, "deadline", in.Deadline, deadlineHour) || !t.putDate(&e, body, "startDate", in.StartDate, startHour) {
		return e
	}
	if in.Tags != nil {
		body["tags"] = in.Tags
	}
	if in.Restricted != nil {
		body["restricted"] = *in.Restricted
	}
	switch v := strings.TrimSpace(in.Visibility); v {
	case "":
	case "default":
		body["visibility"] = ""
	default:
		body["visibility"] = v
	}
	if len(in.Responsible) > 0 {
		people, ok := t.people(ctx, &e, in.Responsible)
		if !ok {
			return e
		}
		body["responsible"] = people
	}
	if !t.putReviewer(ctx, &e, body, in.Reviewer) {
		return e
	}
	if !t.putProject(ctx, &e, body, in.Project) {
		return e
	}
	preserved := 0
	if in.DependsOn != nil {
		ids, ok := t.dependencyIDs(ctx, claims, &e, in.DependsOn)
		if !ok {
			return e
		}
		cur, err := t.tasks.GetTask(ctx, claims, id)
		if errors.Is(err, tasks.ErrNotFound) {
			e.Fail(ErrNotFound, "no visible task with this id")
			return e
		}
		if err != nil {
			e.Fail(ErrUnavailable, "task store read failed")
			return e
		}
		_, hidden, err := t.splitDependencies(ctx, claims, cur.DependsOn)
		if err != nil {
			e.Fail(ErrUnavailable, "dependency lookup failed")
			return e
		}
		body["dependsOn"] = append(ids, hidden...)
		preserved = len(hidden)
		ctx = tasks.WithExpectedDependencies(ctx, cur.DependsOn)
	}
	if len(body) == 0 {
		e.Fail(ErrBadInput, "nothing to change: pass at least one field")
		return e
	}
	result := t.write(ctx, claims, e, http.MethodPatch, "/tasks/"+url.PathEscape(id), body)
	if result.Error == "" && in.DependsOn != nil {
		result.Numbers["hiddenDependenciesPreserved"] = preserved
	}
	return result
}

// MoveWorkTask is move_work_task.
func (t *Tools) MoveWorkTask(ctx context.Context, in MoveWorkTaskIn) Envelope {
	id := strings.TrimSpace(in.ID)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	body := map[string]any{"status": strings.TrimSpace(in.Status)}
	putStr(body, "reason", in.Reason)
	putStr(body, "learningNote", in.LearningNote)
	return t.write(ctx, claims, e, http.MethodPost, "/tasks/"+url.PathEscape(id)+"/move", body)
}

// RespondWorkTask is respond_work_task.
func (t *Tools) RespondWorkTask(ctx context.Context, id, decision, reason, note string) Envelope {
	id = strings.TrimSpace(id)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	body := map[string]any{"decision": strings.TrimSpace(decision)}
	putStr(body, "reason", reason)
	putStr(body, "note", note)
	return t.write(ctx, claims, e, http.MethodPost, "/tasks/"+url.PathEscape(id)+"/acceptance", body)
}

// CommentWorkTask is comment_work_task.
func (t *Tools) CommentWorkTask(ctx context.Context, id, text string) Envelope {
	id = strings.TrimSpace(id)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	if strings.TrimSpace(text) == "" {
		e.Fail(ErrBadInput, "text is required")
		return e
	}
	return t.write(ctx, claims, e, http.MethodPost, "/tasks/"+url.PathEscape(id)+"/comments",
		map[string]any{"text": strings.TrimSpace(text)})
}

// CheckinWorkTask is checkin_work_task.
func (t *Tools) CheckinWorkTask(ctx context.Context, in CheckinWorkTaskIn) Envelope {
	id := strings.TrimSpace(in.ID)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	if strings.TrimSpace(in.Progress) == "" || strings.TrimSpace(in.NextStep) == "" {
		e.Fail(ErrBadInput, "progress and nextStep are required")
		return e
	}
	body := map[string]any{}
	putStr(body, "progress", in.Progress)
	putStr(body, "nextStep", in.NextStep)
	putStr(body, "metric", in.Metric)
	putStr(body, "blockers", in.Blockers)
	return t.write(ctx, claims, e, http.MethodPost, "/tasks/"+url.PathEscape(id)+"/checkins", body)
}

// EditCommentWorkTask is edit_comment_work_task. Mentions are left as they
// were — the agent writes plain text and cannot pick people to ping.
func (t *Tools) EditCommentWorkTask(ctx context.Context, id, commentID, text string) Envelope {
	id = strings.TrimSpace(id)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	commentID = strings.TrimSpace(commentID)
	if commentID == "" || strings.TrimSpace(text) == "" {
		e.Fail(ErrBadInput, "commentId and text are required")
		return e
	}
	return t.write(ctx, claims, e, http.MethodPatch, commentPath(id, commentID),
		map[string]any{"text": strings.TrimSpace(text)})
}

// DeleteCommentWorkTask is delete_comment_work_task.
func (t *Tools) DeleteCommentWorkTask(ctx context.Context, id, commentID string) Envelope {
	id = strings.TrimSpace(id)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	commentID = strings.TrimSpace(commentID)
	if commentID == "" {
		e.Fail(ErrBadInput, "commentId is required")
		return e
	}
	return t.write(ctx, claims, e, http.MethodDelete, commentPath(id, commentID), map[string]any{})
}

// SnoozeWorkTaskIn is the snooze_work_task input. An empty Until wakes the
// task instead of deferring it — one tool for both directions, because
// "never mind, I'm on it now" is the same decision reversed.
type SnoozeWorkTaskIn struct {
	ID     string
	Until  string
	Reason string
}

// SnoozeWorkTask is snooze_work_task: defer the task until a date, or wake
// it. A bare YYYY-MM-DD is read as the start of that working day, since a
// reminder is for when the work resumes, not when it is due.
func (t *Tools) SnoozeWorkTask(ctx context.Context, in SnoozeWorkTaskIn) Envelope {
	id := strings.TrimSpace(in.ID)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	path := "/tasks/" + url.PathEscape(id) + "/snooze"
	if strings.TrimSpace(in.Until) == "" {
		return t.write(ctx, claims, e, http.MethodDelete, path, map[string]any{})
	}
	body := map[string]any{}
	if !t.putDate(&e, body, "until", in.Until, startHour) {
		return e
	}
	putStr(body, "reason", in.Reason)
	return t.write(ctx, claims, e, http.MethodPost, path, body)
}

// AddStepWorkTask is add_step_work_task: one more checklist item, not done.
func (t *Tools) AddStepWorkTask(ctx context.Context, id, title string) Envelope {
	id = strings.TrimSpace(id)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	if strings.TrimSpace(title) == "" {
		e.Fail(ErrBadInput, "title is required")
		return e
	}
	return t.write(ctx, claims, e, http.MethodPost, "/tasks/"+url.PathEscape(id)+"/steps",
		map[string]any{"title": strings.TrimSpace(title)})
}

// UpdateStepWorkTask is update_step_work_task: tick or untick a checklist
// item, or rename it.
func (t *Tools) UpdateStepWorkTask(ctx context.Context, in UpdateStepWorkTaskIn) Envelope {
	id := strings.TrimSpace(in.ID)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	stepID := strings.TrimSpace(in.StepID)
	if stepID == "" {
		e.Fail(ErrBadInput, "stepId is required; step ids come from get_work_task (rows of kind step)")
		return e
	}
	body := map[string]any{}
	if in.Done != nil {
		body["done"] = *in.Done
	}
	if title := strings.TrimSpace(in.Title); title != "" {
		body["title"] = title
	}
	if len(body) == 0 {
		e.Fail(ErrBadInput, "nothing to change: pass done and/or title")
		return e
	}
	return t.write(ctx, claims, e, http.MethodPatch,
		"/tasks/"+url.PathEscape(id)+"/steps/"+url.PathEscape(stepID), body)
}

// EscalateWorkTask is escalate_work_task: the REST AddEscalation, rights and
// the level-3 Telegram alert included.
func (t *Tools) EscalateWorkTask(ctx context.Context, id string, level int, reason string) Envelope {
	id = strings.TrimSpace(id)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	if level < 1 || level > 3 {
		e.Fail(ErrBadInput, "level is 1, 2 or 3")
		return e
	}
	if strings.TrimSpace(reason) == "" {
		e.Fail(ErrBadInput, "reason is required")
		return e
	}
	return t.write(ctx, claims, e, http.MethodPost, "/tasks/"+url.PathEscape(id)+"/escalations",
		map[string]any{"level": level, "reason": strings.TrimSpace(reason)})
}

// ResolveEscalationWorkTaskIn is the resolve_escalation_work_task input.
type ResolveEscalationWorkTaskIn struct {
	ID           string
	EscalationID string
	Resolution   string
	Deadline     string
}

// ResolveEscalationWorkTask is resolve_escalation_work_task: the REST
// ResolveEscalation, which owns the rules — rights, the deadline L1/L2 need,
// already_resolved. All this adds is picking the latest open escalation when
// none is named.
func (t *Tools) ResolveEscalationWorkTask(ctx context.Context, in ResolveEscalationWorkTaskIn) Envelope {
	id := strings.TrimSpace(in.ID)
	id, claims, e, ok := t.writer(ctx, id)
	if !ok {
		return e
	}
	if strings.TrimSpace(in.Resolution) == "" {
		e.Fail(ErrBadInput, "resolution is required")
		return e
	}
	escID := strings.TrimSpace(in.EscalationID)
	if escID == "" {
		if t.tasks == nil {
			e.Fail(ErrBadInput, "escalationId is required")
			return e
		}
		task, err := t.tasks.GetTask(ctx, claims, id)
		if err != nil {
			e.Fail(ErrNotFound, "no visible task with this id; ids come from list_work_tasks")
			return e
		}
		if escID = latestOpenEscalation(task.Escalations); escID == "" {
			e.Fail(ErrRejected, "no_open_escalation: the task has no open escalation")
			return e
		}
	}
	body := map[string]any{"resolution": strings.TrimSpace(in.Resolution)}
	if !t.putDate(&e, body, "newDeadline", in.Deadline, deadlineHour) {
		return e
	}
	task, err := t.taskWriter.Do(ctx, claims, http.MethodPost,
		"/tasks/"+url.PathEscape(id)+"/escalations/"+url.PathEscape(escID)+"/resolve", body)
	var we *WriteError
	if errors.As(err, &we) && we.Code == "esc_not_found" {
		e.Fail(ErrRejected, "esc_not_found: no escalation with this id on the task; ids come from get_work_task")
		return e
	}
	return t.writeResult(ctx, claims, e, http.MethodPost, "/tasks/"+id+"/escalations/"+escID+"/resolve", task, err)
}

// latestOpenEscalation is the id of the newest escalation still open, "" when
// none is.
func latestOpenEscalation(escs []tasks.Escalation) string {
	var latest *tasks.Escalation
	for i := range escs {
		if escs[i].ResolvedAt != nil {
			continue
		}
		if latest == nil || !escs[i].CreatedAt.Before(latest.CreatedAt) {
			latest = &escs[i]
		}
	}
	if latest == nil {
		return ""
	}
	return latest.ID
}

// UpdateStepWorkTaskIn is the update_step_work_task input. Done is a pointer:
// "untick" (false) and "leave as is" (omitted) are different requests.
type UpdateStepWorkTaskIn struct {
	ID     string
	StepID string
	Done   *bool
	Title  string
}

func commentPath(id, commentID string) string {
	return "/tasks/" + url.PathEscape(id) + "/comments/" + url.PathEscape(commentID)
}

// writer returns the caller and a fresh envelope, or a failed envelope when
// writes are not wired or the call carries no identity.
func (t *Tools) writeCaller(ctx context.Context, key string) (*httpx.Claims, Envelope, bool) {
	e := liveEnvelope(key, TypeWorkTask)
	claims, ok := httpx.FromContext(ctx)
	if t.taskWriter == nil || !ok || claims.Email == "" {
		e.Fail(ErrUnavailable, "work task writes are not wired on this server")
		return nil, e, false
	}
	return claims, e, true
}

// writer is writeCaller for a write on an existing task: it also resolves the
// reference the agent passed (full id, short form, link) to the full id the
// REST routes take.
func (t *Tools) writer(ctx context.Context, key string) (string, *httpx.Claims, Envelope, bool) {
	claims, e, ok := t.writeCaller(ctx, key)
	if !ok {
		return "", nil, e, false
	}
	if t.tasks == nil {
		return key, claims, e, true
	}
	id, ok := t.resolveTaskID(ctx, claims, &e, key)
	return id, claims, e, ok
}

func (t *Tools) write(ctx context.Context, c *httpx.Claims, e Envelope, method, path string, body any) Envelope {
	task, err := t.taskWriter.Do(ctx, c, method, path, body)
	return t.writeResult(ctx, c, e, method, path, task, err)
}

// writeResult turns a replayed write's answer into the tool's reply.
func (t *Tools) writeResult(ctx context.Context, c *httpx.Claims, e Envelope, method, path string, task tasks.Task, err error) Envelope {
	var we *WriteError
	switch {
	case err == nil:
		slog.Info("mcp.work_tasks.write", "method", method, "path", path, "task", task.ID, "caller", c.Email)
		return t.workTaskEnvelope(ctx, task)
	case errors.As(err, &we) && we.Status == http.StatusNotFound:
		e.Fail(ErrNotFound, "no visible task with this id; ids come from list_work_tasks")
	case errors.As(err, &we) && we.Status == http.StatusForbidden:
		e.Fail(ErrForbidden, we.Code+": "+we.Message)
	case errors.As(err, &we) && we.Status < http.StatusInternalServerError:
		e.Fail(ErrRejected, we.Code+": "+we.Message)
	default:
		slog.Error("mcp.work_tasks.write", "err", err, "method", method, "path", path, "caller", c.Email)
		e.Fail(ErrUnavailable, "task store write failed")
	}
	return e
}

func (t *Tools) people(ctx context.Context, e *Envelope, emails []string) ([]tasks.Person, bool) {
	clean := make([]string, 0, len(emails))
	for _, m := range emails {
		if m = strings.ToLower(strings.TrimSpace(m)); m == "" {
			continue
		}
		// A name ("Роман", "хоменко") stands for the one person it matches.
		if !strings.Contains(m, "@") {
			email, err := t.emailForName(ctx, m)
			if err != nil {
				e.Fail(ErrBadInput, err.Error())
				return nil, false
			}
			m = strings.ToLower(email)
		}
		clean = append(clean, m)
	}
	if len(clean) == 0 {
		e.Fail(ErrBadInput, "responsible needs at least one email")
		return nil, false
	}
	found, unknown, err := t.taskWriter.People(ctx, clean)
	if err != nil {
		slog.Error("mcp.work_tasks.people", "err", err)
		e.Fail(ErrUnavailable, "user lookup failed")
		return nil, false
	}
	if len(unknown) > 0 {
		e.Fail(ErrBadInput, "no active OpsCore account for: "+strings.Join(unknown, ", "))
		return nil, false
	}
	return found, true
}

// noReviewer is the reviewer value that asks for no review. A plain "" can't
// say it: the tool schema can't tell an empty string from an omitted field.
const noReviewer = "none"

// putReviewer adds `reviewer` to a create / patch body: omitted stays omitted,
// "none" sends null, an email is resolved to its account.
func (t *Tools) putReviewer(ctx context.Context, e *Envelope, body map[string]any, reviewer string) bool {
	switch reviewer = strings.TrimSpace(reviewer); {
	case reviewer == "":
		return true
	case strings.EqualFold(reviewer, noReviewer):
		body["reviewer"] = nil
		return true
	}
	found, ok := t.people(ctx, e, []string{reviewer})
	if !ok {
		return false
	}
	body["reviewer"] = found[0]
	return true
}

// putProject adds `linkedProjectId` to a create / patch body: omitted stays
// omitted, "none" detaches, a name resolves to its project.
func (t *Tools) putProject(ctx context.Context, e *Envelope, body map[string]any, project string) bool {
	if strings.TrimSpace(project) == "" {
		return true
	}
	id, err := t.resolveProject(ctx, project)
	if err != nil {
		e.Fail(ErrBadInput, err.Error())
		return false
	}
	body["linkedProjectId"] = id
	return true
}

// Wall-clock hours a bare YYYY-MM-DD date resolves to: a deadline means the
// end of that working day (so "due Friday" is not overdue at Friday 00:01),
// a start date its beginning (so start and deadline may share a day).
const (
	deadlineHour = 18
	startHour    = 9
)

// putDate parses an RFC 3339 timestamp or a bare YYYY-MM-DD date into
// body[key]; a bare date is read as hour:00 in the OpsCore time zone.
func (t *Tools) putDate(e *Envelope, body map[string]any, key, v string, hour int) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return true
	}
	if ts, err := time.Parse(time.RFC3339, v); err == nil {
		body[key] = ts.UTC()
		return true
	}
	d, err := time.ParseInLocation("2006-01-02", v, t.loc())
	if err != nil {
		e.Fail(ErrBadInput, key+" must be YYYY-MM-DD or RFC 3339")
		return false
	}
	// time.Date, not d.Add: on a DST change day midnight + 18h is 17:00
	// or 19:00 on the wall clock.
	body[key] = time.Date(d.Year(), d.Month(), d.Day(), hour, 0, 0, 0, t.loc()).UTC()
	return true
}

func (t *Tools) loc() *time.Location {
	if t.location != nil {
		return t.location
	}
	return time.UTC
}

func putStr(body map[string]any, key, v string) {
	if v = strings.TrimSpace(v); v != "" {
		body[key] = v
	}
}

// textToHTML turns agent-written plain text into the rich-text HTML the
// task panel renders for description: one paragraph per line, escaped.
func textToHTML(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			b.WriteString("<p>" + html.EscapeString(line) + "</p>")
		}
	}
	return b.String()
}
