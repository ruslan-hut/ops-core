package tasks

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// changeDeadlineMoved is the inbox change key for a deadline that moved.
const changeDeadlineMoved = "deadlineMoved"

// newDeadlineChange is the log entry for moving a task's deadline from `from`
// to `to`. ok is false when nothing moves — the same instant re-sent by a
// form that patches every field is not a postponement.
func newDeadlineChange(from *time.Time, to time.Time, via, reason string, c *httpx.Claims, now time.Time) (DeadlineChange, bool) {
	if from != nil && from.Equal(to) {
		return DeadlineChange{}, false
	}
	ch := DeadlineChange{To: to.UTC(), Via: via, Reason: strings.TrimSpace(reason), At: now}
	if from != nil {
		f := from.UTC()
		ch.From = &f
	}
	if c != nil {
		ch.By, ch.ByName = c.Email, c.Name
	}
	return ch, true
}

// UndoWindow is how soon a move put straight back by the same person counts
// as a mis-click undone (the toast's Undo), not two postponements.
const UndoWindow = 15 * time.Minute

// EffectiveMoves drops a move and its undo: the same person putting the
// deadline back where it was within UndoWindow. Everything that counts moves
// — the chief's alert, the exec dashboard, the web — counts these. Time given
// back on a return from review (DeadlineViaReviewReturn) is no move either.
func EffectiveMoves(all []DeadlineChange) []DeadlineChange {
	log := make([]DeadlineChange, 0, len(all))
	for _, ch := range all {
		if ch.Via != DeadlineViaReviewReturn {
			log = append(log, ch)
		}
	}
	out := make([]DeadlineChange, 0, len(log))
	for i := 0; i < len(log); i++ {
		if i+1 < len(log) {
			a, b := log[i], log[i+1]
			if a.From != nil && strings.EqualFold(a.By, b.By) && b.To.Equal(*a.From) &&
				b.At.Sub(a.At) >= 0 && b.At.Sub(a.At) <= UndoWindow {
				i++
				continue
			}
		}
		out = append(out, log[i])
	}
	return out
}

// deadlineChiefs is who hears that a deadline moved: the chief over the unit
// the task sits in and the chief of whoever does it — they are the ones whose
// plans the date was part of — minus whoever moved it.
func deadlineChiefs(unitChief, doersChief, actor string) []string {
	var out []string
	for _, e := range []string{unitChief, doersChief} {
		out = appendMissing(out, strings.ToLower(strings.TrimSpace(e)))
	}
	return emailsExcept(out, actor)
}

// DeadlineMovedNotifier is the Telegram half of telling a chief about a moved
// deadline. Satisfied by *tg.Bot; optional, like the rest of h.tg.
type DeadlineMovedNotifier interface {
	NotifyDeadlineMoved(ctx context.Context, t Task, ch DeadlineChange, count int, recipients []string)
}

// notifyDeadlineMoved tells the chiefs (inbox + Telegram) that t's deadline
// moved, and how many times it has now. t is the task after the move, with
// ch already in its log. Returns who was told, so a caller sending its own
// "changed" ping can leave them out of it. Best-effort: the move is written.
func (h *Handler) notifyDeadlineMoved(t Task, ch DeadlineChange, c *httpx.Claims) []string {
	recipients := deadlineChiefs(h.chiefEmailFor(t), chiefOfDoers(h.lookup(), t), c.Email)
	if len(recipients) == 0 {
		return nil
	}
	// The same count the dashboard shows: a move put straight back is a
	// mis-click undone, not two postponements.
	count := len(EffectiveMoves(t.DeadlineChanges))
	args := map[string]string{
		"from":  "—",
		"to":    ch.To.UTC().Format(time.RFC3339),
		"count": strconv.Itoa(count),
	}
	if ch.From != nil {
		args["from"] = ch.From.UTC().Format(time.RFC3339)
	}
	if ch.Reason != "" {
		args["reason"] = ch.Reason
	}
	key := changeDeadlineMoved
	if ch.Reason != "" {
		key = changeDeadlineMoved + "Reason"
	}
	fireAndForget(func(ctx context.Context) {
		if h.mentions != nil {
			if err := h.mentions.WriteChanged(ctx, t.ID, t.Title, c.Email, c.Name, key, args, recipients); err != nil {
				slog.Warn("tasks.deadline_moved_notify_failed", "task", t.ID, "err", err)
			}
		}
		if n, ok := h.tg.(DeadlineMovedNotifier); ok && n != nil {
			n.NotifyDeadlineMoved(ctx, t, ch, count, recipients)
		}
	})
	return recipients
}
