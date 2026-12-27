package documents

import (
	"slices"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// covers reports whether the list lets this caller in: the list's promise,
// to be held against the read rule.
func covers(rows []docAudience, c *httpx.Claims, sections SectionAccess) bool {
	for _, e := range rows {
		switch e.Kind {
		case auth.AudEveryone:
			return true
		case auth.AudAllChiefs:
			if auth.IsChief(c) {
				return true
			}
		case auth.AudUnit:
			if auth.InDepartment(c, e.UnitID) {
				return true
			}
		case auth.AudUnitChiefs:
			if auth.ManagesUnit(c, e.UnitID) {
				return true
			}
		case auth.AudPerson:
			if e.Email == callerEmail(c) {
				return true
			}
		case auth.AudAdmins:
			if auth.IsSystemAdmin(c) {
				return true
			}
		case audSection:
			if sections.Allowed(c, e.Section) {
				return true
			}
		}
	}
	return false
}

// The list and the read rule agree for every kind of access and every caller.
func TestWhoSeesMatchesCanRead(t *testing.T) {
	v := readView{sections: itOnly{}, projects: accessProjects}
	gates := []gate{
		{CreatedBy: "root@x"},
		{Access: AccessChiefs, CreatedBy: "mk@x"},
		{Access: AccessDepartment, OwnerUnitID: "MKT", CreatedBy: "s@x"},
		{Access: AccessDepartment, OwnerUnitID: "SMM", CreatedBy: "mk@x"},
		{Access: AccessPeople, Readers: []string{"mk@x", "pm@x"}, CreatedBy: "lead@x"},
		{Access: AccessPeople, CreatedBy: "mk@x"},
		{Access: AccessProject, ProjectIDs: []string{"open-mkt"}, CreatedBy: "s@x"},
		{Access: AccessProject, ProjectIDs: []string{"closed"}, CreatedBy: "mk@x"},
		{Access: AccessProject, ProjectIDs: []string{"closed", "open-mkt"}},
		{Access: AccessProject, ProjectIDs: []string{"open-mkt", "open-sales"}},
		{Access: AccessProject, ProjectIDs: []string{"gone"}},
		{Section: "review", CreatedBy: "mk@x"},
	}
	itDev := &httpx.Claims{Email: "it@x", UnitID: "IT", Dept: []string{"IT"}}
	callers := []*httpx.Claims{mktMember, smmLead, mktChief, salesRep, ceo, outsider, rootAdmin, itDev}
	for i, g := range gates {
		rows := whoSees(g, v)
		for _, c := range callers {
			if got, want := covers(rows, c, itOnly{}), v.canRead(c, g); got != want {
				t.Errorf("gate %d (%+v), %s: list says %v, canRead %v", i, g, c.Email, got, want)
			}
		}
	}
}

func TestWhoSeesRights(t *testing.T) {
	v := readView{sections: itOnly{}, projects: accessProjects}
	rows := whoSees(gate{Access: AccessPeople, Readers: []string{"mk@x"}, CreatedBy: "lead@x"}, v)
	want := map[string]auth.Right{"lead@x": auth.RightManage, "mk@x": auth.RightRead}
	for _, e := range rows {
		if e.Kind == auth.AudPerson && want[e.Email] != e.Right {
			t.Errorf("%s: %s, want %s", e.Email, e.Right, want[e.Email])
		}
	}
	if last := rows[len(rows)-1]; last.Kind != auth.AudAdmins || last.Right != auth.RightManage {
		t.Errorf("admins close the list: %+v", last)
	}
	// A section is the whole list: admins are not let in by the role.
	if rows := whoSees(gate{Section: "review", CreatedBy: "mk@x"}, v); len(rows) != 1 || rows[0].Kind != audSection {
		t.Errorf("a section's list: %+v", rows)
	}
	// A project material lists its project's lead as an editor.
	rows = whoSees(gate{Access: AccessProject, ProjectIDs: []string{"open-sales"}}, v)
	if !slices.ContainsFunc(rows, func(e docAudience) bool { return e.Email == "s@x" && e.Right == auth.RightManage }) {
		t.Errorf("the project's lead edits it: %+v", rows)
	}
}
