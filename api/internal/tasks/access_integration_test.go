package tasks

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func testRepo(t *testing.T) *Repo {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database(fmt.Sprintf("opscore_test_tasks_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	return NewRepo(db)
}

// The list and the read gate must agree: a task the list returns is one the caller
// may open, and a task they may open is on their list. Every combination of what
// decides access, against every kind of caller.
func TestListFilterMatchesCanView(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()

	var all []Task
	n := 0
	add := func(task Task) {
		n++
		task.ID = fmt.Sprintf("T%04d", n)
		task.Title = task.ID
		task.Status = StatusInProgress
		task.CreatedAt, task.UpdatedAt = now, now
		all = append(all, task)
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	people := []func(*Task){
		func(*Task) {},
		func(x *Task) { x.CreatedBy = "me@x" },
		func(x *Task) { x.OwnerEmail = "me@x" },
		func(x *Task) { x.Responsible = []Person{{Email: "me@x"}} },
		func(x *Task) { x.Participants = []Person{{Email: "me@x"}} },
		func(x *Task) { x.Watchers = []Person{{Email: "me@x"}} },
		func(x *Task) { x.Reviewer = &Person{Email: "me@x"} },
	}
	for _, unit := range []string{"", "mine", "headed", "other"} {
		for _, restricted := range []bool{false, true} {
			for _, vis := range []string{"", auth.VisibilityChiefs, auth.VisibilityAll} {
				for _, setPeople := range people {
					base := Task{UnitID: unit, Restricted: restricted, Visibility: vis, CreatedBy: "someone@x"}
					if setPeople != nil {
						setPeople(&base)
					}
					add(base) // outside any project
					for _, projVis := range []string{"", auth.VisibilityChiefs, auth.VisibilityAll} {
						inProject := base
						inProject.LinkedProjectID, inProject.ProjectVisibility = "P1", projVis
						add(inProject)
					}
					// Leads are always within the circle (auth.ProjectZone).
					for _, access := range []struct{ circle, leads []string }{
						{[]string{"lead@x"}, []string{"lead@x"}},
						{[]string{"me@x", "lead@x"}, []string{"lead@x"}},
						{[]string{"me@x", "lead@x"}, []string{"me@x"}},
					} {
						closed := base
						closed.LinkedProjectID, closed.ProjectRestricted = "P2", true
						closed.ProjectPeople, closed.ProjectLeads = access.circle, access.leads
						add(closed)
						open := closed
						open.ProjectRestricted = false
						add(open)
					}
				}
			}
		}
	}

	callers := map[string]*httpx.Claims{
		"employee":        {Email: "me@x", UnitID: "mine"},
		"no unit":         {Email: "me@x"},
		"chief":           {Email: "me@x", UnitID: "mine", Scope: []string{"headed"}},
		"other case":      {Email: "ME@x"},
		"chief of own":    {Email: "me@x", UnitID: "mine", Scope: []string{"mine"}},
		"bystander":       {Email: "else@x", UnitID: "other"},
		"bystander chief": {Email: "else@x", UnitID: "other", Scope: []string{"elsewhere"}},
	}
	for name, c := range callers {
		t.Run(name, func(t *testing.T) {
			listed, err := repo.List(ctx, Query{Visibility: VisibilityFor(c, populatedOrg{}), Limit: int64(len(all) + 1)})
			if err != nil {
				t.Fatal(err)
			}
			got := make(map[string]bool, len(listed))
			for _, x := range listed {
				got[x.ID] = true
			}
			bad := 0
			for _, x := range all {
				if want := CanView(c, x); want != got[x.ID] && bad < 5 {
					bad++
					t.Errorf("%s: CanView=%v listed=%v: %+v", x.ID, want, got[x.ID], accessOf(x))
				}
			}
		})
	}
	t.Logf("%d tasks, %d callers", len(all), len(callers))
}

// populatedOrg is an org tree whose roots no test caller covers, so VisibilityFor
// scopes them as it does anyone short of the whole company.
type populatedOrg struct{ OrgTree }

func (populatedOrg) Populated() bool { return true }
func (populatedOrg) Roots() []string { return []string{"root"} }

func accessOf(x Task) map[string]any {
	return map[string]any{"unit": x.UnitID, "restricted": x.Restricted, "vis": x.Visibility, "projVis": x.ProjectVisibility,
		"linked": x.LinkedProjectID, "projRestricted": x.ProjectRestricted, "circle": x.ProjectPeople, "leads": x.ProjectLeads,
		"created": x.CreatedBy, "owner": x.OwnerEmail, "resp": x.Responsible, "part": x.Participants, "watch": x.Watchers, "rev": x.Reviewer}
}

// call runs a task route as a caller, through the real handler and repo.
func call(t *testing.T, h http.HandlerFunc, c *httpx.Claims, method, id, body string) int {
	t.Helper()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req := httptest.NewRequest(method, "/", strings.NewReader(body))
	req = req.WithContext(context.WithValue(httpx.WithClaims(req.Context(), c), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec.Code
}

// Deleting work under way must not go around its reviewer.
func TestDeleteRespectsSignOff(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	responsible := &httpx.Claims{Email: "doer@x"}
	reviewer := &httpx.Claims{Email: "qa@x"}
	admin := &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}
	chief := &httpx.Claims{Email: "chief@x", Scope: []string{"u1"}}

	cases := []struct {
		name   string
		status string
		review bool
		caller *httpx.Claims
		want   int
	}{
		{"responsible, under way, reviewer", StatusInProgress, true, responsible, http.StatusForbidden},
		{"responsible, blocked, reviewer", StatusBlocked, true, responsible, http.StatusForbidden},
		{"responsible, in review", StatusAwaitingReview, true, responsible, http.StatusForbidden},
		{"chief, under way, reviewer", StatusInProgress, true, chief, http.StatusForbidden},
		{"reviewer, under way", StatusInProgress, true, reviewer, http.StatusNoContent},
		{"admin, under way", StatusInProgress, true, admin, http.StatusNoContent},
		{"responsible, draft with reviewer", StatusDraft, true, responsible, http.StatusNoContent},
		{"responsible, signed off", StatusClosed, true, responsible, http.StatusNoContent},
		{"responsible, no reviewer", StatusInProgress, false, responsible, http.StatusNoContent},
		{"chief, no reviewer", StatusInProgress, false, chief, http.StatusNoContent},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			task := Task{ID: fmt.Sprintf("D%02d", i), Title: "t", Status: c.status, UnitID: "u1", CreatedBy: "author@x",
				Responsible: []Person{{Email: "doer@x"}}, History: []HistoryItem{}, CreatedAt: now, UpdatedAt: now}
			if c.review {
				task.Reviewer = &Person{Email: "qa@x"}
			}
			if err := repo.Insert(ctx, task); err != nil {
				t.Fatal(err)
			}
			if got := call(t, h.Delete, c.caller, "DELETE", task.ID, ""); got != c.want {
				t.Errorf("delete: %d, want %d", got, c.want)
			}
			after, err := repo.Get(ctx, task.ID)
			if err != nil {
				t.Fatal(err)
			}
			if deleted := after.Status == StatusArchived; deleted != (c.want == http.StatusNoContent) && c.status != StatusClosed {
				t.Errorf("status after: %s", after.Status)
			}
		})
	}
}

// The responsible can't take the reviewer off, or close past them.
func TestPatchKeepsReviewer(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	task := Task{ID: "R1", Title: "t", Status: StatusInProgress, UnitID: "u1", CreatedBy: "author@x",
		Responsible: []Person{{Email: "doer@x"}}, Reviewer: &Person{Email: "qa@x"}, History: []HistoryItem{}, CreatedAt: now, UpdatedAt: now}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}
	doer := &httpx.Claims{Email: "doer@x"}
	if got := call(t, h.Patch, doer, "PATCH", "R1", `{"reviewer":null}`); got != http.StatusForbidden {
		t.Errorf("responsible cleared the reviewer: %d", got)
	}
	if got := call(t, h.Patch, doer, "PATCH", "R1", `{"reviewer":{"email":"friend@x","name":"F"}}`); got != http.StatusForbidden {
		t.Errorf("responsible replaced the reviewer: %d", got)
	}
	if got := call(t, h.Move, doer, "POST", "R1", `{"status":"closed"}`); got == http.StatusOK {
		t.Errorf("responsible closed past the reviewer: %d", got)
	}
	after, err := repo.Get(ctx, "R1")
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != StatusInProgress || after.Reviewer == nil || after.Reviewer.Email != "qa@x" {
		t.Errorf("task changed: %s %+v", after.Status, after.Reviewer)
	}
}
