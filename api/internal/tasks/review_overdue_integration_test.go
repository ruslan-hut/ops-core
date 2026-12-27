package tasks

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type recordingNotifier struct {
	mu      sync.Mutex
	doers   []string
	reviews []string
}

func (n *recordingNotifier) NotifyAutoEscalation(_ context.Context, t Task, _ int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.doers = append(n.doers, t.ID)
}

func (n *recordingNotifier) NotifyReviewEscalation(_ context.Context, t Task) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.reviews = append(n.reviews, t.ID)
}

func autoEscalations(t Task) []Escalation {
	var out []Escalation
	for _, e := range t.Escalations {
		if e.Initiator == SystemInitiator {
			out = append(out, e)
		}
	}
	return out
}

// The sweeper on real Mongo: work in review past its deadline never escalates
// to the doer; a review past max(deadline, hand-in + a working day) escalates
// once per hand-in, to the reviewer, leaving the doer's miss record alone.
func TestSweeperSeparatesDoerAndReviewer(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	UseWorkCalendar(time.UTC, [7]bool{0: true, 1: true, 2: true, 3: true, 4: true, 5: true, 6: true})
	t.Cleanup(func() { calendar.Store(nil) })

	now := time.Now().UTC().Truncate(time.Millisecond)
	ago := func(h int) *time.Time { x := now.Add(-time.Duration(h) * time.Hour); return &x }
	doer := []Person{{Email: "doer@x"}}
	rev := &Person{Email: "lead@x"}

	insertTask(t, repo, Task{ID: "S-work", Status: StatusInProgress, Deadline: ago(2), Responsible: doer, Reviewer: rev, Escalations: []Escalation{}})
	// Handed in an hour before the deadline, which passed an hour ago: within the grace.
	insertTask(t, repo, Task{ID: "S-grace", Status: StatusAwaitingReview, Deadline: ago(1), ReviewRequestedAt: ago(2), Responsible: doer, Reviewer: rev, Escalations: []Escalation{}})
	// Handed in before the deadline, two days ago: the review is late.
	insertTask(t, repo, Task{ID: "S-late", Status: StatusAwaitingReview, Deadline: ago(47), ReviewRequestedAt: ago(48), Responsible: doer, Reviewer: rev, Escalations: []Escalation{}})
	// Handed in after the deadline (the doer's miss is on record), two days ago.
	insertTask(t, repo, Task{ID: "S-after", Status: StatusAwaitingReview, Deadline: ago(72), ReviewRequestedAt: ago(48),
		MissedDeadlineCount: 1, LastMissedAt: ago(71), Responsible: doer, Reviewer: rev, Escalations: []Escalation{}})

	n := &recordingNotifier{}
	sw := NewEscalationSweeper(repo, nil, n, time.Minute)
	sw.tick(ctx)
	sw.tick(ctx) // a second pass adds nothing

	for _, c := range []struct {
		id         string
		escalated  int
		missCount  int
		reviewMiss bool
	}{
		{"S-work", 1, 1, false},
		{"S-grace", 0, 0, false},
		{"S-late", 1, 0, true},
		{"S-after", 1, 1, true},
	} {
		got, err := repo.Get(ctx, c.id)
		if err != nil {
			t.Fatal(err)
		}
		if e := autoEscalations(got); len(e) != c.escalated {
			t.Errorf("%s: %d auto-escalations, want %d", c.id, len(e), c.escalated)
		}
		if got.MissedDeadlineCount != c.missCount {
			t.Errorf("%s: missed_deadline_count = %d, want %d", c.id, got.MissedDeadlineCount, c.missCount)
		}
		if (got.ReviewMissedAt != nil) != c.reviewMiss {
			t.Errorf("%s: review_missed_at = %v, want set=%v", c.id, got.ReviewMissedAt, c.reviewMiss)
		}
		if c.reviewMiss {
			if e := autoEscalations(got); len(e) == 1 && !strings.HasPrefix(e[0].Reason, "Перевірка затягнулася") {
				t.Errorf("%s: reason = %q", c.id, e[0].Reason)
			}
		}
	}

	waitFor := func(cond func() bool) {
		for i := 0; i < 100 && !cond(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitFor(func() bool { n.mu.Lock(); defer n.mu.Unlock(); return len(n.doers) == 1 && len(n.reviews) == 2 })
	n.mu.Lock()
	if len(n.doers) != 1 || n.doers[0] != "S-work" {
		t.Errorf("doer escalations told for %v, want [S-work]", n.doers)
	}
	if len(n.reviews) != 2 {
		t.Errorf("review escalations told for %v, want S-late and S-after", n.reviews)
	}
	n.mu.Unlock()

	// Handed in again after a return: a new hand-in, a new escalation once late.
	if err := repo.Update(ctx, "S-late", map[string]any{"review_missed_at": *ago(40), "review_requested_at": *ago(30)}, nil); err != nil {
		t.Fatal(err)
	}
	sw.tick(ctx)
	got, err := repo.Get(ctx, "S-late")
	if err != nil {
		t.Fatal(err)
	}
	if e := autoEscalations(got); len(e) != 2 {
		t.Errorf("S-late after a new hand-in: %d auto-escalations, want 2", len(e))
	}
}

// Through the handler: a move into review stamps the hand-in; sending the work
// back after the deadline gives the doer back the time they had left (at least
// a working day), logs it as review_return, and the sweeper does not escalate
// right after the return.
func TestReturnFromReviewGivesTimeBack(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	UseWorkCalendar(time.UTC, [7]bool{0: true, 1: true, 2: true, 3: true, 4: true, 5: true, 6: true})
	t.Cleanup(func() { calendar.Store(nil) })
	h := NewHandler(repo, nil, nil, nil, nil)
	doer := &httpx.Claims{Email: "doer@x"}
	qa := &httpx.Claims{Email: "qa@x"}
	now := time.Now().UTC().Truncate(time.Millisecond)

	soon := now.Add(3 * time.Hour)
	orig := now.Add(-24 * time.Hour)
	insertTask(t, repo, Task{
		ID: "RV1", Status: StatusInProgress, Deadline: &soon, OriginalDeadline: &orig, CreatedBy: "doer@x",
		Responsible: []Person{{Email: "doer@x"}}, Reviewer: &Person{Email: "qa@x"}, UnitID: "u1",
	})
	if got := call(t, h.Move, doer, "POST", "RV1", `{"status":"awaiting_review"}`); got != http.StatusOK {
		t.Fatalf("hand in: %d", got)
	}
	in, err := repo.Get(ctx, "RV1")
	if err != nil {
		t.Fatal(err)
	}
	if in.ReviewRequestedAt == nil || in.ReviewRequestedAt.Before(now) {
		t.Fatalf("review_requested_at = %v, want the time of the move", in.ReviewRequestedAt)
	}

	// The deadline passes while it waits for review: pretend the hand-in was
	// three hours before a deadline that is now an hour gone.
	handedIn := now.Add(-4 * time.Hour)
	passed := now.Add(-time.Hour)
	if err := repo.Update(ctx, "RV1", map[string]any{"deadline": passed, "review_requested_at": handedIn}, nil); err != nil {
		t.Fatal(err)
	}
	if got := call(t, h.Move, qa, "POST", "RV1", `{"status":"awaiting_start","reason":"fix the totals"}`); got != http.StatusOK {
		t.Fatalf("return: %d", got)
	}
	back, err := repo.Get(ctx, "RV1")
	if err != nil {
		t.Fatal(err)
	}
	if back.Deadline == nil || back.Deadline.Before(now.Add(23*time.Hour)) {
		t.Errorf("deadline after return = %v, want at least a working day from now", back.Deadline)
	}
	if back.OriginalDeadline == nil || !back.OriginalDeadline.Equal(orig) {
		t.Errorf("original deadline changed: %v", back.OriginalDeadline)
	}
	if n := len(back.DeadlineChanges); n != 1 || back.DeadlineChanges[0].Via != DeadlineViaReviewReturn ||
		back.DeadlineChanges[0].By != "qa@x" || back.DeadlineChanges[0].From == nil || !back.DeadlineChanges[0].From.Equal(passed) {
		t.Errorf("deadline log = %+v, want one review_return row by qa@x from %v", back.DeadlineChanges, passed)
	}
	if back.OverdueForDoer(time.Now()) {
		t.Error("returned work is overdue for the doer right away")
	}

	NewEscalationSweeper(repo, nil, nil, time.Minute).tick(ctx)
	after, err := repo.Get(ctx, "RV1")
	if err != nil {
		t.Fatal(err)
	}
	if e := autoEscalations(after); len(e) != 0 {
		t.Errorf("escalated right after the return: %+v", e)
	}
}

// The doer takes a hand-in back: the work goes on with the deadline it had,
// whatever it waits for, and nothing lands in the deadline log. Only one at a
// time — a bulk move leaves it.
func TestRecallFromReviewKeepsTheDeadline(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	h := NewHandler(repo, nil, nil, nil, nil)
	doer := &httpx.Claims{Email: "doer@x"}
	qa := &httpx.Claims{Email: "qa@x"}
	passed := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	handedIn := passed.Add(-time.Hour)

	insertTask(t, repo, Task{ID: "RC0", Status: StatusInProgress, CreatedBy: "doer@x"})
	insertTask(t, repo, Task{
		ID: "RC1", Status: StatusAwaitingReview, Deadline: &passed, ReviewRequestedAt: &handedIn, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "doer@x"}}, Reviewer: &Person{Email: "qa@x"}, UnitID: "u1", DependsOn: []string{"RC0"},
	})
	if got := call(t, h.Move, qa, "POST", "RC1", `{"status":"in_progress"}`); got != http.StatusForbidden {
		t.Errorf("recall by the reviewer: %d, want 403", got)
	}
	call(t, h.BulkMove, doer, "POST", "", `{"ids":["RC1"],"status":"in_progress"}`)
	if cur, err := repo.Get(ctx, "RC1"); err != nil || cur.Status != StatusAwaitingReview {
		t.Fatalf("after a bulk move: %q (%v), want still in review", cur.Status, err)
	}
	if got := call(t, h.Move, doer, "POST", "RC1", `{"status":"in_progress"}`); got != http.StatusOK {
		t.Fatalf("recall: %d", got)
	}
	back, err := repo.Get(ctx, "RC1")
	if err != nil {
		t.Fatal(err)
	}
	if back.Status != StatusInProgress || back.Deadline == nil || !back.Deadline.Equal(passed) || len(back.DeadlineChanges) != 0 {
		t.Errorf("status %q, deadline %v, log %+v; want in_progress with the deadline untouched",
			back.Status, back.Deadline, back.DeadlineChanges)
	}
	if n := len(back.History); n == 0 || back.History[n-1].From != StatusAwaitingReview || back.History[n-1].By != "doer@x" {
		t.Errorf("history = %+v, want the recall by doer@x", back.History)
	}
}

// The MCP "overdue" lens (Query.OverdueAt) leaves out work in review, and keeps
// the caller's own status filter and search beside it.
func TestOverdueQueryLeavesOutReview(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	past := time.Now().Add(-time.Hour).UTC()
	insertTask(t, repo, Task{ID: "Q-work", Status: StatusInProgress, Deadline: &past})
	insertTask(t, repo, Task{ID: "Q-review", Status: StatusAwaitingReview, Deadline: &past})
	insertTask(t, repo, Task{ID: "Q-closed", Status: StatusClosed, Deadline: &past})
	now := time.Now().UTC()
	for _, c := range []struct {
		name string
		q    Query
		want []string
	}{
		{"open", Query{OverdueAt: &now}, []string{"Q-work"}},
		{"with statuses", Query{OverdueAt: &now, Statuses: []string{StatusInProgress, StatusAwaitingReview}}, []string{"Q-work"}},
		{"with search", Query{OverdueAt: &now, Search: "Q-work"}, []string{"Q-work"}},
	} {
		got, err := repo.List(ctx, c.q)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, x := range got {
			ids = append(ids, x.ID)
		}
		if strings.Join(ids, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: %v, want %v", c.name, ids, c.want)
		}
	}
}

// A late review is the reviewer's: a comment from the doer leaves its
// escalation open, the reviewer's return answers it. A doer's auto-escalation
// is still answered by any activity.
func TestReviewEscalationAnsweredOnlyByAMove(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	h := NewHandler(repo, nil, nil, nil, nil)
	doer := &httpx.Claims{Email: "doer@x", Name: "Doer"}
	qa := &httpx.Claims{Email: "qa@x", Name: "QA"}
	raised := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	past := raised.Add(-48 * time.Hour)
	insertTask(t, repo, Task{
		ID: "RE1", Status: StatusAwaitingReview, Deadline: &past, ReviewRequestedAt: &past, ReviewMissedAt: &raised,
		CreatedBy: "doer@x", Responsible: []Person{{Email: "doer@x", Name: "Doer"}}, Reviewer: &Person{Email: "qa@x", Name: "QA"},
		UnitID: "u1", Comments: []Comment{},
		Escalations: []Escalation{
			{ID: "rev", Level: 1, Kind: EscalationKindReview, Initiator: SystemInitiator, InitiatorName: SystemInitiatorName, CreatedAt: raised},
			{ID: "old", Level: 1, Initiator: SystemInitiator, InitiatorName: SystemInitiatorName, CreatedAt: raised},
		},
	})
	if got := call(t, h.AddComment, doer, "POST", "RE1", `{"text":"handed in long ago"}`); got >= 300 {
		t.Fatalf("comment: %d", got)
	}
	got, err := repo.Get(ctx, "RE1")
	if err != nil {
		t.Fatal(err)
	}
	if e := escalationByID(t, got, "rev"); e.ResolvedAt != nil {
		t.Errorf("the doer's comment answered the late review: %q", e.Resolution)
	}
	if e := escalationByID(t, got, "old"); e.ResolvedAt == nil {
		t.Error("the doer's comment left their own auto-escalation open")
	}
	if code := call(t, h.Move, qa, "POST", "RE1", `{"status":"awaiting_start"}`); code != http.StatusOK {
		t.Fatalf("return: %d", code)
	}
	got, err = repo.Get(ctx, "RE1")
	if err != nil {
		t.Fatal(err)
	}
	if e := escalationByID(t, got, "rev"); e.ResolvedAt == nil || e.ResolvedBy != "qa@x" {
		t.Errorf("the return left the late review open: %+v", e)
	}
}
