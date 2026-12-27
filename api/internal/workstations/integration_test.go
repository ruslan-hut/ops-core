package workstations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/mongox"
	"github.com/ruslan-hut/ops-core/api/internal/notices"
)

// testRepo needs a disposable MongoDB: set OPSCORE_TEST_MONGO_URI to run. It
// works in a uniquely named database with the production indexes and drops
// it afterwards.
func testRepo(t *testing.T) *Repo {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" || testing.Short() {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("workstations_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	if err := mongox.EnsureIndexes(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return NewRepo(db)
}

type fakeNotifier struct {
	mu     sync.Mutex
	events []notices.Event
}

func (f *fakeNotifier) Deliver(_ context.Context, evs []notices.Event, _ bool) ([]notices.Outcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, evs...)
	out := make([]notices.Outcome, len(evs))
	for i, e := range evs {
		out[i] = notices.Outcome{DedupKey: e.DedupKey, Status: notices.StatusDelivered, Recipients: 1}
	}
	return out, nil
}

const backupReport = `{"runId":"b526907f","computer":"WIN-OFFICE00001","user":"SYSTEM","scope":"AllProfiles","mode":"DryRun","trigger":"Manual","startedAt":"2026-12-04T12:25:55.2215392Z","finishedAt":"2026-12-04T12:25:56.9987099Z","bootTime":"2026-11-17T06:02:48.5000000Z","profiles":12,"deleted":0,"wouldDelete":2875,"errors":0,"skipped":0,"bytes":24218645710,"scriptVersion":"2026-12-04","osVersion":"10.0.17763.0"}`

func post(t *testing.T, h *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Post("/cleanup-runs", h.PostRun)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/cleanup-runs", strings.NewReader(body)))
	return rec
}

func TestIngestIdempotent(t *testing.T) {
	repo := testRepo(t)
	svc := NewService(repo, nil, Config{Calendar: DefaultCalendar(kyiv)})
	h := NewHandler(repo, svc)
	ctx := context.Background()

	if rec := post(t, h, backupReport); rec.Code != http.StatusCreated {
		t.Fatalf("first: %d %s", rec.Code, rec.Body)
	}
	if rec := post(t, h, backupReport); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "duplicate") {
		t.Fatalf("repeat: %d %s", rec.Code, rec.Body)
	}
	// The same run id from another PC is another run.
	other := strings.Replace(backupReport, "WIN-OFFICE00001", "win-other", 1)
	if rec := post(t, h, other); rec.Code != http.StatusCreated {
		t.Fatalf("other PC: %d %s", rec.Code, rec.Body)
	}
	runs, err := repo.History(ctx, "WIN-OFFICE00001", 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("history = %d runs, %v", len(runs), err)
	}
	pcs, err := repo.List(ctx)
	if err != nil || len(pcs) != 2 {
		t.Fatalf("pcs = %+v, %v", pcs, err)
	}
	for _, ws := range pcs {
		if !ws.Active || ws.ExpectedMode != ModeClean || ws.FirstSeenAt.IsZero() {
			t.Fatalf("new PC = %+v", ws)
		}
	}
	if pcs[0].Computer != "WIN-OTHER" {
		t.Fatalf("name not upper-cased: %q", pcs[0].Computer)
	}

	for name, tc := range map[string]struct {
		body string
		code int
	}{
		"broken json":  {`{"runId":`, http.StatusBadRequest},
		"invalid mode": {strings.Replace(backupReport, `"DryRun"`, `"Test"`, 1), http.StatusUnprocessableEntity},
		"too large":    {strings.Replace(backupReport, `"SYSTEM"`, `"`+strings.Repeat("x", 20000)+`"`, 1), http.StatusRequestEntityTooLarge},
	} {
		if rec := post(t, h, tc.body); rec.Code != tc.code {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

func TestDailyCheck(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	add := func(r Run, computer, id string) {
		t.Helper()
		r.Computer, r.RunID, r.ID = computer, id, RunKey(computer, id)
		if _, err := repo.AddRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	// SILENT ran last on Wednesday the 2nd; DRY runs every day in DryRun;
	// OK runs every day in Clean; RETIRED is silent but taken out.
	add(run(TriggerScheduled, ModeClean, at(2, 19, 0), nil), "SILENT", "a1")
	for d, id := range map[int]string{3: "d3", 4: "d4", 7: "d7"} {
		add(run(TriggerScheduled, ModeDryRun, at(d, 19, 0), nil), "DRY", id)
		add(run(TriggerScheduled, ModeClean, at(d, 19, 0), nil), "OK", id)
	}
	add(run(TriggerScheduled, ModeClean, at(1, 19, 0), nil), "RETIRED", "r1")
	off := false
	if _, err := repo.Update(ctx, "RETIRED", Patch{Active: &off}, "admin@x"); err != nil {
		t.Fatal(err)
	}

	n := &fakeNotifier{}
	svc := NewService(repo, n, Config{Calendar: DefaultCalendar(kyiv), SilentWorkdays: 2, CheckHour: 9, Link: "https://ops/security"})

	for name, now := range map[string]time.Time{
		"before the check time": at(8, 8, 59),
		"saturday":              at(5, 10, 0),
	} {
		svc.now = func() time.Time { return now }
		if ran, err := svc.CheckDue(ctx); err != nil || ran {
			t.Fatalf("%s: ran=%v err=%v", name, ran, err)
		}
	}

	svc.now = func() time.Time { return at(8, 9, 0) } // Tuesday
	if ran, err := svc.CheckDue(ctx); err != nil || !ran {
		t.Fatalf("due: ran=%v err=%v", ran, err)
	}
	if len(n.events) != 1 {
		t.Fatalf("events = %d", len(n.events))
	}
	e := n.events[0]
	if e.Type != notices.TypeWorkstationCleanup || e.DedupKey != "workstation_cleanup:2026-12-08" || e.URL != "https://ops/security" {
		t.Fatalf("event = %+v", e)
	}
	lines := strings.Split(e.Text, "\n")
	if len(lines) != 2 || !strings.Contains(e.Subject, "2 ПК") {
		t.Fatalf("notice = %q / %q", e.Subject, e.Text)
	}
	if !strings.HasPrefix(lines[0], "DRY — ") || !strings.Contains(lines[0], "DryRun замість Clean") {
		t.Fatalf("dry line = %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "SILENT — немає звітів 3 роб. дн.") {
		t.Fatalf("silent line = %q", lines[1])
	}

	// Later the same day, and after a restart: once a day.
	svc.now = func() time.Time { return at(8, 15, 0) }
	if ran, err := svc.CheckDue(ctx); err != nil || ran {
		t.Fatalf("second pass: ran=%v err=%v", ran, err)
	}

	// Errors are reported once: the run that had them came before the
	// last check, so the next day says nothing about it; a new one does.
	add(func() Run {
		r := run(TriggerScheduled, ModeClean, at(8, 19, 0), nil)
		r.Errors = 4
		r.ReceivedAt = at(8, 19, 1)
		return r
	}(), "OK", "e8")
	svc.now = func() time.Time { return at(9, 9, 0) }
	if ran, err := svc.CheckDue(ctx); err != nil || !ran {
		t.Fatalf("next day: ran=%v err=%v", ran, err)
	}
	text := n.events[1].Text
	if !strings.Contains(text, "OK — помилки: 4 у 1 запуск.") {
		t.Fatalf("errors line missing: %q", text)
	}
	svc.now = func() time.Time { return at(10, 9, 0) }
	if _, err := svc.CheckDue(ctx); err != nil {
		t.Fatal(err)
	}
	if text := n.events[2].Text; strings.Contains(text, "помилки") {
		t.Fatalf("errors repeated: %q", text)
	}
	st, err := repo.State(ctx)
	if err != nil || st.Day != "2026-12-10" || st.Findings != 2 {
		t.Fatalf("state = %+v, %v", st, err)
	}
}
