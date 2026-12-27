package analytics

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Cockpit-specific tunables. Kept separate from the exec-dashboard
// constants so the two views can drift independently.
const (
	// CockpitDefaultWindow — performance metrics rolling window (days).
	CockpitDefaultWindow = 30
	// CockpitMaxWindow — hard cap so a runaway client can't request
	// "last decade" and force a full-collection scan with massive output.
	CockpitMaxWindow = 365

	// dueSoonHorizon — what counts as "due this week" for the workload
	// heatmap. Wider than 7 days because real teams plan a working week
	// and a half ahead.
	dueSoonHorizon = 10 * 24 * time.Hour
)

// PersonWorkload — per-person snapshot used by the workload heatmap.
// All counts are "right now"; the load score is a weighted sum that
// surfaces stress (overdue and critical weigh more than plain open).
type PersonWorkload struct {
	Email    string `json:"email"`
	Name     string `json:"name,omitempty"`
	Position string `json:"position,omitempty"`

	OpenCount    int  `json:"openCount"`         // any non-done, non-archived
	OverdueCount int  `json:"overdueCount"`      // open AND deadline passed
	CriticalOpen int  `json:"criticalOpen"`      // open AND priority=critical
	DueThisWeek  int  `json:"dueThisWeek"`       // open AND deadline within dueSoonHorizon (and not yet overdue)
	BlockedOpen  int  `json:"blockedOpen"`       // status=blocked
	OnLeave      bool `json:"onLeave,omitempty"` // reserved — populated by Phase 2 once leave repo is wired

	// LoadScore is a derived metric for sorting/colouring; never shown
	// raw to the user. Formula:  open + 1×dueThisWeek + 2×blocked + 3×overdue + 2×critical.
	// We render thresholds (green/yellow/red) by relative position in
	// the team's distribution, not absolute, so a small team and a big
	// team get sensible colourings.
	LoadScore int `json:"loadScore"`
}

// PersonPerformance — per-person rolling-window scoreboard.
type PersonPerformance struct {
	Email    string `json:"email"`
	Name     string `json:"name,omitempty"`
	Position string `json:"position,omitempty"`

	Completed          int     `json:"completed"`          // tasks moved to done in window
	OnTimeRate         float64 `json:"onTimeRate"`         // 0..1 — share of completions before deadline (or no deadline)
	AvgTimeToCloseDays float64 `json:"avgTimeToCloseDays"` // wall-clock days, createdAt → moved-to-done
	EscalationsRaised  int     `json:"escalationsRaised"`  // L1/L2/L3 created in window where person is on the task
	ReopenedCount      int     `json:"reopenedCount"`      // tasks moved out of done in window

	// SampleSize echoes Completed so the frontend can grey-out rows
	// with too few completions to be meaningful.
	SampleSize int `json:"sampleSize"`
}

// CockpitWorkload returns one PersonWorkload per visible user, sorted
// by LoadScore descending (most loaded first). Visibility uses
// auth.CanViewPerson, which already encodes the «CEO + COO + admin
// see everyone, others see their zone» rule.
func (s *Service) CockpitWorkload(ctx context.Context, viewer *httpx.Claims, users []auth.User) ([]PersonWorkload, error) {
	allTasks, err := s.tasks.List(ctx, tasks.Query{ExcludeRestricted: true})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	dueSoonCutoff := now.Add(dueSoonHorizon)

	// Pre-bucket tasks by responsible email so we don't N×M-scan.
	byEmail := map[string][]tasks.Task{}
	for _, t := range allTasks {
		if t.Status == tasks.StatusClosed || t.Status == tasks.StatusArchived {
			continue
		}
		seen := map[string]bool{}
		for _, p := range t.Responsible {
			e := strings.ToLower(p.Email)
			if e == "" || seen[e] {
				continue
			}
			seen[e] = true
			byEmail[e] = append(byEmail[e], t)
		}
		if t.OwnerEmail != "" {
			e := strings.ToLower(t.OwnerEmail)
			if !seen[e] {
				byEmail[e] = append(byEmail[e], t)
			}
		}
	}

	out := make([]PersonWorkload, 0, len(users))
	for _, u := range users {
		if !auth.CanViewPerson(viewer, s.personZone(u)) {
			continue
		}
		stats := PersonWorkload{
			Email:    u.Email,
			Name:     u.Name,
			Position: u.Position,
		}
		mine := byEmail[strings.ToLower(u.Email)]
		for _, t := range mine {
			stats.OpenCount++
			if t.Priority == tasks.PriorityCritical {
				stats.CriticalOpen++
			}
			if t.Status == tasks.StatusBlocked {
				stats.BlockedOpen++
			}
			// Work handed in for review is no longer due from the doer.
			if t.Deadline != nil && t.DeadlineOnDoer() {
				switch {
				case t.Deadline.Before(now):
					stats.OverdueCount++
				case t.Deadline.Before(dueSoonCutoff):
					stats.DueThisWeek++
				}
			}
		}
		stats.LoadScore = stats.OpenCount +
			1*stats.DueThisWeek +
			2*stats.BlockedOpen +
			3*stats.OverdueCount +
			2*stats.CriticalOpen
		out = append(out, stats)
	}

	// Most loaded first; ties alphabetical so the order is stable.
	sort.Slice(out, func(i, j int) bool {
		if out[i].LoadScore != out[j].LoadScore {
			return out[i].LoadScore > out[j].LoadScore
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Email < out[j].Email
	})
	return out, nil
}

// CockpitPerformance returns one PersonPerformance per visible user
// over the rolling [now-windowDays, now] window. Window is clamped to
// [1, CockpitMaxWindow]; callers pass 0 to get the default.
func (s *Service) CockpitPerformance(ctx context.Context, viewer *httpx.Claims, users []auth.User, windowDays int) ([]PersonPerformance, int, error) {
	if windowDays <= 0 {
		windowDays = CockpitDefaultWindow
	}
	if windowDays > CockpitMaxWindow {
		windowDays = CockpitMaxWindow
	}
	allTasks, err := s.tasks.List(ctx, tasks.Query{ExcludeRestricted: true})
	if err != nil {
		return nil, 0, err
	}
	now := time.Now()
	cutoff := now.Add(-time.Duration(windowDays) * 24 * time.Hour)

	out := make([]PersonPerformance, 0, len(users))
	for _, u := range users {
		if !auth.CanViewPerson(viewer, s.personZone(u)) {
			continue
		}
		stats := PersonPerformance{
			Email:    u.Email,
			Name:     u.Name,
			Position: u.Position,
		}
		var onTime int
		var totalCloseSeconds int64
		emailLower := strings.ToLower(u.Email)
		for _, t := range allTasks {
			involved := strings.EqualFold(t.OwnerEmail, u.Email)
			if !involved {
				for _, p := range t.Responsible {
					if strings.EqualFold(p.Email, u.Email) {
						involved = true
						break
					}
				}
			}
			if !involved {
				continue
			}

			// Completions inside the window — most recent move-to-done wins.
			if t.Status == tasks.StatusClosed {
				if doneAt, ok := lastMoveTo(t, tasks.StatusClosed); ok && doneAt.After(cutoff) {
					stats.Completed++
					if t.Deadline == nil || !doneAt.After(*t.Deadline) {
						onTime++
					}
					totalCloseSeconds += int64(doneAt.Sub(t.CreatedAt).Seconds())
				}
			}

			// Reopened-count: any history row that moves OUT of `done` in
			// the window (i.e. someone took a "completed" task back into
			// active work). Quality signal — high values suggest closures
			// are premature.
			for _, h := range t.History {
				if h.From == tasks.StatusClosed && h.To != tasks.StatusArchived &&
					h.At.After(cutoff) {
					if strings.EqualFold(h.By, emailLower) || strings.EqualFold(t.OwnerEmail, u.Email) {
						stats.ReopenedCount++
					}
					break // one per task is enough — we count tasks, not events
				}
			}

			// Escalations raised in the window where the person is involved.
			for _, e := range t.Escalations {
				if e.CreatedAt.After(cutoff) {
					stats.EscalationsRaised++
				}
			}
		}

		if stats.Completed > 0 {
			stats.OnTimeRate = float64(onTime) / float64(stats.Completed)
			stats.AvgTimeToCloseDays = float64(totalCloseSeconds) / float64(stats.Completed) / 86400.0
		}
		stats.SampleSize = stats.Completed
		out = append(out, stats)
	}

	// Top performers first by completed-and-on-time. Ties: lower
	// avg-close, then alphabetical. Below-meaningful sample (Completed=0)
	// drops to the bottom regardless of OnTimeRate, which is mathematically
	// 0 in that case.
	sort.Slice(out, func(i, j int) bool {
		ai, aj := out[i], out[j]
		// Empty sample sinks.
		if (ai.Completed == 0) != (aj.Completed == 0) {
			return ai.Completed > 0
		}
		if ai.Completed != aj.Completed {
			return ai.Completed > aj.Completed
		}
		if ai.OnTimeRate != aj.OnTimeRate {
			return ai.OnTimeRate > aj.OnTimeRate
		}
		if ai.AvgTimeToCloseDays != aj.AvgTimeToCloseDays {
			return ai.AvgTimeToCloseDays < aj.AvgTimeToCloseDays
		}
		if ai.Name != aj.Name {
			return ai.Name < aj.Name
		}
		return ai.Email < aj.Email
	})
	return out, windowDays, nil
}
