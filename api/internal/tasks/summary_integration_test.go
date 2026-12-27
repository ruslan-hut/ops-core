package tasks

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// A summary row carries the counts and dates the lists read, and none of the
// logs it was worked out from; the order and page are List's.
func TestListSummaries(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	resolved := at(-1)

	full := Task{
		ID: "T1", Title: "full", Status: StatusBlocked, CreatedAt: at(-10), UpdatedAt: now,
		Description: "<p>long</p>",
		Steps:       []Step{{ID: "s1", Title: "a", Done: true}, {ID: "s2", Title: "b"}},
		Comments:    []Comment{{ID: "c1", Text: "x"}, {ID: "c2", Text: "y"}},
		Checkins:    []Checkin{{At: at(-5)}, {At: at(-2)}},
		Escalations: []Escalation{{ID: "e1", Level: 1}, {ID: "e2", Level: 2, ResolvedAt: &resolved}},
		History: []HistoryItem{
			{From: StatusInProgress, To: StatusBlocked, At: at(-6)},
			{From: StatusBlocked, To: StatusInProgress, At: at(-4)},
			{From: StatusInProgress, To: StatusBlocked, At: at(-3)},
			{From: StatusBlocked, To: StatusBlocked, At: at(-1), Reason: "rewritten"},
		},
	}
	bare := Task{ID: "T2", Title: "bare", Status: StatusInProgress, CreatedAt: at(-9), UpdatedAt: now}
	for _, task := range []Task{full, bare} {
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := repo.ListSummaries(ctx, Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != "T2" || rows[1].ID != "T1" {
		t.Fatalf("rows = %+v, want T2, T1 newest first", rows)
	}
	r := rows[1]
	if r.CommentCount != 2 || r.OpenEscalations != 1 {
		t.Errorf("counts = %d comments, %d open escalations; want 2, 1", r.CommentCount, r.OpenEscalations)
	}
	if r.LastCheckinAt == nil || !r.LastCheckinAt.Equal(at(-2)) {
		t.Errorf("lastCheckinAt = %v, want %v", r.LastCheckinAt, at(-2))
	}
	if r.StatusSince == nil || !r.StatusSince.Equal(at(-3)) {
		t.Errorf("statusSince = %v, want the last move into blocked %v (a rewritten reason is no move)", r.StatusSince, at(-3))
	}
	if len(r.Steps) != 2 {
		t.Errorf("steps = %d, want them kept", len(r.Steps))
	}
	if r.Description != "" || r.Task.Comments != nil || r.Task.History != nil || r.Task.Checkins != nil || r.Task.Escalations != nil {
		t.Errorf("logs leaked into the row: %+v", r.Task)
	}
	if b := rows[0]; b.CommentCount != 0 || b.LastCheckinAt != nil || b.StatusSince != nil {
		t.Errorf("bare row = %+v, want zero counts and no dates", b)
	}

	raw, _ := json.Marshal(r)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m["commentCount"] != float64(2) || m["title"] != "full" {
		t.Errorf("json = %s", raw)
	}
	for _, f := range []string{"comments", "history", "checkins", "escalations", "description"} {
		if _, ok := m[f]; ok {
			t.Errorf("row answers %q: %s", f, raw)
		}
	}

	page, err := repo.ListSummaries(ctx, Query{Limit: 1, Offset: 1})
	if err != nil || len(page) != 1 || page[0].ID != "T1" {
		t.Errorf("page = %+v, %v; want T1", page, err)
	}
}
