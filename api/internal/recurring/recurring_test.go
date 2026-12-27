package recurring

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestValidSchedule(t *testing.T) {
	for _, s := range []string{ScheduleDaily, ScheduleWeekdays, ScheduleWeekly} {
		if !ValidSchedule(s) {
			t.Errorf("ValidSchedule(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "monthly", "yearly", "Daily", "weekday"} {
		if ValidSchedule(s) {
			t.Errorf("ValidSchedule(%q) = true, want false", s)
		}
	}
}

func TestFiresOn(t *testing.T) {
	// 0=Sun .. 6=Sat (time.Weekday). Reference: 2026-05-25 is a Monday.
	tests := []struct {
		name     string
		schedule string
		weekday  int // only meaningful for weekly
		on       time.Weekday
		want     bool
	}{
		{"daily fires Monday", ScheduleDaily, 0, time.Monday, true},
		{"daily fires Sunday", ScheduleDaily, 0, time.Sunday, true},
		{"daily fires Saturday", ScheduleDaily, 0, time.Saturday, true},

		{"weekdays fires Monday", ScheduleWeekdays, 0, time.Monday, true},
		{"weekdays fires Friday", ScheduleWeekdays, 0, time.Friday, true},
		{"weekdays skips Saturday", ScheduleWeekdays, 0, time.Saturday, false},
		{"weekdays skips Sunday", ScheduleWeekdays, 0, time.Sunday, false},

		{"weekly fires on matching weekday", ScheduleWeekly, int(time.Wednesday), time.Wednesday, true},
		{"weekly skips non-matching weekday", ScheduleWeekly, int(time.Wednesday), time.Thursday, false},
		{"weekly Sunday=0 matches", ScheduleWeekly, 0, time.Sunday, true},

		{"unknown schedule never fires", "monthly", 0, time.Monday, false},
		{"empty schedule never fires", "", 0, time.Monday, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := Recurring{Schedule: tc.schedule, Weekday: tc.weekday}
			if got := FiresOn(r, tc.on); got != tc.want {
				t.Errorf("FiresOn(%s, %v) = %v, want %v", tc.schedule, tc.on, got, tc.want)
			}
		})
	}
}

func TestParseDeadline(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 5, 29, 8, 30, 12, 0, loc) // the clock-time of `now` must be ignored

	got, err := parseDeadline("14:45", now, loc)
	if err != nil {
		t.Fatalf("parseDeadline returned error: %v", err)
	}
	want := time.Date(2026, 5, 29, 14, 45, 0, 0, loc)
	if !got.Equal(want) {
		t.Errorf("parseDeadline = %v, want %v (date from now, clock from HH:MM)", got, want)
	}
}

func TestParseDeadline_Invalid(t *testing.T) {
	for _, bad := range []string{"", "25:00", "9am", "14:60", "noon"} {
		if _, err := parseDeadline(bad, time.Now(), time.UTC); err == nil {
			t.Errorf("parseDeadline(%q) expected error, got nil", bad)
		}
	}
}

func TestBuildTask(t *testing.T) {
	deadline := time.Date(2026, 5, 29, 9, 0, 0, 0, time.UTC)
	rec := Recurring{
		ID:          "rec1",
		Title:       "Daily standup notes",
		Why:         "keep the team synced",
		Priority:    "medium",
		Steps:       []string{"collect updates", "", "post summary"}, // blank must be dropped
		Responsible: []tasks.Person{{Email: "a@x", Name: "A"}},
		CreatedBy:   "chief@x",
	}

	got := buildTask(rec, deadline, "U1", tasks.ReviewerOrg{})

	if got.Status != tasks.StatusDraft {
		t.Errorf("spawned task status = %q, want %q (recurring tasks start in draft)", got.Status, tasks.StatusDraft)
	}
	if got.RecurringID != "rec1" {
		t.Errorf("RecurringID = %q, want rec1", got.RecurringID)
	}
	if got.CreatedBy != "chief@x" {
		t.Errorf("CreatedBy = %q, want the routine's author chief@x", got.CreatedBy)
	}
	if got.UnitID != "U1" {
		t.Errorf("UnitID = %q, want U1", got.UnitID)
	}
	if got.Deadline == nil || !got.Deadline.Equal(deadline) {
		t.Errorf("Deadline = %v, want %v", got.Deadline, deadline)
	}
	if len(got.Steps) != 2 {
		t.Fatalf("Steps len = %d, want 2 (blank dropped)", len(got.Steps))
	}
	if got.Steps[0].Title != "collect updates" || got.Steps[1].Title != "post summary" {
		t.Errorf("step titles = %q/%q", got.Steps[0].Title, got.Steps[1].Title)
	}
	if got.Steps[0].ID == "" || got.Steps[0].ID == got.Steps[1].ID {
		t.Errorf("steps must get unique non-empty ids, got %q/%q", got.Steps[0].ID, got.Steps[1].ID)
	}
	// Single seed history entry pointing at draft.
	if len(got.History) != 1 || got.History[0].To != tasks.StatusDraft {
		t.Errorf("history = %+v, want one entry To=draft", got.History)
	}
	// Non-nil slices so the JSON encodes [] not null.
	if got.Watchers == nil || got.Checkins == nil || got.Escalations == nil || got.Comments == nil {
		t.Error("expected non-nil empty slices for watchers/checkins/escalations/comments")
	}
}

func TestBuildTask_NilResponsibleBecomesEmptySlice(t *testing.T) {
	got := buildTask(Recurring{ID: "r", Title: "t"}, time.Now(), "", tasks.ReviewerOrg{})
	if got.Responsible == nil {
		t.Error("Responsible must be a non-nil empty slice, got nil")
	}
	if len(got.Responsible) != 0 {
		t.Errorf("Responsible len = %d, want 0", len(got.Responsible))
	}
}

func TestBuildTask_NoAuthorFallsBackToSystem(t *testing.T) {
	got := buildTask(Recurring{ID: "r", Title: "t"}, time.Now(), "", tasks.ReviewerOrg{})
	if got.CreatedBy != "system" {
		t.Errorf("CreatedBy = %q, want system for a spec with no author", got.CreatedBy)
	}
}

type fakeOrg map[string]string

func (f fakeOrg) UnitOfEmail(email string) string { return f[email] }

func TestUnitFor(t *testing.T) {
	org := fakeOrg{"a@x": "UA", "author@x": "UAUTH"}
	w := (&Worker{}).WithOrgTree(org)
	tests := []struct {
		name string
		rec  Recurring
		want string
	}{
		{"backfilled unit wins", Recurring{OwnerUnitID: "UO", Responsible: []tasks.Person{{Email: "a@x"}}}, "UO"},
		{"first placeable responsible", Recurring{Responsible: []tasks.Person{{Email: "ghost@x"}, {Email: "a@x"}}, CreatedBy: "author@x"}, "UA"},
		{"falls back to the author", Recurring{Responsible: []tasks.Person{{Email: "ghost@x"}}, CreatedBy: "author@x"}, "UAUTH"},
		{"nobody placeable stays unrouted", Recurring{CreatedBy: "ghost@x"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := w.unitFor(tc.rec); got != tc.want {
				t.Errorf("unitFor = %q, want %q", got, tc.want)
			}
		})
	}
	if got := (&Worker{}).unitFor(Recurring{CreatedBy: "author@x"}); got != "" {
		t.Errorf("no org tree: unitFor = %q, want empty", got)
	}
}

func TestVisibleTo(t *testing.T) {
	rs := []Recurring{
		{ID: "mine", CreatedBy: "me@x"},
		{ID: "onme", CreatedBy: "chief@x", Responsible: []tasks.Person{{Email: "ME@x"}}},
		{ID: "owned", CreatedBy: "chief@x", OwnerEmail: "me@x"},
		{ID: "other", CreatedBy: "chief@x", Responsible: []tasks.Person{{Email: "b@x"}}},
	}
	ids := func(in []Recurring) []string {
		out := []string{}
		for _, r := range in {
			out = append(out, r.ID)
		}
		return out
	}

	emp := &httpx.Claims{Email: "me@x"}
	if got := ids(visibleTo(emp, rs)); len(got) != 3 || got[0] != "mine" || got[1] != "onme" || got[2] != "owned" {
		t.Errorf("employee sees %v, want [mine onme owned]", got)
	}
	chief := &httpx.Claims{Email: "chief@x", Scope: []string{"U1"}}
	if got := visibleTo(chief, rs); len(got) != 4 {
		t.Errorf("chief sees %d routines, want all 4", len(got))
	}
	if got := visibleTo(nil, rs); len(got) != 0 {
		t.Errorf("no claims sees %d routines, want 0", len(got))
	}
}

func TestAssignable(t *testing.T) {
	h := (&Handler{}).WithOrgTree(fakeOrg{"a@x": "UA", "b@x": "UB"})
	a := []tasks.Person{{Email: "a@x"}}
	b := []tasks.Person{{Email: "b@x"}}
	self := []tasks.Person{{Email: "ME@x"}}

	emp := &httpx.Claims{Email: "me@x"}
	chief := &httpx.Claims{Email: "me@x", Scope: []string{"UA"}}
	admin := &httpx.Claims{Email: "me@x", SystemRole: "admin"}

	tests := []struct {
		name       string
		c          *httpx.Claims
		next, prev []tasks.Person
		want       bool
	}{
		{"employee on self", emp, self, nil, true},
		{"employee on nobody", emp, nil, nil, true},
		{"employee on a colleague", emp, a, nil, false},
		{"chief inside scope", chief, a, nil, true},
		{"chief outside scope", chief, b, nil, false},
		{"chief keeps an existing assignee", chief, b, b, true},
		{"admin anywhere", admin, b, nil, true},
		{"admin on an unplaced person", admin, []tasks.Person{{Email: "ghost@x"}}, nil, true},
		{"chief on an unplaced person", chief, []tasks.Person{{Email: "ghost@x"}}, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := h.assignable(tc.c, tc.next, tc.prev); got != tc.want {
				t.Errorf("assignable = %v, want %v", got, tc.want)
			}
		})
	}
	if (&Handler{}).assignable(chief, a, nil) {
		t.Error("no org tree: a chief must not be able to assign others")
	}
}
