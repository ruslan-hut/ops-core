package mcpserver

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// fakeWriter records the REST call it was asked to make and answers with a
// fixed task or error.
type fakeWriter struct {
	method, path string
	body         map[string]any
	err          error
	known        map[string]string // email → name
	timer        *RunningTimer     // what RunningTimer answers
}

func (f *fakeWriter) RunningTimer(_ context.Context, _ *httpx.Claims) (*RunningTimer, error) {
	f.method, f.path = http.MethodGet, "/tasks/time/running"
	return f.timer, f.err
}

func (f *fakeWriter) Do(_ context.Context, _ *httpx.Claims, method, path string, body any) (tasks.Task, error) {
	f.method, f.path, f.body = method, path, body.(map[string]any)
	if f.err != nil {
		return tasks.Task{}, f.err
	}
	return tasks.Task{ID: "T1", Title: "done", Status: tasks.StatusDraft}, nil
}

func (f *fakeWriter) People(_ context.Context, emails []string) ([]tasks.Person, []string, error) {
	var found []tasks.Person
	var unknown []string
	for _, e := range emails {
		if n, ok := f.known[e]; ok {
			found = append(found, tasks.Person{Email: e, Name: n})
		} else {
			unknown = append(unknown, e)
		}
	}
	return found, unknown, nil
}

func writeTools(w *fakeWriter) *Tools {
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	return NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).WithTaskWriter(w, kyiv)
}

func newFakeWriter() *fakeWriter {
	return &fakeWriter{known: map[string]string{"ops@example.com": "Ops", "dev@example.com": "Dev"}}
}

func TestCreateWorkTask(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := newFakeWriter()
	e := writeTools(w).CreateWorkTask(ctx, CreateWorkTaskIn{
		Title: " verano: µTorrent ", Deadline: "2026-10-23", Tags: []string{"ops"},
		Description: "line <1>\n\nline 2",
	})
	if e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	if w.method != http.MethodPost || w.path != "/tasks" {
		t.Fatalf("call = %s %s", w.method, w.path)
	}
	if w.body["title"] != "verano: µTorrent" {
		t.Errorf("title = %v", w.body["title"])
	}
	// No responsible given: left to the server, which takes the project's or the caller.
	if p, ok := w.body["responsible"]; ok {
		t.Errorf("responsible = %+v", p)
	}
	// Bare date → 18:00 Kyiv (EEST, UTC+3) = 15:00 UTC.
	if d := w.body["deadline"].(time.Time); !d.Equal(time.Date(2026, 10, 23, 15, 0, 0, 0, time.UTC)) {
		t.Errorf("deadline = %v", d)
	}
	if w.body["description"] != "<p>line &lt;1&gt;</p><p>line 2</p>" {
		t.Errorf("description = %v", w.body["description"])
	}
	if _, ok := w.body["priority"]; ok {
		t.Error("empty priority must be left to the server default")
	}
	if e.Key != "T1" || e.Meta["url"] == "" {
		t.Errorf("reply must be the task card: %+v", e)
	}
}

func TestCreateWorkTaskBadInput(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	for _, tc := range []struct {
		name string
		in   CreateWorkTaskIn
		hint string
	}{
		{"no title", CreateWorkTaskIn{Title: "  "}, "title"},
		{"unknown responsible", CreateWorkTaskIn{Title: "x", Responsible: []string{"Ghost@Example.com"}}, "ghost@example.com"},
		{"bad date", CreateWorkTaskIn{Title: "x", Deadline: "23.10.2026"}, "deadline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newFakeWriter()
			e := writeTools(w).CreateWorkTask(ctx, tc.in)
			if e.Error != ErrBadInput || !strings.Contains(e.Hint, tc.hint) {
				t.Fatalf("got %s %q", e.Error, e.Hint)
			}
			if w.method != "" {
				t.Fatal("nothing may be written on bad input")
			}
		})
	}
}

func TestUpdateWorkTask(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := newFakeWriter()
	tl := writeTools(w)

	if e := tl.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T1"}); e.Error != ErrBadInput {
		t.Fatalf("empty update: %s", e.Error)
	}

	// No task source behind it, so the id reaches the route unresolved and
	// its escaping shows.
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	bare := NewTools(fixtureService(), "https://ops.test").WithTaskWriter(w, kyiv)
	e := bare.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T/1", Tags: []string{}, Responsible: []string{"dev@example.com"}})
	if e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	if w.method != http.MethodPatch || w.path != "/tasks/T%2F1" {
		t.Fatalf("call = %s %s", w.method, w.path)
	}
	if tags, ok := w.body["tags"].([]string); !ok || len(tags) != 0 {
		t.Errorf("[] must reach the server as a clear: %+v", w.body)
	}
	if _, ok := w.body["title"]; ok {
		t.Error("omitted fields must stay out of the patch")
	}

	e = tl.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T1", Description: "a <b>\nb", Why: " w "})
	if e.Error != "" {
		t.Fatalf("error %s: %s", e.Error, e.Hint)
	}
	if got := w.body["description"]; got != "<p>a &lt;b&gt;</p><p>b</p>" {
		t.Errorf("description = %v, want escaped paragraphs", got)
	}
	if got := w.body["why"]; got != "w" {
		t.Errorf("why = %v", got)
	}
}

func TestMoveAndCommentWorkTask(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := newFakeWriter()
	tl := writeTools(w)

	tl.MoveWorkTask(ctx, MoveWorkTaskIn{ID: "T1", Status: "blocked", Reason: "ждём NAS"})
	if w.path != "/tasks/T1/move" || w.body["status"] != "blocked" || w.body["reason"] != "ждём NAS" {
		t.Fatalf("move = %s %+v", w.path, w.body)
	}

	// A status several moves away is the same one call: the server walks it,
	// so the tool passes the target through and adds nothing.
	tl.MoveWorkTask(ctx, MoveWorkTaskIn{ID: "T1", Status: "closed", LearningNote: "buy the paper earlier"})
	if w.path != "/tasks/T1/move" || w.body["status"] != "closed" {
		t.Fatalf("distant move = %s %+v", w.path, w.body)
	}
	if w.body["learningNote"] != "buy the paper earlier" {
		t.Errorf("learningNote = %v", w.body["learningNote"])
	}
	if _, ok := w.body["reason"]; ok {
		t.Error("an empty reason must stay out of the body")
	}

	if e := tl.CommentWorkTask(ctx, "T1", " "); e.Error != ErrBadInput {
		t.Fatalf("empty comment: %s", e.Error)
	}
	tl.CommentWorkTask(ctx, "T1", "fixed in 4cc71d6")
	if w.path != "/tasks/T1/comments" || w.body["text"] != "fixed in 4cc71d6" {
		t.Fatalf("comment = %s %+v", w.path, w.body)
	}
}

func TestCheckinAndCommentEdits(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := newFakeWriter()
	tl := writeTools(w)

	if e := tl.CheckinWorkTask(ctx, CheckinWorkTaskIn{ID: "T1", Progress: "done half"}); e.Error != ErrBadInput {
		t.Fatalf("check-in without nextStep: %s", e.Error)
	}
	if w.method != "" {
		t.Fatal("nothing may be written on bad input")
	}
	tl.CheckinWorkTask(ctx, CheckinWorkTaskIn{ID: "T1", Progress: " done half ", NextStep: "the rest", Blockers: "NAS"})
	if w.method != http.MethodPost || w.path != "/tasks/T1/checkins" ||
		w.body["progress"] != "done half" || w.body["nextStep"] != "the rest" || w.body["blockers"] != "NAS" {
		t.Fatalf("check-in = %s %s %+v", w.method, w.path, w.body)
	}
	if _, ok := w.body["metric"]; ok {
		t.Error("omitted metric must stay out of the body")
	}

	if e := tl.EditCommentWorkTask(ctx, "T1", "c1", " "); e.Error != ErrBadInput {
		t.Fatalf("empty edit: %s", e.Error)
	}
	tl.EditCommentWorkTask(ctx, "T1", "c/1", "fixed in 4cc71d6")
	if w.method != http.MethodPatch || w.path != "/tasks/T1/comments/c%2F1" || w.body["text"] != "fixed in 4cc71d6" {
		t.Fatalf("edit = %s %s %+v", w.method, w.path, w.body)
	}
	if _, ok := w.body["mentions"]; ok {
		t.Error("an edit through MCP must leave mentions alone")
	}

	if e := tl.DeleteCommentWorkTask(ctx, "T1", ""); e.Error != ErrBadInput {
		t.Fatalf("delete without commentId: %s", e.Error)
	}
	tl.DeleteCommentWorkTask(ctx, "T1", "c1")
	if w.method != http.MethodDelete || w.path != "/tasks/T1/comments/c1" {
		t.Fatalf("delete = %s %s", w.method, w.path)
	}
}

func TestWriteErrorMapping(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&WriteError{Status: 404, Code: "not_found", Message: "task not found"}, ErrNotFound},
		{&WriteError{Status: 403, Code: "not_authorized", Message: "only the author"}, ErrForbidden},
		{&WriteError{Status: 422, Code: "illegal_transition", Message: "cannot move"}, ErrRejected},
		{&WriteError{Status: 500, Code: "db_error", Message: "update failed"}, ErrUnavailable},
		{context.DeadlineExceeded, ErrUnavailable},
	} {
		w := newFakeWriter()
		w.err = tc.err
		e := writeTools(w).MoveWorkTask(ctx, MoveWorkTaskIn{ID: "T1", Status: "closed"})
		if e.Error != tc.want {
			t.Errorf("%v: error = %s, want %s", tc.err, e.Error, tc.want)
		}
		if tc.want == ErrRejected && e.Hint != "illegal_transition: cannot move" {
			t.Errorf("hint must carry the server reason: %q", e.Hint)
		}
	}
}

func TestWritesUnavailable(t *testing.T) {
	if e := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).CommentWorkTask(callerCtx("ops@example.com", "Ops"), "T1", "x"); e.Error != ErrUnavailable {
		t.Errorf("no writer: %s", e.Error)
	}
	if e := writeTools(newFakeWriter()).CommentWorkTask(callerCtx("", ""), "T1", "x"); e.Error != ErrUnavailable {
		t.Errorf("no caller email: %s", e.Error)
	}
}

// A bare date is a wall-clock hour, also on the DST change days.
func TestPutDateWallClock(t *testing.T) {
	tl := writeTools(newFakeWriter())
	for _, tc := range []struct {
		v    string
		hour int
		want time.Time
	}{
		{"2026-10-23", deadlineHour, time.Date(2026, 10, 23, 15, 0, 0, 0, time.UTC)}, // EEST
		{"2026-10-25", deadlineHour, time.Date(2026, 10, 25, 16, 0, 0, 0, time.UTC)}, // EEST → EET that night
		{"2027-03-28", deadlineHour, time.Date(2027, 3, 28, 15, 0, 0, 0, time.UTC)},  // EET → EEST
		{"2026-10-23", startHour, time.Date(2026, 10, 23, 6, 0, 0, 0, time.UTC)},
		{"2026-10-23T10:00:00+02:00", deadlineHour, time.Date(2026, 10, 23, 8, 0, 0, 0, time.UTC)},
	} {
		body := map[string]any{}
		var e Envelope
		if !tl.putDate(&e, body, "d", tc.v, tc.hour) {
			t.Fatalf("%s: %s", tc.v, e.Hint)
		}
		if got := body["d"].(time.Time); !got.Equal(tc.want) {
			t.Errorf("%s @%d = %v, want %v", tc.v, tc.hour, got, tc.want)
		}
	}
}

func TestStepWorkTask(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")

	w := newFakeWriter()
	if e := writeTools(w).AddStepWorkTask(ctx, "T1", " check azno "); e.Error != "" {
		t.Fatalf("add: %s %s", e.Error, e.Hint)
	}
	if w.method != http.MethodPost || w.path != "/tasks/T1/steps" || w.body["title"] != "check azno" {
		t.Errorf("add call = %s %s %v", w.method, w.path, w.body)
	}

	// Unticking must send done=false, not drop the field.
	w = newFakeWriter()
	no := false
	if e := writeTools(w).UpdateStepWorkTask(ctx, UpdateStepWorkTaskIn{ID: "T1", StepID: "s1", Done: &no}); e.Error != "" {
		t.Fatalf("untick: %s %s", e.Error, e.Hint)
	}
	if w.method != http.MethodPatch || w.path != "/tasks/T1/steps/s1" {
		t.Errorf("update call = %s %s", w.method, w.path)
	}
	if d, ok := w.body["done"]; !ok || d != false {
		t.Errorf("untick body = %v", w.body)
	}
	if _, ok := w.body["title"]; ok {
		t.Errorf("an omitted title must not be sent: %v", w.body)
	}

	for _, in := range []UpdateStepWorkTaskIn{
		{ID: "T1", Title: "x"},   // no step id
		{ID: "T1", StepID: "s1"}, // nothing to change
	} {
		w = newFakeWriter()
		if e := writeTools(w).UpdateStepWorkTask(ctx, in); e.Error != ErrBadInput || w.method != "" {
			t.Errorf("%+v: got %s, call %s", in, e.Error, w.method)
		}
	}
	w = newFakeWriter()
	if e := writeTools(w).AddStepWorkTask(ctx, "T1", "  "); e.Error != ErrBadInput || w.method != "" {
		t.Errorf("blank step title: got %s, call %s", e.Error, w.method)
	}
}

func TestCreateWorkTaskRestrictedInProject(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	source := fakeProjects{
		{ID: "pjC", Slug: "closed", Name: "Closed", Status: "active", Restricted: true},
		{ID: "pjO", Slug: "open", Name: "Open", Status: "active"},
	}
	for _, tc := range []struct {
		name, project, parent string
		want                  bool
	}{
		{name: "closed project", project: "closed"},
		{name: "parent in a closed project", parent: "P1"},
		{name: "open project", project: "open", want: true},
		{name: "no project", want: true},
	} {
		w := newFakeWriter()
		fx := workFixture()
		fx.rows = append(fx.rows, tasks.Task{ID: "P1", ProjectRestricted: true})
		fx.visible["P1"] = true
		kyiv, _ := time.LoadLocation("Europe/Kyiv")
		tools := NewTools(fixtureService(), "https://ops.test").WithTasks(fx).WithTaskWriter(w, kyiv).WithProjects(source)
		e := tools.CreateWorkTask(ctx, CreateWorkTaskIn{Title: "t", Deadline: "2026-10-23", Restricted: true, Project: tc.project, ParentID: tc.parent})
		if e.Error != "" {
			t.Fatalf("%s: %s %s", tc.name, e.Error, e.Hint)
		}
		if _, got := w.body["restricted"]; got != tc.want {
			t.Errorf("%s: restricted sent = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestEscalateWorkTask(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := newFakeWriter()
	if e := writeTools(w).EscalateWorkTask(ctx, "T1", 3, " stuck on access "); e.Error != "" {
		t.Fatalf("escalate: %s %s", e.Error, e.Hint)
	}
	if w.method != http.MethodPost || w.path != "/tasks/T1/escalations" || w.body["level"] != 3 || w.body["reason"] != "stuck on access" {
		t.Errorf("call = %s %s %v", w.method, w.path, w.body)
	}
	for _, tc := range []struct {
		level  int
		reason string
	}{{0, "x"}, {4, "x"}, {2, "  "}} {
		w = newFakeWriter()
		if e := writeTools(w).EscalateWorkTask(ctx, "T1", tc.level, tc.reason); e.Error != ErrBadInput || w.method != "" {
			t.Errorf("%+v: got %s, call %s", tc, e.Error, w.method)
		}
	}
}

func TestResolveEscalationWorkTask(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")

	// No id: the latest open one (e1 — e2 is resolved).
	w := newFakeWriter()
	e := writeTools(w).ResolveEscalationWorkTask(ctx, ResolveEscalationWorkTaskIn{ID: "T1", Resolution: " new plan ", Deadline: "2026-12-11"})
	if e.Error != "" {
		t.Fatalf("resolve: %s %s", e.Error, e.Hint)
	}
	if w.method != http.MethodPost || w.path != "/tasks/T1/escalations/e1/resolve" || w.body["resolution"] != "new plan" {
		t.Errorf("call = %s %s %v", w.method, w.path, w.body)
	}
	if d, _ := w.body["newDeadline"].(time.Time); !d.Equal(time.Date(2026, 12, 11, 16, 0, 0, 0, time.UTC)) {
		t.Errorf("newDeadline = %v", w.body["newDeadline"])
	}

	// A named one goes as named; no deadline sends none — the server decides.
	w = newFakeWriter()
	writeTools(w).ResolveEscalationWorkTask(ctx, ResolveEscalationWorkTaskIn{ID: "T1", EscalationID: "e9", Resolution: "x"})
	if w.path != "/tasks/T1/escalations/e9/resolve" {
		t.Errorf("path = %s", w.path)
	}
	if _, ok := w.body["newDeadline"]; ok {
		t.Errorf("an omitted deadline must not be sent: %v", w.body)
	}

	// The server's refusals come back with its reason.
	for _, tc := range []struct {
		err  *WriteError
		want string
	}{
		{&WriteError{Status: 422, Code: "missing_deadline", Message: "newDeadline required"}, ErrRejected},
		{&WriteError{Status: 422, Code: "stale_deadline", Message: "newDeadline must be in the future"}, ErrRejected},
		{&WriteError{Status: 409, Code: "already_resolved", Message: "escalation already resolved"}, ErrRejected},
		{&WriteError{Status: 404, Code: "esc_not_found", Message: "escalation not found"}, ErrRejected},
		{&WriteError{Status: 403, Code: "forbidden", Message: "only the responsible"}, ErrForbidden},
	} {
		w = newFakeWriter()
		w.err = tc.err
		e := writeTools(w).ResolveEscalationWorkTask(ctx, ResolveEscalationWorkTaskIn{ID: "T1", Resolution: "x"})
		if e.Error != tc.want || !strings.HasPrefix(e.Hint, tc.err.Code+":") {
			t.Errorf("%s: %s %q", tc.err.Code, e.Error, e.Hint)
		}
	}

	w = newFakeWriter()
	if e := writeTools(w).ResolveEscalationWorkTask(ctx, ResolveEscalationWorkTaskIn{ID: "T1", Resolution: " "}); e.Error != ErrBadInput || w.method != "" {
		t.Errorf("blank resolution: %s, call %s", e.Error, w.method)
	}
	w = newFakeWriter()
	if e := writeTools(w).ResolveEscalationWorkTask(ctx, ResolveEscalationWorkTaskIn{ID: "T1", Resolution: "x", Deadline: "next week"}); e.Error != ErrBadInput || w.method != "" {
		t.Errorf("bad deadline: %s, call %s", e.Error, w.method)
	}
}

func TestLatestOpenEscalation(t *testing.T) {
	now := time.Now()
	old, newer := now.Add(-2*time.Hour), now.Add(-time.Hour)
	escs := []tasks.Escalation{
		{ID: "a", CreatedAt: old},
		{ID: "b", CreatedAt: newer},
		{ID: "c", CreatedAt: now, ResolvedAt: &now},
	}
	if got := latestOpenEscalation(escs); got != "b" {
		t.Errorf("latest open = %q, want b", got)
	}
	if got := latestOpenEscalation(escs[2:]); got != "" {
		t.Errorf("none open = %q", got)
	}
}

func TestWorkTaskDependencies(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Ops")
	w := newFakeWriter()
	src := workFixture()
	const dep = "Taabbccdd-1111-2222-3333-444444444444"
	src.rows = append(src.rows, tasks.Task{ID: dep})
	src.visible[dep] = true
	tl := writeTools(w).WithTasks(src)
	for _, ref := range []string{dep, "Taabbccdd", "https://ops.example.com/work/list?open=Taabbccdd", "https://ops.example.com/task/Taabbccdd"} {
		e := tl.CreateWorkTask(ctx, CreateWorkTaskIn{Title: "Build", Tags: []string{"ops"}, DependsOn: []string{ref}})
		if e.Error != "" || !slices.Equal(w.body["dependsOn"].([]string), []string{dep}) {
			t.Fatalf("%s: %v %v", ref, e, w.body)
		}
	}
	src.rows[0].DependsOn = []string{dep, "T2"}
	if e := tl.GetWorkTask(ctx, "T1"); e.Meta["dependsOn"] != dep {
		t.Fatalf("read: %v", e)
	}
	for _, id := range []string{"T2", "missing"} {
		w.body = nil
		if e := tl.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T1", DependsOn: []string{id}}); e.Error != ErrNotFound || w.body != nil {
			t.Fatalf("unknown: %v", e)
		}
	}
	for _, tc := range []struct {
		refs, want []string
		kept       int
	}{
		{[]string{"Taabbccdd"}, []string{dep, "T2"}, 1},
		{[]string{}, []string{"T2"}, 1},
	} {
		e := tl.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T1", DependsOn: tc.refs})
		if e.Error != "" || e.Numbers["hiddenDependenciesPreserved"] != tc.kept || !slices.Equal(w.body["dependsOn"].([]string), tc.want) {
			t.Fatalf("replacement: %v %v", e, w.body)
		}
	}
	src.rows[0].DependsOn = []string{dep}
	if e := tl.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T1", DependsOn: []string{}}); e.Error != "" || !reflect.DeepEqual(w.body["dependsOn"], []string{}) {
		t.Fatalf("clear: %v %v", e, w.body)
	}
	if e := tl.UpdateWorkTask(ctx, UpdateWorkTaskIn{ID: "T1", Title: "Next"}); e.Error != "" || w.body["dependsOn"] != nil {
		t.Fatalf("omit: %v %v", e, w.body)
	}
}
