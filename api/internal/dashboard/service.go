package dashboard

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/bp"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type Service struct {
	repo       *tasks.Repo
	bps        *bp.Repo          // optional — nil safely degrades the BPsNeedingReview widget
	candidates *bp.CandidateRepo // optional — nil hides the BP-candidates widget (Phase L4)
}

func NewService(repo *tasks.Repo, bps *bp.Repo, candidates *bp.CandidateRepo) *Service {
	return &Service{repo: repo, bps: bps, candidates: candidates}
}

// Compute fetches all tasks and computes the dashboard bundle in-process.
// At current scale (≪10k tasks) this is negligible cost; we'll revisit with
// mongo aggregation pipelines if the collection grows past that.
//
// vis scopes the task read to what the caller may see; nil means unscoped
// (admin, or a caller whose scope covers the company). Every number below is
// therefore the caller's own view of the company, not the company's.
//
// match narrows that view further to the lens the caller picked. BP widgets
// aren't tasks and don't follow it.
//
// includeCandidates gates the BP-candidate widget — only admin/manager
// callers should see the "pattern detected" hints.
func (s *Service) Compute(ctx context.Context, vis *tasks.Visibility, match func(tasks.Task) bool, includeCandidates bool) (Dashboard, error) {
	all, err := s.repo.List(ctx, tasks.Query{Visibility: vis})
	if err != nil {
		return Dashboard{}, err
	}
	now := time.Now()

	d := Dashboard{
		UpcomingDeadlines: []tasks.Task{},
		ByUnit:            []UnitCount{},
		BPsNeedingReview:  []bp.BusinessProcess{},
		RecentLearnings:   []LearningEntry{},
		BPCandidates:      []bp.Candidate{},
	}

	type closedWithNote struct {
		t  tasks.Task
		at time.Time // when the task moved to done (latest matching history entry)
	}
	var closed []closedWithNote

	unitAgg := map[string]*UnitCount{}
	// An empty unit id is a real bucket, not a missing one: it counts the work
	// the migration could not route to a department, which is a number worth
	// seeing. The client labels it.
	getUnit := func(unitID string) *UnitCount {
		uc, ok := unitAgg[unitID]
		if !ok {
			uc = &UnitCount{UnitID: unitID}
			unitAgg[unitID] = uc
		}
		return uc
	}

	upcoming := make([]tasks.Task, 0, len(all))

	for _, t := range all {
		if t.Status == tasks.StatusArchived || !match(t) {
			continue
		}
		d.Totals.Total++

		overdue := t.OverdueForDoer(now)

		switch t.Status {
		case tasks.StatusClosed:
			d.Totals.Done++
		case tasks.StatusBlocked:
			d.Totals.Blocked++
		case tasks.StatusAwaitingReview:
			d.Totals.InReview++
		case tasks.StatusDraft, tasks.StatusAwaitingAcceptance:
			d.Totals.Backlog++
		}
		if overdue {
			d.Totals.Overdue++
		}

		uc := getUnit(t.UnitID)
		if t.Status == tasks.StatusClosed {
			uc.Done++
		} else {
			uc.Open++
		}
		if overdue {
			uc.Overdue++
		}

		// Upcoming deadlines are the doers' (handed in for review is not).
		if t.DeadlineOnDoer() && t.Deadline != nil {
			upcoming = append(upcoming, t)
		}

		if t.Status == tasks.StatusClosed && t.LearningNote != "" {
			at := latestHistoryAt(t, tasks.StatusClosed)
			if at.IsZero() {
				at = t.UpdatedAt
			}
			closed = append(closed, closedWithNote{t: t, at: at})
		}
	}

	if d.Totals.Total > 0 {
		d.CompletionRate = float64(d.Totals.Done) / float64(d.Totals.Total)
	}

	// Soonest-first, cap at 6.
	sort.Slice(upcoming, func(i, j int) bool {
		return upcoming[i].Deadline.Before(*upcoming[j].Deadline)
	})
	if len(upcoming) > 6 {
		upcoming = upcoming[:6]
	}
	d.UpcomingDeadlines = upcoming

	// Stable unit output: by Open desc, then unit id asc.
	for _, uc := range unitAgg {
		d.ByUnit = append(d.ByUnit, *uc)
	}
	sort.Slice(d.ByUnit, func(i, j int) bool {
		if d.ByUnit[i].Open != d.ByUnit[j].Open {
			return d.ByUnit[i].Open > d.ByUnit[j].Open
		}
		return d.ByUnit[i].UnitID < d.ByUnit[j].UnitID
	})

	// Recent learning notes (Phase L3). Newest-first, cap at 5 — the
	// dashboard widget is a feed, not an archive.
	sort.Slice(closed, func(i, j int) bool { return closed[i].at.After(closed[j].at) })
	if len(closed) > 5 {
		closed = closed[:5]
	}
	for _, c := range closed {
		d.RecentLearnings = append(d.RecentLearnings, LearningEntry{
			TaskID:    c.t.ID,
			TaskTitle: c.t.Title,
			Note:      c.t.LearningNote,
			By:        c.t.CreatedBy,
			At:        c.at.Format(time.RFC3339),
		})
	}

	// BPs whose 30-day re-confirmation has come due. Failure here is logged
	// and swallowed: the rest of the dashboard is still useful, and the
	// section just renders empty.
	if s.bps != nil {
		due, err := s.bps.NeedingReview(ctx, now)
		if err != nil {
			slog.Error("dashboard.bp_review", "err", err)
		} else {
			if len(due) > 6 {
				due = due[:6]
			}
			d.BPsNeedingReview = due
		}
	}

	// BP candidates (Phase L4) — only for admin/manager callers. Failures are
	// logged-and-swallowed, same posture as the other optional widgets.
	if includeCandidates && s.candidates != nil {
		cands, err := s.candidates.ListOpen(ctx, 5)
		if err != nil {
			slog.Error("dashboard.bp_candidates", "err", err)
		} else {
			visible := make(map[string]bool, len(all))
			for _, t := range all {
				visible[t.ID] = true
			}
			for _, c := range cands {
				d.BPCandidates = append(d.BPCandidates, c.VisibleTo(func(id string) bool { return visible[id] }))
			}
		}
	}

	return d, nil
}

// latestHistoryAt walks the task's history and returns the most recent At
// of an entry that landed in `target`. Zero time means no such entry — the
// caller falls back to UpdatedAt so the feed never drops a learning note
// just because the history was cleared somehow.
func latestHistoryAt(t tasks.Task, target string) time.Time {
	var latest time.Time
	for _, h := range t.History {
		if h.To == target && h.At.After(latest) {
			latest = h.At
		}
	}
	return latest
}
