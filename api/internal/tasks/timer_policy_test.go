package tasks

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// kyiv is Kyiv's winter offset: the dates below are all in November–December.
var kyiv = time.FixedZone("EET", 2*60*60)

func workWeek() TimerPolicy {
	return TimerPolicy{
		CapMinutes: 600, WorkEnd: 18 * time.Hour, Loc: kyiv,
		WorkDays: [7]bool{time.Monday: true, time.Tuesday: true, time.Wednesday: true, time.Thursday: true, time.Friday: true},
	}
}

// 2026-11-30 is a Monday.
func at(day, hour, minute int) time.Time { return time.Date(2026, 11, day, hour, minute, 0, 0, kyiv) }

func TestDayEndStop(t *testing.T) {
	p := workWeek()
	for _, c := range []struct {
		name       string
		start, now time.Time
		want       time.Time
		ok         bool
	}{
		{"started in the day, the day has ended", at(30, 10, 0), at(30, 18, 1), at(30, 18, 0), true},
		{"started before the day began", at(30, 6, 0), at(30, 18, 0), at(30, 18, 0), true},
		{"the day hasn't ended", at(30, 10, 0), at(30, 17, 59), time.Time{}, false},
		{"started after hours: overtime", at(30, 19, 0), at(30, 23, 0), time.Time{}, false},
		{"started right at the end: overtime", at(30, 18, 0), at(30, 23, 0), time.Time{}, false},
		{"on a day off: overtime", time.Date(2026, 11, 29, 10, 0, 0, 0, kyiv), at(30, 18, 30), time.Time{}, false},
		{"missed yesterday's end: still that end", time.Date(2026, 12, 1, 9, 0, 0, 0, kyiv), time.Date(2026, 12, 2, 8, 0, 0, 0, kyiv),
			time.Date(2026, 12, 1, 18, 0, 0, 0, kyiv), true},
	} {
		got, ok := p.dayEndStop(c.start.UTC(), c.now.UTC())
		if ok != c.ok || (ok && !got.Equal(c.want)) {
			t.Errorf("%s: %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
	if _, ok := (TimerPolicy{}).dayEndStop(at(30, 10, 0), at(30, 23, 0)); ok {
		t.Error("no working day configured: nothing stops")
	}
}

func TestTimerEntryCap(t *testing.T) {
	start := at(30, 6, 0).UTC()
	e := timerEntry("a@x", "A", " note ", start, start.Add(11*time.Hour), start.Add(11*time.Hour), 600)
	if e.Minutes != 600 || !e.Truncated || e.MeasuredMinutes != 660 || e.Source != TimeSourceTimer || e.Comment != "note" {
		t.Fatalf("over the cap: %+v", e)
	}
	if !e.EndedAt.Equal(start.Add(10 * time.Hour)) {
		t.Errorf("a cut span ends at the cap: %v", e.EndedAt)
	}
	e = timerEntry("a@x", "A", "", start, start.Add(90*time.Minute), start.Add(90*time.Minute), 600)
	if e.Minutes != 90 || e.Truncated || e.MeasuredMinutes != 0 {
		t.Fatalf("under the cap: %+v", e)
	}
	e = timerEntry("a@x", "A", "", start, start.Add(10*time.Hour), start.Add(10*time.Hour), 600)
	if e.Minutes != 600 || e.Truncated {
		t.Fatalf("exactly the cap is not cut: %+v", e)
	}
}

// timerTG records the Telegram end-of-day alerts; the rest of the notifier is
// not what these tests look at.
type timerTG struct {
	EscalationNotifier
	mu   sync.Mutex
	sent []string
}

func (n *timerTG) NotifyTimerAutoStopped(_ context.Context, _ Task, e TimeEntry, recipient string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, recipient)
}

// The end of the working day stops the clocks started during it — the entry
// ends at the end of the day, capped — and leaves overtime running; the owner
// is told in the inbox and Telegram.
func TestStopTimersAtDayEnd(t *testing.T) {
	repo := testRepo(t)
	tg := &timerTG{}
	sink := &changedSink{}
	h := NewHandler(repo, nil, tg, nil, nil).WithMentions(sink).WithTimerPolicy(workWeek())
	ctx := context.Background()
	now := time.Now().UTC()

	task := Task{
		ID: "TMday", Title: "day", Status: StatusInProgress, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "a@x"}}, UnitID: "u1",
		CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
		TimeTimers: []TimeTimer{
			{Author: "day@x", Name: "Day", StartedAt: at(30, 10, 0).UTC()},
			{Author: "early@x", Name: "Early", StartedAt: at(30, 6, 0).UTC()},
			{Author: "late@x", Name: "Late", StartedAt: at(30, 19, 0).UTC()},
		},
	}
	if err := repo.Insert(ctx, task); err != nil {
		t.Fatal(err)
	}

	if n := h.StopTimersAtDayEnd(ctx, at(30, 19, 30)); n != 2 {
		t.Fatalf("stopped %d, want 2", n)
	}
	got, err := repo.Get(ctx, "TMday")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TimeTimers) != 1 || got.TimeTimers[0].Author != "late@x" {
		t.Fatalf("overtime must keep running: %+v", got.TimeTimers)
	}
	byAuthor := map[string]TimeEntry{}
	for _, e := range got.TimeEntries {
		byAuthor[e.Author] = e
	}
	day := byAuthor["day@x"]
	if day.Minutes != 480 || day.AutoStopped != TimerStopEndOfDay || day.Truncated || !day.EndedAt.Equal(at(30, 18, 0)) {
		t.Errorf("day entry: %+v", day)
	}
	early := byAuthor["early@x"]
	if early.Minutes != 600 || !early.Truncated || early.MeasuredMinutes != 720 || early.AutoStopped != TimerStopEndOfDay {
		t.Errorf("early entry: %+v", early)
	}
	if got.TimeSpentMinutes != 1080 {
		t.Errorf("total %d, want 1080", got.TimeSpentMinutes)
	}

	// Both are written in line, not in a goroutine.
	row, ok := sink.find(changeTimerAutoStopped)
	if !ok || len(row.recipients) != 1 || row.args["time"] != "18:00" {
		t.Errorf("inbox row: %+v %v", row, ok)
	}
	if len(tg.sent) != 2 {
		t.Errorf("telegram: %v", tg.sent)
	}

	// A second run finds nothing more to stop.
	if n := h.StopTimersAtDayEnd(ctx, at(30, 23, 0)); n != 0 {
		t.Errorf("second run stopped %d", n)
	}
}

// A clock stopped by hand is capped too, and the entry the response carries
// says so.
func TestStopTimerCapped(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil).WithTimerPolicy(workWeek())
	ctx := context.Background()
	now := time.Now().UTC()
	started := now.Add(-12 * time.Hour).Truncate(time.Millisecond)
	if err := repo.Insert(ctx, Task{
		ID: "TMcap", Title: "cap", Status: StatusInProgress, CreatedBy: "boss@x",
		Responsible: []Person{{Email: "a@x"}}, UnitID: "u1",
		CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
		TimeTimers: []TimeTimer{{Author: "a@x", Name: "A", StartedAt: started}},
	}); err != nil {
		t.Fatal(err)
	}
	if code := call(t, h.StopTimer, &httpx.Claims{Email: "a@x"}, "POST", "TMcap", `{}`); code != http.StatusCreated {
		t.Fatalf("stop: %d", code)
	}
	got, _ := repo.Get(ctx, "TMcap")
	if len(got.TimeEntries) != 1 {
		t.Fatalf("entries %+v", got.TimeEntries)
	}
	e := got.TimeEntries[0]
	if e.Minutes != 600 || !e.Truncated || e.MeasuredMinutes != 720 || e.AutoStopped != "" || got.TimeSpentMinutes != 600 {
		t.Errorf("capped entry: %+v, total %d", e, got.TimeSpentMinutes)
	}
}
