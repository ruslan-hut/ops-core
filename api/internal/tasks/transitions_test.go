package tasks

import "testing"

// TestTransitions_COOModel locks in the COO workflow graph so an
// accidental edit to transitions.go (or a drift from the Angular
// TRANSITIONS mirror) trips a test rather than reaching production.
func TestTransitions_COOModel(t *testing.T) {
	allowed := []struct{ from, to string }{
		{StatusDraft, StatusAwaitingStart},
		{StatusAwaitingStart, StatusInProgress},
		{StatusDraft, StatusAwaitingAcceptance},
		{StatusAwaitingAcceptance, StatusDraft},
		{StatusInProgress, StatusAwaitingReview},
		{StatusInProgress, StatusBlocked},
		{StatusInProgress, StatusAwaitingStart},
		{StatusBlocked, StatusInProgress},
		{StatusBlocked, StatusAwaitingStart},
		// A chief's return to preparation (ReturnsToPrep).
		{StatusAwaitingStart, StatusDraft},
		{StatusAwaitingStart, StatusAwaitingAcceptance},
		{StatusInProgress, StatusDraft},
		{StatusInProgress, StatusAwaitingAcceptance},
		{StatusBlocked, StatusDraft},
		{StatusBlocked, StatusAwaitingAcceptance},
		{StatusAwaitingReview, StatusClosed},
		// Sent back, it waits for the doer to start it again.
		{StatusAwaitingReview, StatusAwaitingStart},
		{StatusClosed, StatusAwaitingReview},
		{StatusClosed, StatusArchived},
	}
	for _, c := range allowed {
		if !CanMove(c.from, c.to) {
			t.Errorf("expected %s → %s to be allowed", c.from, c.to)
		}
	}

	denied := []struct{ from, to string }{
		{StatusDraft, StatusInProgress},     // must go through awaiting_start
		{StatusDraft, StatusClosed},         // no skip-to-closed
		{StatusInProgress, StatusClosed},    // must pass review first
		{StatusArchived, StatusDraft},       // archived is terminal
		{StatusAwaitingStart, StatusClosed}, // no skip
		{StatusClosed, StatusInProgress},    // reopen goes via review
		{StatusAwaitingReview, StatusDraft}, // review has its own way back
		{StatusAwaitingReview, StatusAwaitingAcceptance},
		{StatusAwaitingReview, StatusInProgress},        // sent back, it waits to be started
		{StatusClosed, StatusDraft},                     // so has closed
		{StatusAwaitingAcceptance, StatusAwaitingStart}, // only through acceptance
	}
	for _, c := range denied {
		if CanMove(c.from, c.to) {
			t.Errorf("expected %s → %s to be denied", c.from, c.to)
		}
	}
}

// TestValidStatus checks the new status set is accepted and the legacy
// values are rejected (they only survive as data until the boot
// migration remaps them).
func TestValidStatus(t *testing.T) {
	valid := []string{
		StatusDraft, StatusAwaitingStart, StatusInProgress,
		StatusBlocked, StatusAwaitingReview, StatusClosed, StatusArchived,
	}
	for _, s := range valid {
		if !ValidStatus(s) {
			t.Errorf("expected %q to be a valid status", s)
		}
	}
	for _, s := range []string{"backlog", "ready", "review", "done", "", "bogus"} {
		if ValidStatus(s) {
			t.Errorf("expected %q to be rejected", s)
		}
	}
}

func TestCanMoveTask_OpsAndReview(t *testing.T) {
	ops := []string{"infra", " OPS "}
	qa := &Person{Email: "qa@x"}
	for _, tc := range []struct {
		name     string
		tags     []string
		reviewer *Person
		from, to string
		want     bool
		direct   bool // closesWithoutReview
	}{
		{"ops draft → in_progress", ops, nil, StatusDraft, StatusInProgress, true, false},
		{"ops keeps the full workflow", ops, nil, StatusDraft, StatusAwaitingStart, true, false},
		{"ops archived stays terminal", ops, nil, StatusArchived, StatusDraft, false, false},
		{"ops cannot skip draft → closed", ops, nil, StatusDraft, StatusClosed, false, false},
		{"plain draft → in_progress", []string{"infra"}, qa, StatusDraft, StatusInProgress, false, false},
		{"no reviewer: in_progress → closed", nil, nil, StatusInProgress, StatusClosed, true, true},
		{"no reviewer: blocked → closed", nil, nil, StatusBlocked, StatusClosed, true, true},
		{"no reviewer: ops in_progress → closed", ops, nil, StatusInProgress, StatusClosed, true, true},
		{"reviewer: in_progress → closed must pass review", nil, qa, StatusInProgress, StatusClosed, false, false},
		{"reviewer: ops task too", ops, qa, StatusInProgress, StatusClosed, false, false},
		{"reviewer: blocked → closed denied", nil, qa, StatusBlocked, StatusClosed, false, false},
		{"review close is a sign-off, not direct", nil, qa, StatusAwaitingReview, StatusClosed, true, false},
		{"no reviewer: review close is still a sign-off", nil, nil, StatusAwaitingReview, StatusClosed, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := Task{Status: tc.from, Tags: tc.tags, Reviewer: tc.reviewer}
			if got := CanMoveTask(task, tc.to); got != tc.want {
				t.Fatalf("CanMoveTask = %v, want %v", got, tc.want)
			}
			if got := closesWithoutReview(task, tc.to); got != tc.direct {
				t.Fatalf("closesWithoutReview = %v, want %v", got, tc.direct)
			}
		})
	}
}

func TestReopens(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{StatusClosed, StatusAwaitingReview, true},
		{StatusClosed, StatusArchived, false},
		{StatusClosed, StatusClosed, false},
		{StatusInProgress, StatusClosed, false},
	} {
		if got := reopens(tc.from, tc.to); got != tc.want {
			t.Errorf("reopens(%s, %s) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}
