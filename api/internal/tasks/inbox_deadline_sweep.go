package tasks

import (
	"context"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// InboxDeadlineNotifier is the subset of MentionSink the inbox-deadline
// sweeper needs. Declared here so the sweeper doesn't pull in the
// notifications package directly — same narrow-interface pattern as the
// other tasks→external integrations (BonusRecorder, FileCleaner, etc.).
// Satisfied by *notifications.InboxSink.
type InboxDeadlineNotifier interface {
	WriteDeadlineSoon(ctx context.Context, taskID, taskTitle string, recipients []string) error
	WriteDeadlinePassed(ctx context.Context, taskID, taskTitle string, recipients []string) error
}

// InboxDeadlineSweeper writes deadline_soon / deadline_passed inbox rows
// for every responsible on a task that crosses the corresponding
// threshold. Fires once per task per deadline value — a Mongo stamp on
// the task (inbox_deadline_soon_at / inbox_deadline_passed_at) gates
// re-fires. When ResolveEscalation moves the deadline forward, it
// clears both stamps so the new deadline gets its own pair of inbox
// notifications.
//
// This is the inbox twin of EscalationSweeper. They're deliberately
// separate cron jobs with distinct dedupe stamps so a hiccup in one
// channel doesn't suppress the other (we shipped a bug once where a
// single shared stamp meant a flaky Telegram push silently swallowed
// the persisted inbox row).
type InboxDeadlineSweeper struct {
	repo     *Repo
	sink     InboxDeadlineNotifier
	interval time.Duration
}

// NewInboxDeadlineSweeper wires the sweeper. interval ≤ 0 falls back
// to 15 min, which is fine for a 24h-resolution "soon" window and an
// open-ended "passed" check — tighter would burn DB scans for no UX
// gain, looser would delay the user-facing ping past the point of
// usefulness.
func NewInboxDeadlineSweeper(repo *Repo, sink InboxDeadlineNotifier, interval time.Duration) *InboxDeadlineSweeper {
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	return &InboxDeadlineSweeper{repo: repo, sink: sink, interval: interval}
}

// Run blocks until ctx is cancelled. Typically started as
// `go s.Run(ctx)`. When sink is nil (notifications disabled in this
// build) the sweeper logs a warning and returns immediately — the
// goroutine doesn't loop, so no DB scans happen.
func (s *InboxDeadlineSweeper) Run(ctx context.Context) {
	if s.sink == nil {
		slog.Warn("inbox deadline sweeper not started: nil sink")
		return
	}
	slog.Info("inbox deadline sweeper started", "interval", s.interval)
	s.tick(ctx)

	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			slog.Info("inbox deadline sweeper stopped")
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

// tick fires both triggers in sequence. Passed runs after soon so a
// task that crosses both thresholds within a single tick window
// (deadline very close to now, sweeper catches up after downtime)
// still gets both rows — the soon row lands first with the original
// stamp, the passed row second once its filter clause activates.
func (s *InboxDeadlineSweeper) tick(ctx context.Context) {
	s.fireSoon(ctx)
	s.firePassed(ctx)
}

func (s *InboxDeadlineSweeper) fireSoon(ctx context.Context) {
	due, err := s.repo.findInboxDeadlineSoonCandidates(ctx)
	if err != nil {
		slog.Error("inbox.deadline_soon.find", "err", err)
		return
	}
	for _, t := range due {
		recips := personEmails(t.Responsible)
		if len(recips) == 0 {
			// No responsible[] → nothing to fan out. Stamp anyway so
			// this task doesn't requeue every tick for the next 24h.
			if err := s.repo.MarkInboxDeadlineSoonAt(ctx, t.ID); err != nil {
				slog.Error("inbox.deadline_soon.mark_noop", "task", t.ID, "err", err)
			}
			continue
		}
		if err := s.sink.WriteDeadlineSoon(ctx, t.ID, t.Title, recips); err != nil {
			// Sink-level error already logged inside writeMany. Don't
			// stamp — leave the task in the queue so the next tick
			// retries (better duplicate than missed).
			slog.Error("inbox.deadline_soon.write", "task", t.ID, "err", err)
			continue
		}
		if err := s.repo.MarkInboxDeadlineSoonAt(ctx, t.ID); err != nil {
			// Inbox row already landed; stamping failed. Next tick
			// will re-fire — accepted trade-off vs. losing the
			// notification entirely.
			slog.Error("inbox.deadline_soon.mark", "task", t.ID, "err", err)
		}
	}
}

func (s *InboxDeadlineSweeper) firePassed(ctx context.Context) {
	due, err := s.repo.findInboxDeadlinePassedCandidates(ctx)
	if err != nil {
		slog.Error("inbox.deadline_passed.find", "err", err)
		return
	}
	for _, t := range due {
		recips := personEmails(t.Responsible)
		if len(recips) == 0 {
			if err := s.repo.MarkInboxDeadlinePassedAt(ctx, t.ID); err != nil {
				slog.Error("inbox.deadline_passed.mark_noop", "task", t.ID, "err", err)
			}
			continue
		}
		if err := s.sink.WriteDeadlinePassed(ctx, t.ID, t.Title, recips); err != nil {
			slog.Error("inbox.deadline_passed.write", "task", t.ID, "err", err)
			continue
		}
		if err := s.repo.MarkInboxDeadlinePassedAt(ctx, t.ID); err != nil {
			slog.Error("inbox.deadline_passed.mark", "task", t.ID, "err", err)
		}
	}
}

// findInboxDeadlineSoonCandidates returns tasks whose deadline is in
// the next 24h and haven't yet had their deadline_soon inbox row
// fired. Closed / archived tasks are excluded; the row only makes
// sense while the work is still open.
//
// Dedupe is the simple "stamp IS NULL" form rather than the
// escalation sweeper's "$expr: stamp < deadline" trick — for the soon
// trigger the firing time is always inside [deadline-24h, deadline],
// so a stamp set during firing is always < deadline and the $expr
// would re-fire every tick. Re-arming on a deadline shift is handled
// in ResolveEscalation, which clears the stamp when newDeadline lands.
func (r *Repo) findInboxDeadlineSoonCandidates(ctx context.Context) ([]Task, error) {
	now := nowUTC()
	soonHorizon := now.Add(24 * time.Hour)
	filter := bson.M{
		"deadline":               bson.M{"$ne": nil, "$gt": now, "$lt": soonHorizon},
		"status":                 bson.M{"$nin": []string{StatusClosed, StatusArchived, StatusAwaitingReview}},
		"inbox_deadline_soon_at": nil,
	}
	cur, err := r.coll.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// findInboxDeadlinePassedCandidates returns tasks whose deadline is
// already in the past and haven't yet had their deadline_passed inbox
// row fired. Only tasks overdue for the doer (DoerOverdueFilter): not closed,
// archived, or handed in for review.
//
// Same dedupe rationale as findInboxDeadlineSoonCandidates — we lean
// on the patch path (ResolveEscalation) to clear the stamp on a
// forward shift rather than encode it in the query.
func (r *Repo) findInboxDeadlinePassedCandidates(ctx context.Context) ([]Task, error) {
	now := nowUTC()
	filter := DoerOverdueFilter(now)
	filter["inbox_deadline_passed_at"] = nil
	cur, err := r.coll.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// MarkInboxDeadlineSoonAt stamps inbox_deadline_soon_at = now on a
// task. Idempotent at the row level — re-stamping just overwrites the
// time, which no consumer relies on beyond "is set".
func (r *Repo) MarkInboxDeadlineSoonAt(ctx context.Context, taskID string) error {
	return r.Update(ctx, taskID, bson.M{"inbox_deadline_soon_at": nowUTC()}, nil)
}

// MarkInboxDeadlinePassedAt stamps inbox_deadline_passed_at = now on
// a task. Same idempotent shape as MarkInboxDeadlineSoonAt.
func (r *Repo) MarkInboxDeadlinePassedAt(ctx context.Context, taskID string) error {
	return r.Update(ctx, taskID, bson.M{"inbox_deadline_passed_at": nowUTC()}, nil)
}
