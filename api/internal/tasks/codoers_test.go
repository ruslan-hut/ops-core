package tasks

import (
	"strings"
	"testing"
)

// overseesYulia is an author who manages yulia@x's work and nobody else's.
var overseesYulia = ReviewerOrg{Oversees: func(email string) bool { return strings.EqualFold(email, "yulia@x") }}

func TestHandedOffReviewer(t *testing.T) {
	own := Task{
		CreatedBy:   "boss@x",
		Responsible: []Person{{Email: "boss@x"}},
		History:     []HistoryItem{{To: StatusDraft, By: "boss@x", ByName: "Boss"}},
	}
	if rev := handedOffReviewer(own, []Person{{Email: "yulia@x"}}, overseesYulia); rev == nil || rev.Email != "boss@x" || rev.Name != "Boss" {
		t.Errorf("handing own task to someone on their team: got %+v, want the author", rev)
	}
	if rev := handedOffReviewer(own, []Person{{Email: "peer@x"}}, overseesYulia); rev != nil {
		t.Errorf("handing own task to a colleague they don't manage: got %+v, want none", rev)
	}
	if rev := handedOffReviewer(own, []Person{{Email: "boss@x"}, {Email: "yulia@x"}}, overseesYulia); rev != nil {
		t.Errorf("author still doing it: got %+v, want none", rev)
	}
	given := Task{CreatedBy: "boss@x", Responsible: []Person{{Email: "dev@x"}}}
	if rev := handedOffReviewer(given, []Person{{Email: "yulia@x"}}, overseesYulia); rev != nil {
		t.Errorf("author was not doing it (reviewer deliberately empty): got %+v, want none", rev)
	}
	reviewed := own
	reviewed.Reviewer = &Person{Email: "lead@x"}
	if rev := handedOffReviewer(reviewed, []Person{{Email: "yulia@x"}}, overseesYulia); rev != nil {
		t.Errorf("reviewer already set: got %+v, want none", rev)
	}
	ops := own
	ops.Tags = []string{OpsTag}
	if rev := handedOffReviewer(ops, []Person{{Email: "yulia@x"}}, overseesYulia); rev != nil {
		t.Errorf("ops task: got %+v, want none", rev)
	}
	withLead := overseesYulia
	withLead.LeadOf = func(email string) string {
		if strings.EqualFold(email, "peer@x") {
			return "lead@x"
		}
		return ""
	}
	if rev := handedOffReviewer(own, []Person{{Email: "peer@x"}}, withLead); rev == nil || rev.Email != "lead@x" {
		t.Errorf("handing own task to a colleague with a team lead: got %+v, want the lead", rev)
	}
	closed := own
	closed.Restricted = true
	if rev := handedOffReviewer(closed, []Person{{Email: "peer@x"}}, withLead); rev != nil {
		t.Errorf("a task closed on its own gains no team lead: got %+v", rev)
	}
}
