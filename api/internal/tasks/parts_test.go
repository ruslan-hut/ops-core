package tasks

import (
	"slices"
	"strings"
	"testing"
)

// The counts a job reports must not depend on who is asking: that is the whole
// point of counting on the server. A reader who sees one part of three still
// has to be told there are three.
func TestPartsSummaryCountsWhatTheReaderCantSee(t *testing.T) {
	kids := []Task{
		{ID: "a", Status: StatusClosed},
		{ID: "b", Status: StatusInProgress},
		{ID: "c", Status: StatusDraft},
		{ID: "d", Status: StatusArchived},
	}
	cases := []struct {
		name                            string
		see                             func(Task) bool
		rows, total, done, open, hidden int
	}{
		{"everything", func(Task) bool { return true }, 3, 3, 1, 2, 0},
		{"one part", func(k Task) bool { return k.ID == "a" }, 1, 3, 1, 2, 2},
		{"nothing", func(Task) bool { return false }, 0, 3, 1, 2, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := partsSummary(kids, c.see)
			if len(got.Parts) != c.rows {
				t.Errorf("rows = %d, want %d", len(got.Parts), c.rows)
			}
			if got.Total != c.total || got.Done != c.done || got.Open != c.open || got.Hidden != c.hidden {
				t.Errorf("total/done/open/hidden = %d/%d/%d/%d, want %d/%d/%d/%d",
					got.Total, got.Done, got.Open, got.Hidden, c.total, c.done, c.open, c.hidden)
			}
		})
	}
}

// An archived part is off the job — it neither holds the job open nor counts
// as finished work.
func TestPartsSummaryDropsArchived(t *testing.T) {
	got := partsSummary([]Task{{ID: "a", Status: StatusArchived}}, func(Task) bool { return true })
	if got.Total != 0 || got.Done != 0 || got.Open != 0 || len(got.Parts) != 0 {
		t.Errorf("archived part counted: %+v", got)
	}
}

func TestFinishesIsTheTwoEndStates(t *testing.T) {
	for _, s := range []string{StatusClosed, StatusAwaitingReview} {
		if !finishes(s) {
			t.Errorf("%s should finish the work", s)
		}
	}
	for _, s := range []string{StatusDraft, StatusAwaitingStart, StatusInProgress, StatusBlocked, StatusArchived} {
		if finishes(s) {
			t.Errorf("%s shouldn't finish the work", s)
		}
	}
}

// Following the job is about reading it: whoever is named on it in any role
// already can, and is not listed a second time.
func TestDoersToFollowSkipsWhoeverIsOnTheJob(t *testing.T) {
	job := Task{
		CreatedBy:    "boss@x",
		OwnerEmail:   "owner@x",
		Responsible:  []Person{{Email: "lead@x"}},
		Participants: []Person{{Email: "Watching@X"}},
		Watchers:     []Person{{Email: "obs@x"}},
		Reviewer:     &Person{Email: "rev@x"},
	}
	doers := []Person{
		{Email: "boss@x"}, {Email: "owner@x"}, {Email: "lead@x"},
		{Email: "watching@x"}, {Email: "obs@x"}, {Email: "rev@x"},
		{Email: ""}, {Email: "New@X", Name: "New"}, {Email: "new@x"},
	}
	got := doersToFollow(job, doers)
	if len(got) != 1 || got[0].Email != "New@X" {
		t.Fatalf("got %+v, want only New@X", got)
	}
}

// One rule of subordination: the job's holder checks its parts, whoever filed
// them.
func TestPartReviewerIsTheJobsHolder(t *testing.T) {
	job := Task{
		CreatedBy:   "boss@x",
		Responsible: []Person{{Email: "coord@x", Name: "Coord"}},
		Reviewer:    &Person{Email: "qa@x"},
	}
	cases := []struct {
		name  string
		job   Task
		doers []Person
		want  string
	}{
		{"the holder", job, []Person{{Email: "dev@x"}}, "coord@x"},
		{"the holder doing the part: the job's reviewer next", job, []Person{{Email: "COORD@x"}}, "qa@x"},
		{"neither: the ordinary default", Task{CreatedBy: "boss@x",
			Responsible: []Person{{Email: "dev@x"}}}, []Person{{Email: "dev@x"}}, ""},
		{"a second holder when the first does the part", Task{Responsible: []Person{
			{Email: "coord@x"}, {Email: "second@x"}}}, []Person{{Email: "coord@x"}}, "second@x"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := partReviewer(c.job, c.doers)
			if c.want == "" {
				if got != nil {
					t.Fatalf("got %s, want the default", got.Email)
				}
				return
			}
			if got == nil || !strings.EqualFold(got.Email, c.want) {
				t.Fatalf("got %v, want %s", got, c.want)
			}
		})
	}
}

// What a part copies to know who holds it above.
func TestJobHolders(t *testing.T) {
	both := Task{CreatedBy: "Boss@X", Responsible: []Person{{Email: "Coord@X"}, {Email: "second@x"}}}
	if got := jobHolders(both); !slices.Equal(got, []string{"coord@x", "second@x"}) {
		t.Errorf("got %v, want its responsible, lower-cased", got)
	}
	// A job nobody is responsible for falls to its author, as responsibleFor
	// does on a task of its own.
	if got := jobHolders(Task{CreatedBy: "Boss@X"}); !slices.Equal(got, []string{"boss@x"}) {
		t.Errorf("got %v, want the author", got)
	}
	if got := parentLeads(nil); got != nil {
		t.Errorf("a task that is nobody's part carries nothing: %v", got)
	}
}
