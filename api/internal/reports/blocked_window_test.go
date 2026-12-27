package reports

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestBlockedSecondsInWindow_ReasonChangeKeepsClock(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	task := tasks.Task{Status: tasks.StatusInProgress, History: []tasks.HistoryItem{
		{From: tasks.StatusInProgress, To: tasks.StatusBlocked, At: now.Add(-3 * time.Hour)},
		{From: tasks.StatusBlocked, To: tasks.StatusBlocked, At: now.Add(-2 * time.Hour)},
		{From: tasks.StatusBlocked, To: tasks.StatusInProgress, At: now.Add(-1 * time.Hour)},
	}}
	got := blockedSecondsInWindow(task, now.Add(-24*time.Hour), now)
	if want := int64((2 * time.Hour).Seconds()); got != want {
		t.Fatalf("blockedSecondsInWindow = %d, want %d", got, want)
	}
}
