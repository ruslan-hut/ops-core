package tasks

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// A status several moves away is one request: the task lands there, and the
// moves between are each in history, from one write.
// born is the single history row every create path stamps on a new task, so an
// inserted fixture is shaped like a real one.
func born(now time.Time) []HistoryItem {
	return []HistoryItem{{To: StatusDraft, By: "doer@x", At: now}}
}

func TestMoveWalksTheRouteInOneRequest(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	doer := &httpx.Claims{Email: "doer@x"}

	task := Task{
		ID: "R1", Title: "draft to closed", Status: StatusDraft,
		CreatedBy: "doer@x", Responsible: []Person{{Email: "doer@x"}},
		UnitID: "u1", CreatedAt: now, UpdatedAt: now,
		History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}

	if got := call(t, h.Move, doer, "POST", "R1", `{"status":"closed"}`); got != http.StatusOK {
		t.Fatalf("move to closed: %d, want 200", got)
	}
	after, err := repo.Get(ctx, "R1")
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != StatusClosed {
		t.Errorf("status = %q, want closed", after.Status)
	}
	want := [][2]string{
		{StatusDraft, StatusAwaitingStart},
		{StatusAwaitingStart, StatusInProgress},
		{StatusInProgress, StatusClosed},
	}
	moves := after.History[1:] // [0] is the row every task is created with
	if len(moves) != len(want) {
		t.Fatalf("history has %d move rows, want %d: %+v", len(moves), len(want), after.History)
	}
	for i, w := range want {
		h := moves[i]
		if h.From != w[0] || h.To != w[1] {
			t.Errorf("history[%d] = %s → %s, want %s → %s", i, h.From, h.To, w[0], w[1])
		}
		if h.By != "doer@x" {
			t.Errorf("history[%d].By = %q, want doer@x", i, h.By)
		}
		// A millisecond apart, so the activity feed can order them.
		if i > 0 && !h.At.After(moves[i-1].At) {
			t.Errorf("history[%d].At = %v, not after %v", i, h.At, moves[i-1].At)
		}
	}
}

// The reviewer's sign-off cannot be routed around: the doer reaches review and
// stops there.
func TestMoveRouteStopsAtTheSignOff(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	doer := &httpx.Claims{Email: "doer@x"}

	task := Task{
		ID: "R2", Title: "reviewed", Status: StatusDraft,
		CreatedBy: "doer@x", Responsible: []Person{{Email: "doer@x"}},
		Reviewer: &Person{Email: "qa@x"}, UnitID: "u1",
		CreatedAt: now, UpdatedAt: now, History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}

	if got := call(t, h.Move, doer, "POST", "R2", `{"status":"closed"}`); got != http.StatusForbidden {
		t.Fatalf("doer routed past the reviewer: %d, want 403", got)
	}
	before, err := repo.Get(ctx, "R2")
	if err != nil {
		t.Fatal(err)
	}
	if before.Status != StatusDraft || len(before.History) != 1 {
		t.Errorf("a refused route wrote something: status %q, %d history rows", before.Status, len(before.History))
	}
	if got := call(t, h.Move, doer, "POST", "R2", `{"status":"awaiting_review"}`); got != http.StatusOK {
		t.Fatalf("move to review: %d, want 200", got)
	}
}

// A job whose parts are still open refuses the whole route, and leaves the task
// where it was — the refusal is asked of the target, before anything is written.
func TestMoveRouteRefusedByOpenPartsWritesNothing(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	doer := &httpx.Claims{Email: "doer@x"}

	job := Task{
		ID: "R3", Title: "job", Status: StatusDraft,
		CreatedBy: "doer@x", Responsible: []Person{{Email: "doer@x"}},
		UnitID: "u1", CreatedAt: now, UpdatedAt: now,
		History: born(now),
	}
	part := Task{
		ID: "R3a", Title: "part", Status: StatusInProgress, ParentID: "R3",
		CreatedBy: "doer@x", Responsible: []Person{{Email: "other@x"}},
		UnitID: "u1", CreatedAt: now, UpdatedAt: now,
		History: born(now),
	}
	for _, x := range []Task{job, part} {
		if err := repo.Insert(ctx, x); err != nil {
			t.Fatal(err)
		}
	}

	if got := call(t, h.Move, doer, "POST", "R3", `{"status":"closed"}`); got != http.StatusUnprocessableEntity {
		t.Fatalf("closed a job with an open part: %d, want 422", got)
	}
	after, err := repo.Get(ctx, "R3")
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != StatusDraft || len(after.History) != 1 {
		t.Errorf("a refused route wrote something: status %q, %d history rows", after.Status, len(after.History))
	}
	// Leaving the part behind knowingly goes through, in one request.
	if got := call(t, h.Move, doer, "POST", "R3", `{"status":"closed","withOpenParts":true}`); got != http.StatusOK {
		t.Fatalf("move with withOpenParts: %d, want 200", got)
	}
}

// Archiving is the one move the route finder leaves out, so it must keep
// working as the single move it is.
func TestMoveToArchivedStaysOneMove(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	doer := &httpx.Claims{Email: "doer@x"}

	task := Task{
		ID: "R4", Title: "closed", Status: StatusClosed,
		CreatedBy: "doer@x", Responsible: []Person{{Email: "doer@x"}},
		UnitID: "u1", CreatedAt: now, UpdatedAt: now,
		History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	if got := call(t, h.Move, doer, "POST", "R4", `{"status":"archived"}`); got != http.StatusOK {
		t.Fatalf("archive a closed task: %d, want 200", got)
	}
	after, err := repo.Get(ctx, "R4")
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != StatusArchived || len(after.History) != 2 {
		t.Errorf("status %q with %d history rows, want archived with 2", after.Status, len(after.History))
	}
	// And from anywhere else it is still no move at all.
	open := Task{
		ID: "R5", Title: "open", Status: StatusInProgress,
		CreatedBy: "doer@x", Responsible: []Person{{Email: "doer@x"}},
		UnitID: "u1", CreatedAt: now, UpdatedAt: now,
		History: born(now),
	}
	if err := repo.Insert(ctx, open); err != nil {
		t.Fatal(err)
	}
	if got := call(t, h.Move, doer, "POST", "R5", `{"status":"archived"}`); got != http.StatusUnprocessableEntity {
		t.Fatalf("archived work in progress: %d, want 422", got)
	}
}

// The write is conditional on the status the route was planned against, so a
// move that lost the race is refused rather than landing on top of the winner.
func TestMoveRefusesAfterSomebodyElseMoved(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()

	task := Task{
		ID: "R6", Title: "raced", Status: StatusInProgress,
		CreatedBy: "doer@x", Responsible: []Person{{Email: "doer@x"}},
		UnitID: "u1", CreatedAt: now, UpdatedAt: now,
		History: born(now),
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	// Somebody moved it after this plan was made.
	if err := repo.Update(ctx, "R6", map[string]any{"status": StatusBlocked}, nil); err != nil {
		t.Fatal(err)
	}
	moved, err := repo.UpdateIfStatus(ctx, "R6", StatusInProgress,
		map[string]any{"status": StatusAwaitingReview}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if moved {
		t.Error("the stale move landed")
	}
	after, err := repo.Get(ctx, "R6")
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != StatusBlocked {
		t.Errorf("status = %q, want blocked", after.Status)
	}
}

// Leaving blocked takes its reason with it — through a single move and a bulk
// one — so the reason never outlives the state it describes.
func TestLeavingBlockedClearsTheReason(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	doer := &httpx.Claims{Email: "doer@x"}

	for _, id := range []string{"B1", "B2"} {
		if err := repo.Insert(ctx, Task{
			ID: id, Title: "blocked", Status: StatusBlocked, BlockedReason: "waiting for data",
			CreatedBy: "doer@x", Responsible: []Person{{Email: "doer@x"}},
			UnitID: "u1", CreatedAt: now, UpdatedAt: now, History: born(now),
		}); err != nil {
			t.Fatal(err)
		}
	}

	if got := call(t, h.Move, doer, "POST", "B1", `{"status":"in_progress"}`); got != http.StatusOK {
		t.Fatalf("move: %d, want 200", got)
	}
	if got := call(t, h.BulkMove, doer, "POST", "", `{"ids":["B2"],"status":"in_progress"}`); got != http.StatusOK {
		t.Fatalf("bulk move: %d, want 200", got)
	}
	for _, id := range []string{"B1", "B2"} {
		after, err := repo.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if after.Status != StatusInProgress || after.BlockedReason != "" {
			t.Errorf("%s: status %q, reason %q; want in_progress and no reason", id, after.Status, after.BlockedReason)
		}
	}

	if got := call(t, h.Move, doer, "POST", "B1", `{"status":"blocked","reason":"again"}`); got != http.StatusOK {
		t.Fatalf("block again: %d, want 200", got)
	}
	if after, _ := repo.Get(ctx, "B1"); after.BlockedReason != "again" {
		t.Errorf("reason = %q, want again", after.BlockedReason)
	}
}
