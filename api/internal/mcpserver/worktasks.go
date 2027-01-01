package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// TypeWorkTask is an operational task from the tasks collection (the
// kanban) — not a responsibility-matrix row, which is TypeTask.
const TypeWorkTask = "work_task"

// maxTextLen caps each free-text field of a work task in an envelope.
const maxTextLen = 4000

// maxActivityRows caps the activity feed in get_work_task; steps,
// checkpoints and open escalations always come first.
const maxActivityRows = 20

// openStatuses is the "still on someone's plate" set — the default lens.
var openStatuses = []string{
	tasks.StatusDraft, tasks.StatusAwaitingAcceptance, tasks.StatusAwaitingStart,
	tasks.StatusInProgress, tasks.StatusBlocked, tasks.StatusAwaitingReview,
}

// TaskSource reads work tasks on behalf of one caller. Implementations
// apply the same visibility rule as GET /tasks and GET /tasks/{id}: a task
// the caller may not see is tasks.ErrNotFound, never a permission error.
// Satisfied by the mcpTaskAdapter in main.go — mcpserver imports neither
// orgstructure nor auth.
type TaskSource interface {
	ListTasks(ctx context.Context, c *httpx.Claims, q tasks.Query) ([]tasks.Task, int64, error)
	GetTask(ctx context.Context, c *httpx.Claims, id string) (tasks.Task, error)
	VisibleTaskIDs(ctx context.Context, c *httpx.Claims, ids []string) ([]string, error)
}

// WorkTaskFilter is the list_work_tasks input after defaults.
type WorkTaskFilter struct {
	Lens      string // mine | visible
	Status    string // open | all | one task status
	Due       string // "" | overdue | week
	Tag       string
	Search    string
	Project   string // project name, or noProject; see resolveProject
	Escalated bool   // only tasks with an open escalation
	Offset    int
}

// liveEnvelope starts a reply for data read straight from Mongo — no
// index behind it, so the source stamp says "live" with the read time.
func liveEnvelope(key, typ string) Envelope {
	return Envelope{
		Key: key, Type: typ,
		Numbers: map[string]int{},
		Meta:    map[string]string{},
		List:    []map[string]any{},
		Defects: []string{},
		Source:  SourceInfo{IndexVersion: "live", BuildDate: ptrTime(time.Now().UTC())},
	}
}

// ListWorkTasks is list_work_tasks: the caller's work tasks, nearest
// deadline first.
func (t *Tools) ListWorkTasks(ctx context.Context, f WorkTaskFilter) Envelope {
	e := liveEnvelope("tasks", TypeWorkTask)
	claims, ok := httpx.FromContext(ctx)
	if t.tasks == nil || !ok || claims.Email == "" {
		e.Fail(ErrUnavailable, "work tasks are not wired on this server")
		return e
	}

	if f.Lens == "" {
		f.Lens = "mine"
	}
	if f.Status == "" {
		f.Status = "open"
	}
	q := tasks.Query{
		Tag:            strings.TrimSpace(f.Tag),
		SortByDeadline: true,
		Limit:          MaxListRows,
		Offset:         int64(max(f.Offset, 0)),
		Escalated:      f.Escalated,
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		q.Search = s
	}
	if p := strings.TrimSpace(f.Project); p != "" {
		if strings.EqualFold(p, noProject) {
			q.NoProject = true
		} else {
			id, err := t.resolveProject(ctx, p)
			if err != nil {
				e.Fail(ErrBadInput, err.Error())
				return e
			}
			q.LinkedProjectID = id
		}
	}
	switch f.Lens {
	case "mine":
		q.AttachedTo = claims.Email
	case "doing":
		q.DoneBy = claims.Email
	case "visible":
	default:
		e.Fail(ErrBadInput, "lens is mine, doing or visible")
		return e
	}
	switch {
	case f.Status == "open":
		q.Statuses = openStatuses
	case f.Status == "all":
	case tasks.ValidStatus(f.Status):
		q.Status = f.Status
	default:
		e.Fail(ErrBadInput, "status is open, all or one of draft, awaiting_acceptance, awaiting_start, in_progress, blocked, awaiting_review, closed, archived")
		return e
	}
	// A deadline lens is about work still due: closed and archived tasks are
	// never overdue, so asking for them alongside one is a contradiction.
	if f.Due != "" && (f.Status == "all" || f.Status == tasks.StatusClosed || f.Status == tasks.StatusArchived) {
		e.Fail(ErrBadInput, "due applies to open tasks only; use status open or one open status")
		return e
	}
	now := time.Now().UTC()
	switch f.Due {
	case "":
	case "overdue":
		q.OverdueAt = &now
	case "week":
		week := now.Add(7 * 24 * time.Hour)
		q.DeadlineBefore = &week
	default:
		e.Fail(ErrBadInput, "due is overdue or week")
		return e
	}

	ts, total, err := t.tasks.ListTasks(ctx, claims, q)
	if err != nil {
		slog.Error("mcp.work_tasks.list", "err", err, "caller", claims.Email)
		e.Fail(ErrUnavailable, "task store read failed")
		return e
	}
	names := t.projectNameMap(ctx)
	rows := make([]map[string]any, 0, len(ts))
	for _, task := range ts {
		row := t.workTaskRow(task, now)
		if n := names[task.LinkedProjectID]; n != "" {
			row["project"] = n
		}
		rows = append(rows, row)
	}
	e.Meta = map[string]string{"lens": f.Lens, "status": f.Status}
	if p := strings.TrimSpace(f.Project); p != "" {
		e.Meta["project"] = p
	}
	if f.Due != "" {
		e.Meta["due"] = f.Due
	}
	if f.Escalated {
		e.Meta["escalated"] = "true"
	}
	e.Numbers["total"] = int(total)
	e.Numbers["offset"] = int(q.Offset)
	e.SetList(rows, int(total))
	return e
}

// GetWorkTask is get_work_task: one task with its brief, steps,
// checkpoints, open escalations and latest activity.
func (t *Tools) GetWorkTask(ctx context.Context, id string) Envelope {
	id = strings.TrimSpace(id)
	e := liveEnvelope(id, TypeWorkTask)
	claims, ok := httpx.FromContext(ctx)
	if t.tasks == nil || !ok {
		e.Fail(ErrUnavailable, "work tasks are not wired on this server")
		return e
	}
	full, ok := t.resolveTaskID(ctx, claims, &e, id)
	if !ok {
		return e
	}
	task, err := t.tasks.GetTask(ctx, claims, full)
	if errors.Is(err, tasks.ErrNotFound) {
		e.Fail(ErrNotFound, "no visible task with this id; ids come from list_work_tasks")
		return e
	}
	if err != nil {
		slog.Error("mcp.work_tasks.get", "err", err, "id", id, "caller", claims.Email)
		e.Fail(ErrUnavailable, "task store read failed")
		return e
	}
	return t.workTaskEnvelope(ctx, task)
}

// workTaskEnvelope renders one task as get_work_task does — also the reply
// of every write tool, so the agent sees the task as it now stands.
func (t *Tools) workTaskEnvelope(ctx context.Context, task tasks.Task) Envelope {
	e := liveEnvelope(task.ID, TypeWorkTask)
	now := time.Now().UTC()
	e.Name = task.Title
	meta := map[string]string{
		"status":   task.Status,
		"priority": task.Priority,
		"ref":      tasks.ShortTaskRef(task.ID),
		"url":      t.workTaskURL(task.ID),
	}
	// What this caller may ask move_work_task for, computed from the live task
	// and their own claims — a status several moves away is one call, so the
	// agent needs the reachable set, not the graph. Absent when nothing is
	// reachable, so an empty value never reads as "any".
	if claims, ok := httpx.FromContext(ctx); ok {
		if moves := tasks.ReachableStatuses(claims, task); len(moves) > 0 {
			meta["moves"] = strings.Join(moves, ", ")
		}
		if tasks.CanAccept(claims, task) {
			meta["canAccept"] = "true"
		}
		putTimerMeta(meta, claims, task.TimeTimers)
	}
	// Acceptance: who it still waits for, and why it was last sent back.
	if pending := task.PendingAcceptors(); len(pending) > 0 {
		meta["awaitingAcceptanceBy"] = strings.Join(pending, ", ")
	}
	if r := task.LastReturn(); r != nil {
		meta["returnedBy"] = r.By
		meta["returnReason"] = r.Reason
		meta["returnNote"] = truncate(plainText(r.Note), maxTextLen)
	}
	if task.AcceptanceReturns > 0 {
		meta["acceptanceReturns"] = strconv.Itoa(task.AcceptanceReturns)
	}
	put := func(k, v string) {
		if v = plainText(v); v != "" {
			meta[k] = truncate(v, maxTextLen)
		}
	}
	put("why", task.Why)
	put("successCriteria", task.SuccessCriteria)
	put("description", task.Description)
	put("howTo", task.HowTo)
	put("resources", task.Resources)
	put("reportTo", task.ReportTo)
	put("blockedReason", task.BlockedReason)
	put("learningNote", task.LearningNote)
	meta["createdBy"] = task.CreatedBy
	meta["createdAt"] = task.CreatedAt.UTC().Format(time.RFC3339)
	meta["updatedAt"] = task.UpdatedAt.UTC().Format(time.RFC3339)
	if task.Deadline != nil {
		meta["deadline"] = task.Deadline.UTC().Format(time.RFC3339)
		if task.OverdueForDoer(now) {
			meta["overdue"] = "true"
		}
		if task.ReviewOverdue(now) {
			meta["reviewOverdue"] = "true"
		}
	}
	if task.ReviewRequestedAt != nil && task.Status == tasks.StatusAwaitingReview {
		meta["reviewRequestedAt"] = task.ReviewRequestedAt.UTC().Format(time.RFC3339)
	}
	// The first commitment beside the current one, and how often it moved.
	if task.OriginalDeadline != nil {
		meta["originalDeadline"] = task.OriginalDeadline.UTC().Format(time.RFC3339)
	}
	if n := len(tasks.EffectiveMoves(task.DeadlineChanges)); n > 0 {
		meta["deadlineMoves"] = strconv.Itoa(n)
	}
	if task.StartDate != nil {
		meta["startDate"] = task.StartDate.UTC().Format(time.RFC3339)
	}
	// Deferred: either still asleep — so the agent knows the task is already
	// accounted for and doesn't start on it or re-raise it — or come back
	// and waiting to be picked up, which is work to do now. snoozeReason is
	// what the person who deferred it said to check.
	if task.SnoozedUntil != nil {
		meta["snoozedUntil"] = task.SnoozedUntil.UTC().Format(time.RFC3339)
		put("snoozeReason", task.SnoozeReason)
		if task.SnoozedBy != "" {
			meta["snoozedBy"] = task.SnoozedBy
		}
		if task.SnoozeDue(now) {
			meta["snoozeDue"] = "true"
		}
	}
	if task.OwnerEmail != "" {
		meta["ownerEmail"] = task.OwnerEmail
	}
	if len(task.Responsible) > 0 {
		meta["responsible"] = people(task.Responsible)
	}
	if task.Reviewer != nil {
		meta["reviewer"] = people([]tasks.Person{*task.Reviewer})
	}
	if len(task.Participants) > 0 {
		meta["participants"] = people(task.Participants)
	}
	if len(task.Tags) > 0 {
		meta["tags"] = strings.Join(task.Tags, ", ")
	}
	if task.ProcessName != "" {
		meta["process"] = task.ProcessName
	}
	if task.ParentID != "" {
		meta["parentId"] = task.ParentID
	}
	if task.LinkedProjectID != "" {
		meta["projectId"] = task.LinkedProjectID
		if n := t.projectNameMap(ctx)[task.LinkedProjectID]; n != "" {
			meta["project"] = n
			// Only for a project the caller can see, like its name.
			if c := t.projectMaterialCount(ctx, task.LinkedProjectID); c > 0 {
				meta["projectMaterials"] = strconv.Itoa(c)
			}
		}
	}
	if c, ok := httpx.FromContext(ctx); ok && t.tasks != nil && len(task.DependsOn) > 0 {
		visible, _, err := t.splitDependencies(ctx, c, task.DependsOn)
		if err != nil {
			slog.Error("mcp.work_tasks.dependencies", "err", err)
		} else if len(visible) > 0 {
			meta["dependsOn"] = strings.Join(visible, ", ")
		}
	}
	meta["unpacked"] = boolStr(task.IsUnpacked)
	if task.Closed() {
		meta["restricted"] = "true"
	}
	if v := tasks.Zone(task).Visibility; v != "" && !task.Closed() {
		meta["visibility"] = v
	}
	e.Meta = meta

	rows := make([]map[string]any, 0)
	stepsDone := 0
	for _, s := range task.Steps {
		if s.Done {
			stepsDone++
		}
		rows = append(rows, map[string]any{"kind": "step", "id": s.ID, "text": plainText(s.Title), "done": s.Done})
	}
	for _, c := range task.Checkpoints {
		rows = append(rows, map[string]any{
			"kind": "checkpoint", "text": plainText(c.What),
			"at": c.Date.UTC().Format(time.RFC3339), "done": c.DoneAt != nil,
		})
	}
	openEsc := 0
	var activity []map[string]any
	for _, x := range task.Escalations {
		row := escalationRow(x)
		if x.ResolvedAt != nil {
			activity = append(activity, row)
			continue
		}
		openEsc++
		rows = append(rows, row)
	}

	for _, c := range task.Comments {
		activity = append(activity, map[string]any{
			"kind": "comment", "id": c.ID, "by": c.Name, "byEmail": c.Author, "text": truncate(plainText(c.Text), maxTextLen),
			"at": c.At.UTC().Format(time.RFC3339),
		})
	}
	for _, c := range task.Checkins {
		text := c.Progress
		if c.Metric != "" {
			text += "\nMetric: " + c.Metric
		}
		if c.Blockers != "" {
			text += "\nBlockers: " + c.Blockers
		}
		if c.NextStep != "" {
			text += "\nNext: " + c.NextStep
		}
		activity = append(activity, map[string]any{
			"kind": "checkin", "by": c.Name, "text": truncate(plainText(text), maxTextLen),
			"at": c.At.UTC().Format(time.RFC3339),
		})
	}
	for _, ch := range task.PeopleChanges {
		row := map[string]any{
			"kind": "people", "field": ch.Field, "by": ch.ByName, "byEmail": ch.By,
			"at": ch.At.UTC().Format(time.RFC3339),
		}
		if len(ch.Added) > 0 {
			row["added"] = people(ch.Added)
		}
		if len(ch.Removed) > 0 {
			row["removed"] = people(ch.Removed)
		}
		stampRow(row, ch.Status, ch.Role)
		activity = append(activity, row)
	}
	for _, ch := range task.DeadlineChanges {
		row := map[string]any{
			"kind": "deadline", "to": ch.To.UTC().Format(time.RFC3339), "via": ch.Via,
			"by": ch.ByName, "byEmail": ch.By, "at": ch.At.UTC().Format(time.RFC3339),
		}
		if ch.From != nil {
			row["from"] = ch.From.UTC().Format(time.RFC3339)
		}
		if ch.Reason != "" {
			row["text"] = truncate(ch.Reason, maxTextLen)
		}
		stampRow(row, ch.Status, ch.Role)
		activity = append(activity, row)
	}
	for _, ch := range task.FieldChanges {
		row := map[string]any{
			"kind": "field", "field": ch.Field, "from": truncate(ch.From, maxTextLen), "to": truncate(ch.To, maxTextLen),
			"by": ch.ByName, "byEmail": ch.By, "at": ch.At.UTC().Format(time.RFC3339),
		}
		if ch.Field == tasks.FieldDependsOn {
			row["from"], row["to"] = ch.From, ch.To
		}
		stampRow(row, ch.Status, ch.Role)
		activity = append(activity, row)
	}
	// RFC 3339 UTC strings sort chronologically as text.
	sort.Slice(activity, func(i, j int) bool { return activityAt(activity[i]) > activityAt(activity[j]) })
	if len(activity) > maxActivityRows {
		activity = activity[:maxActivityRows]
	}
	if err := t.filterDependencyChanges(ctx, activity); err != nil {
		e.Fail(ErrUnavailable, "dependency lookup failed")
		return e
	}
	rows = append(rows, activity...)

	e.Numbers = map[string]int{
		"steps":            len(task.Steps),
		"stepsDone":        stepsDone,
		"checkpoints":      len(task.Checkpoints),
		"openEscalations":  openEsc,
		"comments":         len(task.Comments),
		"checkins":         len(task.Checkins),
		"timeSpentMinutes": task.TimeSpentMinutes,
		"missedDeadlines":  task.MissedDeadlineCount,
		"timeEntries":      len(task.TimeEntries),
		"statusMoves":      len(task.History),
	}
	e.SetList(rows, len(task.Steps)+len(task.Checkpoints)+len(task.Escalations)+len(task.Comments)+len(task.Checkins)+len(task.PeopleChanges)+len(task.DeadlineChanges)+len(task.FieldChanges))
	// Outside the capped list: both must arrive whole (see timeRows, statusRows).
	e.Sections = map[string][]map[string]any{
		"time":   timeRows(task.TimeEntries),
		"status": statusRows(task.History),
	}
	return e
}

// escalationRow is one escalation as get_work_task lists it: open ones at the
// top, resolved ones in the activity feed at the time they were resolved.
func escalationRow(x tasks.Escalation) map[string]any {
	row := map[string]any{
		"kind": "escalation", "id": x.ID, "level": x.Level, "text": plainText(x.Reason),
		"by": x.InitiatorName, "at": x.CreatedAt.UTC().Format(time.RFC3339), "state": "open",
	}
	if x.ResolvedAt == nil {
		return row
	}
	row["state"] = "resolved"
	row["resolvedAt"] = x.ResolvedAt.UTC().Format(time.RFC3339)
	row["resolution"] = truncate(plainText(x.Resolution), maxTextLen)
	if x.ResolvedByName != "" {
		row["resolvedBy"] = x.ResolvedByName
	}
	if x.ResolvedBy != "" {
		row["resolvedByEmail"] = x.ResolvedBy
	}
	return row
}

// activityAt is when an activity row happened: a resolved escalation sits in
// the feed at its resolution.
func activityAt(row map[string]any) string {
	if at, ok := row["resolvedAt"].(string); ok {
		return at
	}
	return row["at"].(string)
}

func (t *Tools) workTaskRow(task tasks.Task, now time.Time) map[string]any {
	row := map[string]any{
		"key":      task.ID,
		"title":    task.Title,
		"status":   task.Status,
		"priority": task.Priority,
		"ref":      tasks.ShortTaskRef(task.ID),
		"url":      t.workTaskURL(task.ID),
	}
	if !task.UpdatedAt.IsZero() {
		row["updatedAt"] = task.UpdatedAt.UTC().Format(time.RFC3339)
	}
	if task.Deadline != nil {
		row["deadline"] = task.Deadline.UTC().Format(time.RFC3339)
		row["overdue"] = task.OverdueForDoer(now)
		if task.ReviewOverdue(now) {
			row["reviewOverdue"] = true
		}
	}
	if len(task.Responsible) > 0 {
		row["responsible"] = people(task.Responsible)
	}
	if task.Reviewer != nil {
		row["reviewer"] = people([]tasks.Person{*task.Reviewer})
	}
	if len(task.Tags) > 0 {
		row["tags"] = task.Tags
	}
	if task.BlockedReason != "" && task.Status == tasks.StatusBlocked {
		row["blockedReason"] = truncate(plainText(task.BlockedReason), 300)
	}
	// A deferred task stays in the list — it is still open work — but says
	// so, so "what should I do next" doesn't pick up something already put
	// off until Friday, and does pick up one whose date has come.
	if task.SnoozedUntil != nil {
		row["snoozedUntil"] = task.SnoozedUntil.UTC().Format(time.RFC3339)
		row["snoozeDue"] = task.SnoozeDue(now)
		if task.SnoozeReason != "" {
			row["snoozeReason"] = truncate(plainText(task.SnoozeReason), 300)
		}
	}
	return row
}

// workTaskURL is the task's short link (/task/{ref}, core/task-panel-url.ts),
// which the web app resolves and opens in the task panel.
func (t *Tools) workTaskURL(id string) string {
	return strings.TrimRight(t.baseURL, "/") + "/task/" + tasks.ShortTaskRef(id)
}

func people(ps []tasks.Person) string {
	names := make([]string, 0, len(ps))
	for _, p := range ps {
		if p.Name != "" {
			names = append(names, p.Name+" <"+p.Email+">")
		} else {
			names = append(names, p.Email)
		}
	}
	return strings.Join(names, ", ")
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// plainText flattens the rich-text editor's HTML to readable text: block
// ends become newlines, list items get a bullet. Plain input passes
// through trimmed.
func plainText(s string) string {
	if !strings.Contains(s, "<") {
		return strings.TrimSpace(html.UnescapeString(s))
	}
	var b strings.Builder
	skip := false
	z := html.NewTokenizer(strings.NewReader(s))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return collapseBlankLines(b.String())
		case html.TextToken:
			if !skip {
				b.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style":
				skip = true
			case "br":
				b.WriteByte('\n')
			case "li":
				b.WriteString("\n• ")
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style":
				skip = false
			case "p", "div", "h1", "h2", "h3", "h4", "ul", "ol", "blockquote", "pre":
				b.WriteByte('\n')
			}
		}
	}
}

func collapseBlankLines(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func ptrTime(t time.Time) *time.Time { return &t }

// stampRow adds the task's status at the change and the editor's role to an
// activity row, when the change recorded them.
func stampRow(row map[string]any, status, role string) {
	if status != "" {
		row["status"] = status
	}
	if role != "" {
		row["role"] = role
	}
}
