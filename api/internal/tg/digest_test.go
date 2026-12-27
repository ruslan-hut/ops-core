package tg

import (
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestDigestFor_Buckets(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 6, 15, 8, 30, 0, 0, loc)
	past := now.Add(-24 * time.Hour)
	laterToday := now.Add(6 * time.Hour)
	nextWeek := now.Add(5 * 24 * time.Hour)

	me := tasks.Person{Email: "me@x"}
	other := tasks.Person{Email: "other@x"}

	all := []tasks.Task{
		{Title: "over", Status: tasks.StatusInProgress, Responsible: []tasks.Person{me}, Deadline: &past},
		{Title: "today", Status: tasks.StatusInProgress, Responsible: []tasks.Person{me}, Deadline: &laterToday},
		{Title: "week", Status: tasks.StatusInProgress, Responsible: []tasks.Person{me}, Deadline: &nextWeek},
		{Title: "review", Status: tasks.StatusAwaitingReview, CreatedBy: "boss@x", Reviewer: &me, Responsible: []tasks.Person{other}},
		{Title: "blocked", Status: tasks.StatusBlocked, Responsible: []tasks.Person{me}},
		// Noise that must not count:
		{Title: "legacy review", Status: tasks.StatusAwaitingReview, CreatedBy: "me@x", Responsible: []tasks.Person{other}},
		{Title: "closed", Status: tasks.StatusClosed, Responsible: []tasks.Person{me}, Deadline: &past},
		{Title: "foreign", Status: tasks.StatusInProgress, Responsible: []tasks.Person{other}, Deadline: &past},
		{Title: "someone else signs off", Status: tasks.StatusAwaitingReview, CreatedBy: "me@x", Reviewer: &other, Responsible: []tasks.Person{other}},
	}

	d := digestFor(all, "me@x", now)
	if d.Overdue != 1 || d.DueToday != 1 || d.ReviewMine != 1 || d.Blocked != 1 {
		t.Errorf("got %+v, want 1/1/1/1", d)
	}
	// Top lines: overdue first, then due-today; the next-week task and
	// noise never appear.
	if len(d.TopLines) != 2 || d.TopLines[0] != "over" || d.TopLines[1] != "today" {
		t.Errorf("top lines = %v", d.TopLines)
	}
	if !digestFor(all, "", now).empty() {
		t.Error("empty email must produce an empty digest")
	}
	if !digestFor(nil, "me@x", now).empty() {
		t.Error("no tasks must produce an empty digest")
	}
}

func TestDigestFor_BlockedOverdueClaimsOverdueOnly(t *testing.T) {
	now := time.Date(2026, 6, 15, 8, 30, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	all := []tasks.Task{{
		Title: "x", Status: tasks.StatusBlocked,
		Responsible: []tasks.Person{{Email: "me@x"}},
		Deadline:    &past,
	}}
	d := digestFor(all, "me@x", now)
	if d.Overdue != 1 || d.Blocked != 0 {
		t.Errorf("blocked+overdue must count once as overdue: %+v", d)
	}
}

func TestInQuietHours(t *testing.T) {
	loc := time.UTC
	b := &Bot{loc: loc, quiet: func() (int, int) { return 21, 8 }}
	at := func(h int) time.Time { return time.Date(2026, 6, 15, h, 30, 0, 0, loc) }

	for _, h := range []int{21, 23, 0, 3, 7} {
		if !b.inQuietHours(at(h)) {
			t.Errorf("%02d:30 must be quiet (21→8 wraps midnight)", h)
		}
	}
	for _, h := range []int{8, 12, 20} {
		if b.inQuietHours(at(h)) {
			t.Errorf("%02d:30 must be loud", h)
		}
	}

	disabled := &Bot{loc: loc, quiet: func() (int, int) { return 0, 0 }}
	if disabled.inQuietHours(at(3)) {
		t.Error("from==to must disable quiet hours")
	}
	// Non-wrapping window.
	day := &Bot{loc: loc, quiet: func() (int, int) { return 13, 15 }}
	if !day.inQuietHours(at(14)) || day.inQuietHours(at(16)) {
		t.Error("non-wrapping window broken")
	}
	var nilBot *Bot
	if nilBot.inQuietHours(at(3)) {
		t.Error("nil receiver must be loud (no-op)")
	}
}

// digestOrg is a tree with one head: chief@x runs "sales" and its subunit
// "sales-east". Nobody else heads anything.
type digestOrg struct{}

func (digestOrg) UnitFor(string) string         { return "" }
func (digestOrg) LeadsUnit(string, string) bool { return false }
func (digestOrg) DepartmentFor(string) string   { return "" }
func (digestOrg) HeadsAnyUnit(ref string) bool {
	return ref == "chief-ref" || ref == "chief-admin-ref"
}
func (digestOrg) CoversUnit(ref, unit string) bool {
	return (ref == "chief-ref" || ref == "chief-admin-ref") && (unit == "sales" || unit == "sales-east")
}

func TestDeptCounts(t *testing.T) {
	now := time.Date(2026, 6, 15, 8, 30, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	later := now.Add(3 * time.Hour)
	other := tasks.Person{Email: "other@x"}
	chief := tasks.Person{Email: "chief@x"}
	all := []tasks.Task{
		{Status: tasks.StatusBlocked, UnitID: "sales", Responsible: []tasks.Person{other}, Deadline: &past}, // overdue beats blocked
		{Status: tasks.StatusInProgress, UnitID: "sales-east", Responsible: []tasks.Person{other}, Deadline: &later},
		{Status: tasks.StatusAwaitingReview, UnitID: "sales", Responsible: []tasks.Person{other}, Reviewer: &other, Deadline: &past}, // in review: not overdue
		{Status: tasks.StatusBlocked, UnitID: "sales", Responsible: []tasks.Person{other}},
		// Not asking for attention, or not the department's to report:
		{Status: tasks.StatusInProgress, UnitID: "sales", Responsible: []tasks.Person{other}},
		{Status: tasks.StatusBlocked, UnitID: "hr", Responsible: []tasks.Person{other}},
		{Status: tasks.StatusBlocked, UnitID: "sales", Responsible: []tasks.Person{other}, Restricted: true},
		{Status: tasks.StatusClosed, UnitID: "sales", Responsible: []tasks.Person{other}, Deadline: &past},
		// The chief's own task is in the sections, not repeated here:
		{Status: tasks.StatusBlocked, UnitID: "sales", Responsible: []tasks.Person{chief}},
	}
	b := &Bot{org: digestOrg{}}

	got := b.deptCountsFor(all, auth.User{Email: "chief@x", OneCRef: "chief-ref"}, now)
	want := deptCounts{Overdue: 1, DueToday: 1, Review: 1, Blocked: 1}
	if got != want {
		t.Errorf("chief = %+v, want %+v", got, want)
	}
	if got := b.deptCountsFor(all, auth.User{Email: "emp@x", OneCRef: "emp-ref"}, now); !got.empty() {
		t.Errorf("employee = %+v, want none", got)
	}
	if got := b.deptCountsFor(all, auth.User{Email: "admin@x", OneCRef: "admin-ref", SystemRole: auth.SysAdmin}, now); !got.empty() {
		t.Errorf("admin without a post = %+v, want none", got)
	}
	if got := b.deptCountsFor(all, auth.User{Email: "admin@x", SystemRole: auth.SysAdmin}, now); !got.empty() {
		t.Errorf("admin not linked to 1C = %+v, want none", got)
	}
	// Another head of the same unit: chief@x's blocked task isn't their own, so
	// it counts as the department's.
	wantAdmin := deptCounts{Overdue: 1, DueToday: 1, Review: 1, Blocked: 2}
	if got := b.deptCountsFor(all, auth.User{Email: "admin@x", OneCRef: "chief-admin-ref", SystemRole: auth.SysAdmin}, now); got != wantAdmin {
		t.Errorf("admin who heads a unit = %+v, want %+v", got, wantAdmin)
	}

	d := digestData{Dept: got}
	if d.empty() {
		t.Error("department counters alone must send the digest")
	}
	text := formatDigest(digestData{Dept: deptCounts{Overdue: 2, Blocked: 1}}, 0, nil)
	if !strings.Contains(text, "прострочено 2 · заблоковано 1") || strings.Contains(text, "на перевірці") {
		t.Errorf("digest text = %q", text)
	}
}
