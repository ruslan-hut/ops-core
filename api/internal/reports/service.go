// Package reports composes meeting-time artifacts from the live tasks + bp
// collections. The first artifact is the weekly meeting protocol PDF (TZ §5.2);
// future bulk exports can hang off the same Service.
package reports

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/bp"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// MaxWindow caps the protocol window so a malformed request can't pull months
// of data on a tight loop. 90 days covers any realistic post-mortem range.
const MaxWindow = 90 * 24 * time.Hour

// Protocol is the aggregated view rendered into the PDF. It is also returned
// from the service so future callers (Telegram digest, JSON export) can reuse
// the same shape without re-walking the collections.
type Protocol struct {
	From time.Time
	To   time.Time

	Done       []TaskRow
	InProgress []TaskRow
	NotDone    []TaskRow
	NewTasks   []TaskRow

	TopBlockers     []BlockerRow
	OpenEscalations []EscalationRow
	BPsNeedingRev   []BPReviewRow
}

type TaskRow struct {
	ID            string
	Title         string
	Status        string
	Priority      string
	Responsible   string
	CreatedAt     time.Time
	Deadline      *time.Time
	DoneAt        *time.Time // populated for the Done bucket
	BlockedReason string     // populated for blocked rows in NotDone
}

type BlockerRow struct {
	Title          string
	BlockedSeconds int64
}

type EscalationRow struct {
	TaskTitle string
	Level     int
	Reason    string
	CreatedAt time.Time
}

type BPReviewRow struct {
	Title       string
	DaysOverdue int
}

type Service struct {
	tasks *tasks.Repo
	bps   *bp.Repo
	org   interface{ Roots() []string }
}

func NewService(t *tasks.Repo, b *bp.Repo) *Service { return &Service{tasks: t, bps: b} }

// WithOrgTree supplies the top-level units, to tell who sees the whole company.
func (s *Service) WithOrgTree(org interface{ Roots() []string }) *Service {
	s.org = org
	return s
}

func (s *Service) seesEverything(viewer *httpx.Claims) bool {
	var roots []string
	if s.org != nil {
		roots = s.org.Roots()
	}
	return auth.SeesEverything(viewer, roots)
}

// MeetingProtocol aggregates everything the weekly meeting needs from tasks
// and BPs scoped to [from, to]. Both bounds are inclusive on the from side,
// exclusive on the to side, mirroring how `time.Time.Before/After` reads.
func (s *Service) MeetingProtocol(ctx context.Context, viewer *httpx.Claims, from, to time.Time) (Protocol, error) {
	if !from.Before(to) {
		return Protocol{}, fmt.Errorf("from must be before to")
	}
	if to.Sub(from) > MaxWindow {
		return Protocol{}, fmt.Errorf("window exceeds %d days", int(MaxWindow/(24*time.Hour)))
	}

	// The whole company for whoever sees everything, a chief's own units otherwise.
	query := tasks.Query{ExcludeRestricted: true}
	whole := s.seesEverything(viewer)
	if !whole {
		query.UnitIDs = append([]string{}, viewer.Scope...)
	}
	allTasks, err := s.tasks.List(ctx, query)
	if err != nil {
		return Protocol{}, err
	}
	allBPs, err := s.bps.List(ctx)
	if err != nil {
		return Protocol{}, err
	}

	out := Protocol{From: from, To: to}

	for _, t := range allTasks {
		if t.Status == tasks.StatusArchived {
			// archived rows aren't useful in a meeting recap — they were
			// retired by hand and the team has already moved on.
			continue
		}

		// --- Done bucket (closed in window) ----------------------------------
		if t.Status == tasks.StatusClosed {
			if doneAt, ok := lastMoveTo(t, tasks.StatusClosed); ok &&
				!doneAt.Before(from) && doneAt.Before(to) {
				row := taskRow(t)
				da := doneAt
				row.DoneAt = &da
				out.Done = append(out.Done, row)
			}
			continue
		}

		// --- New tasks created in window -------------------------------------
		if !t.CreatedAt.Before(from) && t.CreatedAt.Before(to) {
			out.NewTasks = append(out.NewTasks, taskRow(t))
		}

		// --- In-progress / Not-done buckets ----------------------------------
		// Skip rows created strictly after the meeting window — the meeting
		// can't be reporting on something that didn't exist yet.
		if t.CreatedAt.After(to) {
			continue
		}

		switch t.Status {
		case tasks.StatusInProgress, tasks.StatusAwaitingReview:
			out.InProgress = append(out.InProgress, taskRow(t))
		case tasks.StatusDraft, tasks.StatusAwaitingAcceptance, tasks.StatusAwaitingStart, tasks.StatusBlocked:
			row := taskRow(t)
			if t.Status == tasks.StatusBlocked {
				row.BlockedReason = t.BlockedReason
			}
			out.NotDone = append(out.NotDone, row)
		}

		// --- Open escalations (regardless of status) -------------------------
		for _, e := range t.Escalations {
			if e.ResolvedAt != nil {
				continue
			}
			out.OpenEscalations = append(out.OpenEscalations, EscalationRow{
				TaskTitle: t.Title,
				Level:     e.Level,
				Reason:    e.Reason,
				CreatedAt: e.CreatedAt,
			})
		}

		// --- Top blockers — wall-clock seconds spent in `blocked`,
		// intersected with the meeting window so a long-blocked task doesn't
		// dominate every protocol forever.
		if blocked := blockedSecondsInWindow(t, from, to); blocked > 0 {
			out.TopBlockers = append(out.TopBlockers, BlockerRow{
				Title:          t.Title,
				BlockedSeconds: blocked,
			})
		}
	}

	// Done bucket: most recent first.
	sort.Slice(out.Done, func(i, j int) bool {
		return out.Done[i].DoneAt.After(*out.Done[j].DoneAt)
	})
	// In-progress / not-done: deadline asc with no-deadline rows last.
	sortByDeadline(out.InProgress)
	sortByDeadline(out.NotDone)
	// New tasks chronological (oldest first).
	sort.Slice(out.NewTasks, func(i, j int) bool {
		return out.NewTasks[i].CreatedAt.Before(out.NewTasks[j].CreatedAt)
	})
	// Top 3 blockers desc by accumulated time.
	sort.Slice(out.TopBlockers, func(i, j int) bool {
		return out.TopBlockers[i].BlockedSeconds > out.TopBlockers[j].BlockedSeconds
	})
	if len(out.TopBlockers) > 3 {
		out.TopBlockers = out.TopBlockers[:3]
	}
	// Open escalations: highest level first, ties by createdAt asc.
	sort.Slice(out.OpenEscalations, func(i, j int) bool {
		if out.OpenEscalations[i].Level != out.OpenEscalations[j].Level {
			return out.OpenEscalations[i].Level > out.OpenEscalations[j].Level
		}
		return out.OpenEscalations[i].CreatedAt.Before(out.OpenEscalations[j].CreatedAt)
	})

	// --- BPs needing review at the end of the window --------------------
	for _, b := range allBPs {
		if b.Status != bp.StatusDone || b.NextReviewAt == nil || (!whole && !auth.InAnyScope(viewer, b.OwnerUnitIDs)) {
			continue
		}
		if b.NextReviewAt.After(to) {
			continue
		}
		days := int(to.Sub(*b.NextReviewAt) / (24 * time.Hour))
		if days < 0 {
			days = 0
		}
		out.BPsNeedingRev = append(out.BPsNeedingRev, BPReviewRow{Title: b.Title, DaysOverdue: days})
	}
	sort.Slice(out.BPsNeedingRev, func(i, j int) bool {
		return out.BPsNeedingRev[i].DaysOverdue > out.BPsNeedingRev[j].DaysOverdue
	})

	return out, nil
}

func taskRow(t tasks.Task) TaskRow {
	return TaskRow{
		ID:          t.ID,
		Title:       t.Title,
		Status:      t.Status,
		Priority:    t.Priority,
		Responsible: joinResponsible(t.Responsible),
		CreatedAt:   t.CreatedAt,
		Deadline:    t.Deadline,
	}
}

func joinResponsible(rs []tasks.Person) string {
	out := ""
	for i, r := range rs {
		if i > 0 {
			out += ", "
		}
		switch {
		case r.Name != "":
			out += r.Name
		case r.Email != "":
			out += r.Email
		}
	}
	return out
}

func sortByDeadline(rows []TaskRow) {
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i].Deadline, rows[j].Deadline
		switch {
		case a == nil && b == nil:
			return rows[i].Title < rows[j].Title
		case a == nil:
			return false
		case b == nil:
			return true
		}
		return a.Before(*b)
	})
}

// lastMoveTo returns the most recent timestamp of a history move into `to`.
// Mirror of the helper in analytics — duplicated here to keep the packages
// independent (analytics doesn't import reports and vice versa).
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

// blockedSecondsInWindow accumulates the wall-clock seconds the task spent in
// `blocked` status that fall inside [from, to). An interval that started
// before `from` is clipped to from; an open interval (still blocked) is
// clipped to `to`.
func blockedSecondsInWindow(t tasks.Task, from, to time.Time) int64 {
	var total int64
	var enteredAt *time.Time
	clip := func(start, end time.Time) {
		if start.Before(from) {
			start = from
		}
		if end.After(to) {
			end = to
		}
		if end.After(start) {
			total += int64(end.Sub(start).Seconds())
		}
	}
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
			clip(*enteredAt, h.At)
			enteredAt = nil
		}
	}
	if enteredAt != nil && t.Status == tasks.StatusBlocked {
		clip(*enteredAt, to)
	}
	return total
}
