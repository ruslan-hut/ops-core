package tasks

import "strings"

// Transitions — COO workflow model (2026-05). Any change here must be
// mirrored in the Angular client's TRANSITIONS table (shared/models.ts).
//
// Out of draft a task goes to awaiting_acceptance when somebody besides its
// author and the sender is named responsible, otherwise straight to
// awaiting_start — both edges are here, moveDenied picks the one that applies
// to the sender. Acceptance itself is no move: the last person to accept takes
// the task on to awaiting_start (handler_acceptance.go), and a return sends it
// back to draft. awaiting_acceptance → draft here is the author recalling it.
//
// Once accepted the work is the doers', and only the chief of its unit (or an
// admin) takes it back to preparation: from awaiting_start, in_progress or
// blocked to draft, or to awaiting_acceptance for a new round. Never silently —
// a reason is required, and the people on it are told (ReturnsToPrep). Review
// and closed keep their own ways back. Work sent back from review waits in
// awaiting_start, not in_progress: the doer may not have seen it come back yet,
// and the automatic time count runs on in_progress — it starts again when they
// press Start. awaiting_review → in_progress is the doer taking their own
// hand-in back (RecallsReview): as if it had not been handed in.
var Transitions = map[string][]string{
	StatusDraft:              {StatusAwaitingAcceptance, StatusAwaitingStart},
	StatusAwaitingAcceptance: {StatusDraft},
	StatusAwaitingStart:      {StatusInProgress, StatusDraft, StatusAwaitingAcceptance},
	StatusInProgress:         {StatusAwaitingReview, StatusBlocked, StatusAwaitingStart, StatusDraft, StatusAwaitingAcceptance},
	StatusBlocked:            {StatusInProgress, StatusAwaitingStart, StatusDraft, StatusAwaitingAcceptance},
	StatusAwaitingReview:     {StatusClosed, StatusAwaitingStart, StatusInProgress},
	StatusClosed:             {StatusAwaitingReview, StatusArchived},
	StatusArchived:           {},
}

// ReturnsToPrep reports whether the move takes accepted work back to
// preparation — the chief's decision (auth.CanReturnToPrep), with a reason.
func ReturnsToPrep(from, to string) bool {
	switch from {
	case StatusAwaitingStart, StatusInProgress, StatusBlocked:
		return to == StatusDraft || to == StatusAwaitingAcceptance
	}
	return false
}

// RecallsReview reports whether the move is the doer taking back work they
// handed in (auth.CanRecallReview). Unlike a return it is nobody's verdict: the
// work goes on where it was, with the deadline it had.
func RecallsReview(from, to string) bool {
	return from == StatusAwaitingReview && to == StatusInProgress
}

// CanMove reports whether a task may move from one status to another.
func CanMove(from, to string) bool {
	allowed, ok := Transitions[from]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == to {
			return true
		}
	}
	return false
}

// OpsTag marks a lightweight operations task (infrastructure, support
// tickets): no deadline required at create, no unpack, and a short path
// draft → in_progress → closed that the doer may walk alone. The full COO
// workflow stays available to these tasks as well. Mirrored in the Angular
// client (shared/models.ts OPS_TAG / OPS_TRANSITIONS).
const OpsTag = "ops"

// OpsTransitions are the moves an ops task gets on top of Transitions.
var OpsTransitions = map[string][]string{
	StatusDraft: {StatusInProgress},
}

// NoReviewTransitions are the moves a task without a reviewer gets on top of
// Transitions: nobody is to sign the work off, so whoever is doing it closes
// it. A task with a reviewer finishes through awaiting_review instead. Ops
// tasks get no reviewer by default, which is what keeps their old short path.
// Mirrored in the Angular client (shared/models.ts NO_REVIEW_TRANSITIONS).
var NoReviewTransitions = map[string][]string{
	StatusInProgress: {StatusClosed},
	StatusBlocked:    {StatusClosed},
}

// IsOps reports whether the task, or a create request's tag list, carries
// OpsTag (case-insensitive).
func IsOps(tags []string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimSpace(t), OpsTag) {
			return true
		}
	}
	return false
}

// CanMoveTask is CanMove plus the ops shortcuts for tasks tagged OpsTag and
// the direct close for tasks without a reviewer.
func CanMoveTask(t Task, to string) bool {
	if CanMove(t.Status, to) {
		return true
	}
	if IsOps(t.Tags) && contains(OpsTransitions[t.Status], to) {
		return true
	}
	return closesWithoutReview(t, to)
}

// closesWithoutReview reports whether the move is the direct close of a task
// nobody reviews — the doer's acceptance rather than a sign-off.
func closesWithoutReview(t Task, to string) bool {
	return t.Reviewer == nil && contains(NoReviewTransitions[t.Status], to)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
