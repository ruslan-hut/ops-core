package analytics

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Trends bounds. We keep the window short (≤12 months) so a runaway
// client can't trigger a multi-year scan, and the UI doesn't have to
// handle wide historical datasets in a single request.
const (
	TrendsDefaultMonths = 6
	TrendsMaxMonths     = 12
)

// Trends is the response shape for GET /analytics/trends. Each metric
// is an array parallel to Months (same length, same order). Months are
// emitted as YYYY-MM keys in chronological order — oldest left, newest
// right — matching how a sparkline reads.
type Trends struct {
	Months         []string  `json:"months"`       // ["2025-12", "2026-01", ...]
	Closures       []int     `json:"closures"`     // tasks moved to done in month
	OnTimeRate     []float64 `json:"onTimeRate"`   // 0..1 — share of closures before deadline
	AvgCloseDays   []float64 `json:"avgCloseDays"` // wall-clock days, createdAt → moved-to-done
	Escalations    []int     `json:"escalations"`  // L1+L2+L3 raised in month
	Reopened       []int     `json:"reopened"`     // tasks moved out of done in month (one per task)
	WindowMonths   int       `json:"windowMonths"`
	SeesEverything bool      `json:"seesEverything"`
}

// Trends walks all tasks once and accumulates per-month metrics over
// the rolling [now-N months, now] window. Visibility filtering uses
// the same logic as calendar — viewer's zone for managers, everyone
// for top execs (admin/CEO/COO). Tasks count toward a month if any
// involved email (creator / owner / responsible) is in the visible
// set; this matches the cockpit list semantics.
func (s *Service) Trends(ctx context.Context, viewer *httpx.Claims, users []auth.User, months int) (Trends, error) {
	if months <= 0 {
		months = TrendsDefaultMonths
	}
	if months > TrendsMaxMonths {
		months = TrendsMaxMonths
	}
	allTasks, err := s.tasks.List(ctx, tasks.Query{ExcludeRestricted: true})
	if err != nil {
		return Trends{}, err
	}

	now := time.Now()
	out := Trends{
		WindowMonths:   months,
		SeesEverything: s.SeesEverything(viewer),
		Months:         make([]string, months),
		Closures:       make([]int, months),
		OnTimeRate:     make([]float64, months),
		AvgCloseDays:   make([]float64, months),
		Escalations:    make([]int, months),
		Reopened:       make([]int, months),
	}

	// Build the bucket ranges. bucketStart[i] is the first instant in
	// month i; bucketEnd[i] is the first instant in month i+1. The
	// final bucket extends through `now` — partial-month data still
	// shows up so trends include "this month so far".
	bucketStart := make([]time.Time, months)
	bucketEnd := make([]time.Time, months)
	for i := 0; i < months; i++ {
		// (months-1-i) months before the current month start.
		offset := months - 1 - i
		s := time.Date(now.Year(), now.Month()-time.Month(offset), 1, 0, 0, 0, 0, time.UTC)
		bucketStart[i] = s
		bucketEnd[i] = time.Date(s.Year(), s.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		out.Months[i] = fmt.Sprintf("%04d-%02d", s.Year(), int(s.Month()))
	}
	windowStart := bucketStart[0]

	// Pre-compute the visible-email set so we don't re-evaluate
	// CanViewPerson per (task × user). Top execs collapse this to
	// "every user in the directory"; managers get their zone.
	visible := s.visibleTaskEmails(viewer, users)

	// Per-month accumulators for the time-to-close average.
	closeSecondsByMonth := make([]int64, months)

	for _, t := range allTasks {
		if !taskInvolvesVisible(t, visible) {
			continue
		}

		// ── Closures: most recent move-to-done per task. We bucket by
		//    its month if it falls inside the window.
		if t.Status == tasks.StatusClosed {
			if doneAt, ok := lastMoveTo(t, tasks.StatusClosed); ok && !doneAt.Before(windowStart) {
				if idx := findBucket(doneAt, bucketStart, bucketEnd); idx >= 0 {
					out.Closures[idx]++
					if t.Deadline == nil || !doneAt.After(*t.Deadline) {
						// On-time: counts toward the OnTimeRate numerator.
						out.OnTimeRate[idx]++
					}
					closeSecondsByMonth[idx] += int64(doneAt.Sub(t.CreatedAt).Seconds())
				}
			}
		}

		// ── Reopened: at most one event per task per bucket. Multiple
		//    reopens in the same month count as one — protects against
		//    a status ping-pong inflating the metric.
		seenReopenedInBucket := make(map[int]bool, months)
		for _, h := range t.History {
			if h.From != tasks.StatusClosed || h.To == tasks.StatusArchived {
				continue
			}
			if h.At.Before(windowStart) {
				continue
			}
			if idx := findBucket(h.At, bucketStart, bucketEnd); idx >= 0 && !seenReopenedInBucket[idx] {
				seenReopenedInBucket[idx] = true
				out.Reopened[idx]++
			}
		}

		// ── Escalations raised in window (count per creation, regardless
		//    of resolution — the metric is "how loud was last month").
		for _, e := range t.Escalations {
			if e.CreatedAt.Before(windowStart) {
				continue
			}
			if idx := findBucket(e.CreatedAt, bucketStart, bucketEnd); idx >= 0 {
				out.Escalations[idx]++
			}
		}
	}

	// Finalise: OnTimeRate is currently the on-time count; divide by
	// closures to get the rate. AvgCloseDays from accumulated seconds.
	for i := 0; i < months; i++ {
		if out.Closures[i] > 0 {
			out.OnTimeRate[i] = out.OnTimeRate[i] / float64(out.Closures[i])
			out.AvgCloseDays[i] = float64(closeSecondsByMonth[i]) / float64(out.Closures[i]) / 86400.0
		}
	}
	return out, nil
}

// findBucket returns the index i such that starts[i] <= t < ends[i],
// or -1 if t is outside the window. Linear scan — N≤12 so binary
// search isn't worth the readability cost.
func findBucket(t time.Time, starts, ends []time.Time) int {
	for i := range starts {
		if !t.Before(starts[i]) && t.Before(ends[i]) {
			return i
		}
	}
	return -1
}

// visibleTaskEmails returns the set of emails the viewer is allowed to
// see tasks for. For top execs (admin/CEO/COO) this is the full
// directory; for zone managers it's their direct reports + people
// whose process roles overlap theirs. Employees are blocked at the
// route guard, so this never sees them — but the helper is
// nil-claims-safe regardless.
func (s *Service) visibleTaskEmails(viewer *httpx.Claims, users []auth.User) map[string]bool {
	out := make(map[string]bool, len(users))
	if viewer == nil {
		return out
	}
	for _, u := range users {
		if auth.CanViewPerson(viewer, s.personZone(u)) {
			out[strings.ToLower(u.Email)] = true
		}
	}
	return out
}

// taskInvolvesVisible — does this task touch any email in the visible
// set? Walks creator/owner/responsible (the same surfaces that the
// per-person workload uses), so trends mirror the cockpit list math.
func taskInvolvesVisible(t tasks.Task, visible map[string]bool) bool {
	if visible[strings.ToLower(t.CreatedBy)] {
		return true
	}
	if visible[strings.ToLower(t.OwnerEmail)] {
		return true
	}
	for _, p := range t.Responsible {
		if visible[strings.ToLower(p.Email)] {
			return true
		}
	}
	return false
}
