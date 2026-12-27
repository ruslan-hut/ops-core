package tasks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type recordingBus struct{ tasks []Task }

func (b *recordingBus) Broadcast(string, any) {}

func (b *recordingBus) BroadcastWhere(_ string, payload any, _ func(*httpx.Claims) bool) {
	if t, ok := payload.(Task); ok {
		b.tasks = append(b.tasks, t)
	}
}

func escalationByID(t *testing.T, task Task, id string) Escalation {
	t.Helper()
	for _, e := range task.Escalations {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("escalation %s not on task %s", id, task.ID)
	return Escalation{}
}

// A missed deadline raises an auto-escalation; anything the people on the task
// do after it answers it. A person's own escalation stays theirs to resolve,
// and the miss record stays, so the next missed deadline escalates again.
func TestActivityResolvesAutoEscalation(t *testing.T) {
	repo := testRepo(t)
	bus := &recordingBus{}
	h := NewHandler(repo, bus, nil, nil, nil)
	doer := &httpx.Claims{Email: "doer@x", Name: "Олена"}
	raised := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	missed := raised.Add(-time.Minute)
	future := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)

	for _, tc := range []struct {
		name    string
		handler func(*Handler) http.HandlerFunc
		body    string
		params  map[string]string
		kind    string
	}{
		{"comment", func(h *Handler) http.HandlerFunc { return h.AddComment }, `{"text":"working on it"}`, nil, activityComment},
		{"check-in", func(h *Handler) http.HandlerFunc { return h.AddCheckin }, `{"progress":"half","nextStep":"rest"}`, nil, activityCheckin},
		{"status move", func(h *Handler) http.HandlerFunc { return h.Move }, `{"status":"blocked","reason":"waiting on supplier"}`, nil, activityStatus},
		{"deadline moved", func(h *Handler) http.HandlerFunc { return h.Patch }, `{"deadline":"` + future + `"}`, nil, activityDeadline},
		{"step ticked", func(h *Handler) http.HandlerFunc { return h.PatchStep }, `{"done":true}`, map[string]string{"stepId": "s1"}, activityStep},
		{"checkpoint ticked", func(h *Handler) http.HandlerFunc { return h.SetCheckpoint }, `{"done":true}`, map[string]string{"cpId": "cp1"}, activityCheckpoint},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "T-act-" + strings.ReplaceAll(tc.name, " ", "-")
			past := raised.Add(-24 * time.Hour)
			insertTask(t, repo, Task{
				ID: id, Status: StatusInProgress, Deadline: &past,
				Responsible: []Person{{Email: "doer@x", Name: "Олена"}},
				Steps:       []Step{{ID: "s1", Title: "first"}},
				Checkpoints: []Checkpoint{{ID: "cp1", Date: past, What: "halfway"}},
				Comments:    []Comment{}, Checkins: []Checkin{},
				MissedDeadlineCount: 1, LastMissedAt: &missed,
				Escalations: []Escalation{
					{ID: "auto", Level: 1, Initiator: SystemInitiator, InitiatorName: SystemInitiatorName, CreatedAt: raised},
					{ID: "manual", Level: 2, Initiator: "chief@x", InitiatorName: "Chief", CreatedAt: raised},
				},
			})
			bus.tasks = nil

			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("id", id)
			for k, v := range tc.params {
				rctx.URLParams.Add(k, v)
			}
			req := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			req = req.WithContext(context.WithValue(httpx.WithClaims(req.Context(), doer), chi.RouteCtxKey, rctx))
			rec := httptest.NewRecorder()
			tc.handler(h)(rec, req)
			if rec.Code >= 300 {
				t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
			}

			got, err := repo.Get(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			auto := escalationByID(t, got, "auto")
			if auto.ResolvedAt == nil {
				t.Fatal("auto-escalation left open")
			}
			if !strings.HasPrefix(auto.Resolution, "Знято автоматично: активність по задачі ("+tc.kind+", Олена, ") {
				t.Errorf("resolution = %q", auto.Resolution)
			}
			if auto.ResolvedBy != "doer@x" || auto.ResolvedByName != "Олена" {
				t.Errorf("resolved by %q / %q, want the activity's author", auto.ResolvedBy, auto.ResolvedByName)
			}
			if manual := escalationByID(t, got, "manual"); manual.ResolvedAt != nil {
				t.Errorf("manual escalation resolved: %q", manual.Resolution)
			}
			if got.MissedDeadlineCount != 1 || got.LastMissedAt == nil || !got.LastMissedAt.Equal(missed) {
				t.Errorf("miss record changed: count %d, last %v", got.MissedDeadlineCount, got.LastMissedAt)
			}
			if len(bus.tasks) == 0 {
				t.Fatal("nothing broadcast")
			}
			if sent := escalationByID(t, bus.tasks[len(bus.tasks)-1], "auto"); sent.ResolvedAt == nil {
				t.Error("broadcast carries the escalation still open")
			}
		})
	}
}

// An escalation raised after the last activity is news, not answered by it.
func TestActivityBeforeEscalationLeavesItOpen(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	insertTask(t, repo, Task{ID: "T-later", Escalations: []Escalation{
		{ID: "auto", Level: 1, Initiator: SystemInitiator, CreatedAt: now},
	}})
	ok, err := repo.ResolveAutoEscalations(ctx, "T-later",
		newActivity(activityComment, "Олена", "olena@x.test", now.Add(-time.Minute)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Error("an earlier activity resolved a later escalation")
	}
}

// The boot backfill resolves the auto-escalations activity already answered,
// by the first activity after each, and nothing else.
func TestResolveAutoEscalationsWithActivity(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}
	l1 := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	comment := time.Date(2026, 12, 3, 22, 30, 0, 0, time.UTC) // 4 Dec in Kyiv
	move := comment.Add(time.Hour)

	insertTask(t, repo, Task{ID: "T-answered", Status: StatusAwaitingReview,
		Comments: []Comment{
			{ID: "c0", Author: "doer@x", Name: "Олена", Text: "before", At: l1.Add(-time.Hour)},
			{ID: "c1", Author: "doer@x", Name: "Олена", Text: "done", At: comment},
		},
		Escalations: []Escalation{
			{ID: "auto", Level: 1, Initiator: SystemInitiator, CreatedAt: l1},
			{ID: "manual", Level: 2, Initiator: "chief@x", CreatedAt: l1},
		}})
	if err := repo.Update(ctx, "T-answered", nil, map[string]any{"history": HistoryItem{
		From: StatusInProgress, To: StatusAwaitingReview, By: "doer@x", ByName: "Олена", At: move}}); err != nil {
		t.Fatal(err)
	}
	// A checkpoint ticked before who ticked it was recorded: no name to give.
	cpDone := l1.Add(48 * time.Hour)
	insertTask(t, repo, Task{ID: "T-checkpoint",
		Checkpoints: []Checkpoint{{ID: "cp1", Date: l1, What: "halfway", DoneAt: &cpDone}},
		Escalations: []Escalation{{ID: "auto", Level: 1, Initiator: SystemInitiator, CreatedAt: l1}}})
	insertTask(t, repo, Task{ID: "T-quiet",
		Comments:    []Comment{{ID: "c0", Author: "doer@x", Name: "Олена", At: l1.Add(-time.Hour)}},
		Escalations: []Escalation{{ID: "auto", Level: 1, Initiator: SystemInitiator, CreatedAt: l1}}})

	n, err := repo.ResolveAutoEscalationsWithActivity(ctx, kyiv)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("resolved %d, want 2", n)
	}
	cp, err := repo.Get(ctx, "T-checkpoint")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := escalationByID(t, cp, "auto").Resolution,
		"Знято автоматично: активність по задачі (відмітка контрольної точки, 29.11.2026)"; got != want {
		t.Errorf("checkpoint resolution = %q, want %q", got, want)
	}
	// Nobody recorded behind the activity: the system resolved it.
	if e := escalationByID(t, cp, "auto"); e.ResolvedBy != SystemInitiator || e.ResolvedByName != SystemInitiatorName {
		t.Errorf("checkpoint resolved by %q / %q", e.ResolvedBy, e.ResolvedByName)
	}
	got, err := repo.Get(ctx, "T-answered")
	if err != nil {
		t.Fatal(err)
	}
	auto := escalationByID(t, got, "auto")
	if want := "Знято автоматично: активність по задачі (коментар, Олена, 04.12.2026)"; auto.Resolution != want {
		t.Errorf("resolution = %q, want %q", auto.Resolution, want)
	}
	if auto.ResolvedAt == nil || !auto.ResolvedAt.Equal(comment) {
		t.Errorf("resolved_at = %v, want the comment's time", auto.ResolvedAt)
	}
	if auto.ResolvedBy != "doer@x" || auto.ResolvedByName != "Олена" {
		t.Errorf("resolved by %q / %q, want the comment's author", auto.ResolvedBy, auto.ResolvedByName)
	}
	if escalationByID(t, got, "manual").ResolvedAt != nil {
		t.Error("manual escalation resolved")
	}
	quiet, err := repo.Get(ctx, "T-quiet")
	if err != nil {
		t.Fatal(err)
	}
	if escalationByID(t, quiet, "auto").ResolvedAt != nil {
		t.Error("escalation with no activity after it resolved")
	}

	if again, err := repo.ResolveAutoEscalationsWithActivity(ctx, kyiv); err != nil || again != 0 {
		t.Errorf("second run: %d, %v", again, err)
	}
}
