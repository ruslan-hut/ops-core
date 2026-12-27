package tasks

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// orgWithHeads places people and knows who heads which unit.
type orgWithHeads struct {
	units map[string]string // email → unit of their post
	heads map[string]string // email → unit they head
	known map[string]bool   // units that exist
}

func (o orgWithHeads) UnitOfEmail(email string) string       { return o.units[email] }
func (o orgWithHeads) HeadedUnitOfEmail(email string) string { return o.heads[email] }
func (o orgWithHeads) HasUnit(unitID string) bool            { return o.known[unitID] }

func handoffOrg() orgWithHeads {
	return orgWithHeads{
		units: map[string]string{"a1@x": "UA", "a2@x": "UA", "chiefb@x": "UB", "b1@x": "UB", "chiefc@x": "UROOT"},
		heads: map[string]string{"me@x": "UA", "chiefb@x": "UB", "chiefc@x": "UC"},
		known: map[string]bool{"UA": true, "UB": true, "UC": true, "UROOT": true},
	}
}

// A chief puts work on themselves, their people and other chiefs; an
// employee on themselves, a colleague from their unit, and any chief.
func TestAssignableChiefToChief(t *testing.T) {
	org := handoffOrg()
	chiefA := &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}
	emp := &httpx.Claims{Email: "a1@x", UnitID: "UA"}

	tests := []struct {
		name string
		c    *httpx.Claims
		next []Person
		want bool
	}{
		{"chief on own employee", chiefA, []Person{{Email: "a1@x"}}, true},
		{"chief on another chief", chiefA, []Person{{Email: "chiefb@x"}}, true},
		{"chief on another unit's employee", chiefA, []Person{{Email: "b1@x"}}, false},
		{"employee on a chief: a request into their unit", emp, []Person{{Email: "chiefb@x"}}, true},
		{"employee on another unit's employee", emp, []Person{{Email: "b1@x"}}, false},
		{"employee on a colleague from their unit", emp, []Person{{Email: "a2@x"}}, true},
	}
	for _, tc := range tests {
		if got := Assignable(tc.c, org, tc.next, nil); got != tc.want {
			t.Errorf("%s: Assignable = %v, want %v", tc.name, got, tc.want)
		}
	}
	// A lookup that knows nobody's head keeps the old rule.
	if Assignable(chiefA, unitsByEmail{"chiefb@x": "UB"}, []Person{{Email: "chiefb@x"}}, nil) {
		t.Error("without head data a chief must not reach another unit")
	}
}

func TestCanRouteTo(t *testing.T) {
	org := handoffOrg()
	chiefA := &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}
	emp := &httpx.Claims{Email: "a1@x", UnitID: "UA"}
	admin := &httpx.Claims{Email: "root@x", SystemRole: "admin"}

	if !CanRouteTo(chiefA, org, "UB") {
		t.Error("a chief may file a task under another department")
	}
	if CanRouteTo(chiefA, org, "UNKNOWN") || CanRouteTo(chiefA, org, "") {
		t.Error("an unknown or empty unit is not a route")
	}
	if CanRouteTo(emp, org, "UA") {
		t.Error("an employee does not route tasks, not even to their own unit")
	}
	if !CanRouteTo(admin, org, "UB") {
		t.Error("an admin routes anywhere")
	}
}

// Handing work to another department's chief takes the task to their unit.
func TestHandOffUnit(t *testing.T) {
	org := handoffOrg()
	chiefA := &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}

	if got := handOffUnit(chiefA, org, []Person{{Email: "chiefb@x"}}, []Person{{Email: "a1@x"}}); got != "UB" {
		t.Errorf("hand-off to chief B = %q, want UB", got)
	}
	// The unit they head, not the one their post sits in.
	if got := handOffUnit(chiefA, org, []Person{{Email: "chiefc@x"}}, nil); got != "UC" {
		t.Errorf("hand-off to chief C = %q, want UC", got)
	}
	if got := handOffUnit(chiefA, org, []Person{{Email: "a1@x"}}, nil); got != "" {
		t.Errorf("own employee is no hand-off, got %q", got)
	}
	if got := handOffUnit(chiefA, org, []Person{{Email: "chiefb@x"}}, []Person{{Email: "chiefb@x"}}); got != "" {
		t.Errorf("an existing assignee is no hand-off, got %q", got)
	}
	if got := handOffUnit(&httpx.Claims{Email: "a1@x", UnitID: "UA"}, org, []Person{{Email: "chiefb@x"}}, nil); got != "" {
		t.Errorf("reassigning across units stays a chief's move, got %q", got)
	}
}

// A new task from someone who runs nothing, naming another unit's chief, is a
// request into that unit; chiefs and admins keep the ordinary routing.
func TestRequestUnit(t *testing.T) {
	org := handoffOrg()
	emp := &httpx.Claims{Email: "a1@x", UnitID: "UA"}
	if got := requestUnit(emp, org, []Person{{Email: "a1@x"}, {Email: "chiefb@x"}}); got != "UB" {
		t.Errorf("employee's request = %q, want UB", got)
	}
	if got := requestUnit(emp, org, []Person{{Email: "a2@x"}}); got != "" {
		t.Errorf("a colleague is no request, got %q", got)
	}
	chiefA := &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}
	if got := requestUnit(chiefA, org, []Person{{Email: "me@x"}, {Email: "chiefb@x"}}); got != "" {
		t.Errorf("a chief's joint task is not a request, got %q", got)
	}
	if got := requestUnit(nil, org, []Person{{Email: "chiefb@x"}}); got != "" {
		t.Errorf("no caller, got %q", got)
	}
}

// A routine is a standing order: only a chief may point one at another
// unit's chief; colleagues are fine for anyone.
func TestAssignableRoutine(t *testing.T) {
	org := handoffOrg()
	emp := &httpx.Claims{Email: "a1@x", UnitID: "UA"}
	if AssignableRoutine(emp, org, []Person{{Email: "chiefb@x"}}, nil) {
		t.Error("an employee may not schedule work onto another unit's chief")
	}
	if !AssignableRoutine(emp, org, []Person{{Email: "a2@x"}}, nil) {
		t.Error("an employee may schedule work for a colleague")
	}
	if !AssignableRoutine(&httpx.Claims{Email: "me@x", Scope: []string{"UA"}}, org, []Person{{Email: "chiefb@x"}}, nil) {
		t.Error("a chief may schedule work onto another chief")
	}
}

func TestUnitForNewTask(t *testing.T) {
	h := &Handler{org: fakeOrgTree{orgWithHeads: handoffOrg()}}
	me := &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}

	if got := h.unitForNewTask(me, createReq{UnitID: " UB ", Responsible: []Person{{Email: "a1@x"}}}); got != "UB" {
		t.Errorf("chosen unit = %q, want UB", got)
	}
	if got := h.unitForNewTask(me, createReq{Responsible: []Person{{Email: "chiefc@x"}}}); got != "UC" {
		t.Errorf("task on chief C = %q, want the unit they head UC", got)
	}
	if got := h.unitForNewTask(me, createReq{Responsible: []Person{{Email: "b1@x"}}}); got != "UB" {
		t.Errorf("task on an employee = %q, want their unit UB", got)
	}
	if got := h.unitForNewTask(me, createReq{Responsible: []Person{{Email: "me@x"}, {Email: "chiefb@x"}}}); got != "UA" {
		t.Errorf("chief's joint task with chief B = %q, want the unit they head UA", got)
	}
	emp := &httpx.Claims{Email: "a1@x", UnitID: "UA"}
	if got := h.unitForNewTask(emp, createReq{Responsible: []Person{{Email: "a1@x"}, {Email: "chiefb@x"}}}); got != "UB" {
		t.Errorf("employee keeping themselves and adding chief B = %q, want the request in UB", got)
	}
	if got := h.unitForNewTask(emp, createReq{Responsible: []Person{{Email: "a1@x"}, {Email: "a2@x"}}}); got != "UA" {
		t.Errorf("employee with a colleague = %q, want their own unit UA", got)
	}
}

// fakeOrgTree is orgWithHeads as the handler's OrgTree.
type fakeOrgTree struct{ orgWithHeads }

func (fakeOrgTree) Roots() []string                 { return nil }
func (fakeOrgTree) Populated() bool                 { return true }
func (fakeOrgTree) ChiefEmailForUnit(string) string { return "" }

// Admins, chiefs and the project's own people file tasks under a project.
func TestCanAddToProject(t *testing.T) {
	ref := ProjectRef{UnitID: "UB", Responsible: []Person{{Email: "lead@x"}},
		Zone: auth.ProjectZone{CreatedBy: "author@x", Responsible: []string{"lead@x"}}}
	cases := []struct {
		name string
		c    *httpx.Claims
		want bool
	}{
		{"admin", &httpx.Claims{Email: "root@x", SystemRole: "admin"}, true},
		{"any chief", &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}, true},
		{"project lead", &httpx.Claims{Email: "LEAD@x"}, true},
		{"its author, not leading it", &httpx.Claims{Email: "author@x"}, true},
		{"employee", &httpx.Claims{Email: "a1@x"}, false},
		{"nobody", nil, false},
	}
	for _, tc := range cases {
		if got := CanAddToProject(tc.c, ref); got != tc.want {
			t.Errorf("%s: CanAddToProject = %v, want %v", tc.name, got, tc.want)
		}
	}
	ref.Zone = auth.ProjectZone{CreatedBy: "author@x", Participants: []string{"member@x", "cfo@x"}, Restricted: true}
	for _, tc := range []struct {
		name string
		c    *httpx.Claims
		want bool
	}{
		{"its author", &httpx.Claims{Email: "author@x"}, true},
		{"a chief outside the closed project's circle", &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}, false},
		{"a chief in its circle", &httpx.Claims{Email: "cfo@x", Scope: []string{"UF"}}, true},
		{"a participant who runs nothing", &httpx.Claims{Email: "member@x"}, true},
		{"someone outside a closed project", &httpx.Claims{Email: "a1@x"}, false},
	} {
		if got := CanAddToProject(tc.c, ref); got != tc.want {
			t.Errorf("%s: CanAddToProject = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDefaultUnit(t *testing.T) {
	org := handoffOrg()
	if got := DefaultUnit(org, "a1@x", []Person{{Email: "chiefc@x"}}); got != "UC" {
		t.Errorf("chief's headed unit = %q, want UC", got)
	}
	if got := DefaultUnit(org, "a1@x", []Person{{Email: "ghost@x"}, {Email: "b1@x"}}); got != "UB" {
		t.Errorf("first placed person = %q, want UB", got)
	}
	if got := DefaultUnit(org, "a1@x", nil); got != "UA" {
		t.Errorf("author's unit = %q, want UA", got)
	}
	if got := DefaultUnit(nil, "a1@x", nil); got != "" {
		t.Errorf("no org = %q, want empty", got)
	}
}
