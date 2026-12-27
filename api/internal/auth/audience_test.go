package auth

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// strongest is what the list promises a caller: the highest right among the rows
// that apply to them, "" when none do.
func strongest(entries []AudienceEntry, c *httpx.Claims, scope string) Right {
	best := Right("")
	for _, e := range entries {
		if e.Scope != scope {
			continue
		}
		var match bool
		switch e.Kind {
		case AudEveryone:
			match = true
		case AudAllChiefs:
			match = IsChief(c)
		case AudUnit:
			match = InDepartment(c, e.UnitID)
		case AudUnitChiefs:
			match = ManagesUnit(c, e.UnitID)
		case AudPerson:
			match = strings.EqualFold(e.Email, c.Email)
		case AudAdmins:
			match = IsSystemAdmin(c)
		case AudCompanyHeads:
			// Needs the org tree: no persona here heads every root, and the
			// tree-aware rule is held to it in tasks (visibility_integration_test.go).
		}
		if match && (best == "" || e.Right.rank() > best.rank()) {
			best = e.Right
		}
	}
	return best
}

func atLeast(r, want Right) bool { return r != "" && r.rank() >= want.rank() }

var audiencePersonas = []*httpx.Claims{
	{Email: "root@x", SystemRole: SysAdmin},
	{Email: "author@x", UnitID: "sales"},
	{Email: "owner@x", UnitID: "sales"},
	{Email: "doer@x", UnitID: "sales"},
	{Email: "qa@x", UnitID: "sales"},
	{Email: "part@x", UnitID: "sales"},
	{Email: "watch@x", UnitID: "sales"},
	{Email: "coord@x", UnitID: "sales"},
	{Email: "member@x", UnitID: "sales"},
	{Email: "leadmember@x", UnitID: "finance", Scope: []string{"finance"}},
	{Email: "mate@x", UnitID: "it"},
	{Email: "cto@x", UnitID: "it", Scope: []string{"it"}},
	{Email: "cfo@x", UnitID: "finance", Scope: []string{"finance"}},
	{Email: "stranger@x", UnitID: "sales"},
	{Email: "nomad@x"},
}

// For every combination of settings and every kind of person, the list must say
// exactly what the gates do.
func TestWhoSeesTaskMatchesTheGates(t *testing.T) {
	isChief := func(e string) bool { return e == "leadmember@x" || e == "cto@x" || e == "cfo@x" }
	circles := [][]string{nil, {"member@x", "leadmember@x"}, {"author@x", "doer@x", "qa@x", "part@x", "member@x"}}
	for _, unit := range []string{"", "it"} {
		for _, level := range []string{"", VisibilityChiefs, VisibilityAll} {
			for _, own := range []bool{false, true} {
				for _, closed := range []bool{false, true} {
					for _, circle := range circles {
						for _, holds := range [][]string{nil, {"coord@x"}} {
							var leads []string
							if len(circle) > 0 {
								leads = circle[:1]
							}
							z := TaskZone{
								ProjectLeads: leads, ParentLeads: holds,
								CreatedBy: "author@x", OwnerEmail: "owner@x",
								Responsible: []string{"doer@x"}, Reviewer: "qa@x",
								Participants: []string{"part@x"}, Watchers: []string{"watch@x"},
								UnitID: unit, Visibility: level, Restricted: own,
								ProjectRestricted: closed, ProjectPeople: circle,
							}
							entries := WhoSeesTask(z, isChief, nil)
							for _, c := range audiencePersonas {
								got := strongest(entries, c, "")
								name := fmt.Sprintf("%s unit=%q level=%q own=%v closed=%v circle=%v", c.Email, unit, level, own, closed, circle)
								for _, gate := range []struct {
									label string
									right Right
									want  bool
								}{
									{"view", RightRead, CanViewTask(c, z)},
									{"comment", RightComment, CanCommentTask(c, z)},
									{"act", RightAct, CanProgressTask(c, z)},
									{"manage", RightManage, CanManageTask(c, z)},
								} {
									if atLeast(got, gate.right) != gate.want {
										t.Fatalf("%s: list says %q, %s gate says %v", name, got, gate.label, gate.want)
									}
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestWhoSeesProjectMatchesTheGates(t *testing.T) {
	for _, closed := range []bool{false, true} {
		for _, unit := range []string{"", "it"} {
			p := ProjectZone{
				CreatedBy: "author@x", Responsible: []string{"doer@x"}, Participants: []string{"member@x"},
				UnitID: unit, Restricted: closed,
			}
			entries := WhoSeesProject(p, VisibilityChiefs)
			for _, c := range audiencePersonas {
				got := strongest(entries, c, "")
				if atLeast(got, RightRead) != CanViewProject(c, p) {
					t.Errorf("closed=%v %s: list says %q, view gate %v", closed, c.Email, got, CanViewProject(c, p))
				}
				if atLeast(got, RightManage) != CanEditProject(c, p) {
					t.Errorf("closed=%v %s: list says %q, edit gate %v", closed, c.Email, got, CanEditProject(c, p))
				}
			}
		}
	}
}

func TestWhoSeesOrderAndRoles(t *testing.T) {
	entries := WhoSeesTask(TaskZone{
		CreatedBy: "Same@x", Responsible: []string{"same@x"}, UnitID: "it", Visibility: VisibilityAll,
	}, nil, nil)
	var kinds []AudienceKind
	for _, e := range entries {
		kinds = append(kinds, e.Kind)
	}
	want := []AudienceKind{AudEveryone, AudAllChiefs, AudUnit, AudUnitChiefs, AudPerson, AudAdmins}
	if !slices.Equal(kinds, want) {
		t.Fatalf("widest first, one row a person: %v", kinds)
	}
	if got := entries[4]; got.Right != RightManage || !slices.Equal(got.Roles, []string{AudRoleCreator, AudRoleResponsible}) {
		t.Fatalf("a person's roles merge at the highest right: %+v", got)
	}
	closed := WhoSeesProject(ProjectZone{CreatedBy: "a@x", UnitID: "it", Restricted: true}, VisibilityAll)
	for _, e := range closed {
		if e.Kind == AudEveryone || e.Kind == AudAllChiefs || e.Kind == AudUnitChiefs {
			t.Fatalf("a closed project has no groups but admins: %+v", e)
		}
	}
	// An imported author is nobody; a task under no unit is read by whoever
	// heads the whole company, and by admins.
	none := WhoSeesTask(TaskZone{CreatedBy: "system"}, nil, nil)
	if len(none) != 2 || none[0].Kind != AudCompanyHeads || none[1].Kind != AudAdmins {
		t.Fatalf("a task under no unit, by nobody: %+v", none)
	}
}

func TestProjectPeopleLeftOut(t *testing.T) {
	base := TaskZone{
		CreatedBy: "a@x", Responsible: []string{"a@x"},
		ProjectRestricted: true, ProjectPeople: []string{"a@x", "b@x"},
	}
	closed := base
	closed.Restricted = true
	namesAll := closed
	namesAll.Participants = []string{"B@x"}
	for name, tc := range map[string]struct {
		z    TaskZone
		want bool
	}{
		"open to its project":       {base, false},
		"closed, b is left out":     {closed, true},
		"closed, everyone is on it": {namesAll, false},
		"closed, no project at all": {TaskZone{CreatedBy: "a@x", Restricted: true}, false},
	} {
		if got := ProjectPeopleLeftOut(tc.z, WhoSeesTask(tc.z, nil, nil)); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

// An agent's account acts on a task it filed, and the list says so.
func TestAgentAuthor(t *testing.T) {
	z := TaskZone{CreatedBy: "bot@x", Responsible: []string{"dev@x"}, Reviewer: "qa@x", UnitID: "it"}
	bot := &httpx.Claims{Email: "BOT@x", SystemRole: SysAgent}
	if !CanProgressTask(bot, z) || !CanStartTask(bot, z) || !CanReleaseTask(bot, z) || !CanCommentTask(bot, z) {
		t.Fatal("it carries on with what it filed")
	}
	if CanManageTask(bot, z) || CanDeleteTask(bot, z) || CanChangeReviewer(bot, z) || CanFinalCloseTask(bot, z) {
		t.Fatal("and doesn't reshape it, nor sign it off")
	}
	human := &httpx.Claims{Email: "bot@x", SystemRole: SysUser}
	if CanProgressTask(human, z) || CanReleaseTask(human, z) {
		t.Fatal("a person's authorship gives none of it")
	}
	other := z
	other.CreatedBy = "boss@x"
	if CanProgressTask(bot, other) || CanReleaseTask(bot, other) || CanViewTask(bot, other) {
		t.Fatal("an agent has nothing on a task it didn't file")
	}
	closed := z
	closed.ProjectRestricted, closed.ProjectPeople = true, []string{"dev@x"}
	if CanProgressTask(bot, closed) || CanReleaseTask(bot, closed) {
		t.Fatal("a closed project shuts it out like anyone")
	}
	isBot := func(e string) bool { return e == "bot@x" }
	if got := strongest(WhoSeesTask(z, nil, isBot), bot, ""); got != RightAct {
		t.Fatalf("the list says %q", got)
	}
}
