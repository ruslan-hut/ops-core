package tg

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// RunScheduler registers the full TZ §3.3.2 cron suite on the given scheduler
// and starts it. Replaces the old single-job RunDeadlineReminders. Safe to
// call when bot is nil — every job is a no-op via the bot's nil-receiver
// guards, but registration is skipped to avoid pointless wakeups.
func (b *Bot) RunScheduler(ctx context.Context, s *Scheduler) {
	if b == nil {
		return
	}
	// B3 — Wednesday 10:00 mid-week check-in prompt.
	s.Register("weekly.wednesday_checkin", Spec{Weekdays: []time.Weekday{time.Wednesday}, Hour: 10, Minute: 0}, b.jobWednesdayCheckin)

	// Personal morning digest — the /today screen pushed to Telegram.
	// 08:30, ahead of the 09:30 alert batch, so the day opens with one
	// calm summary; users with nothing pending receive nothing. It is also
	// the only deadline reminder: its overdue and due-today sections replaced
	// the separate per-task alerts.
	s.Register("daily.today_digest", Spec{Hour: 8, Minute: 30}, b.jobTodayDigest)

	// B5 — daily 09:30, deduped via a task field.
	s.Register("daily.no_checkin_alert", Spec{Hour: 9, Minute: 30}, b.jobNoCheckinAlert)

	// C2 — daily 09:30 BP liveness review reminder (TZ §3.2.2). Skipped if
	// no BP repo was passed (defensive — current main.go always wires it).
	if b.bps != nil {
		s.Register("daily.bp_review", Spec{Hour: 9, Minute: 30}, b.jobBpReviewReminder)
	}

	// @handles of linked chats. Daily because people change them, and once at
	// startup so chats linked before the field existed get theirs right away.
	s.Register("daily.telegram_usernames", Spec{Hour: 5, Minute: 0}, b.jobSyncUsernames)
	go b.jobSyncUsernames(ctx)

	s.Run(ctx)
}

// ---------- shared helpers ----------

// chatLookup builds an email→chat_id map from the users collection, keyed by
// the normalized email: task rows may spell an address in a different case.
func (b *Bot) chatLookup(ctx context.Context) (map[string]string, []auth.User, error) {
	users, err := b.users.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]string{}
	for _, u := range users {
		if u.TelegramActive() {
			out[auth.NormalizeEmail(u.Email)] = u.TelegramChatID
		}
	}
	return out, users, nil
}

// allTasksCap caps the bulk pull below. M2 scale is ≈500–1000 tasks; the cap
// is a runaway-collection guard, not an expected boundary. If we ever hit it
// in real traffic, switch jobs to status-scoped queries instead.
const allTasksCap = 5000

// allTasks pulls every task up to allTasksCap. Callers filter in-process —
// at M2 scale this is cheaper than a status-conditional Mongo query because
// each job has different status filters anyway. The Limit is a hard ceiling
// so a runaway collection cannot OOM the process during a daily cron tick.
func (b *Bot) allTasks(ctx context.Context) ([]tasks.Task, error) {
	return b.tasks.List(ctx, tasks.Query{Limit: allTasksCap})
}

// stampTask writes a notification timestamp on a task to dedupe future runs.
func (b *Bot) stampTask(ctx context.Context, taskID, field string, at time.Time) {
	if err := b.tasks.Update(ctx, taskID, bson.M{field: at}, nil); err != nil {
		slog.Error("tg.stamp", "field", field, "task", taskID, "err", err)
	}
}

// taskChats resolves the task's responsible people to their linked chats, once
// per chat. Task alerts go to them alone: an author who kept the task is among
// them by default, one who handed it over no longer hears about it.
func taskChats(chat map[string]string, t tasks.Task) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range t.Responsible {
		c := chat[auth.NormalizeEmail(p.Email)]
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// staleInProgress reports a task in work with no activity for a week: neither
// a check-in nor any other update.
func staleInProgress(t tasks.Task, now time.Time) bool {
	if t.Status != tasks.StatusInProgress {
		return false
	}
	latest := t.UpdatedAt
	for _, c := range t.Checkins {
		if c.At.After(latest) {
			latest = c.At
		}
	}
	return !latest.After(now.AddDate(0, 0, -7))
}

// ---------- B3 weekly.wednesday_checkin ----------

func (b *Bot) jobWednesdayCheckin(ctx context.Context) {
	all, err := b.allTasks(ctx)
	if err != nil {
		slog.Error("job.wed.list", "err", err)
		return
	}
	chat, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("job.wed.users", "err", err)
		return
	}
	// Group in-progress tasks by responsible email.
	byEmail := map[string][]tasks.Task{}
	for _, t := range all {
		if t.Status != tasks.StatusInProgress {
			continue
		}
		for _, p := range t.Responsible {
			if p.Email == "" {
				continue
			}
			key := auth.NormalizeEmail(p.Email)
			byEmail[key] = append(byEmail[key], t)
		}
	}
	sent := 0
	for email, ts := range byEmail {
		c := chat[email]
		if c == "" {
			continue
		}
		lines := "🟦 <b>Час для чекіну</b>\n\n"
		for _, t := range ts {
			lines += "• " + escape(t.Title) + "\n"
		}
		var chatID int64
		if _, err := fmt.Sscan(c, &chatID); err != nil {
			continue
		}
		b.sendView(chatID, view{text: lines, rows: [][]tgbotapi.InlineKeyboardButton{
			tgbotapi.NewInlineKeyboardRow(dataButton("Мої задачі", cbMenuNew)),
		}})
		sent++
	}
	slog.Info("job.wednesday_checkin done", "recipients", sent)
}

// ---------- B5 daily.no_checkin_alert ----------

func (b *Bot) jobNoCheckinAlert(ctx context.Context) {
	all, err := b.allTasks(ctx)
	if err != nil {
		slog.Error("job.no_checkin.list", "err", err)
		return
	}
	chat, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("job.no_checkin.users", "err", err)
		return
	}
	now := time.Now().In(b.loc)
	weekAgo := now.AddDate(0, 0, -7)
	sent := 0
	for _, t := range all {
		if !staleInProgress(t, now) {
			continue
		}
		// Dedupe: only notify if last unalert was >7 days ago.
		if t.NotifiedNoCheckinAt != nil && t.NotifiedNoCheckinAt.After(weekAgo) {
			continue
		}
		text := fmt.Sprintf(
			"🟠 <b>Тиждень без чекіну</b>\n\n<b>%s</b>\nЗадача в роботі, але активності не було понад 7 днів.",
			escape(t.Title),
		)
		for _, c := range taskChats(chat, t) {
			b.sendTaskAlert(c, t, text)
			sent++
		}
		b.stampTask(ctx, t.ID, "notified_no_checkin_at", now.UTC())
	}
	slog.Info("job.no_checkin_alert done", "messages", sent)
}

// ---------- C2 daily.bp_review (BP 30-day liveness reminder) ----------

func (b *Bot) jobBpReviewReminder(ctx context.Context) {
	if b.bps == nil {
		return
	}
	now := time.Now().In(b.loc)
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, b.loc)

	due, err := b.bps.NeedingReview(ctx, now.UTC())
	if err != nil {
		slog.Error("job.bp_review.list", "err", err)
		return
	}
	chat, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("job.bp_review.users", "err", err)
		return
	}
	sent := 0
	for _, p := range due {
		// Dedupe: at most one reminder per BP per local day. Once the team
		// reviews (or moves the BP off "done"), the handler clears the stamp
		// so the next overdue cycle fires again.
		if p.NotifiedReviewAt != nil && !p.NotifiedReviewAt.Before(startOfDay.UTC()) {
			continue
		}
		c := chat[auth.NormalizeEmail(p.CreatedBy)]
		if c != "" {
			daysOverdue := 0
			if p.NextReviewAt != nil {
				daysOverdue = int(now.UTC().Sub(*p.NextReviewAt).Hours() / 24)
			}
			text := fmt.Sprintf(
				"🟢 <b>БП потребує підтвердження актуальності</b>\n\n<b>%s</b>\nМинуло 30 днів з моменту завершення (+%d дн.). Підтверди в OpsCore, чи процес досі живий.",
				escape(p.Title), daysOverdue,
			)
			b.sendHTML(c, text)
			sent++
		}
		// Stamp regardless of whether we DM'd — if the creator has no chat,
		// we still don't want to scan the row again today.
		nowUTC := now.UTC()
		if err := b.bps.Update(ctx, p.ID, bson.M{"notified_review_at": nowUTC}); err != nil {
			slog.Error("job.bp_review.stamp", "bp", p.ID, "err", err)
		}
	}
	slog.Info("job.bp_review done", "messages", sent, "due", len(due))
}
