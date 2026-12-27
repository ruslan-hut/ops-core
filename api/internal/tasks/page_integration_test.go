package tasks

import (
	"context"
	"fmt"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// A paged list walks every task of its half exactly once, in the half's order,
// and its total and the tally agree with the rules applied task by task.
func TestPageAndTally(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	day := func(n int) *time.Time { at := now.Add(time.Duration(n) * 24 * time.Hour); return &at }

	var all []Task
	add := func(task Task) {
		task.ID = fmt.Sprintf("T%02d", len(all)+1)
		task.Title = task.ID
		task.LinkedProjectID = "P1"
		task.CreatedAt = now
		if task.UpdatedAt.IsZero() {
			task.UpdatedAt = now
		}
		all = append(all, task)
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	add(Task{Status: StatusInProgress, Deadline: day(3)})
	add(Task{Status: StatusInProgress})
	add(Task{Status: StatusBlocked, Deadline: day(-2)})
	add(Task{Status: StatusAwaitingReview, Deadline: day(-5)})
	add(Task{Status: StatusDraft, Deadline: day(1)})
	add(Task{Status: StatusInProgress, Deadline: day(-1)})
	add(Task{Status: StatusClosed, Deadline: day(-9), History: []HistoryItem{
		{From: StatusInProgress, To: StatusClosed, At: *day(-4)},
		{From: StatusClosed, To: StatusInProgress, At: *day(-3)},
		{From: StatusInProgress, To: StatusClosed, At: *day(-1)},
	}})
	add(Task{Status: StatusClosed, History: []HistoryItem{{From: StatusInProgress, To: StatusClosed, At: *day(-6)}}})
	add(Task{Status: StatusArchived, UpdatedAt: *day(-2)}) // no history: counts from its update
	add(Task{Status: StatusClosed, History: []HistoryItem{{From: StatusInProgress, To: StatusClosed, At: *day(-3)}}})
	// Another project's work stays out.
	other := Task{ID: "X1", Title: "x", Status: StatusInProgress, LinkedProjectID: "P2", CreatedAt: now, UpdatedAt: now}
	if err := repo.Insert(ctx, other); err != nil {
		t.Fatal(err)
	}

	q := Query{LinkedProjectID: "P1"}
	walk := func(state string, limit int64) ([]string, int64) {
		t.Helper()
		var ids []string
		var total int64
		for off := int64(0); ; off += limit {
			page, err := repo.Page(ctx, q, ListPage{State: state, Offset: off, Limit: limit})
			if err != nil {
				t.Fatal(err)
			}
			total = page.Total
			for _, x := range page.Items {
				ids = append(ids, x.ID)
			}
			if int64(len(page.Items)) < limit {
				return ids, total
			}
		}
	}

	// Nearest deadline first, undated last.
	active, total := walk(PageActive, 2)
	if want := []string{"T04", "T03", "T06", "T05", "T01", "T02"}; !slices.Equal(active, want) || total != 6 {
		t.Errorf("active = %v (total %d), want %v (6)", active, total, want)
	}
	// Last move into the status, newest first: a reopened and closed again task by
	// its last close.
	closed, total := walk(PageClosed, 3)
	if want := []string{"T07", "T09", "T10", "T08"}; !slices.Equal(closed, want) || total != 4 {
		t.Errorf("closed = %v (total %d), want %v (4)", closed, total, want)
	}

	got, err := repo.Tally(ctx, q, now)
	if err != nil {
		t.Fatal(err)
	}
	var want Tally
	for _, x := range all {
		want.Total++
		switch x.Status {
		case StatusClosed:
			want.Closed++
		case StatusArchived:
			want.Archived++
		case StatusBlocked:
			want.Blocked++
		}
		if x.OverdueForDoer(now) {
			want.Overdue++
		}
		if x.Deadline != nil && x.DeadlineOnDoer() && (want.NearestDeadline == nil || x.Deadline.Before(*want.NearestDeadline)) {
			want.NearestDeadline = x.Deadline
		}
	}
	if got.Total != want.Total || got.Closed != want.Closed || got.Archived != want.Archived || got.Blocked != want.Blocked || got.Overdue != want.Overdue ||
		got.NearestDeadline == nil || !got.NearestDeadline.Equal(*want.NearestDeadline) {
		t.Errorf("tally = %+v, want %+v", got, want)
	}

	empty, err := repo.Tally(ctx, Query{LinkedProjectID: "none"}, now)
	if err != nil || empty != (Tally{}) {
		t.Errorf("empty tally = %+v, %v", empty, err)
	}

	// A deadline window keeps [from, before).
	page, err := repo.Page(ctx, Query{LinkedProjectID: "P1", DeadlineNotBefore: day(-2), DeadlineBefore: day(3)}, ListPage{State: PageActive, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, x := range page.Items {
		ids = append(ids, x.ID)
	}
	if want := []string{"T03", "T06", "T05"}; !slices.Equal(ids, want) {
		t.Errorf("window = %v, want %v", ids, want)
	}
}

// The list a page reads is the list GET /tasks reads: a visibility rule narrows
// the page and its total alike.
func TestPageKeepsVisibility(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for i, task := range []Task{
		{UnitID: "mine"},
		{UnitID: "other"},
		{UnitID: "other", Responsible: []Person{{Email: "me@x"}}},
		{UnitID: "mine", Restricted: true},
	} {
		task.ID = fmt.Sprintf("T%d", i)
		task.Title, task.Status, task.LinkedProjectID = task.ID, StatusInProgress, "P1"
		task.CreatedAt, task.UpdatedAt = now, now
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	c := &httpx.Claims{Email: "me@x", UnitID: "mine", Dept: []string{"mine"}}
	page, err := repo.Page(ctx, Query{LinkedProjectID: "P1", Visibility: VisibilityFor(c, nil)}, ListPage{State: PageActive, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, x := range page.Items {
		if !CanView(c, x) {
			t.Errorf("page holds %s the caller can't open", x.ID)
		}
		ids = append(ids, x.ID)
	}
	slices.Sort(ids)
	if want := []string{"T0", "T2"}; !slices.Equal(ids, want) || page.Total != 2 {
		t.Errorf("page = %v (total %d), want %v (2)", ids, page.Total, want)
	}
}

func TestParseListPage(t *testing.T) {
	for _, c := range []struct {
		query string
		want  ListPage
		bad   bool
	}{
		{"", ListPage{State: PageActive, Limit: 25}, false},
		{"state=closed&offset=50&limit=10", ListPage{State: PageClosed, Offset: 50, Limit: 10}, false},
		{"limit=1000", ListPage{State: PageActive, Limit: 100}, false},
		{"state=open", ListPage{}, true},
		{"offset=-1", ListPage{}, true},
		{"limit=0", ListPage{}, true},
		{"limit=x", ListPage{}, true},
	} {
		got, err := ParseListPage(httptest.NewRequest("GET", "/?"+c.query, nil))
		if (err != nil) != c.bad || (!c.bad && got != c.want) {
			t.Errorf("%q: got %+v, %v", c.query, got, err)
		}
	}
}
