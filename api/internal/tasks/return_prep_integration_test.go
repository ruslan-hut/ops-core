package tasks

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// changedSink records the WriteChanged rows; the rest of MentionSink is not
// what these tests look at.
type changedSink struct {
	mu   sync.Mutex
	rows []changedRow
}

type changedRow struct {
	key        string
	args       map[string]string
	recipients []string
}

func (s *changedSink) WriteMentions(context.Context, string, string, string, string, string, string, []string) error {
	return nil
}
func (s *changedSink) WriteAssigned(context.Context, string, string, string, string, string, []string) error {
	return nil
}
func (s *changedSink) WriteComment(context.Context, string, string, string, string, string, []string) error {
	return nil
}
func (s *changedSink) WriteChanged(_ context.Context, _, _, _, _ string, key string, args map[string]string, recipients []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, changedRow{key: key, args: args, recipients: append([]string{}, recipients...)})
	return nil
}

func (s *changedSink) find(key string) (changedRow, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rows {
		if r.key == key {
			return r, true
		}
	}
	return changedRow{}, false
}

// Who may return accepted work to preparation, and what the server asks of it.
func TestReturnToPrepGate(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()

	admin := &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}
	chief := &httpx.Claims{Email: "head@x", Scope: []string{"u1"}}
	otherChief := &httpx.Claims{Email: "sales@x", Scope: []string{"u2"}}
	lead := &httpx.Claims{Email: "tl@x", UnitID: "u1", Lead: []string{"u1"}}
	doer := &httpx.Claims{Email: "a@x", UnitID: "u1"}
	author := &httpx.Claims{Email: "boss@x", UnitID: "u1"}

	seed := func(id, status string, over func(*Task)) {
		t.Helper()
		task := Task{
			ID: id, Title: id, Status: status, CreatedBy: "boss@x",
			Responsible: []Person{{Email: "a@x"}, {Email: "b@x"}},
			UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
		}
		if over != nil {
			over(&task)
		}
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name   string
		status string
		over   func(*Task)
		c      *httpx.Claims
		body   string
		want   int
		after  string
	}{
		{"chief returns work in progress to draft", StatusInProgress, nil, chief, `{"status":"draft","reason":"scope changed"}`, http.StatusOK, StatusDraft},
		{"chief returns an accepted task to acceptance", StatusAwaitingStart, nil, chief, `{"status":"awaiting_acceptance","reason":"new brief"}`, http.StatusOK, StatusAwaitingAcceptance},
		{"chief returns a blocked task", StatusBlocked, func(x *Task) { x.BlockedReason = "waiting" }, chief, `{"status":"draft","reason":"rethink"}`, http.StatusOK, StatusDraft},
		{"admin returns it", StatusInProgress, nil, admin, `{"status":"draft","reason":"x"}`, http.StatusOK, StatusDraft},
		{"no reason", StatusInProgress, nil, chief, `{"status":"draft"}`, http.StatusUnprocessableEntity, StatusInProgress},
		{"a blank reason", StatusInProgress, nil, chief, `{"status":"draft","reason":"  "}`, http.StatusUnprocessableEntity, StatusInProgress},
		{"nobody to accept", StatusInProgress, func(x *Task) { x.Responsible = []Person{{Email: "boss@x"}} }, chief,
			`{"status":"awaiting_acceptance","reason":"x"}`, http.StatusUnprocessableEntity, StatusInProgress},
		{"nobody but the chief to accept", StatusInProgress, func(x *Task) { x.Responsible = []Person{{Email: "head@x"}} }, chief,
			`{"status":"awaiting_acceptance","reason":"x"}`, http.StatusUnprocessableEntity, StatusInProgress},
		{"with nobody to accept, draft still works", StatusInProgress, func(x *Task) { x.Responsible = []Person{{Email: "boss@x"}} }, chief,
			`{"status":"draft","reason":"x"}`, http.StatusOK, StatusDraft},
		{"chief of another unit", StatusInProgress, nil, otherChief, `{"status":"draft","reason":"x"}`, http.StatusForbidden, StatusInProgress},
		{"team lead", StatusInProgress, nil, lead, `{"status":"draft","reason":"x"}`, http.StatusForbidden, StatusInProgress},
		{"the responsible", StatusInProgress, nil, doer, `{"status":"draft","reason":"x"}`, http.StatusForbidden, StatusInProgress},
		{"the author", StatusInProgress, nil, author, `{"status":"draft","reason":"x"}`, http.StatusForbidden, StatusInProgress},
		{"a project lead", StatusInProgress, func(x *Task) { x.ProjectLeads = []string{"pl@x"} }, &httpx.Claims{Email: "pl@x"},
			`{"status":"draft","reason":"x"}`, http.StatusForbidden, StatusInProgress},
		{"chief on a restricted task", StatusInProgress, func(x *Task) { x.Restricted = true }, chief,
			`{"status":"draft","reason":"x"}`, http.StatusForbidden, StatusInProgress},
		{"not out of review", StatusAwaitingReview, func(x *Task) { x.Reviewer = &Person{Email: "qa@x"} }, chief,
			`{"status":"draft","reason":"x"}`, http.StatusUnprocessableEntity, StatusAwaitingReview},
		{"not out of closed", StatusClosed, nil, chief, `{"status":"draft","reason":"x"}`, http.StatusUnprocessableEntity, StatusClosed},
	}
	for i, c := range cases {
		id := "RP" + string(rune('a'+i))
		seed(id, c.status, c.over)
		if got := call(t, h.Move, c.c, "POST", id, c.body); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
		got, err := repo.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != c.after {
			t.Errorf("%s: status %s, want %s", c.name, got.Status, c.after)
		}
		if c.want == http.StatusOK {
			last := got.History[len(got.History)-1]
			if last.From != c.status || last.To != c.after || last.Reason == "" || got.BlockedReason != "" {
				t.Errorf("%s: history %+v, blocked reason %q", c.name, last, got.BlockedReason)
			}
		}
	}

	// A return is one task at a time.
	seed("RPbulk", StatusInProgress, nil)
	if got := call(t, h.BulkMove, chief, "POST", "", `{"ids":["RPbulk"],"status":"draft","reason":"x"}`); got != http.StatusOK {
		t.Fatalf("bulk: %d", got)
	}
	if got, _ := repo.Get(ctx, "RPbulk"); got.Status != StatusInProgress {
		t.Errorf("bulk returned a task: %s", got.Status)
	}
}

// Returned to acceptance, the task waits for everyone again — what they
// accepted in the old round does not count — and the people on it hear why.
func TestReturnToPrepNewRound(t *testing.T) {
	repo := testRepo(t)
	sink := &changedSink{}
	h := NewHandler(repo, nil, nil, nil, nil).WithMentions(sink)
	ctx := context.Background()
	now := time.Now().UTC()
	author := &httpx.Claims{Email: "boss@x"}
	chief := &httpx.Claims{Email: "head@x", Scope: []string{"u1"}}
	a := &httpx.Claims{Email: "a@x"}
	b := &httpx.Claims{Email: "b@x"}

	task := Task{
		ID: "RN1", Title: "round", Status: StatusDraft, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "a@x"}, {Email: "b@x"}},
		UnitID:      "u1", CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	// An open part and a task waiting on this one: left alone, noted.
	part := Task{ID: "RN1p", Title: "part", Status: StatusInProgress, ParentID: "RN1", CreatedBy: "a@x",
		Responsible: []Person{{Email: "a@x"}}, UnitID: "u1", CreatedAt: now, UpdatedAt: now, History: born(now)}
	dependent := Task{ID: "RN1d", Title: "next", Status: StatusAwaitingStart, DependsOn: []string{"RN1"}, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "b@x"}}, UnitID: "u1", CreatedAt: now, UpdatedAt: now, History: born(now)}
	for _, x := range []Task{part, dependent} {
		if err := repo.Insert(ctx, x); err != nil {
			t.Fatal(err)
		}
	}

	step := func(what string, got, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: %d, want %d", what, got, want)
		}
	}
	step("send", call(t, h.Move, author, "POST", "RN1", `{"status":"awaiting_acceptance"}`), http.StatusOK)
	step("a accepts", call(t, h.RespondAcceptance, a, "POST", "RN1", `{"decision":"accept"}`), http.StatusOK)
	step("b accepts", call(t, h.RespondAcceptance, b, "POST", "RN1", `{"decision":"accept"}`), http.StatusOK)
	step("start", call(t, h.Move, a, "POST", "RN1", `{"status":"in_progress"}`), http.StatusOK)

	step("chief returns it for acceptance", call(t, h.Move, chief, "POST", "RN1",
		`{"status":"awaiting_acceptance","reason":"the brief changed"}`), http.StatusOK)
	got, err := repo.Get(ctx, "RN1")
	if err != nil {
		t.Fatal(err)
	}
	pending := got.PendingAcceptors()
	if got.Status != StatusAwaitingAcceptance || got.AcceptanceRound() != 2 || len(pending) != 2 {
		t.Fatalf("after return: %s, round %d, pending %v", got.Status, got.AcceptanceRound(), pending)
	}
	if sent, _ := got.roundSent(); sent.By != "head@x" || sent.Note != "the brief changed" {
		t.Errorf("round 2 opened by %q with note %q", sent.By, sent.Note)
	}
	if len(got.Comments) != 1 || !strings.Contains(got.Comments[0].Text, "1") || got.Comments[0].Author != "head@x" {
		t.Errorf("open work note: %+v", got.Comments)
	}
	if p, _ := repo.Get(ctx, "RN1p"); p.Status != StatusInProgress {
		t.Errorf("the open part was touched: %s", p.Status)
	}
	if d, _ := repo.Get(ctx, "RN1d"); d.Status != StatusAwaitingStart {
		t.Errorf("the dependent task was touched: %s", d.Status)
	}

	row, ok := sink.find(changeReturnedToPrep)
	if !ok {
		t.Fatalf("no return notice; rows %+v", sink.rows)
	}
	if row.args["status"] != StatusAwaitingAcceptance || row.args["reason"] != "the brief changed" {
		t.Errorf("notice args %v", row.args)
	}
	for _, who := range []string{"a@x", "b@x", "boss@x"} {
		if !contains(row.recipients, who) {
			t.Errorf("%s not told: %v", who, row.recipients)
		}
	}
	if contains(row.recipients, "head@x") {
		t.Errorf("the chief told about their own return: %v", row.recipients)
	}

	step("the doers can't start it", call(t, h.Move, a, "POST", "RN1", `{"status":"in_progress"}`), http.StatusUnprocessableEntity)
	step("a accepts round 2", call(t, h.RespondAcceptance, a, "POST", "RN1", `{"decision":"accept"}`), http.StatusOK)
	if got, _ := repo.Get(ctx, "RN1"); got.Status != StatusAwaitingAcceptance {
		t.Fatalf("one acceptance of two moved it: %s", got.Status)
	}
	step("b accepts round 2", call(t, h.RespondAcceptance, b, "POST", "RN1", `{"decision":"accept"}`), http.StatusOK)
	if got, _ := repo.Get(ctx, "RN1"); got.Status != StatusAwaitingStart {
		t.Fatalf("both accepted round 2: %s", got.Status)
	}

	// And to draft: the author's again, to rework and send.
	step("chief returns it to draft", call(t, h.Move, chief, "POST", "RN1", `{"status":"draft","reason":"rewrite"}`), http.StatusOK)
	step("the author reworks it", call(t, h.Patch, author, "PATCH", "RN1", `{"description":"v2"}`), http.StatusOK)
	step("and sends it again", call(t, h.Move, author, "POST", "RN1", `{"status":"awaiting_acceptance"}`), http.StatusOK)
	if got, _ := repo.Get(ctx, "RN1"); got.AcceptanceRound() != 3 || len(got.PendingAcceptors()) != 2 {
		t.Errorf("round 3: %d, pending %v", got.AcceptanceRound(), got.PendingAcceptors())
	}
}
