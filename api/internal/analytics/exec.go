// Package analytics computes the CEO / management views over the existing
// tasks and BP collections. In-process aggregation mirrors the dashboard
// service — fine at our current scale; revisit with mongo pipelines if the
// collections grow past ~10k rows.
package analytics

import (
	"context"
	"sort"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/bp"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Window over which "30-day" metrics are computed.
const Window = 30 * 24 * time.Hour

type ExecDashboard struct {
	// % of tasks completed on time across the last 30 days. 0..1.
	TaskCompletionRate30d float64 `json:"taskCompletionRate30d"`
	// Average wall-clock days between createdAt and the move-to-done event,
	// across tasks completed in the last 30 days.
	AvgTimeToCloseDays  float64          `json:"avgTimeToCloseDays"`
	ActiveEscalations   EscalationCounts `json:"activeEscalations"`
	BPScoreDistribution BPScoreBuckets   `json:"bpScoreDistribution"`
	TopBlockers         []TopBlocker     `json:"topBlockers"`
	OverdueByUnit       []UnitOverdue    `json:"overdueByUnit"`
	// DeadlineSlips is how much deadlines move, over the tasks the viewer can
	// read (their own departments for a chief, everything for a root head).
	DeadlineSlips DeadlineSlips `json:"deadlineSlips"`
	// WindowDays mirrors the window used so the UI can render "last N days"
	// without hard-coding the constant on its side.
	WindowDays int `json:"windowDays"`
}

type EscalationCounts struct {
	L1 int `json:"l1"`
	L2 int `json:"l2"`
	L3 int `json:"l3"`
}

// BPScoreBuckets — counts of in_progress + done BPs by 7-point checklist score.
// Archived BPs are excluded so the distribution reflects live work.
type BPScoreBuckets struct {
	Bucket0to3 int `json:"0_3"`
	Bucket4to6 int `json:"4_6"`
	Bucket7    int `json:"7"`
}

type TopBlocker struct {
	TaskID string `json:"taskId"`
	Title  string `json:"title"`
	// UnitID is the department that owns the task. The id, not a name: the
	// client already holds the unit list (GET /org/units) to label it, and
	// resolving names here would make this service depend on the tree for a
	// display string it doesn't otherwise need.
	UnitID         string `json:"unitId,omitempty"`
	BlockedSeconds int64  `json:"blockedSeconds"`
}

// UnitOverdue is one bar in the overdue-by-department breakdown. An empty
// UnitID is the "no owning department" bucket — tasks the migration could not
// route, which is a number worth seeing rather than hiding.
type UnitOverdue struct {
	UnitID  string `json:"unitId"`
	Overdue int    `json:"overdue"`
}

type Service struct {
	tasks *tasks.Repo
	bps   *bp.Repo
	// org resolves a person's unit so per-person visibility can be decided
	// from the org tree. Nil-safe — falls back to the legacy signals.
	org auth.OrgLookup
}

func NewService(t *tasks.Repo, b *bp.Repo) *Service { return &Service{tasks: t, bps: b} }

// WithOrgTree attaches the org structure used for per-person visibility.
func (s *Service) WithOrgTree(org auth.OrgLookup) *Service {
	s.org = org
	return s
}

// SeesEverything reports whether the viewer's reads should go unscoped —
// admins, and anyone heading a root unit.
//
// Replaces auth.IsTopExec, which hardcoded "CEO" and "COO": those strings had
// nothing to do with the org chart, so a rename or a reorg silently broke
// cross-company visibility.
func (s *Service) SeesEverything(viewer *httpx.Claims) bool {
	var roots []string
	if r, ok := s.org.(interface{ Roots() []string }); ok && r != nil {
		roots = r.Roots()
	}
	return auth.SeesEverything(viewer, roots)
}

// personZone projects a user onto the shape CanViewPerson takes, resolving
// their unit through the tree when one is available.
func (s *Service) personZone(u auth.User) auth.PersonZone {
	z := auth.PersonZone{Email: u.Email}
	if s.org != nil && u.OneCRef != "" {
		z.UnitID = s.org.UnitFor(u.OneCRef)
	}
	return z
}

// ExecDashboard covers the whole company for whoever sees everything, and a
// chief's own units for anyone else.
func (s *Service) ExecDashboard(ctx context.Context, viewer *httpx.Claims) (ExecDashboard, error) {
	query := tasks.Query{ExcludeRestricted: true}
	whole := s.SeesEverything(viewer)
	if !whole {
		query.UnitIDs = append([]string{}, viewer.Scope...)
	}
	allTasks, err := s.tasks.List(ctx, query)
	if err != nil {
		return ExecDashboard{}, err
	}
	allBPs, err := s.bps.List(ctx)
	if err != nil {
		return ExecDashboard{}, err
	}

	now := time.Now()
	cutoff := now.Add(-Window)
	out := ExecDashboard{
		TopBlockers:   []TopBlocker{},
		OverdueByUnit: []UnitOverdue{},
		WindowDays:    int(Window / (24 * time.Hour)),
	}

	var doneInWindow, doneOnTime int
	var totalCloseSeconds int64
	overdueByUnit := map[string]int{}

	for _, t := range allTasks {
		// --- Active escalations (any status, anywhere on the task)
		for _, e := range t.Escalations {
			if e.ResolvedAt != nil {
				continue
			}
			switch {
			case e.Level <= 1:
				out.ActiveEscalations.L1++
			case e.Level == 2:
				out.ActiveEscalations.L2++
			default:
				out.ActiveEscalations.L3++
			}
		}

		// --- Time spent in the blocked status (cumulative across history)
		if blocked := blockedSeconds(t, now); blocked > 0 {
			out.TopBlockers = append(out.TopBlockers, TopBlocker{
				TaskID:         t.ID,
				Title:          t.Title,
				UnitID:         t.UnitID,
				BlockedSeconds: blocked,
			})
		}

		// --- Overdue counters (skip archived; current state only)
		if t.OverdueForDoer(now) {
			overdueByUnit[t.UnitID]++
		}

		// --- Completion rate + avg time-to-close, scoped to last 30 days
		if t.Status == tasks.StatusClosed {
			if doneAt, ok := lastMoveTo(t, tasks.StatusClosed); ok && doneAt.After(cutoff) {
				doneInWindow++
				if t.Deadline == nil || !doneAt.After(*t.Deadline) {
					doneOnTime++
				}
				totalCloseSeconds += int64(doneAt.Sub(t.CreatedAt).Seconds())
			}
		}
	}

	if doneInWindow > 0 {
		out.TaskCompletionRate30d = float64(doneOnTime) / float64(doneInWindow)
		out.AvgTimeToCloseDays = float64(totalCloseSeconds) / float64(doneInWindow) / 86400.0
	}

	// Top 5 blockers by accumulated blocked time, desc.
	sort.Slice(out.TopBlockers, func(i, j int) bool {
		return out.TopBlockers[i].BlockedSeconds > out.TopBlockers[j].BlockedSeconds
	})
	if len(out.TopBlockers) > 5 {
		out.TopBlockers = out.TopBlockers[:5]
	}

	// Overdue-by-unit: stable order — most overdue first, ties by id. Ties
	// broken on the id rather than left to map order so the same data always
	// renders the same way; a chart that reshuffles between refreshes reads as
	// movement that didn't happen.
	for unit, n := range overdueByUnit {
		out.OverdueByUnit = append(out.OverdueByUnit, UnitOverdue{UnitID: unit, Overdue: n})
	}
	sort.Slice(out.OverdueByUnit, func(i, j int) bool {
		if out.OverdueByUnit[i].Overdue != out.OverdueByUnit[j].Overdue {
			return out.OverdueByUnit[i].Overdue > out.OverdueByUnit[j].Overdue
		}
		return out.OverdueByUnit[i].UnitID < out.OverdueByUnit[j].UnitID
	})

	// Deadline slips: only what the viewer could open — a task title in the
	// list is a read of the task.
	visible := allTasks
	if !whole {
		visible = make([]tasks.Task, 0, len(allTasks))
		for _, t := range allTasks {
			if viewer != nil && tasks.CanView(viewer, t) {
				visible = append(visible, t)
			}
		}
	}
	out.DeadlineSlips = computeSlips(visible, cutoff)

	// BP score distribution — exclude archived so the picture is live work.
	for _, b := range allBPs {
		if b.Status == bp.StatusArchived || (!whole && !auth.InAnyScope(viewer, b.OwnerUnitIDs)) {
			continue
		}
		switch {
		case b.Score >= 7:
			out.BPScoreDistribution.Bucket7++
		case b.Score >= 4:
			out.BPScoreDistribution.Bucket4to6++
		default:
			out.BPScoreDistribution.Bucket0to3++
		}
	}

	return out, nil
}

// blockedSeconds walks the task history and accumulates wall-clock seconds the
// task spent in the `blocked` status. Open intervals (currently blocked, no
// next move) count up to `now`. Returns 0 when the task never entered blocked.
func blockedSeconds(t tasks.Task, now time.Time) int64 {
	var total int64
	var enteredAt *time.Time
	for i := range t.History {
		h := t.History[i]
		if h.To == tasks.StatusBlocked {
			// blocked → blocked is a reason change: the clock keeps running.
			if h.From != tasks.StatusBlocked {
				at := h.At
				enteredAt = &at
			}
			continue
		}
		if enteredAt != nil && h.From == tasks.StatusBlocked {
			total += int64(h.At.Sub(*enteredAt).Seconds())
			enteredAt = nil
		}
	}
	if enteredAt != nil && t.Status == tasks.StatusBlocked {
		total += int64(now.Sub(*enteredAt).Seconds())
	}
	return total
}

// lastMoveTo returns the timestamp of the most recent history entry whose
// `to` field equals the requested status. The task model has no dedicated
// completedAt field — the move-to-done history row is the source of truth.
func lastMoveTo(t tasks.Task, to string) (time.Time, bool) {
	var at time.Time
	var found bool
	for i := range t.History {
		if t.History[i].To == to && (!found || t.History[i].At.After(at)) {
			at = t.History[i].At
			found = true
		}
	}
	return at, found
}
