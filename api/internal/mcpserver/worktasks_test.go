package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// fakeTasks records the query it was handed and serves fixed rows; tasks
// outside visible are not found, as the real adapter reports them.
type fakeTasks struct {
	rows    []tasks.Task
	visible map[string]bool
	got     tasks.Query
}

func (f *fakeTasks) ListTasks(_ context.Context, _ *httpx.Claims, q tasks.Query) ([]tasks.Task, int64, error) {
	f.got = q
	if q.IDPrefix == "" {
		return f.rows, int64(len(f.rows)), nil
	}
	var out []tasks.Task
	for _, t := range f.rows {
		if strings.HasPrefix(t.ID, q.IDPrefix) && f.visible[t.ID] {
			out = append(out, t)
		}
	}
	return out, int64(len(out)), nil
}

func (f *fakeTasks) GetTask(_ context.Context, _ *httpx.Claims, id string) (tasks.Task, error) {
	for _, t := range f.rows {
		if t.ID == id && f.visible[id] {
			return t, nil
		}
	}
	return tasks.Task{}, tasks.ErrNotFound
}

func (f *fakeTasks) VisibleTaskIDs(_ context.Context, _ *httpx.Claims, ids []string) ([]string, error) {
	var visible []string
	for _, id := range ids {
		if f.visible[id] {
			visible = append(visible, id)
		}
	}
	return visible, nil
}

func workFixture() *fakeTasks {
	past := time.Now().Add(-48 * time.Hour)
	future := time.Now().Add(72 * time.Hour)
	return &fakeTasks{
		rows: []tasks.Task{
			{
				ID: "T1", Title: "Перевірити бекапи", Status: tasks.StatusInProgress, Priority: tasks.PriorityHigh,
				Deadline: &past, Tags: []string{"ops"},
				Responsible: []tasks.Person{{Email: "ops@example.com", Name: "Ops"}},
				Why:         "<p>Бекапи <b>мовчки</b> падали</p><ul><li>azno</li><li>verano</li></ul>",
				Steps:       []tasks.Step{{ID: "s1", Title: "azno", Done: true}, {ID: "s2", Title: "verano"}},
				Checkins: []tasks.Checkin{
					{ID: "k1", Name: "Ops", Progress: "two of three", Metric: "2 of 3", NextStep: "verano", At: past},
				},
				Comments: []tasks.Comment{
					{ID: "c1", Name: "A", Text: "old", At: past},
					{ID: "c2", Name: "B", Text: "new", At: future},
				},
				Escalations: []tasks.Escalation{
					{ID: "e1", Level: 1, Reason: "missed", CreatedAt: past},
					{ID: "e2", Level: 1, Reason: "resolved", CreatedAt: past, ResolvedAt: &past,
						Resolution: "moved to Friday", ResolvedBy: "ops@example.com", ResolvedByName: "Ops"},
				},
			},
			{ID: "T2", Title: "Closed late", Status: tasks.StatusClosed, Priority: tasks.PriorityLow, Deadline: &past},
		},
		visible: map[string]bool{"T1": true},
	}
}

func TestListWorkTasksQuery(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	for _, tc := range []struct {
		name  string
		in    WorkTaskFilter
		check func(t *testing.T, q tasks.Query)
	}{
		{"defaults: mine, open, by deadline", WorkTaskFilter{}, func(t *testing.T, q tasks.Query) {
			if q.AttachedTo != "ops@example.com" || len(q.Statuses) != len(openStatuses) || q.Status != "" || !q.SortByDeadline {
				t.Fatalf("query = %+v", q)
			}
		}},
		{"visible lens drops attachment", WorkTaskFilter{Lens: "visible", Status: "all"}, func(t *testing.T, q tasks.Query) {
			if q.AttachedTo != "" || len(q.Statuses) != 0 || q.Status != "" {
				t.Fatalf("query = %+v", q)
			}
		}},
		{"escalated", WorkTaskFilter{Escalated: true}, func(t *testing.T, q tasks.Query) {
			if !q.Escalated {
				t.Fatalf("query = %+v", q)
			}
		}},
		{"exact status", WorkTaskFilter{Status: tasks.StatusBlocked}, func(t *testing.T, q tasks.Query) {
			if q.Status != tasks.StatusBlocked || len(q.Statuses) != 0 {
				t.Fatalf("query = %+v", q)
			}
		}},
		// Overdue for the doer at now: work in review is not (tasks.DoerOverdueFilter).
		{"overdue cuts at now", WorkTaskFilter{Due: "overdue"}, func(t *testing.T, q tasks.Query) {
			if q.OverdueAt == nil || time.Since(*q.OverdueAt) > time.Minute || q.DeadlineBefore != nil {
				t.Fatalf("overdueAt = %v, deadlineBefore = %v", q.OverdueAt, q.DeadlineBefore)
			}
		}},
		// Raw text: tasks.Query escapes it, and escaping here too would make
		// the dot match only a literal backslash-dot.
		{"search is passed as written", WorkTaskFilter{Search: "a.b (c)"}, func(t *testing.T, q tasks.Query) {
			if q.Search != "a.b (c)" || q.SearchWide {
				t.Fatalf("search = %q", q.Search)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := workFixture()
			e := NewTools(fixtureService(), "https://ops.test").WithTasks(src).ListWorkTasks(ctx, tc.in)
			if e.Error != "" {
				t.Fatalf("error %s: %s", e.Error, e.Hint)
			}
			tc.check(t, src.got)
		})
	}
}

func TestListWorkTasksRows(t *testing.T) {
	e := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).ListWorkTasks(callerCtx("ops@example.com", "Ops"), WorkTaskFilter{Status: "all"})
	if e.Numbers["total"] != 2 || e.Completeness.Total != 2 || len(e.List) != 2 {
		t.Fatalf("envelope = %+v", e)
	}
	if e.List[0]["overdue"] != true {
		t.Errorf("open task past deadline must be overdue: %+v", e.List[0])
	}
	if e.List[1]["overdue"] != false {
		t.Errorf("closed task is never overdue: %+v", e.List[1])
	}
	if !strings.HasSuffix(e.List[0]["url"].(string), "/task/T1") {
		t.Errorf("url = %v", e.List[0]["url"])
	}
}

func TestWorkTaskRowUpdatedAt(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test")
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)

	at := time.Date(2026, 10, 31, 20, 34, 12, 0, time.FixedZone("EET", 2*60*60))
	row := tl.workTaskRow(tasks.Task{ID: "T1", UpdatedAt: at}, now)
	if row["updatedAt"] != "2026-10-31T18:34:12Z" {
		t.Errorf("updatedAt = %v, want UTC RFC 3339", row["updatedAt"])
	}

	if _, ok := tl.workTaskRow(tasks.Task{ID: "T2"}, now)["updatedAt"]; ok {
		t.Error("a zero updatedAt must be left out of the row")
	}
}

func TestListWorkTasksBadInput(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture())
	ctx := callerCtx("ops@example.com", "Ops")
	for _, in := range []WorkTaskFilter{
		{Lens: "all"}, {Status: "done"}, {Due: "today"},
		{Due: "overdue", Status: "all"}, {Due: "week", Status: tasks.StatusClosed},
	} {
		if e := tl.ListWorkTasks(ctx, in); e.Error != ErrBadInput {
			t.Errorf("%+v: error = %q, want %s", in, e.Error, ErrBadInput)
		}
	}
}

func TestWorkTasksUnavailable(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	if e := NewTools(fixtureService(), "https://ops.test").ListWorkTasks(ctx, WorkTaskFilter{}); e.Error != ErrUnavailable {
		t.Errorf("no source: error = %q", e.Error)
	}
	if e := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).GetWorkTask(context.Background(), "T1"); e.Error != ErrUnavailable {
		t.Errorf("no caller: error = %q", e.Error)
	}
	// "mine" with no email would silently widen to everything visible.
	if e := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).ListWorkTasks(callerCtx("", ""), WorkTaskFilter{}); e.Error != ErrUnavailable {
		t.Errorf("no email: error = %q", e.Error)
	}
}

func TestGetWorkTask(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture())
	ctx := callerCtx("ops@example.com", "Ops")

	if e := tl.GetWorkTask(ctx, "T2"); e.Error != ErrNotFound {
		t.Fatalf("invisible task: error = %q", e.Error)
	}

	e := tl.GetWorkTask(ctx, " T1 ")
	if e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	if e.Meta["why"] != "Бекапи мовчки падали\n\n• azno\n• verano" {
		t.Errorf("why = %q", e.Meta["why"])
	}
	if e.Meta["overdue"] != "true" || e.Meta["responsible"] != "Ops <ops@example.com>" {
		t.Errorf("meta = %+v", e.Meta)
	}
	if e.Numbers["stepsDone"] != 1 || e.Numbers["openEscalations"] != 1 || e.Numbers["comments"] != 2 {
		t.Errorf("numbers = %+v", e.Numbers)
	}
	var kinds []string
	for _, r := range e.List {
		kinds = append(kinds, r["kind"].(string))
	}
	if got := strings.Join(kinds, ","); got != "step,step,escalation,comment,escalation,comment,checkin" {
		t.Errorf("kinds = %s", got)
	}
	if e.List[3]["text"] != "new" {
		t.Errorf("activity must be newest first: %+v", e.List[3])
	}
}

// meta.moves is what move_work_task will accept from this caller — every
// status they can reach, however many moves away, so the agent asks once
// instead of probing. Absent for a caller who may move nothing.
func TestGetWorkTaskMoves(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture())

	e := tl.GetWorkTask(callerCtx("ops@example.com", "Ops"), "T1")
	if e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	// T1 is in progress, ops-tagged and unreviewed, and the caller is its
	// responsible: everything but archiving is within reach, and draft: work
	// its people have taken is not handed back.
	if got := e.Meta["moves"]; got != "awaiting_start, awaiting_review, blocked, closed" {
		t.Errorf("moves = %q", got)
	}

	e = tl.GetWorkTask(callerCtx("stranger@example.com", "S"), "T1")
	if e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	if _, ok := e.Meta["moves"]; ok {
		t.Errorf("a caller who may move nothing got moves = %q", e.Meta["moves"])
	}
}

// The work-task tools exist only when wired: reads with a source
// (mcp.work_tasks), writes only with a writer on top of that.
func TestWorkTaskToolsOptIn(t *testing.T) {
	ctx := context.Background()
	count := func(src TaskSource, w TaskWriter) int {
		srv := newMCPServer(ctx, NewTools(fixtureService(), "https://ops.test").WithTasks(src).WithTaskWriter(w, nil))
		serverT, clientT := mcp.NewInMemoryTransports()
		if _, err := srv.Connect(ctx, serverT, nil); err != nil {
			t.Fatal(err)
		}
		session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
		if err != nil {
			t.Fatal(err)
		}
		tools, err := session.ListTools(ctx, nil)
		session.Close()
		if err != nil {
			t.Fatal(err)
		}
		return len(tools.Tools)
	}
	base := count(nil, nil)
	for _, tc := range []struct {
		name  string
		src   TaskSource
		w     TaskWriter
		extra int
	}{
		{"reads", workFixture(), nil, 2},
		{"reads + writes", workFixture(), newFakeWriter(), 20},
		{"writer alone stays off", nil, newFakeWriter(), 0},
	} {
		if got := count(tc.src, tc.w) - base; got != tc.extra {
			t.Errorf("%s: %d extra tools, want %d", tc.name, got, tc.extra)
		}
	}
}

func TestPlainText(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"  plain &amp; simple ", "plain & simple"},
		{"<p>a</p><p>b<br>c</p>", "a\nb\nc"},
		{"<p>x</p><style>p{}</style><script>alert(1)</script>", "x"},
	} {
		if got := plainText(tc.in); got != tc.want {
			t.Errorf("plainText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Step rows carry the id update_step_work_task needs; a check-in shows its
// metric.
func TestGetWorkTaskStepIDsAndCheckinMetric(t *testing.T) {
	e := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).GetWorkTask(callerCtx("ops@example.com", "Ops"), "T1")
	var stepIDs []string
	var checkin string
	for _, row := range e.List {
		switch row["kind"] {
		case "step":
			stepIDs = append(stepIDs, row["id"].(string))
		case "checkin":
			checkin = row["text"].(string)
		}
	}
	if strings.Join(stepIDs, ",") != "s1,s2" {
		t.Errorf("step ids = %v", stepIDs)
	}
	if !strings.Contains(checkin, "Metric: 2 of 3") {
		t.Errorf("check-in without its metric: %q", checkin)
	}
}

// get_work_task takes what a person or a link hands the agent, not only the
// full id: the short form, a longer prefix, the link itself.
func TestGetWorkTaskByRef(t *testing.T) {
	const full = "T5ae3e249-eb08-4040-b8a4-98b51582ad24"
	src := &fakeTasks{
		rows: []tasks.Task{
			{ID: full, Title: "short ids", Status: tasks.StatusDraft},
			{ID: "Tc32d41b2-0000-4000-8000-000000000001", Title: "one", Status: tasks.StatusDraft},
			{ID: "Tc32d41b2-0000-4000-8000-000000000002", Title: "two", Status: tasks.StatusDraft},
			{ID: "T0f50d8f1-0000-4000-8000-000000000003", Title: "hidden", Status: tasks.StatusDraft},
		},
		visible: map[string]bool{
			full:                                    true,
			"Tc32d41b2-0000-4000-8000-000000000001": true,
			"Tc32d41b2-0000-4000-8000-000000000002": true,
		},
	}
	tl := NewTools(fixtureService(), "https://ops.test").WithTasks(src)
	ctx := callerCtx("ops@example.com", "Ops")

	for _, ref := range []string{
		full, "T5ae3e249", "5ae3e249", " t5AE3E249 ", "T5ae3e249-eb08",
		"https://ops.example.com/task/T5ae3e249",
		"https://ops.example.com/work/board?open=" + full,
	} {
		e := tl.GetWorkTask(ctx, ref)
		if e.Error != "" || e.Key != full {
			t.Errorf("%q: key %q, error %s: %s", ref, e.Key, e.Error, e.Hint)
		}
		if e.Meta["ref"] != "T5ae3e249" || !strings.HasSuffix(e.Meta["url"], "/task/T5ae3e249") {
			t.Errorf("%q: meta = %+v", ref, e.Meta)
		}
	}
	if e := tl.GetWorkTask(ctx, "Tc32d41b2"); e.Error != ErrBadInput || !strings.Contains(e.Hint, "one") || !strings.Contains(e.Hint, "two") {
		t.Errorf("ambiguous: %s %s", e.Error, e.Hint)
	}
	for _, ref := range []string{"T0f50d8f1", "Tdeadbeef", "beef", "backup"} {
		if e := tl.GetWorkTask(ctx, ref); e.Error != ErrNotFound {
			t.Errorf("%q: error %q", ref, e.Error)
		}
	}
}

func TestWriteByRef(t *testing.T) {
	w := newFakeWriter()
	src := &fakeTasks{
		rows:    []tasks.Task{{ID: "T5ae3e249-eb08-4040-b8a4-98b51582ad24"}},
		visible: map[string]bool{"T5ae3e249-eb08-4040-b8a4-98b51582ad24": true},
	}
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	tl := NewTools(fixtureService(), "https://ops.test").WithTasks(src).WithTaskWriter(w, kyiv)
	ctx := callerCtx("ops@example.com", "Ops")

	if e := tl.CommentWorkTask(ctx, "T5ae3e249", "x"); e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	if w.path != "/tasks/T5ae3e249-eb08-4040-b8a4-98b51582ad24/comments" {
		t.Errorf("path = %s", w.path)
	}
	w.path = ""
	if e := tl.CommentWorkTask(ctx, "Tdeadbeef", "x"); e.Error != ErrNotFound || w.path != "" {
		t.Errorf("unknown ref: %s, path %q", e.Error, w.path)
	}
}

// An escalation row carries the id resolve_escalation_work_task takes and its
// state; a resolved one moves into the feed with who resolved it.
func TestGetWorkTaskEscalationRows(t *testing.T) {
	e := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).GetWorkTask(callerCtx("ops@example.com", "Ops"), "T1")
	got := map[string]map[string]any{}
	firstActivity := -1
	for i, row := range e.List {
		if row["kind"] == "comment" && firstActivity < 0 {
			firstActivity = i
		}
		if row["kind"] == "escalation" {
			row["index"] = i
			got[row["id"].(string)] = row
		}
	}
	open, done := got["e1"], got["e2"]
	if open == nil || open["state"] != "open" || open["resolvedBy"] != nil {
		t.Fatalf("open row = %v", open)
	}
	if done == nil || done["state"] != "resolved" || done["resolution"] != "moved to Friday" ||
		done["resolvedBy"] != "Ops" || done["resolvedByEmail"] != "ops@example.com" || done["resolvedAt"] == nil {
		t.Fatalf("resolved row = %v", done)
	}
	if open["index"].(int) > firstActivity || done["index"].(int) < firstActivity {
		t.Errorf("open escalations come first, resolved ones in the feed: open %v, resolved %v, feed from %d",
			open["index"], done["index"], firstActivity)
	}
	if e.Numbers["openEscalations"] != 1 {
		t.Errorf("openEscalations = %d", e.Numbers["openEscalations"])
	}
}

// Work handed in for review is not overdue for the doer; a review past its due
// time says so on its own field.
func TestWorkTaskRowReview(t *testing.T) {
	tools := NewTools(fixtureService(), "https://ops.test")
	now := time.Now()
	deadline := now.Add(-72 * time.Hour)
	handedIn := now.Add(-96 * time.Hour)
	inReview := tasks.Task{ID: "T9", Status: tasks.StatusAwaitingReview, Deadline: &deadline, ReviewRequestedAt: &handedIn,
		Reviewer: &tasks.Person{Email: "lead@example.com"}}
	row := tools.workTaskRow(inReview, now)
	if row["overdue"] != false || row["reviewOverdue"] != true {
		t.Errorf("late review: overdue = %v, reviewOverdue = %v", row["overdue"], row["reviewOverdue"])
	}
	fresh := now.Add(-time.Hour)
	inReview.ReviewRequestedAt, inReview.Deadline = &fresh, &fresh
	row = tools.workTaskRow(inReview, now)
	if row["overdue"] != false || row["reviewOverdue"] != nil {
		t.Errorf("review within its grace: overdue = %v, reviewOverdue = %v", row["overdue"], row["reviewOverdue"])
	}
}
