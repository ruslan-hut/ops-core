package tasks

import "github.com/ruslan-hut/ops-core/api/internal/httpx"

// MenuStatuses are the statuses a reader is offered, in reading order. Mirror
// of MENU_STATUSES in web/src/app/shared/status-route.ts. `archived` is not
// among them: it is reachable only as the single move it is, from a closed
// task.
var MenuStatuses = []string{
	StatusDraft, StatusAwaitingAcceptance, StatusAwaitingStart, StatusInProgress,
	StatusAwaitingReview, StatusBlocked, StatusClosed,
}

// Why a status cannot be reached. Mirror of RouteBlock in status-route.ts.
const (
	// BlockCurrent — the task is already there.
	BlockCurrent = "current"
	// BlockReviewer — closing reviewed work is the reviewer's sign-off.
	BlockReviewer = "reviewer"
	// BlockReopen — out of a closed task the first move is to reopen it.
	BlockReopen = "reopen"
	// BlockInReview — out of review the first move is the decision on it.
	BlockInReview = "inReview"
	// BlockNoRights — some step of the way is not the caller's to make.
	BlockNoRights = "noRights"
)

// Route returns the chain of ordinary moves that takes a task from its status
// to `to` — the last element is `to`, and every element is a move the server
// accepts on its own — or nil and one of the Block* reasons why there is none.
//
// Three cases, in this order:
//
//   - `to` is where the task already is: no route.
//   - `to` is one legal move away: that move, and nothing else. This is what
//     keeps a one-step request exactly what it was before routes existed, and
//     it is how `archived` and the deliberate moves below stay reachable
//     while being kept out of every chain. A direct move the caller may not
//     make is a refusal, never a detour: routing around a gate would let an
//     ops task reach awaiting_start through in_progress and so past
//     CanReleaseTask.
//   - otherwise the shortest chain of moves, each one allowed by the
//     transition table and by `canStep`, which is asked with the status the
//     task would have at that step. Sending reviewed work back, taking one's
//     hand-in back and reopening a closed task are someone's decision with a comment, so they are never a
//     step on the way, nor is taking accepted work back to preparation; and
//     nothing routes through `archived`.
//
// `canStep` may read the task only through fields a status move does not
// write — see TestRouteGateIsStatusOnly, which is what keeps that true.
func Route(t Task, to string, canStep func(from, to string) bool) ([]string, string) {
	if to == t.Status {
		return nil, BlockCurrent
	}
	if CanMoveTask(t, to) {
		if canStep(t.Status, to) {
			return []string{to}, ""
		}
		return nil, blockReason(t, to, canStep)
	}
	if path := shortest(t, to, canStep); path != nil {
		return path, ""
	}
	return nil, blockReason(t, to, canStep)
}

// ReachableStatuses lists the statuses the caller can take this task to from
// where it stands, in MenuStatuses order, plus `archived` when that one move is
// theirs to make. What a reader is offered, and what the MCP agent is told it
// may ask for.
func ReachableStatuses(c *httpx.Claims, t Task) []string {
	gate := func(from, to string) bool {
		st := t
		st.Status = from
		return CanMoveAs(c, st, to)
	}
	out := make([]string, 0, len(MenuStatuses)+1)
	for _, s := range MenuStatuses {
		if path, _ := Route(t, s, gate); path != nil {
			out = append(out, s)
		}
	}
	if CanMoveAs(c, t, StatusArchived) {
		out = append(out, StatusArchived)
	}
	return out
}

// blockReason explains an empty route. Out of a closed task or out of review
// there is one deliberate move to make first, so the rest is not a matter of
// rights: name the move that comes first. Closing reviewed work is the
// reviewer's sign-off, and saying so helps more than "no rights" — but only
// when that step is the one the caller lacks.
func blockReason(t Task, to string, canStep func(from, to string) bool) string {
	always := func(string, string) bool { return true }
	if to == StatusClosed && t.Reviewer != nil &&
		!canStep(StatusAwaitingReview, StatusClosed) && reaches(t, to, always) {
		return BlockReviewer
	}
	if t.Status == StatusClosed {
		return BlockReopen
	}
	if t.Status == StatusAwaitingReview {
		return BlockInReview
	}
	return BlockNoRights
}

// reaches reports whether any route to `to` exists under `canStep`, direct move
// included.
func reaches(t Task, to string, canStep func(from, to string) bool) bool {
	if to == t.Status {
		return false
	}
	if CanMoveTask(t, to) {
		return canStep(t.Status, to)
	}
	return shortest(t, to, canStep) != nil
}

// shortest is a breadth-first walk of the status graph. Seven nodes, so it
// needs no cap. The direct move to `to` is the caller's business (see Route);
// here it is only ever an intermediate, which is why a decision edge is
// skipped outright.
func shortest(t Task, to string, canStep func(from, to string) bool) []string {
	prev := map[string]string{}
	queue := []string{t.Status}
	seen := map[string]bool{t.Status: true}
	for len(queue) > 0 {
		from := queue[0]
		queue = queue[1:]
		st := t
		st.Status = from
		for _, next := range allowedFrom(st) {
			if seen[next] || next == StatusArchived || isDecision(from, next) {
				continue
			}
			if !canStep(from, next) {
				continue
			}
			seen[next] = true
			prev[next] = from
			if next == to {
				path := []string{to}
				for s := prev[to]; s != t.Status; s = prev[s] {
					path = append([]string{s}, path...)
				}
				return path
			}
			queue = append(queue, next)
		}
	}
	return nil
}

// allowedFrom is the moves the server accepts for this task, the ops shortcut
// and the no-review close included. Mirror of allowedTransitions in
// shared/models.ts.
func allowedFrom(t Task) []string {
	out := append([]string{}, Transitions[t.Status]...)
	extra := []string{}
	if IsOps(t.Tags) {
		extra = append(extra, OpsTransitions[t.Status]...)
	}
	if t.Reviewer == nil {
		extra = append(extra, NoReviewTransitions[t.Status]...)
	}
	for _, s := range extra {
		if !contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// isDecision reports whether the move is a person's decision on the work
// rather than a step of it. These are offered whole or not at all.
func isDecision(from, to string) bool {
	return (from == StatusAwaitingReview && to == StatusAwaitingStart) ||
		RecallsReview(from, to) ||
		(from == StatusClosed && to == StatusAwaitingReview) ||
		(from == StatusAwaitingAcceptance && to == StatusDraft) ||
		ReturnsToPrep(from, to)
}
