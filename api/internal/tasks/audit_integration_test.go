package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type oneProject struct{ ref ProjectRef }

func (p oneProject) ProjectRef(context.Context, string) (ProjectRef, error) { return p.ref, nil }

func insertTask(t *testing.T, repo *Repo, task Task) {
	t.Helper()
	now := time.Now().UTC()
	task.Title = "secret " + task.ID
	if task.Status == "" {
		task.Status = StatusInProgress
	}
	task.History, task.CreatedAt, task.UpdatedAt = []HistoryItem{}, now, now
	if err := repo.Insert(context.Background(), task); err != nil {
		t.Fatal(err)
	}
}

func TestCreateOwnerNeedsAdminOrChief(t *testing.T) {
	h := NewHandler(testRepo(t), nil, nil, nil, nil)
	deadline := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	body := func(owner string) string {
		return `{"title":"t","deadline":"` + deadline + `","ownerEmail":"` + owner + `"}`
	}
	cases := []struct {
		name   string
		caller *httpx.Claims
		owner  string
		want   int
	}{
		{"employee names themselves", &httpx.Claims{Email: "e@x", UnitID: "u"}, "e@x", http.StatusForbidden},
		{"employee names a stranger", &httpx.Claims{Email: "e@x", UnitID: "u"}, "s@x", http.StatusForbidden},
		{"employee names nobody", &httpx.Claims{Email: "e@x", UnitID: "u"}, "", http.StatusCreated},
		{"chief names themselves", &httpx.Claims{Email: "c@x", UnitID: "u", Scope: []string{"u"}}, "c@x", http.StatusCreated},
		{"admin names anyone", &httpx.Claims{Email: "r@x", SystemRole: auth.SysAdmin}, "s@x", http.StatusCreated},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := call(t, h.Create, c.caller, "POST", "", body(c.owner)); got != c.want {
				t.Errorf("got %d, want %d", got, c.want)
			}
		})
	}
}

// Reading a task doesn't let you split it; whoever runs it can, and the part
// goes to the project's leads.
func TestSubtaskOnlyFromThoseRunningParent(t *testing.T) {
	repo := testRepo(t)
	leads := []Person{{Email: "lead@x"}}
	h := NewHandler(repo, nil, nil, nil, nil).WithProjects(oneProject{ProjectRef{
		Responsible: leads, Zone: auth.ProjectZone{Responsible: []string{"lead@x"}},
	}})
	deadline := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	insertTask(t, repo, Task{ID: "P1", LinkedProjectID: "pj", UnitID: "u", Participants: []Person{{Email: "reader@x"}},
		Responsible: []Person{{Email: "doer@x"}}})

	create := func(c *httpx.Claims, resp string) (int, Task) {
		rctx := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(
			`{"title":"sub","deadline":"`+deadline+`","parentId":"P1"`+resp+`}`))
		h.Create(rctx, req.WithContext(httpx.WithClaims(req.Context(), c)))
		var made Task
		if rctx.Code == http.StatusCreated {
			if err := json.Unmarshal(rctx.Body.Bytes(), &made); err != nil {
				t.Fatal(err)
			}
		}
		return rctx.Code, made
	}

	reader := &httpx.Claims{Email: "reader@x", UnitID: "other"}
	if code, _ := create(reader, `,"responsible":[{"email":"lead@x"}]`); code != http.StatusForbidden {
		t.Errorf("reader naming a lead: %d, want 403", code)
	}
	if code, _ := create(reader, ""); code != http.StatusForbidden {
		t.Errorf("reader naming nobody: %d, want 403", code)
	}
	code, made := create(&httpx.Claims{Email: "doer@x", UnitID: "other"}, "")
	if code != http.StatusCreated || len(made.Responsible) != 1 || made.Responsible[0].Email != "lead@x" {
		t.Errorf("the parent's responsible hands it to the leads: %d %+v", code, made.Responsible)
	}
}

// Moving your own task under someone else's job splits that job: the same right
// as creating the part there.
func TestReparentNeedsTheRightToEditTheNewParent(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	me := &httpx.Claims{Email: "me@x", UnitID: "other"}
	insertTask(t, repo, Task{ID: "THEIRS", UnitID: "u", Participants: []Person{{Email: "me@x"}},
		Responsible: []Person{{Email: "doer@x"}}})
	insertTask(t, repo, Task{ID: "JOB", UnitID: "u", Responsible: []Person{{Email: "me@x"}}})
	insertTask(t, repo, Task{ID: "MINE", UnitID: "u", Responsible: []Person{{Email: "me@x"}}})

	if got := call(t, h.Patch, me, "PATCH", "MINE", `{"parentId":"THEIRS"}`); got != http.StatusForbidden {
		t.Errorf("under a job I only read: %d, want 403", got)
	}
	if got := call(t, h.Patch, me, "PATCH", "MINE", `{"parentId":"JOB"}`); got != http.StatusOK {
		t.Errorf("under my own job: %d, want 200", got)
	}
}

// A dependency on a task the caller can't read answers exactly like one on a task
// that doesn't exist. One already on the task doesn't stand in the way of editing it.
func TestDependsOnDoesNotRevealHiddenTasks(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	me := &httpx.Claims{Email: "me@x", UnitID: "mine"}
	insertTask(t, repo, Task{ID: "HIDDEN", UnitID: "other", Restricted: true, Responsible: []Person{{Email: "x@x"}}})
	insertTask(t, repo, Task{ID: "OPEN", UnitID: "mine", Responsible: []Person{{Email: "x@x"}}})
	insertTask(t, repo, Task{ID: "MINE", UnitID: "mine", Responsible: []Person{{Email: "me@x"}}})
	insertTask(t, repo, Task{ID: "LINKED", UnitID: "mine", Responsible: []Person{{Email: "me@x"}}, DependsOn: []string{"HIDDEN"}})

	patch := func(id, dep string) (int, string) {
		rec := httptest.NewRecorder()
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id)
		req := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"dependsOn":["`+dep+`"]}`))
		h.Patch(rec, req.WithContext(context.WithValue(httpx.WithClaims(req.Context(), me), chi.RouteCtxKey, rctx)))
		return rec.Code, rec.Body.String()
	}
	hiddenCode, hiddenBody := patch("MINE", "HIDDEN")
	missingCode, missingBody := patch("MINE", "NOPE")
	if hiddenCode != http.StatusUnprocessableEntity || hiddenCode != missingCode || hiddenBody != missingBody {
		t.Errorf("hidden %d %s, missing %d %s", hiddenCode, hiddenBody, missingCode, missingBody)
	}
	if code, body := patch("MINE", "OPEN"); code != http.StatusOK {
		t.Errorf("a readable dependency: %d %s", code, body)
	}
	if code, body := patch("LINKED", "HIDDEN"); code != http.StatusOK {
		t.Errorf("a link already there: %d %s", code, body)
	}
}

func TestTimerTitleFollowsView(t *testing.T) {
	me := &httpx.Claims{Email: "me@x", UnitID: "mine"}
	seen := Task{Title: "open", UnitID: "mine"}
	if got := timerTitle(me, seen); got != "open" {
		t.Errorf("a task in sight: %q", got)
	}
	hidden := Task{Title: "secret", UnitID: "other", Restricted: true}
	if got := timerTitle(me, hidden); got != "" {
		t.Errorf("a task out of sight: %q", got)
	}
}

// A closed task's text isn't sent to the model, whoever asks.
func TestSuggestUnpackKeepsClosedTasks(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	admin := &httpx.Claims{Email: "r@x", SystemRole: auth.SysAdmin}
	insertTask(t, repo, Task{ID: "CLOSED", Restricted: true, Responsible: []Person{{Email: "x@x"}}})
	insertTask(t, repo, Task{ID: "INPROJ", ProjectRestricted: true, Responsible: []Person{{Email: "x@x"}}})
	insertTask(t, repo, Task{ID: "OPENT", Responsible: []Person{{Email: "x@x"}}})
	for _, id := range []string{"CLOSED", "INPROJ"} {
		if got := call(t, h.SuggestUnpack, admin, "POST", id, `{}`); got != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", id, got)
		}
	}
	// No AI configured here: an open task gets past the rule to that answer.
	if got := call(t, h.SuggestUnpack, admin, "POST", "OPENT", `{}`); got == http.StatusForbidden {
		t.Errorf("open task: %d", got)
	}
}
