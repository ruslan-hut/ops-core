package playbooks

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestLaunchPlanPreservesForwardReferences(t *testing.T) {
	steps := []PlaybookStep{
		{ID: "publish", Title: "Publish", DependsOn: []string{"review", "review"}},
		{ID: "review", Title: "Review", OwnerUnitID: "editor"},
	}
	ids := map[string]string{"publish": "t2", "review": "t1"}
	plan, links, ok := launchPlan(steps, ids)
	if !ok || len(links["publish"]) != 1 || links["publish"][0] != "t1" {
		t.Fatalf("incorrect task dependencies: %v", links)
	}
	steps[0].DependsOn[0] = "changed"
	steps[1].Title = "Renamed"
	run := PlaybookRun{LaunchSteps: plan, PlaybookName: "Original"}
	wire, err := json.Marshal(run)
	if err != nil || strings.Contains(string(wire), "Publish") {
		t.Fatalf("private launch data in run response: %s, %v", wire, err)
	}
	data, err := bson.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	var stored PlaybookRun
	if err := bson.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	d := buildRunDetail(stored, []tasks.Task{{ID: "t2", StepID: "publish", Status: tasks.StatusDraft}}, "me", time.Now())
	if d.Legacy || d.Playbook.Name != "Original" || len(d.Steps) != 2 || d.Steps[1].StepTitle != "Review" || d.Steps[1].OwnerUnitID != "editor" {
		t.Fatalf("launch data lost: %+v", d)
	}
	if d.Summary.Total != 1 || d.Steps[1].Task != nil || len(d.Steps[0].DependsOn) != 1 || d.Steps[0].DependsOn[0] != (runDepInfo{StepID: "review"}) {
		t.Fatalf("unavailable task contributed to the summary or dependency: %+v", d)
	}
	delete(ids, "review")
	if _, _, ok := launchPlan(steps, ids); ok {
		t.Fatal("unresolved dependency accepted")
	}
}

func TestRunSummaryAndMine(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-time.Hour)
	me := tasks.Person{Email: "me", Name: "Reviewer"}
	visible := []tasks.Task{
		{ID: "a", StepID: "s1", Status: tasks.StatusClosed, Reviewer: &me},
		{ID: "b", StepID: "s2", Status: tasks.StatusArchived, CreatedBy: me.Email},
		{ID: "c", StepID: "s3", Status: tasks.StatusBlocked, Deadline: &past, Responsible: []tasks.Person{{Email: "other"}, me}},
		{ID: "d", StepID: "s4", Status: tasks.StatusDraft, DependsOn: []string{"a", "hidden"}},
	}
	d := buildRunDetail(PlaybookRun{}, visible, "me", now)
	if !d.Legacy || d.Summary.CompletionPct != 25 || d.Summary.ByStatus[tasks.StatusArchived] != 1 ||
		d.Summary.BlockedCount != 1 || d.Summary.OverdueCount != 1 || !d.Summary.NearestDeadline.Equal(past) {
		t.Fatalf("bad summary: %+v", d.Summary)
	}
	if !d.Steps[0].Task.Mine || d.Steps[1].Task.Mine || !d.Steps[2].Task.Mine || len(d.Steps[2].Task.Responsible) != 2 {
		t.Fatalf("incorrect ownership: %+v", d.Steps)
	}
	if deps := d.Steps[3].DependsOn; len(deps) != 1 || deps[0].StepID != "s1" || deps[0].TaskStatus != tasks.StatusClosed {
		t.Fatalf("legacy dependencies: %+v", deps)
	}
	empty := buildRunDetail(PlaybookRun{}, nil, "me", now)
	if empty.Summary.CompletionPct != 0 || empty.Steps == nil {
		t.Fatal("wrong empty state")
	}
}
