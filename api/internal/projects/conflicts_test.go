package projects

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func conflictFixture(ps ...Project) conflictInput {
	in := conflictInput{scope: scope{claims: &httpx.Claims{Email: "reader@example.com"}, projects: map[string]Project{}}}
	for _, p := range ps {
		in.projects[p.ID] = p
	}
	return in
}

func TestConflictDays(t *testing.T) {
	now := time.Date(2027, 1, 4, 0, 1, 0, 0, time.FixedZone("local", 7200))
	midnight := time.Date(2027, 1, 4, 22, 0, 0, 0, time.UTC)
	same := midnight.Add(-time.Millisecond)
	yesterday := now.AddDate(0, 0, -1)
	in := conflictFixture(Project{ID: "A", Mode: ModeRetiring, RetireOn: &now, Milestones: []Milestone{
		{ID: "M", Date: now, TaskIDs: []string{"same", "late", "closed", "archived", "none", "hidden"}},
		{ID: "old", Date: yesterday}, {ID: "done", Date: yesterday, DoneAt: &now},
	}})
	in.tasks = []tasks.Task{
		{ID: "same", LinkedProjectID: "A", Deadline: &same},
		{ID: "late", LinkedProjectID: "A", Deadline: &midnight},
		{ID: "closed", LinkedProjectID: "A", Deadline: &midnight, Status: tasks.StatusClosed},
		{ID: "archived", LinkedProjectID: "A", Deadline: &midnight, Status: tasks.StatusArchived},
		{ID: "none", LinkedProjectID: "A"},
	}
	got := in.evaluate(now)
	if len(got) != 3 || got[0].Kind != "milestone_late_task" || got[0].MilestoneIDs[0] != "old" || len(got[0].TaskIDs) != 0 ||
		got[1].Kind != "milestone_late_task" || got[1].Severity != "high" || got[1].TaskIDs[0] != "late" ||
		got[2].Kind != "retiring_work" || got[2].Severity != "medium" || got[2].TaskIDs[0] != "late" {
		t.Fatalf("%+v", got)
	}
}

func TestMilestoneOrder(t *testing.T) {
	now := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, kind       string
		delta            int
		done             *time.Time
		restricted, want bool
	}{
		{"before", RelationDependsOn, 1, nil, false, true},
		{"same", RelationDependsOn, 0, nil, false, false},
		{"after", RelationDependsOn, -1, nil, false, false},
		{"done", RelationDependsOn, 1, &now, false, false},
		{"other", RelationAffects, 1, nil, false, false},
		{"hidden", RelationDependsOn, 1, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := conflictFixture(Project{ID: "A", Milestones: []Milestone{{ID: "a", Date: now.AddDate(0, 0, 1)}}}, Project{ID: "B", Restricted: tc.restricted, Milestones: []Milestone{{ID: "b", Date: now.AddDate(0, 0, 1+tc.delta), DoneAt: tc.done}}})
			in.relations = []Relation{{ID: "R", Type: tc.kind, From: "A", To: "B", FromMilestoneID: "a", ToMilestoneID: "b"}}
			got := in.evaluate(now)
			if (len(got) > 0) != tc.want || tc.want && (len(got) != 1 || got[0].Kind != "milestone_order" || got[0].RelationID != "R" || !slices.Equal(got[0].MilestoneIDs, []string{"a", "b"})) {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestPlanGap(t *testing.T) {
	now := time.Now()
	later := now.AddDate(0, 0, 1)
	base := Project{ID: "A", Kind: KindInitiative, Status: StatusActive}
	good := base
	good.ID = "B"
	good.Responsible = []Person{{Email: "lead@example.com"}}
	good.SuccessCriteria = "ready"
	good.Milestones = []Milestone{{ID: "M", Date: later}}
	partial := good
	partial.ID = "C"
	partial.Milestones = []Milestone{{Date: later, DoneAt: &now}, {Date: now}}
	in := conflictFixture(partial, base, good, Project{ID: "P", Kind: KindProduct, Status: StatusActive}, Project{ID: "I", Kind: KindInitiative, Status: StatusActive, Mode: ModePaused}, Project{ID: "Z", Kind: KindInitiative, Status: StatusArchived})
	got := in.evaluate(now)
	if len(got) != 2 || got[0].Kind != "plan_gap" || got[0].Severity != "low" || got[0].ProjectIDs[0] != "A" || !slices.Equal(got[0].Missing, []string{"successCriteria", "responsible", "milestone"}) || !slices.Equal(got[1].Missing, []string{"milestone"}) {
		t.Fatalf("%+v", got)
	}
}

func TestUnreviewedDecisions(t *testing.T) {
	now := time.Now()
	in := conflictFixture(Project{ID: "A"}, Project{ID: "S", Restricted: true})
	in.tasks = []tasks.Task{{ID: "T", Status: tasks.StatusClosed}}
	d := Decision{ID: "D", Date: now.AddDate(0, 0, -4), ProjectIDs: []string{"A"}, TaskIDs: []string{"T", "hidden"}}
	in.decisions = []Decision{d}
	got := in.evaluate(now)
	if len(got) != 1 || got[0].Kind != "decision_not_reviewed" || got[0].DecisionID != "D" || !slices.Equal(got[0].TaskIDs, []string{"T"}) {
		t.Fatalf("%+v", got)
	}
	for _, change := range []func(*Decision){
		func(d *Decision) { d.Date = now.AddDate(0, 0, -3) },
		func(d *Decision) { d.ReviewedAt = &now },
		func(d *Decision) { d.SupersededBy = "other" },
		func(d *Decision) { d.ProjectIDs = []string{"A", "S"} },
		func(d *Decision) { d.TaskIDs = []string{"hidden"} },
	} {
		x := d
		change(&x)
		in.decisions = []Decision{x}
		if got := in.evaluate(now); len(got) != 0 {
			t.Errorf("%+v: %+v", x, got)
		}
	}
}

func TestOverloadWeeks(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 3, 28, 12, 0, 0, 0, loc)
	start := time.Date(2027, 3, 22, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 56)
	in := conflictFixture(Project{ID: "A"})
	in.people = map[string]bool{"a@example.com": true}
	for j, date := range []time.Time{start, start.Add(-time.Second), start.AddDate(0, 0, 7).Add(-time.Second), end.Add(-time.Second), end} {
		due := date.UTC()
		for i := range 16 {
			x := tasks.Task{ID: fmt.Sprintf("%d-%02d", j, i), Deadline: &due, LinkedProjectID: "A", OwnerEmail: "A@example.com", Responsible: []tasks.Person{{Email: "a@example.com"}, {Email: "outside@example.com"}}}
			if j == 0 && i == 15 {
				x.Restricted = true
			}
			if j == 2 && i > 0 {
				x.ProjectRestricted = true
			}
			in.tasks = append(in.tasks, x)
		}
	}
	got := in.evaluate(now)
	if len(got) != 2 || got[0].WeekStart != "2027-03-22" || got[1].WeekStart != "2027-05-10" {
		t.Fatalf("%+v", got)
	}
	for _, x := range got {
		if x.Kind != "overload" || x.Count != 16 || len(x.TaskIDs) != 16 || x.Person != "a@example.com" || !slices.IsSorted(x.TaskIDs) || !slices.Equal(x.ProjectIDs, []string{"A"}) {
			t.Errorf("%+v", x)
		}
	}
	in.tasks[32].Status = tasks.StatusClosed
	in.tasks[48].Deadline = nil
	if got := in.evaluate(now); len(got) != 0 {
		t.Fatalf("threshold: %+v", got)
	}
}
