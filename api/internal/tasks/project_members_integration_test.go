package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// A project is a department for the people in it: a participant files work on
// another participant from a different department, and the task lands in the
// project's own unit with the reviewer the ordinary rule picks.
func TestProjectMembersAssignEachOther(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil).
		WithOrgTree(fakeOrgTree{orgWithHeads{units: map[string]string{
			"smm@x": "UA", "dev@x": "UB", "out@x": "UC", "lead@x": "UP",
		}, known: map[string]bool{"UA": true, "UB": true, "UC": true, "UP": true}}}).
		WithProjects(oneProject{ProjectRef{
			UnitID: "UP", Responsible: []Person{{Email: "lead@x"}},
			Zone: auth.ProjectZone{
				CreatedBy:    "author@x",
				Responsible:  []string{"lead@x"},
				Participants: []string{"smm@x", "dev@x"},
				UnitID:       "UP",
			},
		}})
	deadline := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)

	create := func(c *httpx.Claims, body string) (int, Task) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		h.Create(rec, req.WithContext(httpx.WithClaims(req.Context(), c)))
		var made Task
		if rec.Code == http.StatusCreated {
			if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, made
	}
	body := func(resp string) string {
		return `{"title":"t","deadline":"` + deadline + `","linkedProjectId":"pj","responsible":[{"email":"` + resp + `"}]}`
	}

	smm := &httpx.Claims{Email: "smm@x", UnitID: "UA"}
	code, made := create(smm, body("dev@x"))
	if code != http.StatusCreated {
		t.Fatalf("a member putting work on a member: %d", code)
	}
	if len(made.Responsible) != 1 || made.Responsible[0].Email != "dev@x" {
		t.Errorf("responsible = %+v", made.Responsible)
	}
	if made.UnitID != "UP" {
		t.Errorf("unit = %q, want the project's UP", made.UnitID)
	}
	if made.Reviewer != nil {
		t.Errorf("reviewer = %+v, want none: neither member oversees the other", made.Reviewer)
	}
	if code, _ := create(smm, body("lead@x")); code != http.StatusCreated {
		t.Errorf("a member putting work on the project's lead: %d", code)
	}
	// Anyone the structure places takes a task from anyone; the circle is
	// what admits the people it doesn't place.
	if code, _ := create(smm, body("out@x")); code != http.StatusCreated {
		t.Errorf("a task put on someone from another department: %d, want 201", code)
	}
	if code, _ := create(smm, body("ghost@x")); code != http.StatusForbidden {
		t.Errorf("the circle reaching past itself to someone unplaced: %d, want 403", code)
	}
	out := &httpx.Claims{Email: "out@x", UnitID: "UC"}
	if code, _ := create(out, body("dev@x")); code != http.StatusForbidden {
		t.Errorf("someone outside the project filing into it: %d, want 403", code)
	}
}

// The gate judges the project the task is in once the patch lands: the circle a
// task is leaving must not admit a newcomer, and the one it is moving into must.
func TestAssignGateFollowsTheProjectThePatchLandsIn(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil).
		// dev@x has no post in the structure: only the project's circle lets
		// smm@x put work on them, so the gate has to follow the project.
		WithOrgTree(fakeOrgTree{orgWithHeads{units: map[string]string{"smm@x": "UA"},
			known: map[string]bool{"UA": true, "UB": true, "UP": true}}}).
		WithProjects(oneProject{ProjectRef{
			UnitID: "UP", Responsible: []Person{{Email: "lead@x"}},
			Zone: auth.ProjectZone{Responsible: []string{"lead@x"}, Participants: []string{"smm@x", "dev@x"}, UnitID: "UP"},
		}})
	circle := []string{"lead@x", "smm@x", "dev@x"}
	// Drafts: once a task is accepted only an admin changes who does it, and
	// this is about who may be named, not when.
	insertTask(t, repo, Task{ID: "IN", Status: StatusDraft, LinkedProjectID: "pj", UnitID: "UP", ProjectPeople: circle,
		ProjectLeads: []string{"lead@x"}, Responsible: []Person{{Email: "smm@x"}}})
	insertTask(t, repo, Task{ID: "LEAVE", Status: StatusDraft, LinkedProjectID: "pj", UnitID: "UP", ProjectPeople: circle,
		ProjectLeads: []string{"lead@x"}, Responsible: []Person{{Email: "smm@x"}}})
	insertTask(t, repo, Task{ID: "OUT", Status: StatusDraft, UnitID: "UA", Responsible: []Person{{Email: "smm@x"}}})

	smm := &httpx.Claims{Email: "smm@x", UnitID: "UA"}
	both := `"responsible":[{"email":"smm@x"},{"email":"dev@x"}]`
	if got := call(t, h.Patch, smm, "PATCH", "IN", `{`+both+`}`); got != http.StatusOK {
		t.Errorf("adding a member inside the project: %d, want 200", got)
	}
	if got := call(t, h.Patch, smm, "PATCH", "LEAVE", `{`+both+`,"linkedProjectId":""}`); got != http.StatusForbidden {
		t.Errorf("adding a member while taking the task out of the project: %d, want 403", got)
	}
	if got := call(t, h.Patch, smm, "PATCH", "OUT", `{`+both+`,"linkedProjectId":"pj"}`); got != http.StatusOK {
		t.Errorf("naming a member while filing the task into the project: %d, want 200", got)
	}
	left, err := repo.Get(context.Background(), "LEAVE")
	if err != nil {
		t.Fatal(err)
	}
	if len(left.Responsible) != 1 || left.LinkedProjectID != "pj" {
		t.Errorf("the refused patch must leave the task alone: %+v %q", left.Responsible, left.LinkedProjectID)
	}
}
