package analytics

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// BPCreatedWindow — how far back "BPs created" looks. The TZ asks for 90 days.
const BPCreatedWindow = 90 * 24 * time.Hour
const checkinWindow = Window // reuse the 30-day exec-dashboard window so the "per week" math is bounded

// BPCadenceTarget — expected number of BPs a manager creates in BPCreatedWindow.
// Six per 90 days ≈ one every two weeks, the Layer-3
// generation cadence of the management methodology.
// The frontend renders a tone chip on the management-health row keyed off this.
const BPCadenceTarget = 6

type ManagementHealth struct {
	WindowDays          int            `json:"windowDays"` // Mirrors checkinWindow.
	BPCreatedWindowDays int            `json:"bpCreatedWindowDays"`
	BPCadenceTarget     int            `json:"bpCadenceTarget"`
	Managers            []ManagerStats `json:"managers"`
}

type ManagerStats struct {
	Email      string `json:"email"`
	Name       string `json:"name,omitempty"`
	SystemRole string `json:"systemRole"`

	// Across all non-archived tasks the manager created.
	UnpackRate       float64 `json:"unpackRate"`       // 0..1 — share of created tasks with is_unpacked=true
	CreatedTaskCount int     `json:"createdTaskCount"` // denominator of UnpackRate

	// Across all non-archived tasks where the manager is in responsible[].
	AvgCheckinsPerWeek   float64 `json:"avgCheckinsPerWeek"`   // checkins authored by the manager in the last 30d / (tasks responsible for / 1) / weeks. See doc on the field.
	OverdueWithoutAction float64 `json:"overdueWithoutAction"` // 0..1 — share of overdue tasks (responsible) with no checkin or escalation since the deadline
	OverdueResponsible   int     `json:"overdueResponsible"`   // denominator of OverdueWithoutAction

	// Tasks where the manager is in responsible[]. self-created = also createdBy=manager.
	SelfCreated int `json:"selfCreated"`
	Received    int `json:"received"`

	// BPs the manager created in the last 90 days.
	BPsCreated90d int `json:"bpsCreated90d"`
}

// ManagementHealth aggregates per-manager metrics over the current task + BP
// state. Slow path (full collection scan) is fine at this scale; the dashboard
// service follows the same pattern.
func (s *Service) ManagementHealth(ctx context.Context, users []auth.User) (ManagementHealth, error) {
	allTasks, err := s.tasks.List(ctx, tasks.Query{ExcludeRestricted: true})
	if err != nil {
		return ManagementHealth{}, err
	}
	allBPs, err := s.bps.List(ctx)
	if err != nil {
		return ManagementHealth{}, err
	}

	now := time.Now()
	checkinCutoff := now.Add(-checkinWindow)
	bpCutoff := now.Add(-BPCreatedWindow)
	weeks := float64(checkinWindow) / float64(7*24*time.Hour)

	out := ManagementHealth{
		WindowDays:          int(checkinWindow / (24 * time.Hour)),
		BPCreatedWindowDays: int(BPCreatedWindow / (24 * time.Hour)),
		BPCadenceTarget:     BPCadenceTarget,
		Managers:            []ManagerStats{},
	}

	for _, u := range users {
		// Management tier = system admins OR anyone heading an org unit.
		// Was a stored org_role flag; now a fact about the org chart, so the
		// report can't include someone who was flagged a manager years ago
		// and no longer runs anything.
		if u.SystemRole != auth.SysAdmin && !auth.UserIsChief(u, s.org) {
			continue
		}
		stats := ManagerStats{
			Email: u.Email, Name: u.Name,
			SystemRole: u.SystemRole,
		}
		email := strings.ToLower(u.Email)

		var unpackedCreated int
		var checkinsByMe int
		var overdueNoAction int

		for _, t := range allTasks {
			if t.Status == tasks.StatusArchived {
				continue
			}
			isCreator := strings.EqualFold(t.CreatedBy, u.Email)
			isResponsible := false
			for _, p := range t.Responsible {
				if strings.EqualFold(p.Email, u.Email) {
					isResponsible = true
					break
				}
			}

			if isCreator {
				stats.CreatedTaskCount++
				if t.IsUnpacked {
					unpackedCreated++
				}
			}

			if isResponsible {
				if isCreator {
					stats.SelfCreated++
				} else {
					stats.Received++
				}

				// Overdue-without-action: deadline passed, status not done/archived,
				// and no manager-or-team check-in / escalation since the deadline.
				if t.OverdueForDoer(now) {
					stats.OverdueResponsible++
					if !taskActedOnAfter(t, *t.Deadline) {
						overdueNoAction++
					}
				}

				// Check-ins authored by this manager within the rolling window.
				for _, c := range t.Checkins {
					if c.At.After(checkinCutoff) && strings.EqualFold(c.Author, email) {
						checkinsByMe++
					}
				}
			}
		}

		if stats.CreatedTaskCount > 0 {
			stats.UnpackRate = float64(unpackedCreated) / float64(stats.CreatedTaskCount)
		}
		if stats.OverdueResponsible > 0 {
			stats.OverdueWithoutAction = float64(overdueNoAction) / float64(stats.OverdueResponsible)
		}
		if weeks > 0 {
			stats.AvgCheckinsPerWeek = float64(checkinsByMe) / weeks
		}

		for _, b := range allBPs {
			if strings.EqualFold(b.CreatedBy, u.Email) && b.CreatedAt.After(bpCutoff) {
				stats.BPsCreated90d++
			}
		}

		out.Managers = append(out.Managers, stats)
	}

	// Stable order — most overdue-without-action first, ties alphabetical by name then email.
	sort.Slice(out.Managers, func(i, j int) bool {
		ai, aj := out.Managers[i], out.Managers[j]
		if ai.OverdueResponsible != aj.OverdueResponsible {
			return ai.OverdueResponsible > aj.OverdueResponsible
		}
		if ai.Name != aj.Name {
			return ai.Name < aj.Name
		}
		return ai.Email < aj.Email
	})

	return out, nil
}

// taskActedOnAfter returns true if the task has any check-in OR any escalation
// (resolved or not) whose timestamp is after `since`. Used to detect "overdue
// but actively being managed" so the metric captures neglect, not just slips.
func taskActedOnAfter(t tasks.Task, since time.Time) bool {
	for _, c := range t.Checkins {
		if c.At.After(since) {
			return true
		}
	}
	for _, e := range t.Escalations {
		if e.CreatedAt.After(since) {
			return true
		}
	}
	return false
}
