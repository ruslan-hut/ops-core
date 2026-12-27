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

// Limits on the embedded lists in PersonProfile. The person's task list
// itself is paged by PersonTasks.
const (
	personRecentClosuresMax    = 10
	personActiveEscalationsMax = 5
)

// PersonProfile is the drill-down payload returned by GET
// /analytics/person/{email}. It bundles identity, current load,
// rolling-window performance, and short lists of the person's
// active engagements so the cockpit can render a one-page summary.
type PersonProfile struct {
	Email        string     `json:"email"`
	Name         string     `json:"name,omitempty"`
	Position     string     `json:"position,omitempty"`
	ManagerEmail string     `json:"managerEmail,omitempty"`
	ManagerName  string     `json:"managerName,omitempty"`
	HireDate     *time.Time `json:"hireDate,omitempty"`
	BirthDate    *time.Time `json:"birthDate,omitempty"`

	// Same shape as the workload / performance list rows so the
	// frontend can reuse the heatmap-cell rendering.
	Workload    PersonWorkload    `json:"workload"`
	Performance PersonPerformance `json:"performance"`
	WindowDays  int               `json:"windowDays"`

	RecentClosures    []TaskBrief       `json:"recentClosures"`
	ActiveEscalations []EscalationBrief `json:"activeEscalations"`

	// Acceptance — handing tasks over and taking them, in the window.
	Acceptance PersonAcceptance `json:"acceptance"`
}

// TaskBrief is the minimum a drill-down list needs — enough to
// identify and click through to the kanban panel without a second
// fetch. Deadline is populated for open tasks; DoneAt for closures.
type TaskBrief struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Status   string     `json:"status"`
	Priority string     `json:"priority,omitempty"`
	Deadline *time.Time `json:"deadline,omitempty"`
	DoneAt   *time.Time `json:"doneAt,omitempty"`
}

// EscalationBrief — flattened "task X has an open L<N>" row. Resolved
// escalations don't surface here; cockpit's job is to show what
// needs attention now.
type EscalationBrief struct {
	TaskID    string    `json:"taskId"`
	TaskTitle string    `json:"taskTitle"`
	Level     int       `json:"level"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// PersonProfile aggregates one person's snapshot. The caller is
// responsible for the visibility check (auth.CanViewPerson) — the
// service trusts that target is allowed to be inspected. windowDays
// is clamped to [1, CockpitMaxWindow]; pass 0 to get the default.
func (s *Service) PersonProfile(ctx context.Context, viewer *httpx.Claims, target auth.User, manager *auth.User, windowDays int) (PersonProfile, error) {
	if windowDays <= 0 {
		windowDays = CockpitDefaultWindow
	}
	if windowDays > CockpitMaxWindow {
		windowDays = CockpitMaxWindow
	}
	allTasks, err := s.tasks.List(ctx, tasks.Query{ExcludeRestricted: true})
	if err != nil {
		return PersonProfile{}, err
	}
	now := time.Now()
	cutoff := now.Add(-time.Duration(windowDays) * 24 * time.Hour)
	dueSoonCutoff := now.Add(dueSoonHorizon)

	out := PersonProfile{
		Email:        target.Email,
		Name:         target.Name,
		Position:     target.Position,
		ManagerEmail: target.ManagerEmail,
		HireDate:     target.HireDate,
		BirthDate:    target.BirthDate,
		WindowDays:   windowDays,

		Workload: PersonWorkload{
			Email:    target.Email,
			Name:     target.Name,
			Position: target.Position,
		},
		Performance: PersonPerformance{
			Email:    target.Email,
			Name:     target.Name,
			Position: target.Position,
		},

		RecentClosures:    []TaskBrief{},
		ActiveEscalations: []EscalationBrief{},
	}
	if manager != nil {
		out.ManagerName = manager.Name
	}

	// The dates are HR data: a colleague reaching this page doesn't get them.
	if !auth.IsSystemAdmin(viewer) && !strings.EqualFold(viewer.Email, target.Email) && !auth.InScope(viewer, s.personZone(target).UnitID) {
		out.HireDate, out.BirthDate = nil, nil
	}
	// The numbers count all of the person's work, the lists name only what the
	// viewer may open: their tasks can sit in units the viewer doesn't run.
	hidden := map[string]bool{}

	var onTime int
	var totalCloseSeconds int64
	emailLower := strings.ToLower(target.Email)

	for _, t := range allTasks {
		involved := strings.EqualFold(t.OwnerEmail, target.Email)
		if !involved {
			for _, p := range t.Responsible {
				if strings.EqualFold(p.Email, target.Email) {
					involved = true
					break
				}
			}
		}
		if !involved {
			continue
		}
		if !tasks.CanView(viewer, t) {
			hidden[t.ID] = true
		}

		// ── Workload counters (current snapshot, skip done/archived)
		if t.Status != tasks.StatusClosed && t.Status != tasks.StatusArchived {
			out.Workload.OpenCount++
			if t.Priority == tasks.PriorityCritical {
				out.Workload.CriticalOpen++
			}
			if t.Status == tasks.StatusBlocked {
				out.Workload.BlockedOpen++
			}
			// Work handed in for review is no longer due from the doer.
			if t.Deadline != nil && t.DeadlineOnDoer() {
				switch {
				case t.Deadline.Before(now):
					out.Workload.OverdueCount++
				case t.Deadline.Before(dueSoonCutoff):
					out.Workload.DueThisWeek++
				}
			}
		}

		// ── Performance: completions in window
		if t.Status == tasks.StatusClosed {
			if doneAt, ok := lastMoveTo(t, tasks.StatusClosed); ok && doneAt.After(cutoff) {
				out.Performance.Completed++
				if t.Deadline == nil || !doneAt.After(*t.Deadline) {
					onTime++
				}
				totalCloseSeconds += int64(doneAt.Sub(t.CreatedAt).Seconds())
				doneAtCopy := doneAt
				out.RecentClosures = append(out.RecentClosures, TaskBrief{
					ID:       t.ID,
					Title:    t.Title,
					Status:   t.Status,
					Priority: t.Priority,
					Deadline: t.Deadline,
					DoneAt:   &doneAtCopy,
				})
			}
		}

		// ── Reopened-from-done events in window. One bump per task.
		for _, h := range t.History {
			if h.From == tasks.StatusClosed && h.To != tasks.StatusArchived &&
				h.At.After(cutoff) {
				if strings.EqualFold(h.By, emailLower) || strings.EqualFold(t.OwnerEmail, target.Email) {
					out.Performance.ReopenedCount++
				}
				break
			}
		}

		// ── Active escalations on this task. Resolved ones don't count.
		for _, e := range t.Escalations {
			if e.ResolvedAt != nil {
				continue
			}
			out.ActiveEscalations = append(out.ActiveEscalations, EscalationBrief{
				TaskID:    t.ID,
				TaskTitle: t.Title,
				Level:     e.Level,
				Reason:    e.Reason,
				CreatedAt: e.CreatedAt,
			})
		}

		// ── Total escalations raised in window where the person is involved.
		for _, e := range t.Escalations {
			if e.CreatedAt.After(cutoff) {
				out.Performance.EscalationsRaised++
			}
		}
	}

	// Workload load score — same formula as the team list, so the
	// drill-down tile stays consistent with the row the user clicked.
	out.Workload.LoadScore = out.Workload.OpenCount +
		1*out.Workload.DueThisWeek +
		2*out.Workload.BlockedOpen +
		3*out.Workload.OverdueCount +
		2*out.Workload.CriticalOpen

	if out.Performance.Completed > 0 {
		out.Performance.OnTimeRate = float64(onTime) / float64(out.Performance.Completed)
		out.Performance.AvgTimeToCloseDays = float64(totalCloseSeconds) / float64(out.Performance.Completed) / 86400.0
	}
	out.Performance.SampleSize = out.Performance.Completed

	// ── Sort + truncate the embedded lists.

	// Recent closures: newest first.
	sort.Slice(out.RecentClosures, func(i, j int) bool {
		ai, aj := out.RecentClosures[i], out.RecentClosures[j]
		if ai.DoneAt == nil || aj.DoneAt == nil {
			return aj.DoneAt == nil
		}
		return ai.DoneAt.After(*aj.DoneAt)
	})
	if len(out.RecentClosures) > personRecentClosuresMax {
		out.RecentClosures = out.RecentClosures[:personRecentClosuresMax]
	}

	// Active escalations: highest level first, then newest.
	sort.Slice(out.ActiveEscalations, func(i, j int) bool {
		ai, aj := out.ActiveEscalations[i], out.ActiveEscalations[j]
		if ai.Level != aj.Level {
			return ai.Level > aj.Level
		}
		return ai.CreatedAt.After(aj.CreatedAt)
	})
	if len(out.ActiveEscalations) > personActiveEscalationsMax {
		out.ActiveEscalations = out.ActiveEscalations[:personActiveEscalationsMax]
	}

	out.Acceptance = acceptanceStats(allTasks, target.Email, cutoff)

	hideTasks(&out, hidden)
	return out, nil
}

// PersonTasks is one page of the work a person does (owner or responsible —
// the profile's "involved"), active or closed, cut to what the viewer may open
// (tasks.VisibilityFor, the GET /tasks rule) and, like the profile's numbers,
// never a restricted task. The caller checks auth.CanViewPerson. dueFrom and
// dueBefore, when set, keep the deadlines inside [dueFrom, dueBefore).
func (s *Service) PersonTasks(ctx context.Context, viewer *httpx.Claims, email string, p tasks.ListPage, dueFrom, dueBefore *time.Time) (tasks.TaskPage[TaskBrief], error) {
	tree, _ := s.org.(tasks.OrgTree)
	q := tasks.Query{
		DoneBy:            email,
		ExcludeRestricted: true,
		DeadlineNotBefore: dueFrom,
		DeadlineBefore:    dueBefore,
		Visibility:        tasks.VisibilityFor(viewer, tree),
	}
	page, err := s.tasks.Page(ctx, q, p)
	if err != nil {
		return tasks.TaskPage[TaskBrief]{}, err
	}
	out := tasks.TaskPage[TaskBrief]{Items: make([]TaskBrief, 0, len(page.Items)), Total: page.Total}
	for _, t := range page.Items {
		b := TaskBrief{ID: t.ID, Title: t.Title, Status: t.Status, Priority: t.Priority, Deadline: t.Deadline}
		if p.State == tasks.PageClosed {
			at := closedAt(t)
			b.DoneAt = &at
		}
		out.Items = append(out.Items, b)
	}
	return out, nil
}

// closedAt — when a closed or archived task reached that status: its last
// move into it, falling back to the last update for rows with no history
// (imports, tasks created straight into a terminal status).
func closedAt(t tasks.Task) time.Time {
	if at, ok := lastMoveTo(t, t.Status); ok {
		return at
	}
	return t.UpdatedAt
}

// hideTasks drops from a profile's lists the tasks the viewer may not open.
func hideTasks(p *PersonProfile, hidden map[string]bool) {
	keep := func(in []TaskBrief) []TaskBrief {
		out := in[:0]
		for _, b := range in {
			if !hidden[b.ID] {
				out = append(out, b)
			}
		}
		return out
	}
	p.RecentClosures = keep(p.RecentClosures)
	esc := p.ActiveEscalations[:0]
	for _, e := range p.ActiveEscalations {
		if !hidden[e.TaskID] {
			esc = append(esc, e)
		}
	}
	p.ActiveEscalations = esc
}
