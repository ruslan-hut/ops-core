package tg

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
)

// Spec is the firing rule for a Job: a wall-clock HH:MM in the bot's TZ,
// optionally narrowed to a set of weekdays. Empty Weekdays = every day.
type Spec struct {
	Weekdays []time.Weekday
	Hour     int
	Minute   int
}

func (s Spec) firesOn(d time.Weekday) bool {
	if len(s.Weekdays) == 0 {
		return true
	}
	for _, w := range s.Weekdays {
		if w == d {
			return true
		}
	}
	return false
}

// JobFn does the actual work. It runs in its own goroutine on each fire so a
// slow job (network, Mongo) never blocks the scheduler tick.
type JobFn func(ctx context.Context)

// Job is the scheduler's unit. lastRun is updated synchronously when we kick
// off a fire; the JobFn itself runs async.
type Job struct {
	Name string
	Spec Spec
	Run  JobFn

	mu      sync.Mutex
	lastRun time.Time
}

// JobHealth is the read-only snapshot exposed by /health/jobs. Times are RFC
// 3339 strings rather than time.Time so the JSON payload reads cleanly in
// curl / browser dev tools without ms-since-epoch math.
type JobHealth struct {
	Name      string `json:"name"`
	Spec      string `json:"spec"`
	LastRunAt string `json:"lastRunAt,omitempty"`
	NextRunAt string `json:"nextRunAt"`
}

// Scheduler runs registered jobs at their wall-clock specs in a single
// minute-resolution ticker. Survives restart by not persisting anything —
// dedupe is the responsibility of each JobFn (e.g. via task fields).
type Scheduler struct {
	loc  *time.Location
	mu   sync.RWMutex
	jobs []*Job
}

// NewScheduler builds an empty scheduler bound to a TZ. Caller registers jobs
// via Register, then calls Run in its own goroutine.
func NewScheduler(loc *time.Location) *Scheduler {
	if loc == nil {
		loc = time.UTC
	}
	return &Scheduler{loc: loc}
}

// Register adds a job. Safe to call before Run; calling after Run is supported
// but unusual — most callers register everything up front.
func (s *Scheduler) Register(name string, spec Spec, fn JobFn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = append(s.jobs, &Job{Name: name, Spec: spec, Run: fn})
}

// Run blocks until ctx is cancelled. Ticks every minute on the wall clock —
// good enough since every job's spec resolves to a HH:MM (no sub-minute work).
func (s *Scheduler) Run(ctx context.Context) {
	slog.Info("scheduler started", "tz", s.loc.String(), "jobs", len(s.jobs))

	// First tick aligned to the next whole minute so logs read cleanly.
	wait := time.Until(time.Now().In(s.loc).Truncate(time.Minute).Add(time.Minute))
	if wait < 0 {
		wait = time.Second
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(wait):
	}
	s.tick(ctx)

	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			slog.Info("scheduler stopped")
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

func (s *Scheduler) tick(ctx context.Context) {
	now := time.Now().In(s.loc)
	s.mu.RLock()
	jobs := append([]*Job(nil), s.jobs...)
	s.mu.RUnlock()

	for _, j := range jobs {
		if !j.Spec.firesOn(now.Weekday()) {
			continue
		}
		if now.Hour() != j.Spec.Hour || now.Minute() != j.Spec.Minute {
			continue
		}
		// Guard against the same minute firing twice (clock jitter).
		j.mu.Lock()
		if !j.lastRun.IsZero() && now.Sub(j.lastRun) < 30*time.Second {
			j.mu.Unlock()
			continue
		}
		j.lastRun = now
		j.mu.Unlock()

		slog.Info("scheduler fire", "job", j.Name, "at", now.Format(time.RFC3339))
		go func(j *Job) {
			defer func() {
				if rec := recover(); rec != nil {
					slog.Error("scheduler job panic", "job", j.Name, "panic", rec)
				}
			}()
			j.Run(ctx)
		}(j)
	}
}

// Health returns the registered jobs and their next-fire timestamps for
// /health/jobs. Sorted by next run so an operator skimming the list sees the
// closest activity first.
func (s *Scheduler) Health() []JobHealth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().In(s.loc)
	out := make([]JobHealth, 0, len(s.jobs))
	for _, j := range s.jobs {
		j.mu.Lock()
		last := j.lastRun
		j.mu.Unlock()
		next := nextFire(j.Spec, now)
		h := JobHealth{
			Name:      j.Name,
			Spec:      formatSpec(j.Spec),
			NextRunAt: next.Format(time.RFC3339),
		}
		if !last.IsZero() {
			h.LastRunAt = last.Format(time.RFC3339)
		}
		out = append(out, h)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].NextRunAt < out[k].NextRunAt })
	return out
}

// nextFire returns the next time after `from` at which a job with the given
// spec will fire, in `from`'s location. Walks forward day-by-day up to a week
// — works for both daily and weekday-restricted specs.
func nextFire(s Spec, from time.Time) time.Time {
	candidate := time.Date(from.Year(), from.Month(), from.Day(), s.Hour, s.Minute, 0, 0, from.Location())
	for i := 0; i < 8; i++ {
		c := candidate.AddDate(0, 0, i)
		if !s.firesOn(c.Weekday()) {
			continue
		}
		if i == 0 && !c.After(from) {
			continue
		}
		return c
	}
	return candidate.AddDate(0, 0, 1) // unreachable in practice
}

func formatSpec(s Spec) string {
	hhmm := time.Date(2000, 1, 1, s.Hour, s.Minute, 0, 0, time.UTC).Format("15:04")
	if len(s.Weekdays) == 0 {
		return "daily " + hhmm
	}
	names := make([]string, 0, len(s.Weekdays))
	for _, w := range s.Weekdays {
		names = append(names, w.String()[:3])
	}
	return strings.Join(names, ",") + " " + hhmm
}
