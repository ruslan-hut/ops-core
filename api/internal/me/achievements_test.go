package me

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

var achNow = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func ach(t *testing.T, list []Achievement, code string) Achievement {
	t.Helper()
	for _, a := range list {
		if a.Code == code {
			return a
		}
	}
	t.Fatalf("no achievement %q", code)
	return Achievement{}
}

func closedAt(by string, at time.Time) []tasks.HistoryItem {
	return []tasks.HistoryItem{
		{From: tasks.StatusAwaitingStart, To: tasks.StatusInProgress, By: "x@x", At: at.Add(-time.Hour)},
		{From: tasks.StatusInProgress, To: tasks.StatusClosed, By: by, At: at},
	}
}

func TestTenureFallsBackToOPSAppearance(t *testing.T) {
	created := time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC) // four months back
	u := auth.User{Email: "me@x", CreatedAt: created}
	got := AchievementsForUser(u, nil, achNow)
	fy := ach(t, got, "first_year")
	if fy.Progress != 4 || fy.Target != 12 || fy.Unit != UnitMonth || fy.Unlocked {
		t.Fatalf("first_year from CreatedAt = %+v, want 4/12 months, locked", fy)
	}
	vet := ach(t, got, "veteran")
	if vet.Progress != 0 || vet.Target != 3 || vet.Unit != UnitYear {
		t.Fatalf("veteran = %+v, want 0/3 years", vet)
	}
}

func TestTenureHireDateWins(t *testing.T) {
	hired := time.Date(2022, 12, 3, 0, 0, 0, 0, time.UTC)
	u := auth.User{Email: "me@x", HireDate: &hired, CreatedAt: achNow.AddDate(0, -1, 0)}
	got := AchievementsForUser(u, nil, achNow)
	if fy := ach(t, got, "first_year"); !fy.Unlocked || fy.Progress != 12 {
		t.Fatalf("first_year with a four-year hire date = %+v", fy)
	}
	if vet := ach(t, got, "veteran"); !vet.Unlocked || vet.Progress != 3 {
		t.Fatalf("veteran with a four-year hire date = %+v", vet)
	}
}

func TestTenureNeverFromZeroTime(t *testing.T) {
	got := AchievementsForUser(auth.User{Email: "me@x"}, nil, achNow)
	if fy := ach(t, got, "first_year"); fy.Progress != 0 || fy.Unlocked {
		t.Fatalf("no hire date and no CreatedAt must count nothing: %+v", fy)
	}
	if vet := ach(t, got, "veteran"); vet.Progress != 0 || vet.Unlocked {
		t.Fatalf("veteran from a zero time: %+v", vet)
	}
}

func TestTenureMonthsFullMonthsOnly(t *testing.T) {
	start := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		now  time.Time
		want int
	}{
		{time.Date(2026, 2, 14, 0, 0, 0, 0, time.UTC), 0},
		{time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC), 1},
		{time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC), 12},
		{time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), 0}, // start in the future
	}
	for _, c := range cases {
		if got := tenureMonths(&start, c.now); got != c.want {
			t.Errorf("tenureMonths(%s) = %d, want %d", c.now.Format("02.01.2006"), got, c.want)
		}
	}
}

func TestArchivedClosedTasksKeepCounting(t *testing.T) {
	me := tasks.Person{Email: "me@x"}
	at := achNow.AddDate(0, -1, 0)
	all := []tasks.Task{
		{ID: "1", Status: tasks.StatusClosed, Responsible: []tasks.Person{me}, History: closedAt("me@x", at)},
		{ID: "2", Status: tasks.StatusArchived, Responsible: []tasks.Person{me}, History: append(closedAt("me@x", at),
			tasks.HistoryItem{From: tasks.StatusClosed, To: tasks.StatusArchived, By: "me@x", At: at.Add(time.Hour)}),
			LearningNote: "lesson", Kudos: []tasks.Kudos{{Author: "boss@x"}}},
		// Archived without ever closing — cancelled work earns nothing.
		{ID: "3", Status: tasks.StatusArchived, Responsible: []tasks.Person{me}, LearningNote: "n",
			History: []tasks.HistoryItem{{From: tasks.StatusInProgress, To: tasks.StatusArchived, By: "me@x", At: at}}},
	}
	got := AchievementsForUser(auth.User{Email: "me@x"}, all, achNow)
	if w := ach(t, got, "workhorse"); w.Progress != 2 {
		t.Fatalf("workhorse = %d, want 2 (closed + archived after closing)", w.Progress)
	}
	if c := ach(t, got, "chronicler"); c.Progress != 1 {
		t.Fatalf("chronicler = %d, want 1 (the archived task's note)", c.Progress)
	}
	if k := ach(t, got, "first_kudos"); !k.Unlocked {
		t.Fatalf("kudos on an archived task must still count: %+v", k)
	}
}

func TestChroniclerCreditsTheCloser(t *testing.T) {
	at := achNow.AddDate(0, -1, 0)
	task := tasks.Task{
		ID: "1", Status: tasks.StatusClosed, CreatedBy: "author@x", LearningNote: "lesson",
		Responsible: []tasks.Person{{Email: "doer@x"}},
		History:     closedAt("doer@x", at),
	}
	if c := ach(t, AchievementsForUser(auth.User{Email: "doer@x"}, []tasks.Task{task}, achNow), "chronicler"); c.Progress != 1 {
		t.Fatalf("closer's chronicler = %d, want 1", c.Progress)
	}
	if c := ach(t, AchievementsForUser(auth.User{Email: "author@x"}, []tasks.Task{task}, achNow), "chronicler"); c.Progress != 0 {
		t.Fatalf("author's chronicler = %d, want 0", c.Progress)
	}
	// The latest close wins after a reopen.
	reopened := task
	reopened.History = append(closedAt("doer@x", at),
		tasks.HistoryItem{From: tasks.StatusClosed, To: tasks.StatusInProgress, By: "boss@x", At: at.Add(time.Hour)},
		tasks.HistoryItem{From: tasks.StatusInProgress, To: tasks.StatusClosed, By: "boss@x", At: at.Add(2 * time.Hour)})
	if got := closedBy(reopened); got != "boss@x" {
		t.Fatalf("closedBy after reopen = %q, want boss@x", got)
	}
	// No history entry: the author, as before.
	legacy := task
	legacy.History = nil
	if got := closedBy(legacy); got != "author@x" {
		t.Fatalf("closedBy without history = %q, want the author", got)
	}
}

func TestKudosOnlyForTheResponsible(t *testing.T) {
	task := tasks.Task{
		ID: "1", Status: tasks.StatusInProgress, CreatedBy: "author@x",
		Responsible: []tasks.Person{{Email: "doer@x"}},
		Kudos:       []tasks.Kudos{{Author: "boss@x"}, {Author: "doer@x"}},
	}
	if k := ach(t, AchievementsForUser(auth.User{Email: "author@x"}, []tasks.Task{task}, achNow), "first_kudos"); k.Progress != 0 {
		t.Fatalf("author got kudos credit: %+v", k)
	}
	if k := ach(t, AchievementsForUser(auth.User{Email: "doer@x"}, []tasks.Task{task}, achNow), "first_kudos"); k.Progress != 1 {
		t.Fatalf("responsible kudos = %+v, want 1 (self-kudos excluded)", k)
	}
}

func TestOwnRestrictedTasksCountForOwnBadges(t *testing.T) {
	me := tasks.Person{Email: "me@x"}
	at := achNow.AddDate(0, -1, 0)
	open := tasks.Task{ID: "1", Status: tasks.StatusClosed, Responsible: []tasks.Person{me}, History: closedAt("me@x", at)}
	secret := tasks.Task{ID: "2", Status: tasks.StatusClosed, Restricted: true, Responsible: []tasks.Person{me}, History: closedAt("me@x", at)}
	inClosedProject := tasks.Task{ID: "3", Status: tasks.StatusClosed, ProjectRestricted: true, Responsible: []tasks.Person{me}, History: closedAt("me@x", at)}

	all := []tasks.Task{open}
	mine := []tasks.Task{open, secret, inClosedProject}
	merged := withOwnRestricted(all, mine)
	if len(merged) != 3 {
		t.Fatalf("merged = %d tasks, want 3 (the open one once, both restricted added)", len(merged))
	}
	if len(all) != 1 {
		t.Fatalf("the company list must not change: %d", len(all))
	}
	if w := ach(t, AchievementsForUser(auth.User{Email: "me@x"}, merged, achNow), "workhorse"); w.Progress != 3 {
		t.Fatalf("workhorse = %d, want 3", w.Progress)
	}
}

func TestBuildLearningsCreditsTheCloser(t *testing.T) {
	at := achNow.AddDate(0, -1, 0)
	all := []tasks.Task{
		{ID: "1", Title: "A", Status: tasks.StatusClosed, CreatedBy: "author@x", LearningNote: "a", History: closedAt("doer@x", at)},
		{ID: "2", Title: "B", Status: tasks.StatusArchived, CreatedBy: "author@x", LearningNote: "b",
			History: append(closedAt("doer@x", at), tasks.HistoryItem{From: tasks.StatusClosed, To: tasks.StatusArchived, By: "doer@x", At: at.Add(time.Hour)})},
		{ID: "3", Title: "C", Status: tasks.StatusClosed, CreatedBy: "doer@x", LearningNote: "c"}, // no history: the author
	}
	if got := buildLearnings(all, "doer@x"); len(got) != 3 {
		t.Fatalf("doer's learnings = %d, want 3", len(got))
	}
	if got := buildLearnings(all, "author@x"); len(got) != 0 {
		t.Fatalf("author's learnings = %d, want 0", len(got))
	}
}
