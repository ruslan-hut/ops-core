package tasks

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
)

// SnoozeNotifier is the subset of the inbox sink the snooze sweeper needs,
// declared here for the same reason InboxDeadlineNotifier is: this package
// doesn't import notifications. Satisfied by *notifications.InboxSink.
type SnoozeNotifier interface {
	WriteSnoozeDue(ctx context.Context, taskID, taskTitle, note string, recipients []string) error
}

// SnoozeSweeper is the other half of the snooze: without it, SnoozedUntil
// would be a date nobody reads. Every tick it takes the tasks whose snooze
// has run out, stamps SnoozeWokeAt and writes a snooze_due inbox row to the
// people on the task — so a deferred task comes back by itself instead of
// waiting to be remembered.
//
// The stamp is the dedupe, exactly as inbox_deadline_soon_at is for the
// deadline sweeper, and it is also what keeps the woken task on Today until
// somebody answers it. Only a person clears it: picking the task up
// (Unsnooze) or putting it off again (Snooze).
type SnoozeSweeper struct {
	repo     *Repo
	bus      EscalationBroadcaster
	sink     SnoozeNotifier
	interval time.Duration
}

// NewSnoozeSweeper wires the sweeper. interval ≤ 0 falls back to 5 min:
// people snooze to the day or the hour, so finer resolution would buy
// nothing but DB scans. sink may be nil (notifications disabled) — tasks
// still wake up, they just wake quietly.
func NewSnoozeSweeper(repo *Repo, bus EscalationBroadcaster, sink SnoozeNotifier, interval time.Duration) *SnoozeSweeper {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	return &SnoozeSweeper{repo: repo, bus: bus, sink: sink, interval: interval}
}

// Run blocks until ctx is cancelled. Typically started as `go s.Run(ctx)`.
// The first tick happens immediately, which is what catches the tasks whose
// snooze expired while the process was down.
func (s *SnoozeSweeper) Run(ctx context.Context) {
	slog.Info("snooze sweeper started", "interval", s.interval)
	s.tick(ctx)

	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			slog.Info("snooze sweeper stopped")
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

// tick wakes every task whose snooze has run out.
//
// The inbox row is written *before* the stamp lands, deliberately: a crash in
// between re-fires the row on the next tick (a duplicate reminder), where the
// other order would drop it (a reminder that never arrives). For a mechanism
// whose entire job is not to forget, a duplicate is the cheaper failure — the
// same trade the deadline sweepers make with their stamps.
func (s *SnoozeSweeper) tick(ctx context.Context) {
	due, err := s.repo.findDueSnoozes(ctx)
	if err != nil {
		slog.Error("snooze.find", "err", err)
		return
	}
	for _, t := range due {
		// Finished while asleep: the reminder has nothing left to ask for,
		// so the snooze is dropped outright and nobody is told. Waking
		// closed work would put it in front of someone with nothing to do.
		if t.Status == StatusClosed || t.Status == StatusArchived {
			if err := s.repo.dropSnooze(ctx, t); err != nil {
				slog.Error("snooze.drop", "task", t.ID, "err", err)
			}
			continue
		}
		if s.sink != nil {
			if recips := snoozeRecipients(t); len(recips) > 0 {
				if err := s.sink.WriteSnoozeDue(ctx, t.ID, t.Title, t.SnoozeReason, recips); err != nil {
					// Leave the stamp off so the next tick retries. The
					// task surfaces late rather than silently.
					slog.Error("snooze.write", "task", t.ID, "err", err)
					continue
				}
			}
		}
		if err := s.repo.markSnoozeWoke(ctx, t); err != nil {
			slog.Error("snooze.wake", "task", t.ID, "err", err)
			continue
		}
		if s.bus != nil {
			if fresh, err := s.repo.Get(ctx, t.ID); err == nil {
				s.bus.BroadcastWhere(realtime.EventTaskUpdated, fresh,
					func(c *httpx.Claims) bool { return CanView(c, fresh) })
			}
		}
		slog.Info("snooze.woke", "task", t.ID, "until", t.SnoozedUntil)
	}
}

// snoozeRecipients is who hears that a task woke up: the people responsible
// for it, plus whoever deferred it. The latter matters when a chief or a
// team lead put somebody else's task to sleep — the reminder they set comes
// back to them too, rather than only to the person they set it for.
func snoozeRecipients(t Task) []string {
	out := personEmails(t.Responsible)
	by := strings.ToLower(strings.TrimSpace(t.SnoozedBy))
	if by != "" && !slices.Contains(out, by) {
		out = append(out, by)
	}
	return filterReachable(t, out)
}

// filterReachable drops anyone who can't open the task — someone named on a
// task of a project that was closed around them, which is the same reason
// comments filter their recipients.
func filterReachable(t Task, emails []string) []string {
	out := make([]string, 0, len(emails))
	for _, e := range emails {
		if reachable(t, e) {
			out = append(out, e)
		}
	}
	return out
}

// findDueSnoozes returns the tasks whose snooze has run out and whose
// reminder hasn't fired yet. Closed and archived tasks are included on
// purpose — tick drops their snooze without notifying, so a task finished
// while asleep doesn't keep a stale date.
func (r *Repo) findDueSnoozes(ctx context.Context) ([]Task, error) {
	filter := bson.M{
		"snoozed_until":  bson.M{"$ne": nil, "$lte": nowUTC()},
		"snooze_woke_at": nil,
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

// markSnoozeWoke stamps the fired reminder and appends the "due" row to the
// log. Conditional on the date it was read at, so a snooze pushed further
// out between the find and the write isn't stamped as though it had come
// due — the re-snooze wins and the new date gets its own reminder.
func (r *Repo) markSnoozeWoke(ctx context.Context, t Task) error {
	now := nowUTC()
	ev := SnoozeEvent{Until: t.SnoozedUntil, Reason: t.SnoozeReason, At: now, Via: SnoozeViaDue}
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": t.ID, "snoozed_until": t.SnoozedUntil},
		bson.M{
			"$set":  bson.M{"snooze_woke_at": now, "updated_at": now},
			"$push": bson.M{"snooze_log": ev},
		})
	return err
}

// dropSnooze takes the snooze off a task that finished while asleep. No log
// row: nothing happened to the work, the reminder simply stopped applying.
func (r *Repo) dropSnooze(ctx context.Context, t Task) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": t.ID, "snoozed_until": t.SnoozedUntil},
		bson.M{"$set": clearSnooze(nowUTC())})
	return err
}
