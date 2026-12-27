package onecaudit

import (
	"testing"
	"time"
)

func TestNextStep(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	obj := func(id, status string, prio int, age int, stages ...int) Object {
		return Object{ID: id, Key: "Document." + id, Status: status, Priority: prio,
			CreatedAt: t0.Add(time.Duration(age) * time.Hour), StagesDone: stages}
	}
	check := func(id, status string, n, owner, agent int) Check {
		return Check{ID: id, Status: status, N: n, OwnerPriority: owner, AgentPriority: agent}
	}
	cases := []struct {
		name  string
		items []QueueItem
		want  Step
	}{
		{"empty", nil, Step{Kind: StepIdle}},
		{"only waiting", []QueueItem{
			{Object: obj("A", StatusPlanReview, 50, 0)},
			{Object: obj("B", StatusConclusionsReview, 50, 1)},
			{Object: obj("C", StatusAccepted, 50, 2)},
		}, Step{Kind: StepIdle}},
		{"queued starts at stage 0", []QueueItem{{Object: obj("A", StatusQueued, 50, 0)}},
			Step{Kind: "stage0", ObjectID: "A", Object: "Document.A"}},
		{"studying goes before a new object", []QueueItem{
			{Object: obj("Q", StatusQueued, 1, 0)},
			{Object: obj("S", StatusStudying, 50, 1, 0, 1)},
		}, Step{Kind: "stage2", ObjectID: "S", Object: "Document.S"}},
		{"plan after stages 0-3", []QueueItem{{Object: obj("S", StatusStudying, 50, 0, 0, 1, 2, 3)}},
			Step{Kind: "stage4", ObjectID: "S", Object: "Document.S"}},
		{"plan written, no checks proposed yet", []QueueItem{{Object: obj("S", StatusStudying, 50, 0, 0, 1, 2, 3, 4)}},
			Step{Kind: "stage4", ObjectID: "S", Object: "Document.S"}},
		{"plan waits: next object is studied", []QueueItem{
			{Object: obj("P", StatusPlanReview, 1, 0, 0, 1, 2, 3, 4)},
			{Object: obj("Q", StatusQueued, 50, 1)},
		}, Step{Kind: "stage0", ObjectID: "Q", Object: "Document.Q"}},
		{"check before studying", []QueueItem{
			{Object: obj("S", StatusStudying, 1, 0, 0)},
			{Object: obj("C", StatusChecking, 50, 1), Pending: []Check{check("c1", CheckApproved, 1, 0, 0)}},
		}, Step{Kind: StepCheck, ObjectID: "C", Object: "Document.C", CheckID: "c1"}},
		{"owner priority, then agent, then order", []QueueItem{
			{Object: obj("C", StatusChecking, 50, 0), Pending: []Check{
				check("c1", CheckApproved, 1, 0, 1),
				check("c2", CheckApproved, 2, 3, 1),
				check("c3", CheckApproved, 3, 0, 0),
				check("c4", CheckApproved, 4, 1, 5),
				check("c5", CheckApproved, 5, 1, 2),
				check("c6", CheckProposed, 6, 1, 1),
			}},
		}, Step{Kind: StepCheck, ObjectID: "C", Object: "Document.C", CheckID: "c5"}},
		{"conclusions when no approved check is left", []QueueItem{
			{Object: obj("C", StatusChecking, 50, 0), Pending: []Check{check("c1", CheckRejected, 1, 0, 0)}},
			{Object: obj("S", StatusStudying, 1, 1)},
		}, Step{Kind: StepConclusions, ObjectID: "C", Object: "Document.C"}},
		{"dropped is passed over in every status", []QueueItem{
			{Object: obj("D", StatusDropped, 1, 0)},
			{Object: obj("Q", StatusQueued, 50, 1)},
		}, Step{Kind: "stage0", ObjectID: "Q", Object: "Document.Q"}},
		{"only dropped: idle", []QueueItem{
			{Object: obj("D", StatusDropped, 1, 0, 0, 1)},
		}, Step{Kind: StepIdle}},
		{"queue priority then age", []QueueItem{
			{Object: obj("Old", StatusQueued, 50, 0)},
			{Object: obj("Urgent", StatusQueued, 10, 5)},
			{Object: obj("Older", StatusQueued, 10, 1)},
		}, Step{Kind: "stage0", ObjectID: "Older", Object: "Document.Older"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NextStep(c.items); got != c.want {
				t.Errorf("NextStep = %+v, want %+v", got, c.want)
			}
		})
	}
}
