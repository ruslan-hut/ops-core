package tg

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestStaleInProgress(t *testing.T) {
	now := time.Date(2026, 6, 15, 9, 30, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -10)
	recent := now.AddDate(0, 0, -2)

	tests := []struct {
		name string
		task tasks.Task
		want bool
	}{
		{"no activity", tasks.Task{Status: tasks.StatusInProgress, UpdatedAt: old}, true},
		{"recent update, no check-ins", tasks.Task{Status: tasks.StatusInProgress, UpdatedAt: recent}, false},
		{"recent update, old check-in", tasks.Task{Status: tasks.StatusInProgress, UpdatedAt: recent, Checkins: []tasks.Checkin{{At: old}}}, false},
		{"old update, recent check-in", tasks.Task{Status: tasks.StatusInProgress, UpdatedAt: old, Checkins: []tasks.Checkin{{At: recent}}}, false},
		{"draft", tasks.Task{Status: tasks.StatusDraft, UpdatedAt: old}, false},
		{"blocked", tasks.Task{Status: tasks.StatusBlocked, UpdatedAt: old}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := staleInProgress(tt.task, now); got != tt.want {
				t.Errorf("staleInProgress = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTaskChats(t *testing.T) {
	chat := map[string]string{"boss@x": "1", "dev@x": "2", "qa@x": "3"}

	tests := []struct {
		name string
		task tasks.Task
		want []string
	}{
		{
			"author and owner hear nothing once they handed the task over",
			tasks.Task{OwnerEmail: "qa@x", CreatedBy: "boss@x", Responsible: []tasks.Person{{Email: "dev@x"}}},
			[]string{"2"},
		},
		{
			"author who stayed responsible",
			tasks.Task{CreatedBy: "boss@x", Responsible: []tasks.Person{{Email: "boss@x"}}},
			[]string{"1"},
		},
		{
			"no responsible, nobody",
			tasks.Task{CreatedBy: "boss@x"},
			nil,
		},
		{
			"email case and spaces are ignored",
			tasks.Task{Responsible: []tasks.Person{{Email: "Boss@X"}, {Email: " DEV@x "}}},
			[]string{"1", "2"},
		},
		{
			"one message per chat",
			tasks.Task{Responsible: []tasks.Person{{Email: "boss@x"}, {Email: "BOSS@x"}}},
			[]string{"1"},
		},
		{
			"unlinked people are skipped",
			tasks.Task{Responsible: []tasks.Person{{Email: "ghost@x"}, {Email: "dev@x"}}},
			[]string{"2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := taskChats(chat, tt.task)
			if len(got) != len(tt.want) {
				t.Fatalf("taskChats = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("taskChats = %v, want %v", got, tt.want)
				}
			}
		})
	}
}
