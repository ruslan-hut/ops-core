package applog

import (
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Entry is one captured log record as the admin screen sees it. Attrs are
// flattened to dotted keys (`group.key`) so the UI can render them as pills
// without walking a tree.
type Entry struct {
	Seq   uint64         `json:"seq"`
	Time  time.Time      `json:"time"`
	Level string         `json:"level"`
	Msg   string         `json:"msg"`
	Attrs map[string]any `json:"attrs,omitempty"`

	level  slog.Level
	search string // lowercased msg + attrs, precomputed for Q matching
}

// Filter narrows a ring query. After/Before are exclusive seq cursors; zero
// means unbounded.
type Filter struct {
	After, Before uint64
	MinLevel      slog.Level
	Q             string
	HideHTTP      bool
	Limit         int
}

const (
	defaultLimit = 200
	maxLimit     = 1000
	statMinutes  = 60
)

// Ring is a fixed-capacity buffer of the most recent records. Seq increases
// monotonically for the life of the process, so a client can poll "everything
// after the last seq I saw" without caring about wraparound.
type Ring struct {
	id   string
	mu   sync.RWMutex
	buf  []Entry
	next int    // slot the next entry is written to
	full bool   // buf has wrapped at least once
	seq  uint64 // seq of the last entry written
}

// NewRing returns a ring holding up to capacity entries (min 100).
func NewRing(capacity int) *Ring {
	if capacity < 100 {
		capacity = 100
	}
	return &Ring{id: uuid.NewString(), buf: make([]Entry, capacity)}
}

// Capacity is the maximum number of entries kept.
func (r *Ring) Capacity() int { return len(r.buf) }

func (r *Ring) add(e Entry) {
	r.mu.Lock()
	r.seq++
	e.Seq = r.seq
	r.buf[r.next] = e
	r.next++
	if r.next == len(r.buf) {
		r.next = 0
		r.full = true
	}
	r.mu.Unlock()
}

// each walks entries newest first until fn returns false. Caller holds mu.
func (r *Ring) each(fn func(*Entry) bool) {
	n := r.next
	if r.full {
		n = len(r.buf)
	}
	for i := 0; i < n; i++ {
		idx := r.next - 1 - i
		if idx < 0 {
			idx += len(r.buf)
		}
		if !fn(&r.buf[idx]) {
			return
		}
	}
}

// Query returns matching entries newest first, plus the seq of the newest
// entry in the ring (matching or not) so a poller can advance its cursor past
// records its filter hides.
func (r *Ring) Query(f Filter) ([]Entry, uint64) {
	limit := f.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	q := strings.ToLower(strings.TrimSpace(f.Q))

	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Entry, 0, min(limit, 64))
	r.each(func(e *Entry) bool {
		if f.After > 0 && e.Seq <= f.After {
			return false // newest first: everything further is older still
		}
		if f.Before > 0 && e.Seq >= f.Before {
			return true
		}
		if e.level < f.MinLevel {
			return true
		}
		if f.HideHTTP && e.Msg == "http" {
			return true
		}
		if q != "" && !strings.Contains(e.search, q) {
			return true
		}
		out = append(out, *e)
		return len(out) < limit
	})
	return out, r.seq
}

// MinuteBucket counts records per level within one minute.
type MinuteBucket struct {
	T     int64 `json:"t"` // minute start, unix ms
	Debug int   `json:"debug"`
	Info  int   `json:"info"`
	Warn  int   `json:"warn"`
	Error int   `json:"error"`
}

// Stats summarises the whole ring: counts per level and a per-minute
// histogram for the last hour (oldest bucket first).
type Stats struct {
	ByLevel   map[string]int `json:"byLevel"`
	PerMinute []MinuteBucket `json:"perMinute"`
}

// Stats computes counts over every entry currently held.
func (r *Ring) Stats(now time.Time) Stats {
	end := now.Truncate(time.Minute)
	start := end.Add(-(statMinutes - 1) * time.Minute)
	buckets := make([]MinuteBucket, statMinutes)
	for i := range buckets {
		buckets[i].T = start.Add(time.Duration(i) * time.Minute).UnixMilli()
	}
	by := map[string]int{"debug": 0, "info": 0, "warn": 0, "error": 0}

	r.mu.RLock()
	defer r.mu.RUnlock()
	r.each(func(e *Entry) bool {
		by[e.Level]++
		m := e.Time.Truncate(time.Minute)
		if m.Before(start) || m.After(end) {
			return true
		}
		b := &buckets[int(m.Sub(start)/time.Minute)]
		switch e.Level {
		case "debug":
			b.Debug++
		case "info":
			b.Info++
		case "warn":
			b.Warn++
		default:
			b.Error++
		}
		return true
	})
	return Stats{ByLevel: by, PerMinute: buckets}
}

// LevelName maps a slog level onto the four names the UI knows.
func LevelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warn"
	case l >= slog.LevelInfo:
		return "info"
	default:
		return "debug"
	}
}

// ParseLevel is the inverse of LevelName; ok is false for anything else.
func ParseLevel(s string) (slog.Level, bool) {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	}
	return 0, false
}
