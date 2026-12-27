package analytics

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestAcceptanceStats(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-30 * 24 * time.Hour)
	at := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	accepted := at(1)
	doer := []tasks.Person{{Email: "doer@x"}}

	all := []tasks.Task{
		// Returned once for missing data, accepted in round 2.
		{CreatedBy: "boss@x", Responsible: doer, Status: tasks.StatusAwaitingStart, AcceptedAt: &accepted, Acceptance: []tasks.AcceptanceEvent{
			{Kind: tasks.AcceptanceSent, Round: 1, By: "boss@x", At: at(10)},
			{Kind: tasks.AcceptanceReturned, Round: 1, By: "doer@x", At: at(8), Reason: tasks.ReturnMissingData},
			{Kind: tasks.AcceptanceSent, Round: 2, By: "boss@x", At: at(5)},
			{Kind: tasks.AcceptanceAccepted, Round: 2, By: "doer@x", At: at(1)},
		}},
		// Accepted first time.
		{CreatedBy: "boss@x", Responsible: doer, Status: tasks.StatusInProgress, AcceptedAt: &accepted, Acceptance: []tasks.AcceptanceEvent{
			{Kind: tasks.AcceptanceSent, Round: 1, By: "boss@x", At: at(4)},
			{Kind: tasks.AcceptanceAccepted, Round: 1, By: "doer@x", At: at(1)},
		}},
		// Waiting for the doer now.
		{CreatedBy: "boss@x", Responsible: doer, Status: tasks.StatusAwaitingAcceptance, Acceptance: []tasks.AcceptanceEvent{
			{Kind: tasks.AcceptanceSent, Round: 1, By: "boss@x", At: at(2)},
		}},
		// Before the window: not counted.
		{CreatedBy: "boss@x", Responsible: doer, Status: tasks.StatusDraft, Acceptance: []tasks.AcceptanceEvent{
			{Kind: tasks.AcceptanceSent, Round: 1, By: "boss@x", At: cutoff.Add(-2 * time.Hour)},
			{Kind: tasks.AcceptanceReturned, Round: 1, By: "doer@x", At: cutoff.Add(-time.Hour), Reason: tasks.ReturnUnclear},
		}},
	}

	a := acceptanceStats(all, "boss@x", cutoff).AsAuthor
	if a.Accepted != 2 || a.FirstPass != 1 || a.Returns != 1 || a.ByReason[tasks.ReturnMissingData] != 1 || a.ByReason[tasks.ReturnUnclear] != 0 {
		t.Errorf("author = %+v", a)
	}
	d := acceptanceStats(all, "DOER@x", cutoff).AsDoer
	if d.Accepted != 2 || d.Returned != 1 || d.Pending != 1 {
		t.Errorf("doer = %+v", d)
	}
	// Decisions took 2h, 4h and 3h: the median is 3h.
	if d.MedianDecisionHours == nil || *d.MedianDecisionHours != 3 {
		t.Errorf("median = %v", d.MedianDecisionHours)
	}
	if d := acceptanceStats(nil, "x@x", cutoff).AsDoer; d.MedianDecisionHours != nil {
		t.Errorf("no decisions, no median")
	}
}
