package tg

// The unread-inbox part of the morning digest. A counter on its own
// ("🔔 3") tells the reader that something was missed but not what, so
// the digest lists the newest unread rows: what happened, in which task,
// and from whom. Capped at unreadListLimit — past that the message would
// bury the day's own tasks, and the web inbox has the rest.

import (
	"context"
	"log/slog"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// NotifInbox is the slice of the notifications repo the digest needs.
// Interface so tg doesn't import notifications (that would cycle:
// tg→tasks→notifications); main.go adapts the repo to it.
type NotifInbox interface {
	CountUnread(ctx context.Context, email string) (int64, error)
	UnreadRecent(ctx context.Context, email string, limit int) ([]NotifRow, error)
}

// NotifRow is one inbox row flattened to what a digest line shows. The
// change vocabulary (ChangeKey / ChangeArgs) is the notifications
// package's; the wording for it lives here, with the rest of the bot's
// text.
type NotifRow struct {
	Kind       string
	TaskID     string
	Title      string
	Actor      string
	Excerpt    string
	ChangeKey  string
	ChangeArgs map[string]string
}

// unreadListLimit caps the listed rows; unreadExcerptLimit caps a
// comment's own words on its line.
const (
	unreadListLimit    = 5
	unreadExcerptLimit = 120
)

// inboxScanLimit is how deep the digest reads the unread inbox. The rows
// feed two things: the five listed lines, and the tasks behind the whole
// scanned stretch, which the menu's notification section opens as cards.
const inboxScanLimit = 30

var unreadIcons = map[string]string{
	"mention":                "📣",
	"comment":                "💬",
	"assigned":               "➕",
	"changed":                "✏️",
	"deadline_soon":          "⏳",
	"deadline_passed":        "⌛️",
	"payment_request_status": "💳",
}

var unreadKindLabels = map[string]string{
	"mention":                "вас згадали",
	"comment":                "коментар",
	"assigned":               "вас призначили на задачу",
	"changed":                "зміни в задачі",
	"deadline_soon":          "дедлайн менш ніж за добу",
	"deadline_passed":        "дедлайн минув",
	"payment_request_status": "заявка на оплату",
}

// unreadLines renders the newest unread rows, newest first, one line each.
func unreadLines(rows []NotifRow) []string {
	if len(rows) > unreadListLimit {
		rows = rows[:unreadListLimit]
	}
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		icon := unreadIcons[r.Kind]
		if icon == "" {
			icon = "🔔"
		}
		line := icon
		if r.Title != "" {
			line += " <b>" + escape(truncateRunes(r.Title, 60)) + "</b>"
		}
		if d := unreadDetail(r); d != "" {
			line += " — " + d
		}
		lines = append(lines, line)
	}
	return lines
}

// unreadDetail is the "what happened" half of a line: a comment's own
// words where there are any, otherwise the change the server named.
func unreadDetail(r NotifRow) string {
	who := escape(r.Actor)
	switch r.Kind {
	case "mention", "comment":
		text := escape(truncateRunes(plainText(r.Excerpt), unreadExcerptLimit))
		switch {
		case who != "" && text != "":
			return who + ": " + text
		case text != "":
			return text
		case who != "":
			return unreadKindLabels[r.Kind] + ": " + who
		}
	}
	what := changeDetail(r.ChangeKey, r.ChangeArgs)
	if what == "" {
		what = unreadKindLabels[r.Kind]
	}
	if what != "" && who != "" {
		return what + " · " + who
	}
	if what != "" {
		return what
	}
	return who
}

// changeDetail words the notifications package's change vocabulary (see
// its Payload.ChangeKey). An unknown key renders as nothing, so a new
// kind degrades to the plain per-kind label rather than to a raw code.
func changeDetail(key string, args map[string]string) string {
	switch key {
	case "status":
		return "статус: " + statusLabel(args["status"])
	case "fields":
		return "змінено поля задачі"
	case "role":
		if args["role"] == "participant" {
			return "вас додали як учасника"
		}
		return "вас додали як відповідального"
	case "deadlineRequested":
		return withReason("просять перенести дедлайн", args["reason"])
	case "deadlineApproved":
		return "перенесення дедлайну підтверджено"
	case "deadlineRejected":
		return "перенесення дедлайну відхилено"
	case "acceptanceRequested":
		return "чекає вашого прийняття"
	case "acceptanceAccepted":
		return "один із виконавців прийняв задачу"
	case "acceptanceCompleted":
		return "задачу прийнято"
	case "acceptanceReturned":
		return withReason("повернули на доопрацювання: "+escape(returnReasonLabels[args["reason"]]), args["note"])
	case "acceptanceReset":
		return "задачу змінено, прийміть ще раз (" + escape(editedLabels(strings.Split(args["fields"], ","))) + ")"
	case "acceptanceRecalled":
		return "автор відкликав задачу"
	case "returnedToPrep":
		return withReason("повернуто на підготовку: "+statusLabel(args["status"]), args["reason"])
	case "paymentRequestStatus":
		return "статус заявки: " + escape(args["paymentStatus"])
	case "paymentRequestStatusComment":
		return withReason("статус заявки: "+escape(args["paymentStatus"]), args["comment"])
	case "paymentRequestDeleted":
		return "заявку позначено на видалення в 1С"
	}
	return ""
}

func withReason(what, reason string) string {
	if reason = strings.TrimSpace(reason); reason == "" {
		return what
	}
	return what + " (" + escape(truncateRunes(plainText(reason), unreadExcerptLimit)) + ")"
}

// statusLabel keeps an unknown status code readable instead of blank.
func statusLabel(code string) string {
	if label := statusLabels[code]; label != "" {
		return label
	}
	return escape(code)
}

// inboxSectionFor reads the person's unread inbox and returns the menu
// section for the tasks behind it. Nil when nothing unread is about a task
// they may still see.
func (b *Bot) inboxSectionFor(ctx context.Context, c *httpx.Claims, email string) *section {
	if b == nil || b.notif == nil {
		return nil
	}
	rows, err := b.notif.UnreadRecent(ctx, email, inboxScanLimit)
	if err != nil {
		slog.Error("tg.inbox.unread", "user", email, "err", err)
		return nil
	}
	return b.inboxSection(ctx, c, rows)
}

// inboxSection resolves the tasks the given rows are about: newest first,
// one card per task however many rows name it, and only what the person may
// still see (a task they lost access to, or one since deleted, drops out).
func (b *Bot) inboxSection(ctx context.Context, c *httpx.Claims, rows []NotifRow) *section {
	if b == nil || b.tasks == nil {
		return nil
	}
	var ts []tasks.Task
	for _, id := range inboxTaskIDs(rows) {
		t, err := b.tasks.Get(ctx, id)
		if err != nil || !tasks.CanView(c, t) {
			continue
		}
		ts = append(ts, t)
	}
	if len(ts) == 0 {
		return nil
	}
	return &section{Kind: secInbox, Tasks: ts}
}

// inboxTaskIDs is the tasks the rows are about, newest first and once each.
func inboxTaskIDs(rows []NotifRow) []string {
	seen := map[string]bool{}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.TaskID == "" || seen[r.TaskID] {
			continue
		}
		seen[r.TaskID] = true
		ids = append(ids, r.TaskID)
	}
	return ids
}
