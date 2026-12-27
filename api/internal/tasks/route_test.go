package tasks

import (
	"reflect"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The cases below are the Go side of web/src/app/shared/status-route.spec.ts.
// The two implementations must agree, because the client offers the statuses
// this one accepts.

func routeTask(over Task) Task {
	if over.Status == "" {
		over.Status = StatusDraft
	}
	return over
}

func anyStep(string, string) bool { return true }

func TestRoute_SpecParity(t *testing.T) {
	reviewer := &Person{Email: "r@x", Name: "R"}

	cases := []struct {
		name  string
		task  Task
		to    string
		gate  func(from, to string) bool
		path  []string
		block string
	}{
		{
			name: "walks a draft without a reviewer straight to closed",
			task: routeTask(Task{}), to: StatusClosed, gate: anyStep,
			path: []string{StatusAwaitingStart, StatusInProgress, StatusClosed},
		},
		{
			name: "goes through review when there is a reviewer",
			task: routeTask(Task{Reviewer: reviewer}), to: StatusClosed, gate: anyStep,
			path: []string{StatusAwaitingStart, StatusInProgress, StatusAwaitingReview, StatusClosed},
		},
		{
			name: "names the reviewer when the sign-off is not the caller's",
			task: routeTask(Task{Reviewer: reviewer}), to: StatusClosed,
			gate:  func(from, to string) bool { return !(from == StatusAwaitingReview && to == StatusClosed) },
			block: BlockReviewer,
		},
		{
			name: "offers review itself to whoever may submit",
			task: routeTask(Task{Reviewer: reviewer}), to: StatusAwaitingReview,
			gate: func(from, to string) bool { return !(from == StatusAwaitingReview && to == StatusClosed) },
			path: []string{StatusAwaitingStart, StatusInProgress, StatusAwaitingReview},
		},
		{
			name: "does not point the reviewer at themselves when an earlier step is what they lack",
			task: routeTask(Task{Reviewer: reviewer}), to: StatusClosed,
			gate:  func(from, to string) bool { return from == StatusAwaitingReview && to == StatusClosed },
			block: BlockNoRights,
		},
		{
			name: "the sign-off itself is one move",
			task: routeTask(Task{Status: StatusAwaitingReview, Reviewer: reviewer}), to: StatusClosed,
			gate: func(from, to string) bool { return from == StatusAwaitingReview && to == StatusClosed },
			path: []string{StatusClosed},
		},
		{
			name: "takes the ops shortcut",
			task: routeTask(Task{Tags: []string{"ops"}}), to: StatusClosed, gate: anyStep,
			path: []string{StatusInProgress, StatusClosed},
		},
		{
			name: "blocks a draft by starting it first",
			task: routeTask(Task{}), to: StatusBlocked, gate: anyStep,
			path: []string{StatusAwaitingStart, StatusInProgress, StatusBlocked},
		},
		{
			name: "sends reviewed work back as the whole move",
			task: routeTask(Task{Status: StatusAwaitingReview, Reviewer: reviewer}), to: StatusAwaitingStart, gate: anyStep,
			path: []string{StatusAwaitingStart},
		},
		{
			name: "takes a hand-in back as the whole move",
			task: routeTask(Task{Status: StatusAwaitingReview, Reviewer: reviewer}), to: StatusInProgress, gate: anyStep,
			path: []string{StatusInProgress},
		},
		{
			name: "never starts reviewed work on the doer's behalf",
			task: routeTask(Task{Status: StatusAwaitingReview, Reviewer: reviewer}), to: StatusInProgress,
			gate:  func(from, to string) bool { return !RecallsReview(from, to) },
			block: BlockInReview,
		},
		{
			name: "never sends reviewed work back on the way somewhere else",
			task: routeTask(Task{Status: StatusAwaitingReview, Reviewer: reviewer}), to: StatusBlocked, gate: anyStep,
			block: BlockInReview,
		},
		{
			name: "reopens a closed task as the whole move",
			task: routeTask(Task{Status: StatusClosed, Reviewer: reviewer}), to: StatusAwaitingReview, gate: anyStep,
			path: []string{StatusAwaitingReview},
		},
		{
			name: "out of a closed task, anything else asks to reopen first",
			task: routeTask(Task{Status: StatusClosed, Reviewer: reviewer}), to: StatusInProgress, gate: anyStep,
			block: BlockReopen,
		},
		{
			name: "marks the current status",
			task: routeTask(Task{}), to: StatusDraft, gate: anyStep,
			block: BlockCurrent,
		},
		{
			name: "marks a move nobody may make",
			task: routeTask(Task{}), to: StatusInProgress,
			gate:  func(string, string) bool { return false },
			block: BlockNoRights,
		},
		// Beyond the client spec: archiving is the one move it leaves out.
		{
			name: "archives a closed task as the single move it is",
			task: routeTask(Task{Status: StatusClosed}), to: StatusArchived, gate: anyStep,
			path: []string{StatusArchived},
		},
		{
			name: "never routes to archived from anywhere else",
			task: routeTask(Task{Status: StatusInProgress}), to: StatusArchived, gate: anyStep,
			block: BlockNoRights,
		},
		// A denied direct move is a refusal, not a detour: on an ops task
		// draft → in_progress → awaiting_start would otherwise reach the same
		// status past the release gate.
		{
			name: "refuses a denied release instead of detouring around it",
			task: routeTask(Task{Tags: []string{"ops"}}), to: StatusAwaitingStart,
			gate:  func(from, to string) bool { return !(from == StatusDraft && to == StatusAwaitingStart) },
			block: BlockNoRights,
		},
		// A return to preparation is a chief's decision with a reason: the
		// whole move or nothing, never a way around another gate.
		{
			name: "returns work in progress to draft as the whole move",
			task: routeTask(Task{Status: StatusInProgress}), to: StatusDraft, gate: anyStep,
			path: []string{StatusDraft},
		},
		{
			name: "returns blocked work to acceptance as the whole move",
			task: routeTask(Task{Status: StatusBlocked}), to: StatusAwaitingAcceptance, gate: anyStep,
			path: []string{StatusAwaitingAcceptance},
		},
		{
			name: "never sends a draft for acceptance through a release and a return",
			task: routeTask(Task{}), to: StatusAwaitingAcceptance,
			gate:  func(from, to string) bool { return !(from == StatusDraft && to == StatusAwaitingAcceptance) },
			block: BlockNoRights,
		},
		{
			name: "never reaches draft by way of awaiting_start",
			task: routeTask(Task{Status: StatusInProgress}), to: StatusDraft,
			gate:  func(from, to string) bool { return from != StatusInProgress || to != StatusDraft },
			block: BlockNoRights,
		},
		{
			name: "never reaches acceptance by way of a return to draft",
			task: routeTask(Task{Status: StatusAwaitingStart}), to: StatusAwaitingAcceptance,
			gate:  func(from, to string) bool { return from != StatusAwaitingStart || to != StatusAwaitingAcceptance },
			block: BlockNoRights,
		},
	}

	for _, c := range cases {
		path, block := Route(c.task, c.to, c.gate)
		if !reflect.DeepEqual(path, c.path) {
			t.Errorf("%s: path = %v, want %v", c.name, path, c.path)
		}
		if block != c.block {
			t.Errorf("%s: block = %q, want %q", c.name, block, c.block)
		}
	}
}

// No route anywhere in the graph takes a return to preparation as a step: it
// appears only as the single move it is.
func TestRoute_ReturnToPrepIsNeverAStep(t *testing.T) {
	for from := range Transitions {
		for _, rev := range []*Person{nil, {Email: "qa@x"}} {
			for _, tags := range [][]string{nil, {OpsTag}} {
				task := Task{Status: from, Reviewer: rev, Tags: tags}
				for _, to := range append(append([]string{}, MenuStatuses...), StatusArchived) {
					path, _ := Route(task, to, anyStep)
					prev := from
					for i, step := range path {
						if ReturnsToPrep(prev, step) && len(path) > 1 {
							t.Errorf("%s → %s (reviewer %v, tags %v): step %d %s → %s is a return inside %v",
								from, to, rev != nil, tags, i, prev, step, path)
						}
						prev = step
					}
				}
			}
		}
	}
}

func TestReachableStatuses(t *testing.T) {
	doer := &httpx.Claims{Email: "worker@x", SystemRole: auth.SysUser, UnitID: "mkt"}
	reviewer := &httpx.Claims{Email: "qa@x", SystemRole: auth.SysUser, UnitID: "qa"}
	stranger := &httpx.Claims{Email: "other@x", SystemRole: auth.SysUser, UnitID: "fin"}
	chief := &httpx.Claims{Email: "head@x", SystemRole: auth.SysUser, Scope: []string{"mkt"}}

	task := func(status string, rev *Person) Task {
		return Task{
			Status:      status,
			CreatedBy:   "worker@x",
			Responsible: []Person{{Email: "worker@x"}},
			UnitID:      "mkt",
			Reviewer:    rev,
		}
	}
	qa := &Person{Email: "qa@x", Name: "QA"}
	withOther := func(t Task) Task {
		t.Responsible = append(t.Responsible, Person{Email: "second@x"})
		return t
	}

	cases := []struct {
		name   string
		claims *httpx.Claims
		t      Task
		want   []string
	}{
		{
			"the doer of an unreviewed draft can take it anywhere short of archived",
			doer, task(StatusDraft, nil),
			[]string{StatusAwaitingStart, StatusInProgress, StatusAwaitingReview, StatusBlocked, StatusClosed},
		},
		{
			"with a reviewer the doer may reach review but not the sign-off",
			doer, task(StatusDraft, qa),
			[]string{StatusAwaitingStart, StatusInProgress, StatusAwaitingReview, StatusBlocked},
		},
		{
			"the reviewer of work in review signs off or sends it back",
			reviewer, task(StatusAwaitingReview, qa),
			[]string{StatusAwaitingStart, StatusClosed},
		},
		{
			"a closed task offers reopening and archiving",
			doer, task(StatusClosed, nil),
			[]string{StatusAwaitingReview, StatusArchived},
		},
		{"a stranger moves nothing", stranger, task(StatusDraft, nil), []string{}},
		{
			"the doer can't hand accepted work back",
			doer, task(StatusInProgress, nil),
			[]string{StatusAwaitingStart, StatusAwaitingReview, StatusBlocked, StatusClosed},
		},
		{
			"the chief over the unit returns it to draft; with nobody else to accept, not to acceptance",
			chief, task(StatusInProgress, nil),
			[]string{StatusDraft, StatusAwaitingStart, StatusAwaitingReview, StatusBlocked, StatusClosed},
		},
		{
			"the chief returns a task with somebody else to accept to either",
			chief, withOther(task(StatusAwaitingStart, nil)),
			[]string{StatusDraft, StatusAwaitingAcceptance, StatusInProgress, StatusAwaitingReview, StatusBlocked, StatusClosed},
		},
	}
	for _, c := range cases {
		got := ReachableStatuses(c.claims, c.t)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRouteGateIsStatusOnly pins the contract Route's doc-comment states: the
// per-step gate is asked about a copy of the task with only `status` replaced,
// so it must not read anything else a status move writes. If a Can* helper ever
// starts reading UnderWay, blocked_reason or learning_note, this fails and the
// route stops being a faithful stand-in for walking the moves by hand.
func TestRouteGateIsStatusOnly(t *testing.T) {
	callers := []*httpx.Claims{
		{Email: "worker@x", SystemRole: auth.SysUser, UnitID: "mkt"},
		{Email: "qa@x", SystemRole: auth.SysUser, UnitID: "qa"},
		{Email: "chief@x", SystemRole: auth.SysUser, Scope: []string{"mkt"}},
		{Email: "root@x", SystemRole: auth.SysAdmin},
		{Email: "other@x", SystemRole: auth.SysUser, UnitID: "fin"},
	}
	base := Task{
		CreatedBy:     "worker@x",
		Responsible:   []Person{{Email: "worker@x"}},
		UnitID:        "mkt",
		Reviewer:      &Person{Email: "qa@x"},
		BlockedReason: "waiting on the printer",
		LearningNote:  "order the paper earlier",
	}
	for _, c := range callers {
		for from := range Transitions {
			// What a real move leaves behind beside the status: a blocked
			// reason, a learning note, a fresh updated_at.
			walked := base
			walked.Status = from
			walked.BlockedReason = ""
			walked.LearningNote = ""
			simulated := base
			simulated.Status = from
			for _, to := range allowedFrom(simulated) {
				if moveDenied(c, simulated, to) != moveDenied(c, walked, to) {
					t.Errorf("%s: gate on %s → %s differs between a simulated and a written status",
						c.Email, from, to)
				}
			}
		}
	}
}
