package tasks

import (
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestMoveDenied_Release(t *testing.T) {
	author := &httpx.Claims{Email: "boss@x", SystemRole: auth.SysUser, UnitID: "mkt"}
	assignee := &httpx.Claims{Email: "worker@x", SystemRole: auth.SysUser, UnitID: "mkt"}
	chief := &httpx.Claims{Email: "chief@x", SystemRole: auth.SysUser, Scope: []string{"mkt"}}

	task := func(unpacked bool) Task {
		return Task{
			Status:      StatusDraft,
			CreatedBy:   "boss@x",
			Responsible: []Person{{Email: "worker@x"}},
			UnitID:      "mkt",
			IsUnpacked:  unpacked,
		}
	}

	opsTask := func() Task {
		t := task(false)
		t.Tags = []string{OpsTag}
		return t
	}
	selfTask := func() Task {
		t := task(false)
		t.Responsible = []Person{{Email: "boss@x"}}
		return t
	}

	cases := []struct {
		name   string
		claims *httpx.Claims
		t      Task
		to     string
		denied bool
	}{
		{"assignee releases a packed task — unpack is optional", assignee, task(false), StatusAwaitingStart, false},
		{"assignee releases an unpacked task", assignee, task(true), StatusAwaitingStart, false},
		{"the author can't hand work to someone who hasn't accepted it", author, task(false), StatusAwaitingStart, true},
		{"the author sends it for acceptance", author, task(false), StatusAwaitingAcceptance, false},
		{"neither can a chief", chief, task(true), StatusAwaitingStart, true},
		{"a chief sends it for acceptance", chief, task(false), StatusAwaitingAcceptance, false},
		{"the ops shortcut doesn't skip acceptance", author, opsTask(), StatusInProgress, true},
		{"the assignee taking it themselves has nobody to wait for", assignee, task(false), StatusAwaitingAcceptance, true},
		{"the author on their own task has nobody to wait for", author, selfTask(), StatusAwaitingAcceptance, true},
		{"and releases it straight away", author, selfTask(), StatusAwaitingStart, false},
	}
	for _, c := range cases {
		if got := moveDenied(c.claims, c.t, c.to) != ""; got != c.denied {
			t.Errorf("%s: denied = %v, want %v", c.name, got, c.denied)
		}
	}
}

func TestMoveDenied_Review(t *testing.T) {
	author := &httpx.Claims{Email: "boss@x", SystemRole: auth.SysUser, UnitID: "mkt"}
	worker := &httpx.Claims{Email: "worker@x", SystemRole: auth.SysUser, UnitID: "mkt"}
	reviewer := &httpx.Claims{Email: "qa@x", SystemRole: auth.SysUser, UnitID: "qa"}
	chief := &httpx.Claims{Email: "chief@x", SystemRole: auth.SysUser, Scope: []string{"mkt"}}
	admin := &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}

	task := func(status string, rev *Person) Task {
		return Task{
			Status:      status,
			CreatedBy:   "boss@x",
			Responsible: []Person{{Email: "worker@x"}},
			Reviewer:    rev,
			UnitID:      "mkt",
		}
	}
	qa := &Person{Email: "qa@x"}

	cases := []struct {
		name   string
		claims *httpx.Claims
		t      Task
		to     string
		denied bool
	}{
		{"reviewer signs off", reviewer, task(StatusAwaitingReview, qa), StatusClosed, false},
		{"admin signs off for a departed reviewer", admin, task(StatusAwaitingReview, qa), StatusClosed, false},
		{"author cannot skip the reviewer", author, task(StatusAwaitingReview, qa), StatusClosed, true},
		{"chief cannot skip the reviewer", chief, task(StatusAwaitingReview, qa), StatusClosed, true},
		{"assignee never signs off own work", worker, task(StatusAwaitingReview, qa), StatusClosed, true},
		{"reviewer sends it back to wait for the doer", reviewer, task(StatusAwaitingReview, qa), StatusAwaitingStart, false},
		{"assignee pulls a submission back", worker, task(StatusAwaitingReview, qa), StatusAwaitingStart, false},
		{"assignee takes their hand-in back", worker, task(StatusAwaitingReview, qa), StatusInProgress, false},
		{"reviewer cannot restart the work", reviewer, task(StatusAwaitingReview, qa), StatusInProgress, true},
		{"chief cannot restart it for the doer", chief, task(StatusAwaitingReview, qa), StatusInProgress, true},
		{"nor can an admin", admin, task(StatusAwaitingReview, qa), StatusInProgress, true},
		{"nor the author", author, task(StatusAwaitingReview, qa), StatusInProgress, true},
		{"the author is not the one to send work back", author, task(StatusAwaitingReview, qa), StatusAwaitingStart, true},
		{"reviewer cannot start someone's work", reviewer, task(StatusAwaitingStart, qa), StatusInProgress, true},
		{"no reviewer: whoever manages closes a legacy review", worker, task(StatusAwaitingReview, nil), StatusClosed, false},
		{"no reviewer: an author who isn't responsible can't", author, task(StatusAwaitingReview, nil), StatusClosed, true},
		{"no reviewer: assignee closes from work", worker, task(StatusInProgress, nil), StatusClosed, false},
		{"no reviewer: assignee closes a blocked task", worker, task(StatusBlocked, nil), StatusClosed, false},
		{"assignee submits for review", worker, task(StatusInProgress, qa), StatusAwaitingReview, false},
	}
	for _, c := range cases {
		if got := moveDenied(c.claims, c.t, c.to) != ""; got != c.denied {
			t.Errorf("%s: denied = %v, want %v", c.name, got, c.denied)
		}
	}
}

func TestReleaseWithoutAcceptance_Agent(t *testing.T) {
	agent := &httpx.Claims{Email: "hermes-ops@x", SystemRole: auth.SysAgent}
	user := &httpx.Claims{Email: "boss@x", SystemRole: auth.SysUser, UnitID: "mkt"}
	mcpUser := &httpx.Claims{Email: "boss@x", SystemRole: auth.SysUser, UnitID: "mkt", TokenScope: httpx.ScopeMCP}
	otherAgent := &httpx.Claims{Email: "hermes-support@x", SystemRole: auth.SysAgent}

	draft := func(author string) Task {
		return Task{Status: StatusDraft, CreatedBy: author, Responsible: []Person{{Email: "worker@x"}}, UnitID: "mkt"}
	}

	cases := []struct {
		name   string
		claims *httpx.Claims
		t      Task
		to     string
		denied bool
		needs  bool
		moves  []string
	}{
		{"an agent releases its task on someone straight to work", agent, draft("hermes-ops@x"), StatusAwaitingStart, false, false,
			[]string{StatusAwaitingAcceptance, StatusAwaitingStart, StatusInProgress, StatusAwaitingReview, StatusBlocked, StatusClosed}},
		{"or sends it for acceptance when it asks for that", agent, draft("hermes-ops@x"), StatusAwaitingAcceptance, false, false, nil},
		{"but not a task only it is named on", agent, Task{Status: StatusDraft, CreatedBy: "hermes-ops@x", Responsible: []Person{{Email: "hermes-ops@x"}}, UnitID: "mkt"},
			StatusAwaitingAcceptance, true, false, nil},
		{"an agent can't send a task it didn't write", otherAgent, draft("hermes-ops@x"), StatusAwaitingAcceptance, true, true, nil},
		{"a person still sends it for acceptance", user, draft("boss@x"), StatusAwaitingStart, true, true,
			[]string{StatusAwaitingAcceptance}},
		{"and so does a person over MCP", mcpUser, draft("boss@x"), StatusAwaitingStart, true, true,
			[]string{StatusAwaitingAcceptance}},
		{"an agent on a task it didn't write gains nothing", otherAgent, draft("hermes-ops@x"), StatusAwaitingStart, true, true, nil},
	}
	for _, c := range cases {
		if got := moveDenied(c.claims, c.t, c.to) != ""; got != c.denied {
			t.Errorf("%s: denied = %v, want %v", c.name, got, c.denied)
		}
		if got := ReleaseNeedsAcceptance(c.claims, c.t); got != c.needs {
			t.Errorf("%s: needs acceptance = %v, want %v", c.name, got, c.needs)
		}
		if c.moves == nil {
			continue
		}
		got := ReachableStatuses(c.claims, c.t)
		if strings.Join(got, ",") != strings.Join(c.moves, ",") {
			t.Errorf("%s: moves = %v, want %v", c.name, got, c.moves)
		}
	}
}
