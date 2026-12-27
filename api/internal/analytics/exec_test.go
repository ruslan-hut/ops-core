package analytics

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestBlockedSeconds(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	mk := func(at time.Time, from, to string) tasks.HistoryItem {
		return tasks.HistoryItem{From: from, To: to, At: at}
	}

	cases := []struct {
		name    string
		task    tasks.Task
		wantSec int64
	}{
		{
			name: "never blocked",
			task: tasks.Task{Status: tasks.StatusInProgress, History: []tasks.HistoryItem{
				mk(now.Add(-2*time.Hour), tasks.StatusDraft, tasks.StatusInProgress),
			}},
			wantSec: 0,
		},
		{
			name: "one closed interval",
			task: tasks.Task{Status: tasks.StatusInProgress, History: []tasks.HistoryItem{
				mk(now.Add(-2*time.Hour), tasks.StatusInProgress, tasks.StatusBlocked),
				mk(now.Add(-1*time.Hour), tasks.StatusBlocked, tasks.StatusInProgress),
			}},
			wantSec: int64((1 * time.Hour).Seconds()),
		},
		{
			name: "open interval ending now",
			task: tasks.Task{Status: tasks.StatusBlocked, History: []tasks.HistoryItem{
				mk(now.Add(-30*time.Minute), tasks.StatusInProgress, tasks.StatusBlocked),
			}},
			wantSec: int64((30 * time.Minute).Seconds()),
		},
		{
			name: "reason change does not restart the clock",
			task: tasks.Task{Status: tasks.StatusInProgress, History: []tasks.HistoryItem{
				mk(now.Add(-3*time.Hour), tasks.StatusInProgress, tasks.StatusBlocked),
				mk(now.Add(-2*time.Hour), tasks.StatusBlocked, tasks.StatusBlocked),
				mk(now.Add(-1*time.Hour), tasks.StatusBlocked, tasks.StatusInProgress),
			}},
			wantSec: int64((2 * time.Hour).Seconds()),
		},
		{
			name: "two intervals add",
			task: tasks.Task{Status: tasks.StatusInProgress, History: []tasks.HistoryItem{
				mk(now.Add(-5*time.Hour), tasks.StatusInProgress, tasks.StatusBlocked),
				mk(now.Add(-4*time.Hour), tasks.StatusBlocked, tasks.StatusInProgress),
				mk(now.Add(-2*time.Hour), tasks.StatusInProgress, tasks.StatusBlocked),
				mk(now.Add(-1*time.Hour), tasks.StatusBlocked, tasks.StatusAwaitingReview),
			}},
			wantSec: int64((2 * time.Hour).Seconds()),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := blockedSeconds(tc.task, now)
			if got != tc.wantSec {
				t.Fatalf("blockedSeconds = %d, want %d", got, tc.wantSec)
			}
		})
	}
}

func TestLastMoveTo(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	task := tasks.Task{History: []tasks.HistoryItem{
		{To: tasks.StatusClosed, At: now.Add(-72 * time.Hour)},
		{To: tasks.StatusInProgress, At: now.Add(-48 * time.Hour)},
		{To: tasks.StatusClosed, At: now.Add(-1 * time.Hour)}, // most recent
	}}
	at, ok := lastMoveTo(task, tasks.StatusClosed)
	if !ok || !at.Equal(now.Add(-1*time.Hour)) {
		t.Fatalf("lastMoveTo = %v ok=%v, want %v true", at, ok, now.Add(-1*time.Hour))
	}

	if _, ok := lastMoveTo(tasks.Task{}, tasks.StatusClosed); ok {
		t.Fatalf("lastMoveTo on empty history should report not-found")
	}
}

func TestTaskActedOnAfter(t *testing.T) {
	deadline := time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC)
	older := tasks.Task{
		Checkins:    []tasks.Checkin{{At: deadline.Add(-1 * time.Hour)}},
		Escalations: []tasks.Escalation{{CreatedAt: deadline.Add(-2 * time.Hour)}},
	}
	if taskActedOnAfter(older, deadline) {
		t.Fatalf("checkin/escalation before deadline should not count as action")
	}
	checkinAfter := tasks.Task{Checkins: []tasks.Checkin{{At: deadline.Add(1 * time.Hour)}}}
	if !taskActedOnAfter(checkinAfter, deadline) {
		t.Fatalf("checkin after deadline should count")
	}
	escAfter := tasks.Task{Escalations: []tasks.Escalation{{CreatedAt: deadline.Add(1 * time.Hour)}}}
	if !taskActedOnAfter(escAfter, deadline) {
		t.Fatalf("escalation after deadline should count")
	}
}

func TestClosedAt(t *testing.T) {
	at := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	upd := at.Add(48 * time.Hour)

	moved := tasks.Task{Status: tasks.StatusArchived, UpdatedAt: upd, History: []tasks.HistoryItem{
		{From: tasks.StatusInProgress, To: tasks.StatusClosed, At: at.Add(-time.Hour)},
		{From: tasks.StatusClosed, To: tasks.StatusArchived, At: at},
	}}
	if got := closedAt(moved); !got.Equal(at) {
		t.Errorf("archived with history: got %v, want %v", got, at)
	}

	bare := tasks.Task{Status: tasks.StatusClosed, UpdatedAt: upd}
	if got := closedAt(bare); !got.Equal(upd) {
		t.Errorf("no history: got %v, want UpdatedAt %v", got, upd)
	}
}
