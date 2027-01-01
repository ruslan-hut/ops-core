package applog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fill(r *Ring, n int) {
	for i := 0; i < n; i++ {
		lvl := slog.LevelInfo
		if i%10 == 0 {
			lvl = slog.LevelError
		}
		r.add(Entry{Time: time.Now(), Level: LevelName(lvl), level: lvl, Msg: "m", search: "m"})
	}
}

func TestRingWraparoundKeepsNewest(t *testing.T) {
	r := NewRing(100)
	fill(r, 250)
	got, last := r.Query(Filter{Limit: 1000, MinLevel: slogLevelMin})
	if last != 250 {
		t.Fatalf("lastSeq = %d, want 250", last)
	}
	if len(got) != 100 || got[0].Seq != 250 || got[99].Seq != 151 {
		t.Fatalf("got %d entries, first %d last %d", len(got), got[0].Seq, got[len(got)-1].Seq)
	}
}

func TestRingCursors(t *testing.T) {
	r := NewRing(100)
	fill(r, 50)
	after, _ := r.Query(Filter{After: 45, MinLevel: slogLevelMin})
	if len(after) != 5 || after[0].Seq != 50 || after[4].Seq != 46 {
		t.Fatalf("after: %+v", after)
	}
	before, _ := r.Query(Filter{Before: 11, Limit: 3, MinLevel: slogLevelMin})
	if len(before) != 3 || before[0].Seq != 10 || before[2].Seq != 8 {
		t.Fatalf("before: %+v", before)
	}
}

func TestRingFilters(t *testing.T) {
	r := NewRing(100)
	fill(r, 30)
	r.add(Entry{Level: "info", level: slog.LevelInfo, Msg: "http", search: "http path=/x"})
	r.add(Entry{Level: "warn", level: slog.LevelWarn, Msg: "Mongo slow", search: "mongo slow coll=tasks"})

	errs, _ := r.Query(Filter{MinLevel: slog.LevelError})
	if len(errs) != 3 {
		t.Fatalf("errors = %d, want 3", len(errs))
	}
	warnUp, _ := r.Query(Filter{MinLevel: slog.LevelWarn})
	if len(warnUp) != 4 {
		t.Fatalf("warn+ = %d, want 4", len(warnUp))
	}
	q, _ := r.Query(Filter{MinLevel: slogLevelMin, Q: "  TASKS "})
	if len(q) != 1 || q[0].Msg != "Mongo slow" {
		t.Fatalf("q: %+v", q)
	}
	noHTTP, _ := r.Query(Filter{MinLevel: slogLevelMin, HideHTTP: true, Limit: 1000})
	if len(noHTTP) != 31 {
		t.Fatalf("hideHttp = %d, want 31", len(noHTTP))
	}
}

func TestRingLimitCap(t *testing.T) {
	r := NewRing(5000)
	fill(r, 3000)
	got, _ := r.Query(Filter{Limit: 99999, MinLevel: slogLevelMin})
	if len(got) != maxLimit {
		t.Fatalf("len = %d, want %d", len(got), maxLimit)
	}
	def, _ := r.Query(Filter{MinLevel: slogLevelMin})
	if len(def) != defaultLimit {
		t.Fatalf("default len = %d, want %d", len(def), defaultLimit)
	}
}

func TestRingStats(t *testing.T) {
	r := NewRing(100)
	now := time.Date(2026, 9, 30, 12, 30, 20, 0, time.UTC)
	r.add(Entry{Time: now, Level: "error", level: slog.LevelError})
	r.add(Entry{Time: now.Add(-5 * time.Minute), Level: "info", level: slog.LevelInfo})
	r.add(Entry{Time: now.Add(-2 * time.Hour), Level: "info", level: slog.LevelInfo})
	s := r.Stats(now)
	if s.ByLevel["error"] != 1 || s.ByLevel["info"] != 2 {
		t.Fatalf("byLevel: %+v", s.ByLevel)
	}
	if len(s.PerMinute) != statMinutes {
		t.Fatalf("buckets = %d", len(s.PerMinute))
	}
	if last := s.PerMinute[statMinutes-1]; last.Error != 1 {
		t.Fatalf("last bucket: %+v", last)
	}
	if b := s.PerMinute[statMinutes-6]; b.Info != 1 {
		t.Fatalf("-5m bucket: %+v", b)
	}
}

func TestDailyFileRotatesAndPrunes(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "api-2026-09-25.log")
	old := filepath.Join(dir, "api-2026-09-01.log")
	foreign := filepath.Join(dir, "api-notadate.log")
	for _, p := range []string{keep, old, foreign} {
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Date(2026, 9, 29, 23, 59, 0, 0, time.UTC)
	d := NewDailyFile(filepath.Join(dir, "api.log"), time.UTC, 14)
	d.now = func() time.Time { return now }
	defer d.Close()

	if _, err := d.Write([]byte("one\n")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute) // past midnight
	if _, err := d.Write([]byte("two\n")); err != nil {
		t.Fatal(err)
	}

	for p, want := range map[string]string{
		filepath.Join(dir, "api-2026-09-29.log"): "one\n",
		filepath.Join(dir, "api-2026-09-30.log"): "two\n",
	} {
		b, err := os.ReadFile(p)
		if err != nil || string(b) != want {
			t.Fatalf("%s = %q, %v; want %q", p, b, err, want)
		}
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old file not pruned: %v", err)
	}
	for _, p := range []string{keep, foreign} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s should survive: %v", p, err)
		}
	}
	if got := d.CurrentPath(); got != filepath.Join(dir, "api-2026-09-30.log") {
		t.Fatalf("CurrentPath = %s", got)
	}
}

func TestTeeHandlerCapturesBoundAttrs(t *testing.T) {
	var out bytes.Buffer
	ring := NewRing(100)
	h := NewTeeHandler(slog.LevelInfo, slog.NewTextHandler(&out, nil), nil, ring)
	log := slog.New(h).With("svc", "tg").WithGroup("req")

	log.Debug("dropped")
	log.Info("sent", "chat", 42, slog.Group("user", "email", "a@b.c"), "err", errors.New("Boom"))

	got, _ := ring.Query(Filter{MinLevel: slogLevelMin})
	if len(got) != 1 {
		t.Fatalf("entries = %d, want 1 (debug must be filtered)", len(got))
	}
	e := got[0]
	want := map[string]any{"svc": "tg", "req.chat": int64(42), "req.user.email": "a@b.c", "req.err": "Boom"}
	for k, v := range want {
		if e.Attrs[k] != v {
			t.Fatalf("attr %s = %#v, want %#v (all: %+v)", k, e.Attrs[k], v, e.Attrs)
		}
	}
	if found, _ := ring.Query(Filter{MinLevel: slogLevelMin, Q: "boom"}); len(found) != 1 {
		t.Fatal("search should match attr values case-insensitively")
	}
	if !bytes.Contains(out.Bytes(), []byte("req.chat=42")) {
		t.Fatalf("stdout missing record: %s", out.String())
	}
}

func TestListEndpoint(t *testing.T) {
	sink := setup(Options{Env: "local", Path: filepath.Join(t.TempDir(), "api.log"), BufferSize: 100}, io.Discard)
	defer sink.Close()
	defer slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	slog.Info("http", "method", "GET", "path", "/x", "status", 200)
	slog.Warn("slow query", "coll", "tasks")
	h := NewHandler(sink)

	for _, bad := range []string{"?after=-1", "?level=loud", "?limit=0"} {
		rec := httptest.NewRecorder()
		h.List(rec, httptest.NewRequest(http.MethodGet, "/admin/logs"+bad, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: code %d, want 400", bad, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	h.List(rec, httptest.NewRequest(http.MethodGet, "/admin/logs?hideHttp=true", nil))
	var resp listResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || len(resp.Entries) != 1 || resp.Entries[0].Msg != "slow query" {
		t.Fatalf("code %d, entries %+v", rec.Code, resp.Entries)
	}
	if resp.RingID == "" || resp.RingID != sink.Ring.id || resp.RingID == NewRing(100).id {
		t.Fatalf("invalid ring identity %q", resp.RingID)
	}
	if resp.LastSeq != 2 || !resp.File.Enabled || resp.Stats.ByLevel["warn"] != 1 {
		t.Fatalf("resp: %+v", resp)
	}
	b, err := os.ReadFile(resp.File.Path)
	if err != nil || !bytes.Contains(b, []byte(`"msg":"slow query"`)) {
		t.Fatalf("file %s: %q %v", resp.File.Path, b, err)
	}
}
