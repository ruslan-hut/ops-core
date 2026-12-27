package tg

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The morning digest — the Today screen pushed into Telegram. One message per
// user at 08:30 local with the same buckets the /today route shows, as the
// buttons of the task menu (menu.go), plus the unread-inbox count. Users with
// nothing pending get nothing (calm by default); users without a linked chat
// are skipped.
//
// Who hears about what follows the person's post, not their access: everyone
// gets the tasks that relate to them (relatesTo), and whoever heads a unit also
// gets that unit's tasks. A system admin is no special case: they get what their
// post gives them.
//
// This is the "summary over spark" half of the notification policy:
// event-driven pushes stay for @mentions and escalations only, and
// even those go quiet at night (see quietHours in notify.go) because
// whatever happened overnight lands here at breakfast.

// digestData is the pure computation result for one user — split from
// the sending so digest_test.go can pin the bucket semantics without a
// bot or a DB.
type digestData struct {
	Overdue    int
	DueToday   int
	ReviewMine int
	Blocked    int
	StartReady int
	// AcceptMine — sent to the person and waiting for their acceptance;
	// Returned — their own drafts sent back to them. The daily reminder of
	// both sides of an acceptance that hasn't happened yet.
	AcceptMine int
	Returned   int
	// Sections are the menu the digest opens with.
	Sections []section
	// TopLines — up to three most-urgent task titles (overdue first,
	// then due-today), shown above the menu so the message is actionable
	// without a tap.
	TopLines []string
	// Dept — the rest of the department, for someone who heads one. Counts
	// only: the buttons above stay the person's own work.
	Dept deptCounts
}

// deptCounts is what asks for a chief's attention in the units they head,
// without the tasks that already relate to them personally.
type deptCounts struct {
	Overdue  int
	DueToday int
	Review   int
	Blocked  int
}

func (c deptCounts) empty() bool { return c == deptCounts{} }

// summary is the non-zero counters in one line.
func (c deptCounts) summary() string {
	var parts []string
	add := func(label string, n int) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", label, n))
		}
	}
	add("прострочено", c.Overdue)
	add("дедлайн сьогодні", c.DueToday)
	add("на перевірці", c.Review)
	add("заблоковано", c.Blocked)
	return strings.Join(parts, " · ")
}

// deptCountsFor buckets the open tasks of the units u manages — as their chief
// or as a team lead (auth.UserCoversTask) — the way sectionOf does: a task
// counts once, in its most urgent bucket. Zero for anyone who manages nothing.
func (b *Bot) deptCountsFor(all []tasks.Task, u auth.User, now time.Time) deptCounts {
	var c deptCounts
	me := auth.NormalizeEmail(u.Email)
	endOfDay := endOfDayOf(now)
	for _, t := range all {
		if t.Status == tasks.StatusClosed || t.Status == tasks.StatusArchived {
			continue
		}
		if relatesTo(t, me) || !b.userCoversTask(u, t) {
			continue
		}
		switch {
		case t.OverdueForDoer(now):
			c.Overdue++
		case t.DeadlineOnDoer() && t.Deadline != nil && !t.Deadline.After(endOfDay):
			c.DueToday++
		case t.Status == tasks.StatusAwaitingReview:
			c.Review++
		case t.Status == tasks.StatusBlocked:
			c.Blocked++
		}
	}
	return c
}

// empty reports nothing asking for attention. Work simply in progress doesn't:
// it would send the same message every morning.
func (d digestData) empty() bool {
	return d.Overdue == 0 && d.DueToday == 0 && d.ReviewMine == 0 && d.Blocked == 0 && d.StartReady == 0 &&
		d.AcceptMine == 0 && d.Returned == 0 && d.Dept.empty()
}

// digestFor buckets the open tasks for one user through the menu's sections,
// so the morning message and the buttons under it can't disagree.
func digestFor(all []tasks.Task, email string, now time.Time) digestData {
	d := digestData{Sections: buildSections(all, email, now)}
	var urgent []string
	for _, s := range d.Sections {
		switch s.Kind {
		case secOverdue:
			d.Overdue = len(s.Tasks)
		case secDueToday:
			d.DueToday = len(s.Tasks)
		case secReview:
			d.ReviewMine = len(s.Tasks)
		case secBlocked:
			d.Blocked = len(s.Tasks)
		case secStart:
			d.StartReady = len(s.Tasks)
		case secAccept:
			d.AcceptMine = len(s.Tasks)
		case secReturned:
			d.Returned = len(s.Tasks)
		}
		// Sections come most urgent first, and acceptance leads: nothing else
		// moves until somebody takes the work.
		if s.Kind == secAccept || s.Kind == secOverdue || s.Kind == secDueToday {
			for _, t := range s.Tasks {
				urgent = append(urgent, t.Title)
			}
		}
	}
	if len(urgent) > 3 {
		urgent = urgent[:3]
	}
	d.TopLines = urgent
	return d
}

// jobTodayDigest sends the morning digest to every linked,
// unpaused user with something pending. Registered daily at 08:30.
func (b *Bot) jobTodayDigest(ctx context.Context) {
	users, err := b.users.List(ctx)
	if err != nil {
		slog.Error("job.digest.users", "err", err)
		return
	}
	all, err := b.tasks.List(ctx, tasks.Query{})
	if err != nil {
		slog.Error("job.digest.tasks", "err", err)
		return
	}
	now := time.Now().In(b.loc)

	sent := 0
	for _, u := range users {
		if !u.TelegramActive() {
			continue
		}
		d := digestFor(all, u.Email, now)
		d.Dept = b.deptCountsFor(all, u, now)
		unread := 0
		var unreadRows []NotifRow
		if b.notif != nil {
			if n, err := b.notif.CountUnread(ctx, u.Email); err == nil {
				unread = int(n)
			}
			if unread > 0 {
				rows, err := b.notif.UnreadRecent(ctx, u.Email, inboxScanLimit)
				if err != nil {
					slog.Error("job.digest.unread", "user", u.Email, "err", err)
				}
				unreadRows = rows
				// The tasks behind those rows get their own menu section,
				// so the reader can open them from the digest.
				claims := auth.ClaimsFor(u, b.scopes)
				if sec := b.inboxSection(ctx, &claims, rows); sec != nil {
					d.Sections = append(d.Sections, *sec)
				}
			}
		}
		if d.empty() && unread == 0 {
			continue // calm by default — no "all clear" spam
		}
		var chatID int64
		if _, err := fmt.Sscan(u.TelegramChatID, &chatID); err != nil {
			continue
		}
		b.sendView(chatID, view{
			text: formatDigest(d, unread, unreadRows),
			rows: b.digestRows(d.Sections, unread),
		})
		sent++
	}
	slog.Info("job.digest.done", "sent", sent, "users", len(users))
}

// digestRows is the digest's menu plus a way into the inbox when
// something there is unread.
func (b *Bot) digestRows(secs []section, unread int) [][]tgbotapi.InlineKeyboardButton {
	rows := b.menuRows(secs)
	if unread > 0 {
		if web := b.webButton("Сповіщення ↗", "/notifications"); web != nil {
			rows = append(rows, web)
		}
	}
	return rows
}

func formatDigest(d digestData, unread int, unreadRows []NotifRow) string {
	var sb strings.Builder
	sb.WriteString(menuHeader)
	if unread > 0 {
		fmt.Fprintf(&sb, "\n\n🔔 Непрочитані сповіщення: <b>%d</b>", unread)
		lines := unreadLines(unreadRows)
		for _, l := range lines {
			fmt.Fprintf(&sb, "\n%s", l)
		}
		if rest := unread - len(lines); len(lines) > 0 && rest > 0 {
			fmt.Fprintf(&sb, "\n<i>…та ще %d</i>", rest)
		}
	}
	if len(d.TopLines) > 0 {
		sb.WriteString("\n")
		for _, t := range d.TopLines {
			fmt.Fprintf(&sb, "\n• %s", escape(t))
		}
	}
	if !d.Dept.empty() {
		fmt.Fprintf(&sb, "\n\n🏢 <b>Відділ:</b> %s", d.Dept.summary())
	}
	return sb.String()
}
