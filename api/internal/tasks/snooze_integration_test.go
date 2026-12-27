package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Deferring a task is a statement about work in flight, so it belongs to the
// people doing it and to whoever manages it — not to a bystander who can
// merely read the task.
func TestSnoozeAuthority(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	until := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	body := `{"until":"` + until + `","reason":"check the night sync"}`

	for _, tc := range []struct {
		name   string
		caller *httpx.Claims
		want   int
	}{
		{"responsible", &httpx.Claims{Email: "doer@x"}, http.StatusOK},
		{"chief over the unit", &httpx.Claims{Email: "chief@x", Scope: []string{"u1"}}, http.StatusOK},
		{"admin", &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}, http.StatusOK},
		{"reader in the department", &httpx.Claims{Email: "mate@x", Dept: []string{"u1"}}, http.StatusForbidden},
		{"stranger", &httpx.Claims{Email: "who@x"}, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "T-snooze-" + tc.name
			insertTask(t, repo, Task{ID: id, UnitID: "u1",
				Responsible: []Person{{Email: "doer@x"}}})
			if got := call(t, h.Snooze, tc.caller, "POST", id, body); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestSnoozeRejectsImpossibleDates(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	doer := &httpx.Claims{Email: "doer@x"}
	future := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)

	for _, tc := range []struct {
		name   string
		status string
		body   string
		want   int
	}{
		{"no date", StatusInProgress, `{"reason":"later"}`, http.StatusUnprocessableEntity},
		{"a date gone by", StatusInProgress,
			`{"until":"` + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + `"}`,
			http.StatusUnprocessableEntity},
		// Finished work has no attention left to defer, and waking it would
		// put a reminder in front of somebody with nothing to do.
		{"closed task", StatusClosed, `{"until":"` + future + `"}`, http.StatusUnprocessableEntity},
		{"archived task", StatusArchived, `{"until":"` + future + `"}`, http.StatusUnprocessableEntity},
		{"a date ahead", StatusInProgress, `{"until":"` + future + `"}`, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "T-date-" + tc.name
			insertTask(t, repo, Task{ID: id, Status: tc.status,
				Responsible: []Person{{Email: "doer@x"}}})
			if got := call(t, h.Snooze, doer, "POST", id, tc.body); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}

// The whole point of the field: a task deferred to a date comes back by
// itself, the people on it are told, and the log says what happened.
func TestSnoozeSweeperWakesTheTask(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	doer := &httpx.Claims{Email: "doer@x", Name: "Doer"}

	insertTask(t, repo, Task{ID: "T-wake", Responsible: []Person{{Email: "doer@x"}}})
	soon := time.Now().Add(2 * time.Second).UTC().Format(time.RFC3339)
	if got := call(t, h.Snooze, doer, "POST", "T-wake",
		`{"until":"`+soon+`","reason":"check the night sync"}`); got != http.StatusOK {
		t.Fatalf("snooze: got %d", got)
	}
	asleep, err := repo.Get(ctx, "T-wake")
	if err != nil {
		t.Fatal(err)
	}
	if !asleep.Snoozed(time.Now().UTC()) {
		t.Fatal("task is not asleep after being snoozed")
	}
	if asleep.SnoozedBy != "doer@x" || asleep.SnoozeReason != "check the night sync" {
		t.Fatalf("snooze fields: by=%q reason=%q", asleep.SnoozedBy, asleep.SnoozeReason)
	}

	// Nothing is due yet, so a sweep must leave it alone.
	sink := &fakeSnoozeSink{}
	sw := NewSnoozeSweeper(repo, nil, sink, time.Minute)
	sw.tick(ctx)
	if still, _ := repo.Get(ctx, "T-wake"); still.SnoozedUntil == nil {
		t.Fatal("sweeper woke a task whose date had not come")
	}
	if len(sink.calls) != 0 {
		t.Fatalf("sweeper notified early: %v", sink.calls)
	}

	// Past the date: stamped, logged, and the reminder carries the note.
	*asleep.SnoozedUntil = time.Now().Add(-time.Minute).UTC()
	if err := repo.Update(ctx, "T-wake", map[string]any{"snoozed_until": *asleep.SnoozedUntil}, nil); err != nil {
		t.Fatal(err)
	}
	sw.tick(ctx)
	woke, err := repo.Get(ctx, "T-wake")
	if err != nil {
		t.Fatal(err)
	}
	// The date and the note survive the wake-up: the task is on Today's
	// "came back" list until a person answers it, and the list has to be
	// able to say what the reminder was about.
	if woke.SnoozeWokeAt == nil {
		t.Fatal("reminder fired without a stamp — it will fire again every tick")
	}
	if !woke.SnoozeDue(time.Now().UTC()) || woke.SnoozeReason != "check the night sync" {
		t.Fatalf("woken task not waiting to be picked up: %+v", woke.SnoozedUntil)
	}
	if len(sink.calls) != 1 {
		t.Fatalf("want one reminder, got %v", sink.calls)
	}
	if sink.calls[0].note != "check the night sync" {
		t.Errorf("reminder note = %q", sink.calls[0].note)
	}
	if len(sink.calls[0].to) != 1 || sink.calls[0].to[0] != "doer@x" {
		t.Errorf("reminder recipients = %v", sink.calls[0].to)
	}
	if len(woke.SnoozeLog) != 2 ||
		woke.SnoozeLog[0].Via != SnoozeViaSet || woke.SnoozeLog[1].Via != SnoozeViaDue {
		t.Fatalf("snooze log = %+v", woke.SnoozeLog)
	}

	// The stamp is the dedupe: a second sweep must not send it again.
	sw.tick(ctx)
	if len(sink.calls) != 1 {
		t.Fatalf("reminder re-sent: %v", sink.calls)
	}

	// Put off again: asleep once more, and the new date gets its own
	// reminder rather than inheriting the fired one.
	later := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
	if got := call(t, h.Snooze, doer, "POST", "T-wake",
		`{"until":"`+later+`","reason":"one more night"}`); got != http.StatusOK {
		t.Fatalf("re-snooze: got %d", got)
	}
	again, err := repo.Get(ctx, "T-wake")
	if err != nil {
		t.Fatal(err)
	}
	if again.SnoozeWokeAt != nil {
		t.Error("re-snooze left the fired stamp behind")
	}
	if !again.Snoozed(time.Now().UTC()) || again.SnoozeDue(time.Now().UTC()) {
		t.Error("re-snoozed task is not asleep")
	}
}

// A task closed while asleep loses its snooze without telling anybody: the
// date is stale, and a reminder about finished work is noise.
func TestSnoozeSweeperStaysQuietOnFinishedWork(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	past := time.Now().Add(-time.Hour).UTC()
	insertTask(t, repo, Task{ID: "T-closed", Status: StatusClosed,
		Responsible: []Person{{Email: "doer@x"}}, SnoozedUntil: &past, SnoozedBy: "doer@x"})

	sink := &fakeSnoozeSink{}
	NewSnoozeSweeper(repo, nil, sink, time.Minute).tick(ctx)

	got, err := repo.Get(ctx, "T-closed")
	if err != nil {
		t.Fatal(err)
	}
	if got.SnoozedUntil != nil {
		t.Error("stale snooze left on a closed task")
	}
	if len(sink.calls) != 0 {
		t.Errorf("notified about closed work: %v", sink.calls)
	}
}

// Waking by hand is the same decision reversed, and open to the same people.
func TestUnsnooze(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	doer := &httpx.Claims{Email: "doer@x"}
	until := time.Now().Add(72 * time.Hour).UTC()

	woke := time.Now().Add(-time.Minute).UTC()
	insertTask(t, repo, Task{ID: "T-cancel", Responsible: []Person{{Email: "doer@x"}},
		SnoozedUntil: &until, SnoozeReason: "later", SnoozedBy: "doer@x", SnoozeWokeAt: &woke})
	if got := call(t, h.Unsnooze, doer, "DELETE", "T-cancel", ""); got != http.StatusOK {
		t.Fatalf("unsnooze: got %d", got)
	}
	got, err := repo.Get(ctx, "T-cancel")
	if err != nil {
		t.Fatal(err)
	}
	if got.SnoozedUntil != nil || got.SnoozeWokeAt != nil || got.SnoozeReason != "" {
		t.Error("snooze survived being cancelled")
	}
	if len(got.SnoozeLog) != 1 || got.SnoozeLog[0].Via != SnoozeViaCancel {
		t.Fatalf("snooze log = %+v", got.SnoozeLog)
	}

	// Already awake: answers with the task rather than making the client
	// check first.
	if got := call(t, h.Unsnooze, doer, "DELETE", "T-cancel", ""); got != http.StatusOK {
		t.Errorf("unsnooze on an awake task: got %d", got)
	}
	if after, _ := repo.Get(ctx, "T-cancel"); len(after.SnoozeLog) != 1 {
		t.Error("a no-op wake wrote a log row")
	}
}

// A sleeping task is still on the board and still answers GET — the snooze
// hides it from the attention buckets, not from the system.
func TestSnoozedTaskStaysReadable(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	doer := &httpx.Claims{Email: "doer@x"}
	until := time.Now().Add(48 * time.Hour).UTC()
	insertTask(t, repo, Task{ID: "T-visible", Responsible: []Person{{Email: "doer@x"}},
		SnoozedUntil: &until, SnoozeReason: "friday"})

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "T-visible")
	req := httptest.NewRequest("GET", "/", strings.NewReader(""))
	req = req.WithContext(context.WithValue(httpx.WithClaims(req.Context(), doer), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	h.Get(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET a sleeping task: got %d", rec.Code)
	}
	var out Task
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.SnoozedUntil == nil || out.SnoozeReason != "friday" {
		t.Errorf("snooze not reported on the task: %+v", out.SnoozedUntil)
	}
}

type snoozeCall struct {
	task, note string
	to         []string
}

type fakeSnoozeSink struct{ calls []snoozeCall }

func (f *fakeSnoozeSink) WriteSnoozeDue(_ context.Context, taskID, _, note string, to []string) error {
	f.calls = append(f.calls, snoozeCall{task: taskID, note: note, to: to})
	return nil
}
