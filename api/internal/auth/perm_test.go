package auth

import (
	"slices"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Fixtures for the org-tree model.
//
// Note the shape these mimic: 1C's departments are **flat siblings**, each
// containing positions, one of which is the chief post. There is no single root
// unit, which is why company-wide scope has to be granted (User.ExtraUnits)
// rather than derived — see TestSeesEverythingRequiresAllRoots.
//
//	it     (department) ── it-chief (chief post, held by cto)
//	                    └─ it-dev
//	sales  (department)

func adminClaims() *httpx.Claims {
	return &httpx.Claims{Email: "admin@x", SystemRole: SysAdmin}
}

// chiefClaims heads the given units (scope is the flattened subtree).
func chiefClaims(email string, scope ...string) *httpx.Claims {
	return &httpx.Claims{Email: email, SystemRole: SysUser, Scope: scope}
}

// staffClaims is a plain employee sitting in a unit: no scope, no authority.
func staffClaims(email, unit string) *httpx.Claims {
	return &httpx.Claims{Email: email, SystemRole: SysUser, UnitID: unit}
}

// unplaced is someone 1C hasn't put anywhere — no unit, no scope. The
// fail-closed case that matters most.
func unplaced(email string) *httpx.Claims {
	return &httpx.Claims{Email: email, SystemRole: SysUser}
}

func TestIsSystemAdmin(t *testing.T) {
	if IsSystemAdmin(nil) {
		t.Fatal("nil claims must not be admin")
	}
	if !IsSystemAdmin(adminClaims()) {
		t.Fatal("admin claims should report admin")
	}
	if IsSystemAdmin(chiefClaims("c@x", "it")) {
		t.Fatal("heading a unit does not make you a platform admin")
	}
}

func TestIsChief(t *testing.T) {
	if IsChief(nil) {
		t.Fatal("nil claims is not a chief")
	}
	if IsChief(staffClaims("e@x", "it-dev")) {
		t.Fatal("sitting in a unit does not make you a chief")
	}
	if !IsChief(chiefClaims("cto@x", "it", "it-dev")) {
		t.Fatal("heading a unit makes you a chief")
	}
}

func TestInScopeAndInDepartment(t *testing.T) {
	cto := chiefClaims("cto@x", "it", "it-dev")
	dev := staffClaims("dev@x", "it-dev")

	if !InScope(cto, "it-dev") {
		t.Fatal("a chief's scope includes units beneath the one they head")
	}
	if InScope(cto, "sales") {
		t.Fatal("scope must not leak into a sibling branch")
	}
	if InScope(cto, "") {
		t.Fatal("an empty unit must never be in scope — unrouted work stays unreachable")
	}
	if InScope(dev, "it-dev") {
		t.Fatal("an employee has no scope even over their own unit")
	}

	if !InDepartment(dev, "it-dev") {
		t.Fatal("employee's own unit is in their department even without the claim")
	}
	if InDepartment(dev, "sales") {
		t.Fatal("employee is not in another unit")
	}
	if InDepartment(dev, "") || InDepartment(unplaced("x@x"), "it-dev") {
		t.Fatal("empty on either side must not match")
	}
}

// deptClaims is an employee in a підрозділ of a department: the department
// claim carries every unit of it.
func deptClaims(email, unit string, dept ...string) *httpx.Claims {
	return &httpx.Claims{Email: email, SystemRole: SysUser, UnitID: unit, Dept: dept}
}

// The department is the top-level group, not the підрозділ: a colleague in a
// sibling підрозділ reads and discusses the work, and manages none of it.
func TestDepartmentReadsAcrossSubdivisions(t *testing.T) {
	marketing := []string{"mkt", "mkt-smm", "mkt-pr"}
	smm := deptClaims("smm@x", "mkt-smm", marketing...)
	prTask := TaskZone{CreatedBy: "pr@x", Responsible: []string{"pr@x"}, UnitID: "mkt-pr"}
	deptTask := TaskZone{CreatedBy: "cmo@x", Responsible: []string{"cmo@x"}, UnitID: "mkt"}

	for name, z := range map[string]TaskZone{"sibling subdivision": prTask, "department level": deptTask} {
		if !CanViewTask(smm, z) || !InTaskAudience(smm, z) || !CanCommentTask(smm, z) {
			t.Errorf("%s: a department member reads and discusses the department's work", name)
		}
		if CanManageTask(smm, z) {
			t.Errorf("%s: reading the department's work gives no authority over it", name)
		}
	}
	if CanViewTask(smm, TaskZone{CreatedBy: "s@x", Responsible: []string{"s@x"}, UnitID: "sales"}) {
		t.Fatal("another department's work stays out of reach")
	}
	closed := prTask
	closed.Restricted = true
	if CanViewTask(smm, closed) {
		t.Fatal("a task closed on its own is not the department's to read")
	}
	if !CanViewPerson(smm, PersonZone{Email: "pr@x", UnitID: "mkt-pr"}) {
		t.Fatal("colleagues across the department see each other")
	}
}

// A team lead manages the work of their підрозділ and everything beneath it —
// not the rest of the department, and nothing that hangs off headship.
func TestTeamLeadManagesSubdivision(t *testing.T) {
	marketing := []string{"mkt", "mkt-smm", "mkt-smm-video", "mkt-pr"}
	lead := &httpx.Claims{Email: "lead@x", SystemRole: SysUser, UnitID: "mkt-smm",
		Dept: marketing, Lead: []string{"mkt-smm", "mkt-smm-video"}}

	own := TaskZone{CreatedBy: "smm@x", Responsible: []string{"smm@x"}, Reviewer: "cmo@x", UnitID: "mkt-smm"}
	below := TaskZone{CreatedBy: "v@x", Responsible: []string{"v@x"}, UnitID: "mkt-smm-video"}
	sibling := TaskZone{CreatedBy: "pr@x", Responsible: []string{"pr@x"}, UnitID: "mkt-pr"}

	if !IsTeamLead(lead) || IsChief(lead) {
		t.Fatal("a team lead is not a chief")
	}
	if !CanManageTask(lead, own) || !CanManageTask(lead, below) {
		t.Fatal("a team lead manages their підрозділ and what is beneath it")
	}
	if !CanChangeReviewer(lead, own) {
		t.Fatal("a team lead has the chief's say over the sign-off in their підрозділ")
	}
	if CanManageTask(lead, sibling) {
		t.Fatal("a sibling підрозділ is not the team lead's to manage")
	}
	if !CanViewTask(lead, sibling) {
		t.Fatal("…but it is their department's, so they read it")
	}
	closed := own
	closed.Restricted = true
	if CanManageTask(lead, closed) || CanViewTask(lead, closed) {
		t.Fatal("a closed task shuts the team lead out like a chief")
	}
	if CanAssignTask(lead, "mkt-smm") || InScope(lead, "mkt-smm") {
		t.Fatal("a team lead holds no headship")
	}
	if !InTeam(lead, "mkt-pr") || InTeam(lead, "sales") {
		t.Fatal("a team lead's team is their whole department")
	}
	if !CanEditProject(lead, ProjectZone{UnitID: "mkt-smm"}) || CanEditProject(lead, ProjectZone{UnitID: "mkt-pr"}) {
		t.Fatal("a team lead edits the projects of their підрозділ only")
	}
}

// "My team" is a підрозділ, whoever is asking: the unit you work in, plus any
// you head or lead. The department around it is what the "All" lens shows.
func TestInMyUnitIsTheSubdivision(t *testing.T) {
	marketing := []string{"mkt", "mkt-smm", "mkt-brand", "mkt-pr"}
	designer := deptClaims("designer@x", "mkt-brand", marketing...)
	lead := &httpx.Claims{Email: "lead@x", SystemRole: SysUser, UnitID: "mkt-brand",
		Dept: marketing, Lead: []string{"mkt-brand"}}
	cmo := &httpx.Claims{Email: "cmo@x", SystemRole: SysUser, UnitID: "mkt",
		Dept: marketing, Scope: marketing}

	if !InMyUnit(designer, "mkt-brand") {
		t.Fatal("an employee's own підрозділ is their team")
	}
	for _, u := range []string{"mkt", "mkt-pr", "mkt-smm"} {
		if InMyUnit(designer, u) {
			t.Fatalf("%s is the department, not the employee's team", u)
		}
		if !InDepartment(designer, u) {
			t.Fatalf("%s is still theirs to read", u)
		}
	}
	if !InMyUnit(lead, "mkt-brand") || InMyUnit(lead, "mkt-pr") {
		t.Fatal("a team lead's team is the unit they lead, not the department")
	}
	if !InTeam(lead, "mkt-pr") {
		t.Fatal("…while their read reach stays department-wide")
	}
	if !InMyUnit(cmo, "mkt-pr") || !InMyUnit(cmo, "mkt") {
		t.Fatal("a chief's team is everything they head")
	}
	if InMyUnit(designer, "") || InMyUnit(nil, "mkt-brand") {
		t.Fatal("no unit, no team")
	}
}

// The responsible hold the rights on a task; authorship gives reading and comments.
func TestResponsibleManagesAuthorReads(t *testing.T) {
	zone := TaskZone{CreatedBy: "boss@x", Responsible: []string{"dev@x"}, UnitID: "it-dev"}

	author := unplaced("boss@x")
	resp := staffClaims("dev@x", "it-dev")
	other := staffClaims("z@x", "sales")

	if !CanManageTask(resp, zone) || !CanProgressTask(resp, zone) || !CanDeleteTask(resp, zone) {
		t.Fatal("the responsible hold every right on the task")
	}
	if CanManageTask(author, zone) || CanProgressTask(author, zone) || CanDeleteTask(author, zone) {
		t.Fatal("an author who isn't responsible doesn't manage")
	}
	if !CanViewTask(author, zone) || !CanCommentTask(author, zone) {
		t.Fatal("the author reads and comments")
	}
	if CanProgressTask(other, zone) || CanManageTask(other, zone) {
		t.Fatal("someone in another department must not act on it")
	}
}

// A draft belongs to whoever is writing it, however junior: they finish it and
// release it. Once it is released the ordinary rule takes over.
func TestAuthorHoldsTheirDraft(t *testing.T) {
	draft := TaskZone{CreatedBy: "boss@x", Responsible: []string{"dev@x"}, UnitID: "it-dev", Draft: true}
	author := unplaced("boss@x")

	if !CanManageTask(author, draft) || !CanReleaseTask(author, draft) || !CanProgressTask(author, draft) {
		t.Fatal("the author writes and releases their own draft")
	}
	released := draft
	released.Draft = false
	if CanManageTask(author, released) || CanReleaseTask(author, released) {
		t.Fatal("once released the task is the responsible's")
	}
	if CanManageTask(unplaced("z@x"), draft) {
		t.Fatal("somebody else's draft is not theirs to touch")
	}
	// A closed project shuts an author out of their own draft: they left its
	// circle, and the task's contents were the circle's.
	outside := draft
	outside.ProjectRestricted, outside.ProjectPeople = true, []string{"dev@x"}
	if CanManageTask(author, outside) {
		t.Fatal("a closed project comes first")
	}
}

// Handing work off: the author named a colleague, who took them off the task.
func TestAuthorRemovedFromResponsible(t *testing.T) {
	before := TaskZone{CreatedBy: "me@x", Responsible: []string{"me@x", "dev@x"}, UnitID: "it"}
	after := before
	after.Responsible = []string{"dev@x"}
	me := unplaced("me@x")
	if !CanManageTask(me, before) {
		t.Fatal("while responsible, the author manages")
	}
	if CanManageTask(me, after) || !CanCommentTask(me, after) {
		t.Fatal("taken off it, they comment and no more")
	}
	after.Restricted = true
	if !CanViewTask(me, after) || CanManageTask(me, after) {
		t.Fatal("on a closed task too")
	}
}

func TestNobodyResponsibleFallsToAuthor(t *testing.T) {
	zone := TaskZone{CreatedBy: "boss@x", UnitID: "it"}
	if !CanManageTask(unplaced("boss@x"), zone) {
		t.Fatal("an imported task nobody does stays with its author")
	}
}

func TestChiefHasTheRightsOfTheResponsible(t *testing.T) {
	zone := TaskZone{CreatedBy: "boss@x", Responsible: []string{"dev@x"}, UnitID: "it-dev"}
	chief := chiefClaims("cto@x", "it-dev")
	if !CanManageTask(chief, zone) || !CanDeleteTask(chief, zone) {
		t.Fatal("the chief over the unit manages")
	}
	if CanManageTask(chiefClaims("cfo@x", "finance"), zone) {
		t.Fatal("a chief of another unit doesn't")
	}
	zone.Restricted = true
	if CanManageTask(chief, zone) {
		t.Fatal("not on a closed task")
	}
}

func TestProjectLeadsHaveTheRightsOfTheResponsible(t *testing.T) {
	zone := TaskZone{
		CreatedBy: "boss@x", Responsible: []string{"dev@x"}, UnitID: "it",
		ProjectPeople: []string{"boss@x", "lead@x", "member@x"}, ProjectLeads: []string{"lead@x"},
	}
	lead, member := unplaced("LEAD@x"), unplaced("member@x")
	if !CanViewTask(lead, zone) || !CanCommentTask(lead, zone) || !CanManageTask(lead, zone) || !CanDeleteTask(lead, zone) {
		t.Fatal("a project's lead manages its tasks")
	}
	if CanManageTask(member, zone) || CanCommentTask(member, zone) || !CanViewTask(member, zone) {
		t.Fatal("anyone else in its circle only reads")
	}
	closedProject := zone
	closedProject.ProjectRestricted = true
	if !CanManageTask(lead, closedProject) {
		t.Fatal("in a closed project too")
	}
	closedTask := zone
	closedTask.Restricted = true
	if CanViewTask(lead, closedTask) || CanManageTask(lead, closedTask) {
		t.Fatal("a task closed on its own stays hidden from them")
	}
}

// One rule of subordination: whoever holds a job holds its parts. The same
// shape as a project's leads over its tasks, with one difference — a part's
// restriction is its job's own, so it doesn't shut the job's holder out.
func TestWhoeverHoldsTheJobHoldsItsParts(t *testing.T) {
	part := TaskZone{
		CreatedBy: "coord@x", Responsible: []string{"dev@x"}, UnitID: "it",
		ParentLeads: []string{"coord@x", "second@x"},
	}
	coord, second, stranger := unplaced("COORD@x"), unplaced("second@x"), unplaced("nobody@x")
	for _, c := range []*httpx.Claims{coord, second} {
		if !CanViewTask(c, part) || !CanCommentTask(c, part) || !CanManageTask(c, part) || !CanDeleteTask(c, part) {
			t.Fatalf("%s holds the job, so they plan its part", c.Email)
		}
	}
	if CanViewTask(stranger, part) || CanManageTask(stranger, part) {
		t.Fatal("holding no job gives nothing")
	}
	restricted := part
	restricted.Restricted = true
	if !CanViewTask(coord, restricted) || !CanManageTask(coord, restricted) {
		t.Fatal("a restricted part is restricted because its job is")
	}
	closedProject := part
	closedProject.ProjectRestricted = true
	if CanViewTask(coord, closedProject) || CanManageTask(coord, closedProject) {
		t.Fatal("a closed project shuts out whoever is outside its circle, job or no job")
	}
	inCircle := closedProject
	inCircle.ProjectPeople = []string{"coord@x"}
	if !CanManageTask(coord, inCircle) {
		t.Fatal("inside the circle it holds again")
	}
}

func TestCanChangeReviewer(t *testing.T) {
	zone := TaskZone{CreatedBy: "boss@x", Responsible: []string{"dev@x"}, Reviewer: "qa@x", UnitID: "it"}
	none := zone
	none.Reviewer = ""
	closed := zone
	closed.Restricted = true
	dev, qa, chief := unplaced("dev@x"), unplaced("qa@x"), chiefClaims("cto@x", "it")
	for _, tc := range []struct {
		name string
		c    *httpx.Claims
		t    TaskZone
		want bool
	}{
		{"the responsible, with a reviewer", dev, zone, false},
		{"the responsible, with none", dev, none, true},
		{"the reviewer", qa, zone, true},
		{"the chief over the unit", chief, zone, true},
		{"that chief, on a closed task", chief, closed, false},
		{"an admin", adminClaims(), zone, true},
		{"the author", unplaced("boss@x"), zone, true},
		{"the author, closed task", unplaced("boss@x"), finished(zone), false},
		{"a watcher", unplaced("w@x"), watched(zone), false},
		{"nobody", nil, none, false},
	} {
		if got := CanChangeReviewer(tc.c, tc.t); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
	lead := zone
	lead.ProjectLeads = []string{"lead@x"}
	if !CanChangeReviewer(unplaced("lead@x"), lead) {
		t.Error("a project's lead edits the task, the reviewer included")
	}
	doerChief := zone
	doerChief.ResponsibleUnits = []string{"design"}
	cd := chiefClaims("cd@x", "design")
	if CanChangeReviewer(cd, doerChief) || CanEditTask(cd, doerChief) || CanManageTask(cd, doerChief) {
		t.Error("the chief over the doer's unit acts only on a task they can read")
	}
	cd.Dept = []string{"it", "design"}
	if !CanChangeReviewer(cd, doerChief) || !CanManageTask(cd, doerChief) {
		t.Error("the chief over the doer's unit, reading the task, changes the reviewer")
	}
}

func finished(z TaskZone) TaskZone { z.Finished = true; return z }
func watched(z TaskZone) TaskZone  { z.Participants = []string{"w@x"}; return z }

func TestOwnerEmailIsAnAssignmentNotAuthorship(t *testing.T) {
	c := unplaced("owner@x")
	zone := TaskZone{CreatedBy: "x@x", OwnerEmail: "owner@x"}

	if CanManageTask(c, zone) {
		t.Fatal("owner_email alone must NOT grant manage")
	}
	if !CanProgressTask(c, zone) || !CanViewTask(c, zone) {
		t.Fatal("owner_email must grant progress and view")
	}
}

func TestCanViewTask_DepartmentVisibility(t *testing.T) {
	devTask := TaskZone{CreatedBy: "dev@x", Responsible: []string{"dev@x"}, UnitID: "it-dev"}

	tests := []struct {
		name   string
		caller *httpx.Claims
		want   bool
	}{
		{"assignee sees their own work", staffClaims("dev@x", "it-dev"), true},
		{"colleague in the same department sees it", staffClaims("peer@x", "it-dev"), true},
		{"someone in a sibling department does not", staffClaims("sales@x", "sales"), false},
		{"the chief of the department sees it", chiefClaims("cto@x", "it", "it-dev"), true},
		{"the chief two levels up sees it", chiefClaims("ceo@x", "root", "it", "it-dev", "sales"), true},
		{"an admin sees it", adminClaims(), true},
		{"someone with no unit at all does not", unplaced("nomad@x"), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanViewTask(tc.caller, devTask); got != tc.want {
				t.Fatalf("CanViewTask = %v, want %v", got, tc.want)
			}
		})
	}

	// Same-department visibility is read-only — that's the whole point.
	peer := staffClaims("peer@x", "it-dev")
	if CanManageTask(peer, devTask) || CanProgressTask(peer, devTask) {
		t.Fatal("same-department visibility must not carry authority")
	}
	if !CanManageTask(chiefClaims("cto@x", "it", "it-dev"), devTask) {
		t.Fatal("a chief over the unit must manage")
	}
}

func TestCanViewTask_UnroutedFailsClosed(t *testing.T) {
	orphan := TaskZone{CreatedBy: "c@x"}

	if !CanViewTask(adminClaims(), orphan) || !CanViewTask(unplaced("c@x"), orphan) {
		t.Fatal("admin and creator must always see")
	}
	if CanViewTask(staffClaims("someone@x", "it-dev"), orphan) {
		t.Fatal("an unrouted task must not be visible company-wide")
	}
	if CanViewTask(chiefClaims("cto@x", "it", "it-dev"), orphan) {
		t.Fatal("an unrouted task must not be reachable by an arbitrary chief")
	}
}

func TestCanViewTask_ParticipantsAndWatchers(t *testing.T) {
	zone := TaskZone{
		CreatedBy:    "c@x",
		UnitID:       "it-dev",
		Participants: []string{"p@x"},
		Watchers:     []string{"w@x"},
	}
	for _, email := range []string{"p@x", "w@x"} {
		c := staffClaims(email, "sales") // deliberately another department
		if !CanViewTask(c, zone) {
			t.Fatalf("%s is attached to the task and must see it", email)
		}
		if CanManageTask(c, zone) || CanProgressTask(c, zone) {
			t.Fatalf("%s has visibility but no authority", email)
		}
	}
}

func TestCanViewTask_VisibilityLevels(t *testing.T) {
	base := TaskZone{CreatedBy: "c@x", Responsible: []string{"r@x"}, UnitID: "it-dev"}
	with := func(v string, restricted bool) TaskZone {
		z := base
		z.Visibility, z.Restricted = v, restricted
		return z
	}
	stranger := staffClaims("sales@x", "sales")
	otherChief := chiefClaims("cfo@x", "finance")

	tests := []struct {
		name   string
		caller *httpx.Claims
		zone   TaskZone
		want   bool
	}{
		{"default: another department does not see", stranger, with("", false), false},
		{"default: an outside chief does not see", otherChief, with("", false), false},
		{"chiefs: any chief sees", otherChief, with(VisibilityChiefs, false), true},
		{"chiefs: a non-chief elsewhere does not", stranger, with(VisibilityChiefs, false), false},
		{"all: anyone sees", stranger, with(VisibilityAll, false), true},
		{"all: someone with no unit sees", unplaced("nomad@x"), with(VisibilityAll, false), true},
		{"restricted beats all", stranger, with(VisibilityAll, true), false},
		{"restricted beats chiefs", otherChief, with(VisibilityChiefs, true), false},
		{"restricted: the assignee still sees", staffClaims("r@x", "it-dev"), with(VisibilityAll, true), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanViewTask(tc.caller, tc.zone); got != tc.want {
				t.Fatalf("CanViewTask = %v, want %v", got, tc.want)
			}
		})
	}

	// Widened visibility reads only: no audience, no authority.
	open := with(VisibilityAll, false)
	if InTaskAudience(stranger, open) {
		t.Fatal("a reader by visibility level must not join the audience")
	}
	if CanManageTask(otherChief, with(VisibilityChiefs, false)) || CanProgressTask(stranger, open) {
		t.Fatal("visibility level must not carry authority")
	}
}

func TestEffectiveVisibility(t *testing.T) {
	tests := []struct {
		name         string
		own, project string
		linked       bool
		want         string
	}{
		{"no project: its own level", VisibilityAll, "", false, VisibilityAll},
		{"inherits the project's level", "", VisibilityAll, true, VisibilityAll},
		{"may narrow it", VisibilityChiefs, VisibilityAll, true, VisibilityChiefs},
		{"may not exceed it", VisibilityAll, VisibilityChiefs, true, VisibilityChiefs},
		{"may not open what the project leaves to the department", VisibilityAll, "", true, ""},
		{"equal", VisibilityChiefs, VisibilityChiefs, true, VisibilityChiefs},
	}
	for _, tc := range tests {
		if got := EffectiveVisibility(tc.own, tc.project, tc.linked); got != tc.want {
			t.Errorf("%s: EffectiveVisibility(%q, %q, %v) = %q, want %q", tc.name, tc.own, tc.project, tc.linked, got, tc.want)
		}
	}
}

// A closed project shuts out everyone beyond its circle, named on the task or
// not, and the unit gives nothing.
func TestClosedProjectCapsItsTasks(t *testing.T) {
	zone := TaskZone{
		CreatedBy:         "author@x",
		Responsible:       []string{"doer@x"},
		Reviewer:          "qa@x",
		UnitID:            "it",
		Visibility:        VisibilityAll,
		ProjectRestricted: true,
		ProjectPeople:     []string{"doer@x", "member@x", "qa@x"},
	}
	admin := &httpx.Claims{Email: "root@x", SystemRole: SysAdmin}
	doer := staffClaims("doer@x", "it")
	member := staffClaims("member@x", "sales")
	author := staffClaims("author@x", "it")
	colleague := staffClaims("mate@x", "it")
	chief := chiefClaims("cto@x", "it")

	for _, tc := range []struct {
		name                         string
		c                            *httpx.Claims
		view, discuss, manage, moves bool
	}{
		{"admin", admin, true, true, true, true},
		{"doer in the circle", doer, true, true, true, true},
		{"circle member: reads only", member, true, false, false, false},
		{"author outside the circle", author, false, false, false, false},
		{"colleague", colleague, false, false, false, false},
		{"chief over the unit", chief, false, false, false, false},
	} {
		if got := CanViewTask(tc.c, zone); got != tc.view {
			t.Errorf("%s: CanViewTask = %v", tc.name, got)
		}
		if got := InTaskAudience(tc.c, zone); got != tc.discuss {
			t.Errorf("%s: InTaskAudience = %v", tc.name, got)
		}
		if got := CanManageTask(tc.c, zone); got != tc.manage {
			t.Errorf("%s: CanManageTask = %v", tc.name, got)
		}
		if got := CanProgressTask(tc.c, zone); got != tc.moves {
			t.Errorf("%s: CanProgressTask = %v", tc.name, got)
		}
	}
	if !CanFinalCloseTask(staffClaims("qa@x", "it"), zone) {
		t.Error("a reviewer in the circle signs off")
	}
	outsideReviewer := zone
	outsideReviewer.ProjectPeople = []string{"doer@x"}
	if CanFinalCloseTask(staffClaims("qa@x", "it"), outsideReviewer) {
		t.Error("a reviewer outside the circle has no sign-off")
	}
	if got := TaskRoleFor(author, TaskAudience{TaskZone: zone}); got != RoleBystander {
		t.Errorf("an author outside the circle is a bystander, got %s", got)
	}
}

// The circle reads every task of its project, except one closed on its own.
func TestProjectCircleReads(t *testing.T) {
	open := TaskZone{CreatedBy: "author@x", UnitID: "it", ProjectPeople: []string{"member@x"}}
	member := staffClaims("member@x", "sales")
	if !CanViewTask(member, open) {
		t.Fatal("the circle of an open project reads its tasks in another unit")
	}
	if InTaskAudience(member, open) || CanManageTask(member, open) {
		t.Fatal("reading through the circle carries no discussion and no authority")
	}
	if !CanViewTask(staffClaims("mate@x", "it"), open) {
		t.Fatal("an open project leaves the task's own unit its access")
	}
	own := open
	own.Restricted = true
	if CanViewTask(member, own) {
		t.Fatal("a task closed on its own stays with its people")
	}
	both := own
	both.ProjectRestricted = true
	both.Responsible = []string{"member@x"}
	if !CanViewTask(member, both) {
		t.Fatal("named on the task and in the circle: reads")
	}
	both.Participants = []string{"out@x"}
	if CanViewTask(staffClaims("out@x", "it"), both) {
		t.Fatal("named on the task, outside the circle: no")
	}
}

func TestProjectLeads(t *testing.T) {
	if got := (ProjectZone{CreatedBy: "a@x", Responsible: []string{" B@x "}}).Leads(); !slices.Equal(got, []string{"b@x"}) {
		t.Fatalf("Leads = %v", got)
	}
	if got := (ProjectZone{CreatedBy: "A@x"}).Leads(); !slices.Equal(got, []string{"a@x"}) {
		t.Fatalf("a project nobody leads falls to its author: %v", got)
	}
	if got := (ProjectZone{CreatedBy: "system"}).Leads(); len(got) != 0 {
		t.Fatalf("an imported project's author is nobody: %v", got)
	}
}

func TestProjectZone(t *testing.T) {
	zone := ProjectZone{
		CreatedBy:    "Author@X",
		Responsible:  []string{"lead@x", "author@x"},
		Participants: []string{"member@x"},
		UnitID:       "it",
	}
	if got := zone.Circle(); !slices.Equal(got, []string{"author@x", "lead@x", "member@x"}) {
		t.Fatalf("Circle = %v", got)
	}
	if got := (ProjectZone{CreatedBy: "system"}).Circle(); len(got) != 0 {
		t.Fatalf("an imported project's author is nobody: %v", got)
	}
	closed := zone
	closed.Restricted = true
	admin := &httpx.Claims{Email: "root@x", SystemRole: SysAdmin}
	chief := chiefClaims("cto@x", "it")
	mate := staffClaims("mate@x", "it")
	member := staffClaims("member@x", "sales")
	lead := staffClaims("lead@x", "it")
	author := staffClaims("author@x", "it")

	if !CanViewProject(mate, zone) || !CanEditProject(chief, zone) {
		t.Fatal("an open project is read by all and edited by its unit's chief")
	}
	for _, c := range []*httpx.Claims{admin, author, lead, member} {
		if !CanViewProject(c, closed) {
			t.Errorf("%s must read the closed project", c.Email)
		}
	}
	for _, c := range []*httpx.Claims{chief, mate, nil} {
		if CanViewProject(c, closed) {
			t.Errorf("%v must not read the closed project", c)
		}
	}
	authorOnly := closed
	authorOnly.Responsible = []string{"lead@x"}
	if CanEditProject(chief, closed) || CanEditProject(member, closed) || CanEditProject(author, authorOnly) {
		t.Fatal("a closed project is edited by its responsible and admins")
	}
	if !CanEditProject(lead, closed) || !CanEditProject(admin, closed) {
		t.Fatal("its responsible and admins keep it")
	}
	if CanLeadProject(chief, zone) || CanLeadProject(author, authorOnly) || !CanLeadProject(lead, closed) {
		t.Fatal("who sees a project is its responsible's or an admin's call")
	}
	// Membership, not a view right: the open project is read by everyone.
	for _, c := range []*httpx.Claims{author, lead, member} {
		if !InProjectCircle(c, zone) {
			t.Errorf("%s is in the project", c.Email)
		}
	}
	for _, c := range []*httpx.Claims{chief, mate, admin, nil} {
		if InProjectCircle(c, zone) {
			t.Errorf("%v is not in the project", c)
		}
	}
}

func TestCanStartTask(t *testing.T) {
	zone := TaskZone{CreatedBy: "c@x", Responsible: []string{"r@x"}, UnitID: "it-dev"}

	if !CanStartTask(unplaced("r@x"), zone) {
		t.Fatal("responsible must be able to start")
	}
	if CanStartTask(unplaced("c@x"), zone) {
		t.Fatal("an author who isn't responsible doesn't start it")
	}
	if !CanStartTask(adminClaims(), zone) {
		t.Fatal("admin must be able to start")
	}
	// The chief accountable for the unit can pick the work up — that is what
	// lets a stalled task be rescued when the assignee has left.
	if !CanStartTask(chiefClaims("cto@x", "it-dev"), zone) {
		t.Fatal("a chief over the unit must be able to start")
	}
	if CanStartTask(chiefClaims("sales@x", "sales"), zone) {
		t.Fatal("a chief of another unit must NOT start")
	}
	if CanStartTask(staffClaims("other@x", "it-dev"), zone) {
		t.Fatal("an unattached colleague must NOT start")
	}
}

func TestCanFinalCloseTask(t *testing.T) {
	zone := TaskZone{CreatedBy: "c@x", Responsible: []string{"r@x"}, UnitID: "it-dev"}

	if CanFinalCloseTask(unplaced("c@x"), zone) || !CanFinalCloseTask(adminClaims(), zone) {
		t.Fatal("with no reviewer: whoever manages it, not the author")
	}
	if !CanFinalCloseTask(chiefClaims("cto@x", "it-dev"), zone) {
		t.Fatal("the chief over the unit signs work off")
	}
	if CanFinalCloseTask(chiefClaims("sales@x", "sales"), zone) {
		t.Fatal("a chief of another unit must NOT close")
	}
}

// With a reviewer named, the sign-off is theirs: the author chose who checks
// the work and can't skip that check, nor can the chief. Admins remain the
// way out when the reviewer has left.
func TestCanFinalCloseTask_Reviewer(t *testing.T) {
	zone := TaskZone{CreatedBy: "c@x", Responsible: []string{"r@x"}, Reviewer: "qa@x", UnitID: "it-dev"}

	if !CanFinalCloseTask(unplaced("QA@x"), zone) || !CanFinalCloseTask(adminClaims(), zone) {
		t.Fatal("reviewer and admin sign off")
	}
	if CanFinalCloseTask(unplaced("c@x"), zone) {
		t.Fatal("the author must NOT skip the reviewer")
	}
	if CanFinalCloseTask(chiefClaims("cto@x", "it-dev"), zone) {
		t.Fatal("the chief must NOT skip the reviewer")
	}
	if CanFinalCloseTask(unplaced("r@x"), zone) {
		t.Fatal("responsible must NOT sign off their own work")
	}
	if !CanViewTask(unplaced("qa@x"), TaskZone{Reviewer: "qa@x", Restricted: true}) {
		t.Fatal("the reviewer must see the task they sign off, restricted or not")
	}
	if !CanReturnTask(unplaced("qa@x"), zone) || !CanReturnTask(unplaced("r@x"), zone) {
		t.Fatal("reviewer rejects, responsible pulls back")
	}
	if CanReturnTask(staffClaims("other@x", "sales"), zone) {
		t.Fatal("an outsider must NOT return the task")
	}
}

// Taking accepted work back to preparation is the head's call over the unit,
// or an admin's — nobody who merely manages or does the task.
func TestCanReturnToPrep(t *testing.T) {
	zone := TaskZone{
		CreatedBy: "author@x", Responsible: []string{"r@x"}, UnitID: "it-dev",
		ProjectLeads: []string{"pl@x"}, ParentLeads: []string{"job@x"},
	}
	lead := &httpx.Claims{Email: "tl@x", SystemRole: SysUser, UnitID: "it-dev", Lead: []string{"it-dev"}}
	closedProject := zone
	closedProject.ProjectRestricted = true
	closedProject.ProjectPeople = []string{"cto@x"}
	closedProjectOutside := zone
	closedProjectOutside.ProjectRestricted = true
	closedProjectOutside.ProjectPeople = []string{"r@x"}
	restricted := zone
	restricted.Restricted = true
	unrouted := zone
	unrouted.UnitID = ""

	cases := []struct {
		name string
		c    *httpx.Claims
		zone TaskZone
		want bool
	}{
		{"admin", adminClaims(), zone, true},
		{"admin on a restricted task", adminClaims(), restricted, true},
		{"chief of the unit", chiefClaims("cto@x", "it", "it-dev"), zone, true},
		{"chief of another unit", chiefClaims("sales@x", "sales"), zone, false},
		{"team lead over the unit", lead, zone, false},
		{"responsible", staffClaims("r@x", "it-dev"), zone, false},
		{"author", staffClaims("author@x", "it-dev"), zone, false},
		{"project lead", unplaced("pl@x"), zone, false},
		{"holder of the job", unplaced("job@x"), zone, false},
		{"chief on a restricted task", chiefClaims("cto@x", "it-dev"), restricted, false},
		{"chief in a closed project they are in", chiefClaims("cto@x", "it-dev"), closedProject, false},
		{"chief outside a closed project", chiefClaims("cto@x", "it-dev"), closedProjectOutside, false},
		{"chief on an unrouted task", chiefClaims("cto@x", "it-dev"), unrouted, false},
		{"no claims", nil, zone, false},
	}
	for _, tc := range cases {
		if got := CanReturnToPrep(tc.c, tc.zone); got != tc.want {
			t.Errorf("%s: CanReturnToPrep = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCanAssignTask(t *testing.T) {
	cto := chiefClaims("cto@x", "it", "it-dev")

	if !CanAssignTask(cto, "it-dev") {
		t.Fatal("a chief can assign into a unit they run")
	}
	if CanAssignTask(cto, "sales") {
		t.Fatal("a chief must not assign into a unit they don't run")
	}
	if CanAssignTask(cto, "") {
		t.Fatal("an empty target must not be assignable by a non-admin")
	}
	if !CanAssignTask(adminClaims(), "") {
		t.Fatal("admin may assign anywhere, including unrouted")
	}
	if CanAssignTask(staffClaims("dev@x", "it-dev"), "it-dev") {
		t.Fatal("an employee cannot assign work, even inside their own unit")
	}
}

func TestCanUnpackTask(t *testing.T) {
	zone := TaskZone{CreatedBy: "c@x", Responsible: []string{"r@x"}, UnitID: "it-dev"}

	if !CanUnpackTask(adminClaims(), zone) {
		t.Fatal("admin can unpack")
	}
	if !CanUnpackTask(chiefClaims("cto@x", "it-dev"), zone) {
		t.Fatal("the chief over the unit can unpack")
	}
	if !CanUnpackTask(unplaced("r@x"), zone) || CanUnpackTask(unplaced("c@x"), zone) {
		t.Fatal("the responsible unpacks, not the author")
	}
	if CanUnpackTask(staffClaims("e@x", "it-dev"), zone) {
		t.Fatal("an employee cannot unpack")
	}
	if CanUnpackTask(nil, zone) {
		t.Fatal("nil cannot unpack")
	}
}

func TestChiefOutsideZoneCannotUnpack(t *testing.T) {
	zone := TaskZone{CreatedBy: "c@x", UnitID: "it-dev"}

	// Unpack used to be granted to any chief anywhere, while TaskRoleFor
	// already refused to advertise it cross-department. The server now agrees
	// with the UI.
	if CanUnpackTask(chiefClaims("sales@x", "sales"), zone) {
		t.Fatal("a chief of another unit must NOT unpack")
	}
}

func TestCanDeleteTask_AdminResponsibleOrChief(t *testing.T) {
	zone := TaskZone{CreatedBy: "c@x", Responsible: []string{"r@x"}, UnitID: "it-dev"}

	if !CanDeleteTask(adminClaims(), zone) {
		t.Fatal("admin can delete anything")
	}
	if CanDeleteTask(unplaced("c@x"), zone) {
		t.Fatal("an author who isn't responsible can't delete")
	}
	// Widened deliberately: delete is a soft archive, and the chief can
	// already reach `archived` through an ordinary status move.
	if !CanDeleteTask(chiefClaims("cto@x", "it-dev"), zone) {
		t.Fatal("the chief over the unit can delete")
	}
	if CanDeleteTask(chiefClaims("sales@x", "sales"), zone) {
		t.Fatal("a chief of another unit must NOT delete")
	}
	if !CanDeleteTask(unplaced("r@x"), zone) {
		t.Fatal("the responsible can delete")
	}
	if CanDeleteTask(nil, zone) {
		t.Fatal("nil claims cannot delete")
	}
}

func TestUnroutedTaskStaysWithItsPeople(t *testing.T) {
	// No unit means nobody's scope contains it. Every widened gate must still
	// fail closed for a chief who is not otherwise attached.
	zone := TaskZone{CreatedBy: "c@x", Responsible: []string{"r@x"}}
	cto := chiefClaims("cto@x", "it-dev")

	for name, got := range map[string]bool{
		"CanManageTask":     CanManageTask(cto, zone),
		"CanFinalCloseTask": CanFinalCloseTask(cto, zone),
		"CanUnpackTask":     CanUnpackTask(cto, zone),
		"CanDeleteTask":     CanDeleteTask(cto, zone),
		"CanStartTask":      CanStartTask(cto, zone),
	} {
		if got {
			t.Fatalf("%s must fail closed on an unrouted task", name)
		}
	}
	if !CanDeleteTask(unplaced("r@x"), zone) {
		t.Fatal("the responsible keep authority over unrouted work")
	}
}

func TestChiefHasFullAuthorityOverSubtree(t *testing.T) {
	// The headline of the overhaul: over a task owned by a unit beneath them,
	// a chief can do everything the responsible can.
	zone := TaskZone{CreatedBy: "c@x", Responsible: []string{"r@x"}, UnitID: "it-dev"}
	cto := chiefClaims("cto@x", "it", "it-dev")

	for name, got := range map[string]bool{
		"CanViewTask":       CanViewTask(cto, zone),
		"CanManageTask":     CanManageTask(cto, zone),
		"CanProgressTask":   CanProgressTask(cto, zone),
		"CanStartTask":      CanStartTask(cto, zone),
		"CanFinalCloseTask": CanFinalCloseTask(cto, zone),
		"CanUnpackTask":     CanUnpackTask(cto, zone),
		"CanDeleteTask":     CanDeleteTask(cto, zone),
	} {
		if !got {
			t.Fatalf("%s must allow a chief over the owning unit", name)
		}
	}
	if !CanAssignTask(cto, "it-dev") {
		t.Fatal("a chief can reassign within their own subtree")
	}
}

func TestEmailComparisonIsCaseInsensitive(t *testing.T) {
	zone := TaskZone{CreatedBy: "Creator@Example.com", Responsible: []string{"Resp@Example.COM"}}

	if !CanViewTask(unplaced("creator@example.com"), zone) {
		t.Fatal("creator must match regardless of case")
	}
	if !CanProgressTask(unplaced("RESP@example.com"), zone) {
		t.Fatal("responsible must match regardless of case")
	}
	if CanManageTask(unplaced(""), TaskZone{CreatedBy: ""}) {
		t.Fatal("empty email must never match an empty field")
	}
}

// 1C's departments are flat siblings, so "in scope of a root" does NOT mean
// "runs the company". An earlier version returned true if *any* root was in
// scope, which silently gave every department head company-wide read access.
func TestSeesEverythingRequiresAllRoots(t *testing.T) {
	roots := []string{"it", "sales", "finance"}

	itHead := chiefClaims("cto@x", "it", "it-chief")
	if SeesEverything(itHead, roots) {
		t.Fatal("heading ONE department must not grant company-wide reads")
	}

	// Company-wide comes from being granted every department (ExtraUnits),
	// which is the only way to express it when the structure is flat.
	ceo := chiefClaims("ceo@x", "it", "it-chief", "sales", "finance")
	if !SeesEverything(ceo, roots) {
		t.Fatal("scope covering every department must grant company-wide reads")
	}

	// One department short is still not everything.
	almost := chiefClaims("almost@x", "it", "sales")
	if SeesEverything(almost, roots) {
		t.Fatal("missing even one department must not grant company-wide reads")
	}

	if !SeesEverything(adminClaims(), roots) {
		t.Fatal("admin always sees everything")
	}
	if SeesEverything(ceo, nil) {
		t.Fatal("with no known roots, nothing grants company-wide reads")
	}
}

func TestCanViewPerson(t *testing.T) {
	target := PersonZone{Email: "dev@x", UnitID: "it-dev"}

	if !CanViewPerson(staffClaims("dev@x", "it-dev"), target) {
		t.Fatal("everyone sees themselves")
	}
	if !CanViewPerson(staffClaims("peer@x", "it-dev"), target) {
		t.Fatal("same-unit colleagues see each other")
	}
	if !CanViewPerson(chiefClaims("cto@x", "it", "it-dev"), target) {
		t.Fatal("a chief sees people in units they run")
	}
	if CanViewPerson(staffClaims("sales@x", "sales"), target) {
		t.Fatal("someone in another department must not see a person's metrics")
	}
	if !CanViewPerson(adminClaims(), target) {
		t.Fatal("admin sees everyone")
	}
}

func TestCanReviewBP(t *testing.T) {
	bp := BPZone{CreatedBy: "c@x", OwnerUnitIDs: []string{"finance"}}

	if !CanReviewBP(adminClaims(), bp) || !CanReviewBP(unplaced("c@x"), bp) {
		t.Fatal("admin and creator review")
	}
	if !CanReviewBP(chiefClaims("cfo@x", "finance"), bp) {
		t.Fatal("chief over the owning unit reviews")
	}
	if CanReviewBP(chiefClaims("cto@x", "it"), bp) {
		t.Fatal("a chief of another unit must not review")
	}
	if CanReviewBP(staffClaims("e@x", "finance"), bp) {
		t.Fatal("sitting in the unit is not authority over its processes")
	}
}

// A co-owned process answers to every owning chief independently. This is the
// case a single owner_unit_id could not express: pricing belongs to product and
// finance both, and making one of them a mere spectator would be a fiction.
func TestCanReviewCoOwnedBP(t *testing.T) {
	bp := BPZone{CreatedBy: "c@x", OwnerUnitIDs: []string{"product", "finance"}}

	if !CanReviewBP(chiefClaims("cpo@x", "product"), bp) {
		t.Fatal("the first owner's chief reviews")
	}
	if !CanReviewBP(chiefClaims("cfo@x", "finance"), bp) {
		t.Fatal("a secondary owner's chief reviews too — there is no primary here")
	}
	if CanReviewBP(chiefClaims("cto@x", "it"), bp) {
		t.Fatal("a chief of an unrelated unit must not review")
	}
	// An ownerless process is the fail-closed case: only admin and creator.
	orphan := BPZone{CreatedBy: "c@x"}
	if CanReviewBP(chiefClaims("cpo@x", "product"), orphan) {
		t.Fatal("no owner means no chief authority")
	}
	if !CanReviewBP(adminClaims(), orphan) || !CanReviewBP(unplaced("c@x"), orphan) {
		t.Fatal("admin and creator still reach an ownerless process")
	}
}

func TestCanDeleteOwnedArtifact(t *testing.T) {
	if !CanDeleteOwnedArtifact(adminClaims(), "anyone@x") {
		t.Fatal("admin deletes anyone's artifact")
	}
	if !CanDeleteOwnedArtifact(unplaced("c@x"), "c@x") {
		t.Fatal("creator deletes own artifact")
	}
	if CanDeleteOwnedArtifact(unplaced("z@x"), "c@x") {
		t.Fatal("non-creator non-admin cannot delete")
	}
}

func TestEveryGateIsNilSafe(t *testing.T) {
	zone := TaskZone{CreatedBy: "x@x", UnitID: "it"}
	checks := map[string]bool{
		"CanViewTask":            CanViewTask(nil, zone),
		"CanManageTask":          CanManageTask(nil, zone),
		"CanProgressTask":        CanProgressTask(nil, zone),
		"CanAssignTask":          CanAssignTask(nil, "it"),
		"CanStartTask":           CanStartTask(nil, zone),
		"CanFinalCloseTask":      CanFinalCloseTask(nil, zone),
		"CanDeleteTask":          CanDeleteTask(nil, zone),
		"CanUnpackTask":          CanUnpackTask(nil, zone),
		"CanReviewBP":            CanReviewBP(nil, BPZone{OwnerUnitIDs: []string{"it"}}),
		"CanViewPerson":          CanViewPerson(nil, PersonZone{UnitID: "it"}),
		"CanDeleteOwnedArtifact": CanDeleteOwnedArtifact(nil, "x@x"),
		"IsChief":                IsChief(nil),
		"InScope":                InScope(nil, "it"),
		"InDepartment":           InDepartment(nil, "it"),
		"InLead":                 InLead(nil, "it"),
		"ManagesUnit":            ManagesUnit(nil, "it"),
		"InTeam":                 InTeam(nil, "it"),
		"IsTeamLead":             IsTeamLead(nil),
		"SeesEverything":         SeesEverything(nil, []string{"root"}),
	}
	for name, granted := range checks {
		if granted {
			t.Errorf("%s granted access to nil claims", name)
		}
	}
}

// ---------- User-record helpers ----------

type fakeOrg struct {
	units  map[string]string   // onecRef → unit
	scopes map[string][]string // onecRef → units headed (flattened)
	leads  map[string][]string // onecRef → units led as a team lead (flattened)
	depts  map[string]string   // onecRef → department
}

func (f fakeOrg) UnitFor(ref string) string       { return f.units[ref] }
func (f fakeOrg) DepartmentFor(ref string) string { return f.depts[ref] }
func (f fakeOrg) LeadsUnit(ref, unit string) bool {
	return unit != "" && slices.Contains(f.leads[ref], unit)
}
func (f fakeOrg) HeadsAnyUnit(ref string) bool {
	return len(f.scopes[ref]) > 0
}
func (f fakeOrg) CoversUnit(ref, unit string) bool {
	for _, u := range f.scopes[ref] {
		if u == unit && unit != "" {
			return true
		}
	}
	return false
}

func testOrg() fakeOrg {
	return fakeOrg{
		units:  map[string]string{"cto": "it", "dev": "it-dev", "peer": "it-dev", "ops": "it-ops", "lead": "it-dev", "sales": "sales"},
		scopes: map[string][]string{"cto": {"it", "it-dev", "it-ops"}},
		leads:  map[string][]string{"lead": {"it-dev"}},
		depts:  map[string]string{"cto": "it", "dev": "it", "peer": "it", "ops": "it", "lead": "it", "sales": "sales"},
	}
}

func TestUserCoversTask(t *testing.T) {
	org := testOrg()
	cto := User{OneCRef: "cto"}
	dev := User{OneCRef: "dev"}

	if !UserCoversTask(cto, TaskUnit{UnitID: "it-dev"}, org) {
		t.Fatal("a unit head covers work beneath them")
	}
	if UserCoversTask(cto, TaskUnit{UnitID: "sales"}, org) {
		t.Fatal("must not cover a sibling branch")
	}
	if UserCoversTask(cto, TaskUnit{}, org) {
		t.Fatal("unrouted work is covered by nobody")
	}
	if UserCoversTask(dev, TaskUnit{UnitID: "it-dev"}, org) {
		t.Fatal("sitting in a unit is not authority over it")
	}
	if UserCoversTask(cto, TaskUnit{UnitID: "it-dev"}, nil) {
		t.Fatal("with no org lookup nothing is covered — fails closed")
	}
	if UserCoversTask(User{}, TaskUnit{UnitID: "it-dev"}, org) {
		t.Fatal("a user with no 1C link covers nothing")
	}
	lead := User{OneCRef: "lead"}
	if !UserCoversTask(lead, TaskUnit{UnitID: "it-dev"}, org) || UserCoversTask(lead, TaskUnit{UnitID: "it-ops"}, org) {
		t.Fatal("a team lead covers their підрозділ and nothing beside it")
	}
	if UserCoversTask(lead, TaskUnit{UnitID: "it-dev", Restricted: true}, org) {
		t.Fatal("a restricted task is in no team lead's reach")
	}
	if UserIsChief(lead, org) {
		t.Fatal("leading a team is not heading a unit")
	}
}

func TestSameDepartment(t *testing.T) {
	org := testOrg()

	if !SameDepartment(User{OneCRef: "dev"}, User{OneCRef: "ops"}, org) {
		t.Fatal("dev and ops sit in different підрозділи of one department")
	}
	if SameDepartment(User{OneCRef: "dev"}, User{OneCRef: "sales"}, org) {
		t.Fatal("different departments must not match")
	}
	// Two unplaced people are not colleagues just because both are unplaced.
	if SameDepartment(User{OneCRef: "ghost1"}, User{OneCRef: "ghost2"}, org) {
		t.Fatal("two people with no department must not count as colleagues")
	}
	if SameDepartment(User{OneCRef: "dev"}, User{OneCRef: "peer"}, nil) {
		t.Fatal("no org lookup means no match")
	}
}

func TestUserIsChief(t *testing.T) {
	org := testOrg()
	if !UserIsChief(User{OneCRef: "cto"}, org) {
		t.Fatal("cto heads units")
	}
	if UserIsChief(User{OneCRef: "dev"}, org) {
		t.Fatal("dev heads nothing")
	}
	if UserIsChief(User{OneCRef: "cto"}, nil) || UserIsChief(User{}, org) {
		t.Fatal("no lookup or no 1C link means not a chief")
	}
}

// A restricted task keeps only its own people and system admins: the unit
// stops granting view or manage rights, and nobody covers it as management.
func TestRestrictedTaskDropsUnitRights(t *testing.T) {
	zone := TaskZone{
		CreatedBy: "boss@x", UnitID: "it", Restricted: true,
		Responsible: []string{"dev@x"}, Watchers: []string{"watch@x"},
	}
	for _, tc := range []struct {
		name         string
		c            *httpx.Claims
		view, manage bool
	}{
		{"admin", &httpx.Claims{Email: "a@x", SystemRole: SysAdmin}, true, true},
		{"creator", &httpx.Claims{Email: "boss@x"}, true, false},
		{"responsible", &httpx.Claims{Email: "dev@x"}, true, true},
		{"watcher", &httpx.Claims{Email: "watch@x"}, true, false},
		{"same unit", &httpx.Claims{Email: "peer@x", UnitID: "it"}, false, false},
		{"chief in scope", &httpx.Claims{Email: "cto@x", UnitID: "top", Scope: []string{"top", "it"}}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanViewTask(tc.c, zone); got != tc.view {
				t.Errorf("CanViewTask = %v, want %v", got, tc.view)
			}
			if got := CanManageTask(tc.c, zone); got != tc.manage {
				t.Errorf("CanManageTask = %v, want %v", got, tc.manage)
			}
		})
	}
	open := zone
	open.Restricted = false
	if !CanViewTask(&httpx.Claims{Email: "peer@x", UnitID: "it"}, open) {
		t.Error("an open task stays visible to its unit")
	}
	if UserCoversTask(User{OneCRef: "r"}, TaskUnit{UnitID: "it", Restricted: true}, coversAll{}) {
		t.Error("a restricted task is in nobody's management reach")
	}
}

type coversAll struct{}

func (coversAll) CoversUnit(string, string) bool { return true }

func (coversAll) UnitFor(string) string         { return "it" }
func (coversAll) LeadsUnit(string, string) bool { return false }
func (coversAll) DepartmentFor(string) string   { return "" }
func (coversAll) HeadsAnyUnit(string) bool      { return true }

// A chief who can read a task may comment on it; nobody else gains anything.
func TestCanCommentTask(t *testing.T) {
	chief := chiefClaims("cfo@x", "finance")
	staff := staffClaims("s@x", "sales")
	base := TaskZone{CreatedBy: "c@x", UnitID: "it"}
	level := func(v string) TaskZone { z := base; z.Visibility = v; return z }

	if CanCommentTask(chief, base) {
		t.Error("a chief who can't read the task can't comment")
	}
	for _, v := range []string{VisibilityChiefs, VisibilityAll} {
		if !CanCommentTask(chief, level(v)) {
			t.Errorf("%s: a chief who reads the task comments", v)
		}
		if InTaskAudience(chief, level(v)) || CanManageTask(chief, level(v)) {
			t.Errorf("%s: commenting brings the chief no other right", v)
		}
	}
	if CanCommentTask(staff, level(VisibilityAll)) {
		t.Error("a non-chief reader through a level stays read only")
	}
	if !CanCommentTask(staffClaims("mate@x", "it"), base) {
		t.Error("the audience still comments")
	}
	circle := base
	circle.ProjectPeople = []string{"cfo@x", "s@x"}
	if !CanCommentTask(chief, circle) || CanCommentTask(staff, circle) {
		t.Error("in a project's circle: the chief comments, a non-chief reads")
	}
	closed := level(VisibilityAll)
	closed.Restricted = true
	if CanCommentTask(chief, closed) {
		t.Error("a closed task stays closed to a chief")
	}
}

func TestCanChangeResponsible(t *testing.T) {
	author := &httpx.Claims{Email: "boss@x"}
	doer := &httpx.Claims{Email: "a@x"}
	chief := &httpx.Claims{Email: "chief@x", Scope: []string{"u1"}}
	admin := &httpx.Claims{Email: "root@x", SystemRole: SysAdmin}
	zone := func(draft, pending bool) TaskZone {
		return TaskZone{CreatedBy: "boss@x", Responsible: []string{"a@x"}, UnitID: "u1", Draft: draft, Pending: pending}
	}
	for _, c := range []struct {
		name string
		c    *httpx.Claims
		z    TaskZone
		want bool
	}{
		{"author edits a draft", author, zone(true, false), true},
		{"author re-targets a sent task", author, zone(false, true), true},
		{"author after acceptance", author, zone(false, false), true},
		{"the doer can't while it waits for them", doer, zone(false, true), false},
		{"chief before acceptance", chief, zone(false, true), true},
		{"doer after acceptance", doer, zone(false, false), true},
		{"chief after acceptance", chief, zone(false, false), true},
		{"admin after acceptance", admin, zone(false, false), true},
		{"nobody without claims", nil, zone(false, false), false},
	} {
		if got := CanChangeResponsible(c.c, c.z); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCanEditGraph(t *testing.T) {
	if CanEditGraph(nil) {
		t.Fatal("nil claims may not edit the graph")
	}
	if !CanEditGraph(adminClaims()) {
		t.Fatal("system admin edits the graph")
	}
	if CanEditGraph(chiefClaims("cto@x", "it", "it-dev")) {
		t.Fatal("heading a unit grants nothing on the graph")
	}
	granted := staffClaims("e@x", "it-dev")
	granted.GraphEditor = true
	if !CanEditGraph(granted) {
		t.Fatal("the explicit grant edits the graph")
	}
}

// TestPeopleChangeMatrix: who changes the people on a task — responsible,
// reviewer, participants — in each status. Everyone who may edit it does, up
// to and including review: the author, the doer (once they have accepted), the
// reviewer, the chief or team lead over its unit or over a doer's unit; a
// closed task keeps its people (admins excepted). Only the doer can't take
// the reviewer off. Watchers and strangers never.
func TestPeopleChangeMatrix(t *testing.T) {
	roles := map[string]*httpx.Claims{
		"chief": {Email: "chief@x", Scope: []string{"u1"}},
		"lead":  {Email: "lead@x", Lead: []string{"u1"}},
		// Over the doer's unit, in the same department as the task (u1).
		"doerChief": {Email: "dchief@x", Scope: []string{"u2"}, Dept: []string{"u1", "u2"}},
		"doerLead":  {Email: "dlead@x", Lead: []string{"u2"}, Dept: []string{"u1", "u2"}},
		"doer":      {Email: "a@x"},
		"author":    {Email: "boss@x"},
		"reviewer":  {Email: "qa@x"},
		"watcher":   {Email: "w@x"},
		"stranger":  {Email: "s@x", Scope: []string{"u9"}},
		"admin":     {Email: "root@x", SystemRole: SysAdmin},
	}
	statuses := []string{"draft", "awaiting_acceptance", "awaiting_start", "in_progress", "blocked", "awaiting_review", "closed", "archived"}
	zone := func(status string) TaskZone {
		return TaskZone{
			CreatedBy: "boss@x", Responsible: []string{"a@x"}, Reviewer: "qa@x", UnitID: "u1",
			ResponsibleUnits: []string{"u2"},
			Participants:     []string{"w@x"},
			Draft:            status == "draft",
			Pending:          status == "awaiting_acceptance",
			PendingAcceptors: map[bool][]string{true: {"a@x"}}[status == "awaiting_acceptance"],
			Finished:         status == "closed" || status == "archived",
			UnderWay:         status == "in_progress" || status == "blocked" || status == "awaiting_review",
		}
	}
	fields := map[string]func(*httpx.Claims, TaskZone) bool{
		"responsible":  CanChangeResponsible,
		"reviewer":     CanChangeReviewer,
		"participants": CanChangeParticipants,
		"fields":       CanEditTask,
	}
	want := func(role, status, field string) bool {
		// A closed or archived task, fields and people alike: admins only.
		finished := status == "closed" || status == "archived"
		switch role {
		case "admin":
			return true
		case "chief", "lead", "doerChief", "doerLead", "author", "reviewer":
			return !finished
		case "doer":
			// Waiting for their acceptance they only decide whether to take it;
			// the reviewer checks their work, so it isn't theirs to take off.
			return !finished && status != "awaiting_acceptance" && field != "reviewer"
		}
		return false
	}
	for role, c := range roles {
		for _, status := range statuses {
			for field, gate := range fields {
				if got := gate(c, zone(status)); got != want(role, status, field) {
					t.Errorf("%s / %s / %s: %v, want %v", role, status, field, got, !got)
				}
			}
		}
	}
	restricted := zone("in_progress")
	restricted.Restricted = true
	for _, r := range []string{"lead", "chief", "doerChief", "doerLead"} {
		if CanChangeResponsible(roles[r], restricted) || CanEditTask(roles[r], restricted) {
			t.Errorf("%s: a restricted task is out of the units' reach", r)
		}
	}
	if !CanEditTask(roles["author"], restricted) || !CanEditTask(roles["reviewer"], restricted) {
		t.Error("the people on a restricted task still edit it")
	}
}

func TestEditRole(t *testing.T) {
	z := TaskZone{
		CreatedBy: "boss@x", Responsible: []string{"a@x"}, Reviewer: "qa@x", UnitID: "u1",
		ResponsibleUnits: []string{"u2"}, ProjectLeads: []string{"pl@x"},
	}
	for c, want := range map[*httpx.Claims]string{
		{Email: "a@x"}:                                                 EditRoleResponsible,
		{Email: "qa@x"}:                                                EditRoleReviewer,
		{Email: "boss@x"}:                                              EditRoleAuthor,
		{Email: "pl@x"}:                                                EditRoleProjectLead,
		{Email: "c@x", Scope: []string{"u2"}}:                          EditRoleChief,
		{Email: "l@x", Lead: []string{"u1"}}:                           EditRoleTeamLead,
		{Email: "r@x", SystemRole: SysAdmin}:                           EditRoleAdmin,
		{Email: "a@x", SystemRole: SysAdmin}:                           EditRoleResponsible,
		{Email: "s@x", Scope: []string{"u9"}}:                          "",
		{Email: "both@x", Scope: []string{"u1"}, Lead: []string{"u2"}}: EditRoleChief,
	} {
		if got := EditRole(c, z); got != want {
			t.Errorf("%s: %q, want %q", c.Email, got, want)
		}
	}
}

// The matrix_editor grant rides into the token the way graph_editor does,
// and neither implies the other.
func TestClaimsForCarriesMatrixEditor(t *testing.T) {
	c := ClaimsFor(User{Email: "m@x", SystemRole: SysUser, MatrixEditor: true}, nil)
	if !c.MatrixEditor || c.GraphEditor {
		t.Fatalf("claims = %+v", c)
	}
	if !c.CanEditMatrix() || c.CanEditGraph() {
		t.Fatal("matrix grant must open the matrix and nothing of the graph")
	}
}
