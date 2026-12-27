package tasks

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// EscalationBroadcaster mirrors the broadcaster interface in the handler so
// the sweeper can ship `task.escalated` events without depending on the
// concrete realtime hub.
type EscalationBroadcaster interface {
	BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool)
}

// AutoEscalationNotifier is satisfied by *tg.Bot — DMs the auto-escalation
// recipient set (the doers and their team lead from L1; owner, reviewer and the
// doers' chief from L2 — see EscalationManagers). Optional — the sweeper
// degrades to "no Telegram" if nil.
type AutoEscalationNotifier interface {
	NotifyAutoEscalation(ctx context.Context, t Task, level int)
}

// ReviewEscalationNotifier is the optional half of the notifier that tells a
// reviewer their review has waited past ReviewDueAt (*tg.Bot). Without it the
// escalation is still recorded and broadcast.
type ReviewEscalationNotifier interface {
	NotifyReviewEscalation(ctx context.Context, t Task)
}

// EscalationSweeper finds tasks whose deadline has passed while the work is
// still the doers' (OverdueForDoer), and creates a ladder-driven escalation
// entry per fresh miss; and reviews that have waited past ReviewDueAt, with one
// escalation to the reviewer per hand-in. Runs once at startup (backfill) and
// then on a fixed interval.
type EscalationSweeper struct {
	repo     *Repo
	bus      EscalationBroadcaster
	notifier AutoEscalationNotifier
	interval time.Duration
}

// NewEscalationSweeper wires the sweeper. interval ≤ 0 falls back to 5 min,
// which is the right cadence for an internal tool: deadlines are wall-clock
// minutes, but a tighter interval just burns DB scans for no UX gain.
func NewEscalationSweeper(repo *Repo, bus EscalationBroadcaster, notifier AutoEscalationNotifier, interval time.Duration) *EscalationSweeper {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	return &EscalationSweeper{repo: repo, bus: bus, notifier: notifier, interval: interval}
}

// Run blocks until ctx is cancelled. Typically started as `go s.Run(ctx)`.
func (s *EscalationSweeper) Run(ctx context.Context) {
	slog.Info("escalation sweeper started", "interval", s.interval)
	s.tick(ctx)

	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			slog.Info("escalation sweeper stopped")
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

func (s *EscalationSweeper) tick(ctx context.Context) {
	s.sweepDoers(ctx)
	s.sweepReviews(ctx)
}

func (s *EscalationSweeper) sweepDoers(ctx context.Context) {
	due, err := s.repo.findFreshMisses(ctx)
	if err != nil {
		slog.Error("sweep.find", "err", err)
		return
	}
	for _, t := range due {
		count, err := s.repo.MarkMissed(ctx, t.ID)
		if err != nil {
			slog.Error("sweep.markMissed", "task", t.ID, "err", err)
			continue
		}
		level := count
		if level > 3 {
			level = 3
		}
		reason := autoEscalationReason(level, *t.Deadline)
		e, err := s.repo.AddEscalation(ctx, t.ID, level, reason, SystemInitiator, SystemInitiatorName)
		if err != nil {
			slog.Error("sweep.addEscalation", "task", t.ID, "err", err)
			continue
		}
		// Re-fetch so the broadcast payload carries the new escalation entry +
		// updated miss count (subscribers swap in the full task to refresh UI).
		fresh, err := s.repo.Get(ctx, t.ID)
		if err != nil {
			slog.Error("sweep.reload", "task", t.ID, "err", err)
			continue
		}
		s.broadcastEscalated(fresh)
		if s.notifier != nil {
			// Detach from the sweeper tick context (short-lived, may be
			// cancelled before the Telegram send completes); fireAndForget
			// caps the I/O so the goroutine can't outlive a graceful shutdown.
			t, l := fresh, level
			fireAndForget(func(ctx context.Context) {
				s.notifier.NotifyAutoEscalation(ctx, t, l)
			})
		}
		slog.Info("sweep.escalated",
			"task", t.ID, "level", level, "miss_count", count, "esc_id", e.ID)
	}
}

// sweepReviews escalates, to the reviewer, each review that has waited past
// ReviewDueAt — once per hand-in (review_missed_at). The doer's miss counter
// is not touched: the lateness is the reviewer's.
func (s *EscalationSweeper) sweepReviews(ctx context.Context) {
	now := nowUTC()
	due, err := s.repo.findReviewMisses(ctx, now)
	if err != nil {
		slog.Error("sweep.review.find", "err", err)
		return
	}
	for _, t := range due {
		dueAt, _ := t.ReviewDueAt()
		e, added, err := s.repo.AddReviewEscalation(ctx, t, reviewEscalationReason(t, dueAt), now)
		if err != nil {
			slog.Error("sweep.review.addEscalation", "task", t.ID, "err", err)
			continue
		}
		if !added {
			continue
		}
		fresh, err := s.repo.Get(ctx, t.ID)
		if err != nil {
			slog.Error("sweep.reload", "task", t.ID, "err", err)
			continue
		}
		s.broadcastEscalated(fresh)
		if n, ok := s.notifier.(ReviewEscalationNotifier); ok && n != nil {
			ft := fresh
			fireAndForget(func(ctx context.Context) {
				n.NotifyReviewEscalation(ctx, ft)
			})
		}
		slog.Info("sweep.review_escalated", "task", t.ID, "esc_id", e.ID)
	}
}

// broadcastEscalated ships the task with its new escalation to whoever may see
// it (subscribers swap in the full task to refresh the UI).
func (s *EscalationSweeper) broadcastEscalated(t Task) {
	if s.bus == nil {
		return
	}
	canView := func(c *httpx.Claims) bool { return CanView(c, t) }
	s.bus.BroadcastWhere(realtime.EventTaskEscalated, t, canView)
	s.bus.BroadcastWhere(realtime.EventTaskUpdated, t, canView)
}

// findFreshMisses returns tasks where:
//   - the deadline has passed while the work is the doers' (DoerOverdueFilter:
//     not closed, archived or in review),
//   - we haven't yet recorded a miss for *this* deadline (last_missed_at is
//     either unset or older than the current deadline).
//
// The Mongo query expresses the third condition with $expr because a field
// comparison inside the same document needs aggregation operators.
func (r *Repo) findFreshMisses(ctx context.Context) ([]Task, error) {
	filter := DoerOverdueFilter(nowUTC())
	filter["$expr"] = bson.M{"$or": []bson.M{
		{"$eq": []any{"$last_missed_at", nil}},
		{"$lt": []any{"$last_missed_at", "$deadline"}},
	}}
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

func autoEscalationReason(level int, deadline time.Time) string {
	switch level {
	case 1:
		return "Дедлайн пропущено (автоматична L1). Дедлайн був: " + deadline.Format("2006-01-02 15:04 MST")
	case 2:
		return "Повторне пропущення дедлайну (автоматична L2). Дедлайн був: " + deadline.Format("2006-01-02 15:04 MST")
	default:
		return "Третє пропущення дедлайну (автоматична L3). Дедлайн був: " + deadline.Format("2006-01-02 15:04 MST")
	}
}

// findReviewMisses returns tasks in review whose review is overdue
// (ReviewOverdue) and not yet escalated for this hand-in: review_missed_at is
// unset or older than review_requested_at. Mongo narrows to reviews past their
// deadline; the working-day grace is applied here.
func (r *Repo) findReviewMisses(ctx context.Context, now time.Time) ([]Task, error) {
	filter := bson.M{
		"status":   StatusAwaitingReview,
		"deadline": bson.M{"$ne": nil, "$lt": now},
		"$expr": bson.M{"$or": []bson.M{
			{"$eq": []any{bson.M{"$ifNull": []any{"$review_missed_at", nil}}, nil}},
			{"$lt": []any{"$review_missed_at", "$review_requested_at"}},
		}},
	}
	cur, err := r.coll.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	var all []Task
	if err := cur.All(ctx, &all); err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(all))
	for _, t := range all {
		if t.ReviewOverdue(now) {
			out = append(out, t)
		}
	}
	return out, nil
}

// AddReviewEscalation raises the late-review escalation and stamps
// review_missed_at = now in one write, on a task still in the review it was
// read in (same status, same hand-in, not stamped since). added is false when
// the review was decided or handed in again meanwhile — so one hand-in never
// gets two escalations, and none lands on work already sent back.
func (r *Repo) AddReviewEscalation(ctx context.Context, t Task, reason string, now time.Time) (Escalation, bool, error) {
	e := Escalation{
		ID: "e" + uuid.NewString(), Level: 1, Kind: EscalationKindReview, Reason: reason,
		Initiator: SystemInitiator, InitiatorName: SystemInitiatorName, CreatedAt: now,
	}
	filter := bson.M{
		"_id":                 t.ID,
		"status":              StatusAwaitingReview,
		"review_requested_at": t.ReviewRequestedAt,
		"review_missed_at":    t.ReviewMissedAt,
	}
	res, err := r.coll.UpdateOne(ctx, filter, bson.M{
		"$set":  bson.M{"review_missed_at": now, "updated_at": now},
		"$push": bson.M{"escalations": e},
	})
	if err != nil {
		return Escalation{}, false, err
	}
	return e, res.MatchedCount > 0, nil
}

func reviewEscalationReason(t Task, due time.Time) string {
	reason := "Перевірка затягнулася (автоматична L1): робота чекає на перевірку довше строку"
	if t.Reviewer != nil {
		reason += ". Перевіряє: " + personLabel(*t.Reviewer)
	}
	if t.ReviewRequestedAt != nil {
		reason += ". Здано: " + t.ReviewRequestedAt.Format("2006-01-02 15:04 MST")
	}
	return reason + ". Строк перевірки: " + due.Format("2006-01-02 15:04 MST")
}
