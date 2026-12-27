package tasks

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// companyOrg is a populated tree with one root, so a caller heading "root"
// heads the whole company (auth.SeesEverything).
type companyOrg struct{}

func (companyOrg) Roots() []string                 { return []string{"root"} }
func (companyOrg) Populated() bool                 { return true }
func (companyOrg) UnitOfEmail(string) string       { return "" }
func (companyOrg) ChiefEmailForUnit(string) string { return "" }

// The list and the card read by one rule. For every kind of caller and every
// kind of task the set GET /tasks returns (VisibilityFor → filter) is the set
// GET /tasks/{id} opens (CanView), the company's head included: they read a
// task filed under no unit, never a restricted one or one in a closed project.
// Everyone else reads exactly what the claims-only rule gave them before.
func TestListAndCardReadAlike(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	org := companyOrg{}
	UseOrg(org)
	t.Cleanup(func() { UseOrg(nil) })
	h := NewHandler(repo, nil, nil, nil, nil)

	var all []Task
	for _, unit := range []string{"", "a", "zzz"} {
		for _, restricted := range []bool{false, true} {
			for _, project := range []string{"", "open", "closed"} {
				for _, vis := range []string{"", auth.VisibilityChiefs, auth.VisibilityAll} {
					for _, doer := range []string{"", "emp@x"} {
						x := Task{
							ID:     fmt.Sprintf("T%03d", len(all)),
							Status: StatusInProgress, UnitID: unit, Restricted: restricted,
							Visibility: visibilityUnlessRestricted(vis, restricted),
							CreatedBy:  "system", CreatedAt: now, UpdatedAt: now,
						}
						x.Title = x.ID
						if doer != "" {
							x.Responsible = []Person{{Email: doer}}
						}
						switch project {
						case "open":
							x.LinkedProjectID, x.ProjectVisibility = "P1", vis
						case "closed":
							x.LinkedProjectID, x.ProjectRestricted, x.ProjectPeople = "P2", true, []string{"circ@x", "emp@x"}
						}
						all = append(all, x)
						if err := repo.Insert(ctx, x); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
		}
	}

	head := &httpx.Claims{Email: "ceo@x", UnitID: "root", Scope: []string{"root", "a"}, Dept: []string{"root"}}
	employee := &httpx.Claims{Email: "emp@x", UnitID: "a", Dept: []string{"a"}}
	callers := map[string]*httpx.Claims{
		"admin":    {Email: "root@x", SystemRole: auth.SysAdmin},
		"head":     head,
		"chief":    {Email: "chief@x", UnitID: "a", Dept: []string{"a"}, Scope: []string{"a"}},
		"lead":     {Email: "lead@x", UnitID: "a", Dept: []string{"a"}, Lead: []string{"a"}},
		"employee": employee,
		"outsider": {Email: "out@x", UnitID: "z", Dept: []string{"z"}},
		"circle":   {Email: "circ@x", UnitID: "z", Dept: []string{"z"}},
	}
	for name, c := range callers {
		t.Run(name, func(t *testing.T) {
			listed, err := repo.List(ctx, Query{Visibility: VisibilityFor(c, org)})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, x := range listed {
				got[x.ID] = true
			}
			for _, x := range all {
				want := CanView(c, x)
				if got[x.ID] != want {
					t.Errorf("%s: listed=%v, CanView=%v: %+v", x.ID, got[x.ID], want, accessOf(x))
				}
				code := call(t, h.Get, c, http.MethodGet, x.ID, "")
				if (code == http.StatusOK) != want {
					t.Errorf("%s: GET answers %d, CanView=%v: %+v", x.ID, code, want, accessOf(x))
				}
				if c != head && want != auth.CanViewTask(c, taskZone(x)) {
					t.Errorf("%s: %s reads differently than before: %+v", x.ID, name, accessOf(x))
				}
			}
		})
	}

	// The cases the rule was decided on, spelled out.
	find := func(unit string, restricted bool, project string) Task {
		for _, x := range all {
			if x.UnitID == unit && x.Restricted == restricted && len(x.Responsible) == 0 && x.Visibility == "" &&
				(project == "" && x.LinkedProjectID == "" || project == "closed" && x.ProjectRestricted) {
				return x
			}
		}
		t.Fatalf("no task unit=%q restricted=%v project=%q", unit, restricted, project)
		return Task{}
	}
	for _, c := range []struct {
		name string
		task Task
		want bool
	}{
		{"head reads a task under no unit", find("", false, ""), true},
		{"head doesn't read a restricted one", find("", true, ""), false},
		{"head doesn't read one in a closed project", find("", false, "closed"), false},
	} {
		if got := CanView(head, c.task); got != c.want {
			t.Errorf("%s: CanView=%v", c.name, got)
		}
	}
	if !CanComment(head, find("", false, "")) {
		t.Error("a chief who reads a task comments on it (auth.CanCommentTask)")
	}
	if CanDiscuss(head, find("", false, "")) {
		t.Error("reading a task under no unit doesn't put the head in its audience")
	}
	if CanView(employee, find("", false, "")) {
		t.Error("an employee reads a task under no unit nobody is on")
	}

	// The list of who sees it names the company's head for a task under no
	// unit, and only while it is open.
	if !namesHeads(auth.WhoSeesTask(taskZone(find("", false, "")), nil, nil)) ||
		namesHeads(auth.WhoSeesTask(taskZone(find("", true, "")), nil, nil)) ||
		namesHeads(auth.WhoSeesTask(taskZone(find("a", false, "")), nil, nil)) {
		t.Error("who-sees names the company's heads on exactly the open tasks under no unit")
	}
}

func namesHeads(entries []auth.AudienceEntry) bool {
	for _, e := range entries {
		if e.Kind == auth.AudCompanyHeads {
			return true
		}
	}
	return false
}
