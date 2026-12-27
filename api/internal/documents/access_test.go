package documents

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
)

// The org of these tests: Marketing (MKT) with its підрозділ SMM, and Sales.
var (
	mktMember = &httpx.Claims{Email: "mk@x", UnitID: "MKT", Dept: []string{"MKT", "SMM"}}
	smmLead   = &httpx.Claims{Email: "lead@x", UnitID: "SMM", Dept: []string{"MKT", "SMM"}, Lead: []string{"SMM"}}
	mktChief  = &httpx.Claims{Email: "chief@x", UnitID: "MKT", Dept: []string{"MKT", "SMM"}, Scope: []string{"MKT", "SMM"}}
	salesRep  = &httpx.Claims{Email: "s@x", UnitID: "SALES", Dept: []string{"SALES"}}
	ceo       = &httpx.Claims{Email: "ceo@x", UnitID: "BOARD", Scope: []string{"BOARD", "MKT", "SMM", "SALES"}}
	outsider  = &httpx.Claims{Email: "pm@x", UnitID: "SALES", Dept: []string{"SALES"}}
	rootAdmin = &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}
)

// Projects: an open one filed under Marketing with pm@x from Sales in it, a
// closed one whose circle is pm@x alone, and an open one under Sales.
var accessProjects = map[string]auth.ProjectZone{
	"open-mkt":   {CreatedBy: "mk@x", Participants: []string{"pm@x"}, UnitID: "MKT"},
	"closed":     {CreatedBy: "pm@x", UnitID: "MKT", Restricted: true},
	"open-sales": {CreatedBy: "s@x", UnitID: "SALES"},
}

func TestCanReadAccess(t *testing.T) {
	v := readView{sections: itOnly{}, projects: accessProjects}
	dept := gate{Access: AccessDepartment, OwnerUnitID: "MKT"}
	smm := gate{Access: AccessDepartment, OwnerUnitID: "SMM"}
	tests := []struct {
		name string
		g    gate
		c    *httpx.Claims
		want bool
	}{
		{"company document, anyone", gate{}, salesRep, true},
		{"company spelled out", gate{Access: AccessCompany}, salesRep, true},
		{"owner alone closes nothing", gate{OwnerUnitID: "MKT"}, salesRep, true},
		{"company document cited by a closed project stays open", gate{ProjectIDs: []string{"closed"}}, salesRep, true},

		{"department document, its member", dept, mktMember, true},
		{"department document, member of its підрозділ", dept, smmLead, true},
		{"department document, other department", dept, salesRep, false},
		{"department document, chief over the company", dept, ceo, true},
		{"department document, admin", dept, rootAdmin, true},
		{"підрозділ document, the whole department", smm, mktMember, true},
		{"department document without an owner", gate{Access: AccessDepartment}, mktMember, false},

		{"open project material, its unit's department", gate{Access: AccessProject, ProjectIDs: []string{"open-mkt"}}, mktMember, true},
		{"open project material, its circle from another department", gate{Access: AccessProject, ProjectIDs: []string{"open-mkt"}}, outsider, true},
		{"open project material, a stranger", gate{Access: AccessProject, ProjectIDs: []string{"open-mkt"}}, salesRep, false},
		{"open project material, chief over its unit", gate{Access: AccessProject, ProjectIDs: []string{"open-mkt"}}, mktChief, true},
		{"material of two open projects, either's people", gate{Access: AccessProject, ProjectIDs: []string{"open-mkt", "open-sales"}}, salesRep, true},

		{"closed project material, its circle", gate{Access: AccessProject, ProjectIDs: []string{"closed"}}, outsider, true},
		{"closed project material, its unit's department", gate{Access: AccessProject, ProjectIDs: []string{"closed"}}, mktMember, false},
		{"closed project material, chief over its unit", gate{Access: AccessProject, ProjectIDs: []string{"closed"}}, mktChief, false},
		{"closed project material, admin", gate{Access: AccessProject, ProjectIDs: []string{"closed"}}, rootAdmin, true},
		{"closed and open project, the closed one decides", gate{Access: AccessProject, ProjectIDs: []string{"closed", "open-mkt"}}, mktMember, false},
		{"closed and open project, the closed circle reads", gate{Access: AccessProject, ProjectIDs: []string{"open-mkt", "closed"}}, outsider, true},
		{"material of a deleted project", gate{Access: AccessProject, ProjectIDs: []string{"gone"}}, mktMember, false},

		{"chiefs document, a chief", gate{Access: AccessChiefs}, mktChief, true},
		{"chiefs document, a team lead is no chief", gate{Access: AccessChiefs}, smmLead, false},
		{"chiefs document, an employee", gate{Access: AccessChiefs}, mktMember, false},
		{"chiefs document, admin", gate{Access: AccessChiefs}, rootAdmin, true},
		{"people document, a named reader", gate{Access: AccessPeople, Readers: []string{"mk@x"}}, mktMember, true},
		{"people document, the reader's chief", gate{Access: AccessPeople, Readers: []string{"mk@x"}}, mktChief, false},
		{"people document, nobody named", gate{Access: AccessPeople}, ceo, false},
		{"the author reads a department document of another", gate{Access: AccessDepartment, OwnerUnitID: "SALES", CreatedBy: "mk@x"}, mktMember, true},
		{"the author reads a people document they left out", gate{Access: AccessPeople, CreatedBy: "mk@x"}, mktMember, true},
		{"authorship opens no closed project", gate{Access: AccessProject, ProjectIDs: []string{"closed"}, CreatedBy: "mk@x"}, mktMember, false},
		{"authorship opens no section", gate{Section: "review", CreatedBy: "mk@x"}, mktMember, false},
		{"a section decides alone", gate{Section: "review", Access: AccessDepartment, OwnerUnitID: "MKT"}, mktMember, false},
		{"unknown access fails closed", gate{Access: "friends"}, mktMember, false},
		{"no claims", gate{}, nil, false},
	}
	for _, tt := range tests {
		if got := v.canRead(tt.c, tt.g); got != tt.want {
			t.Errorf("%s: canRead = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestOpenToAll(t *testing.T) {
	tests := []struct {
		d    Document
		want bool
	}{
		{Document{}, true},
		{Document{Access: AccessCompany, OwnerUnitID: "MKT", ProjectIDs: []string{"p"}}, true},
		{Document{Access: AccessDepartment, OwnerUnitID: "MKT"}, false},
		{Document{Access: AccessProject, ProjectIDs: []string{"p"}}, false},
		{Document{Section: "review"}, false},
	}
	for _, tt := range tests {
		if got := tt.d.OpenToAll(); got != tt.want {
			t.Errorf("%+v: OpenToAll = %v, want %v", tt.d, got, tt.want)
		}
	}
}

func TestAccessError(t *testing.T) {
	tests := []struct {
		name   string
		d      Document
		status int // 0: accepted
	}{
		{"company", Document{}, 0},
		{"department with an owner", Document{Access: AccessDepartment, OwnerUnitID: "MKT"}, 0},
		{"department without an owner", Document{Access: AccessDepartment}, 422},
		{"project with a project", Document{Access: AccessProject, ProjectIDs: []string{"p"}}, 0},
		{"project without one", Document{Access: AccessProject}, 422},
		// A graph document closes like any other (G107): the graph keeps its
		// card, the content goes to its readers.
		{"graph document closed", Document{Access: AccessDepartment, OwnerUnitID: "MKT", Graph: &GraphCard{}}, 0},
		{"graph document closed to chiefs", Document{Access: AccessChiefs, Graph: &GraphCard{}}, 0},
		{"graph document closed by a section", Document{Section: "review", Graph: &GraphCard{}}, 0},
		{"graph document open", Document{OwnerUnitID: "MKT", Graph: &GraphCard{}}, 0},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		failed := accessError(rec, tt.d)
		if failed != (tt.status != 0) || (failed && rec.Code != tt.status) {
			t.Errorf("%s: failed=%v status=%d, want %d", tt.name, failed, rec.Code, tt.status)
		}
	}
	rec := httptest.NewRecorder()
	if a, ok := parseAccess(rec, AccessCompany); !ok || a != "" {
		t.Errorf("company is stored as empty, got %q %v", a, ok)
	}
	if _, ok := parseAccess(httptest.NewRecorder(), "friends"); ok {
		t.Error("unknown access accepted")
	}
}

func TestOwnerError(t *testing.T) {
	tests := []struct {
		name     string
		c        *httpx.Claims
		from, to string
		refused  bool
	}{
		{"no change", salesRep, "MKT", "MKT", false},
		{"chief takes a document for their unit", mktChief, "", "MKT", false},
		{"team lead takes one for their підрозділ", smmLead, "", "SMM", false},
		{"team lead takes one for the department", smmLead, "", "MKT", true},
		{"chief hands over within their scope", mktChief, "MKT", "SMM", false},
		{"chief hands to another department", mktChief, "MKT", "SALES", true},
		{"employee claims for their own unit", mktMember, "", "MKT", true},
		{"stranger takes a unit's document away", salesRep, "MKT", "", true},
		{"admin anywhere", rootAdmin, "MKT", "SALES", false},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		if got := ownerError(rec, tt.c, tt.from, tt.to); got != tt.refused {
			t.Errorf("%s: refused = %v, want %v", tt.name, got, tt.refused)
		}
	}
}

func TestCanEditDocument(t *testing.T) {
	h := newAccessHandler()
	ctx := context.Background()
	owned := Document{OwnerUnitID: "SMM"}
	tests := []struct {
		name string
		c    *httpx.Claims
		d    Document
		want bool
	}{
		{"admin", rootAdmin, Document{}, true},
		{"team lead of the owner unit, not its author", smmLead, owned, false},
		{"chief above the owner unit, not its author", mktChief, owned, false},
		{"member of the owner unit", mktMember, owned, false},
		{"its author", mktMember, Document{OwnerUnitID: "SMM", CreatedBy: "MK@x"}, true},
		{"its author, filed in a wiki section", mktMember, Document{RubricID: "WR1", CreatedBy: "mk@x"}, true},
		{"editor of its project", editor, Document{ProjectIDs: []string{"mine"}}, true},
		{"chief above a project material's owner unit", mktChief, Document{ProjectIDs: []string{"theirs"}, OwnerUnitID: "SMM"}, true},
		{"author of a project material they no longer edit", mktMember, Document{ProjectIDs: []string{"theirs"}, CreatedBy: "mk@x"}, false},
		{"nobody's document", mktChief, Document{}, false},
	}
	for _, tt := range tests {
		if got := h.canEdit(ctx, tt.c, tt.d); got != tt.want {
			t.Errorf("%s: canEdit = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestBroadcastFollowsAccess(t *testing.T) {
	bus := &fakeBus{}
	h := (&Handler{bus: bus}).WithProjects(fakeProjects{
		"closed": {ID: "closed", CreatedBy: "pm@x", OwnerUnitID: "MKT", Restricted: true},
	})
	ctx := context.Background()
	dept := Document{ID: "D1", Access: AccessDepartment, OwnerUnitID: "MKT"}
	h.broadcastDoc(ctx, EventDocumentUpdated, dept, nil)
	if len(bus.sent) != 1 || bus.sent[0].allow == nil {
		t.Fatalf("a department document's event must be scoped: %+v", bus.sent)
	}
	if allow := bus.sent[0].allow; !allow(mktMember) || allow(salesRep) {
		t.Error("a department document's event reaches its department only")
	}

	// Moving it from the department into a closed project: Marketing loses it,
	// the project's circle from Sales never had it, so only Marketing hears.
	bus.sent = nil
	after := dept
	after.Access, after.ProjectIDs = AccessProject, []string{"closed"}
	h.broadcastGone(ctx, dept, after)
	if len(bus.sent) != 1 || bus.sent[0].typ != EventDocumentDeleted {
		t.Fatalf("gone = %+v", bus.sent)
	}
	if gone := bus.sent[0].allow; !gone(mktMember) || gone(outsider) || gone(salesRep) {
		t.Error("only those who lost the document hear it is gone")
	}

	bus.sent = nil
	h.broadcastGone(ctx, dept, dept)
	if len(bus.sent) != 0 {
		t.Error("an unchanged audience sends no gone event")
	}
}

func TestListFilterReach(t *testing.T) {
	h := (&Handler{}).WithProjects(fakeProjects{
		"open-mkt": {ID: "open-mkt", CreatedBy: "mk@x", Participants: []projects.Person{{Email: "pm@x"}}, OwnerUnitID: "MKT"},
		"closed":   {ID: "closed", CreatedBy: "pm@x", OwnerUnitID: "MKT", Restricted: true},
	})
	ctx := context.Background()
	f, err := h.listFilter(ctx, mktMember)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.ReadOpen) != 1 || f.ReadOpen[0] != "open-mkt" || len(f.ReadClosed) != 0 || len(f.ClosedProjects) != 1 {
		t.Errorf("marketing member reach = %+v", f)
	}
	if f, _ := h.listFilter(ctx, outsider); len(f.ReadClosed) != 1 || len(f.ReadOpen) != 1 {
		t.Errorf("the circle member reads both projects: %+v", f)
	}
	if f, _ := h.listFilter(ctx, rootAdmin); !f.All {
		t.Error("an admin lists every document outside the sections")
	}
}

func TestRubricTitle(t *testing.T) {
	if got, ok := rubricTitle(httptest.NewRecorder(), "  Регламенти \n маркетингу "); !ok || got != "Регламенти маркетингу" {
		t.Errorf("rubricTitle = %q %v", got, ok)
	}
	rec := httptest.NewRecorder()
	if _, ok := rubricTitle(rec, " \t "); ok || rec.Code != 400 {
		t.Errorf("a blank title is refused, got %v %d", ok, rec.Code)
	}
	long := strings.Repeat("я", MaxRubricLen+1)
	rec = httptest.NewRecorder()
	if _, ok := rubricTitle(rec, long); ok || rec.Code != 422 {
		t.Errorf("an overlong title is refused, got %v %d", ok, rec.Code)
	}
}
