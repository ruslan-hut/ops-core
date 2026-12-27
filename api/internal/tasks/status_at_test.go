package tasks

import (
	"testing"
	"time"
)

func TestStatusAt(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC) }
	h := []HistoryItem{
		{From: "draft", To: "awaiting_start", At: day(2)},
		{From: "awaiting_start", To: "in_progress", At: day(4)},
		{From: "in_progress", To: "awaiting_review", At: day(6)},
	}
	for _, c := range []struct {
		name    string
		history []HistoryItem
		at      time.Time
		want    string
	}{
		{"before any move: where the first started", h, day(1), "draft"},
		{"at a move: where it went", h, day(4), "in_progress"},
		{"between moves", h, day(5), "in_progress"},
		{"after the last", h, day(9), "awaiting_review"},
		{"no history: current", nil, day(5), "closed"},
		{"creation row without from", []HistoryItem{{To: "draft", At: day(1)}, {From: "draft", To: "in_progress", At: day(3)}}, day(2), "draft"},
	} {
		if got := StatusAt(c.history, "closed", c.at); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
