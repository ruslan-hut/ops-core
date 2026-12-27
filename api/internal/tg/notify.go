package tg

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// NotifyL3Escalation DMs the people on the task and the heads of its unit
// (AudManualL3). Safe to call on nil receiver.
func (b *Bot) NotifyL3Escalation(ctx context.Context, t tasks.Task, initiatorEmail, initiatorName, reason string) {
	if b == nil {
		return
	}
	text := fmt.Sprintf("🔺 <b>L3 ескалація</b>\n\n<b>%s</b>\nІніціатор: %s\n\nПричина:\n%s",
		escape(t.Title), escape(b.personLabel(ctx, initiatorEmail, initiatorName)), linkedHTML(reason, commentAlertLimit))

	for _, u := range b.recipientsForTask(ctx, t, AudManualL3) {
		b.sendTaskAlert(u.TelegramChatID, t, text)
	}
}

// NotifyKudos DMs the praise to the task's responsible[] (deduped per linked
// chat). Safe to call on nil receiver. The emoji-free body keeps
// the existing "no decorative glyphs" lint guard happy on the OpsCore UI; the
// bot side is a separate channel and Telegram users expect lightweight
// formatting, so we keep <b> for emphasis but skip the celebratory icons.
func (b *Bot) NotifyKudos(ctx context.Context, t tasks.Task, k tasks.Kudos) {
	if b == nil {
		return
	}
	text := fmt.Sprintf(
		"<b>Подяка по задачі</b>\n\n<b>%s</b>\nВід: %s\n\n%s",
		escape(t.Title), escape(b.personLabel(ctx, k.Author, k.Name)), escape(k.Text),
	)
	for _, u := range b.recipientsForTask(ctx, t, AudResponsible) {
		b.sendTaskAlert(u.TelegramChatID, t, text)
	}
}

// NotifyAutoEscalation DMs the right audience for a ladder-driven escalation:
//
//	L1    → responsible[] + the doer's team lead       (AudResponsible)
//	L2/L3 → + owner, reviewer + the doer's chief       (AudOnTask)
//
// The team lead and the chief are tasks.EscalationManagers: not on a task
// closed on its own, nor outside a closed project's circle.
// Each linked chat receives the message at most once per call.
func (b *Bot) NotifyAutoEscalation(ctx context.Context, t tasks.Task, level int) {
	if b == nil {
		return
	}
	deadline := ""
	if t.Deadline != nil {
		deadline = t.Deadline.In(b.loc).Format("2006-01-02 15:04")
	}
	text := fmt.Sprintf(
		"%s <b>Автоескалація L%d</b>\n\n<b>%s</b>\n%sПропусків поспіль: %d",
		levelEmoji(level), level, escape(t.Title),
		deadlineLine(deadline), t.MissedDeadlineCount,
	)
	aud := AudResponsible
	if level >= 2 {
		aud = AudOnTask
	}
	for _, u := range b.recipientsForTask(ctx, t, aud, b.escalationManagers(t, level)...) {
		b.sendTaskAlert(u.TelegramChatID, t, text)
	}
}

// NotifyReviewEscalation DMs the reviewer, and the team lead over them (else
// their chief — tasks.ReviewEscalationManager), that work handed in has waited
// for review past its due time (tasks.Task.ReviewDueAt). The doers are not
// told: the delay is not theirs.
func (b *Bot) NotifyReviewEscalation(ctx context.Context, t tasks.Task) {
	if b == nil {
		return
	}
	text := "⏰ <b>Перевірка затягнулася</b>\n\n<b>" + escape(t.Title) + "</b>\n"
	if t.ReviewRequestedAt != nil {
		text += "Здано на перевірку: " + t.ReviewRequestedAt.In(b.loc).Format("2006-01-02 15:04") + "\n"
	}
	if due, ok := t.ReviewDueAt(); ok {
		text += "Мало бути перевірено до: " + due.In(b.loc).Format("2006-01-02 15:04") + "\n"
	}
	if t.Reviewer != nil {
		text += "Перевіряє: " + escape(t.Reviewer.Name) + "\n"
	}
	for _, u := range b.recipientsForTask(ctx, t, AudReviewer, b.reviewEscalationManager(t)) {
		b.sendTaskAlert(u.TelegramChatID, t, text)
	}
}

func levelEmoji(level int) string {
	switch {
	case level >= 3:
		return "🔺"
	case level == 2:
		return "🟧"
	default:
		return "🟡"
	}
}

func deadlineLine(deadline string) string {
	if deadline == "" {
		return ""
	}
	return "Дедлайн був: " + deadline + "\n"
}

// NotifyMention DMs a single user who was @-mentioned in a comment, with the
// comment's text. Silently skipped when the user has no chat linked or has
// paused Telegram. Safe to call on nil receiver (when the bot wasn't
// initialised the API still runs).
func (b *Bot) NotifyMention(ctx context.Context, recipientEmail, taskID, taskTitle, actorEmail, actorName, text string) {
	if b == nil || recipientEmail == "" {
		return
	}
	// Quiet hours: a night-time mention still lands in the in-app inbox
	// and surfaces in the 08:30 digest's unread counter — nothing is
	// lost, it's just summarised at breakfast instead of buzzing the
	// phone at 23:40 (Basecamp's "calm" notification posture).
	if b.inQuietHours(time.Now()) {
		return
	}
	u, err := b.users.FindByEmail(ctx, recipientEmail)
	if err != nil || !u.TelegramActive() {
		return
	}
	body := commentAlert(mentionHeading, taskTitle, b.personLabel(ctx, actorEmail, actorName), text)
	b.sendCommentAlert(u.TelegramChatID, taskID, body)
}

// NotifyReviewRequested tells the task's reviewer that work has come to them to
// sign off. Quiet hours apply: the inbox row and the morning digest still carry
// it. Safe to call on nil receiver.
func (b *Bot) NotifyReviewRequested(ctx context.Context, t tasks.Task, actorEmail, actorName string) {
	if b == nil || t.Reviewer == nil || b.inQuietHours(time.Now()) {
		return
	}
	u, err := b.users.FindByEmail(ctx, auth.NormalizeEmail(t.Reviewer.Email))
	if err != nil || !u.TelegramActive() {
		return
	}
	text := fmt.Sprintf("👀 <b>Задача на перевірку</b>\n\n<b>%s</b>\nВід: %s",
		escape(t.Title), escape(b.personLabel(ctx, actorEmail, actorName)))
	b.sendTaskAlert(u.TelegramChatID, t, text)
}

// NotifyComment pushes a new comment, with its text, to the given recipients.
// Quiet hours apply: the inbox row still carries it. Safe to call on nil
// receiver.
func (b *Bot) NotifyComment(ctx context.Context, t tasks.Task, c tasks.Comment, recipients []string) {
	if b == nil || b.inQuietHours(time.Now()) {
		return
	}
	chats, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("tg.comment.users", "err", err)
		return
	}
	text := commentAlert(commentHeading, t.Title, b.personLabel(ctx, c.Author, c.Name), c.Text)
	for _, chat := range chatsFor(chats, recipients) {
		b.sendCommentAlert(chat, t.ID, text)
	}
}

// commentAlertLimit keeps a long comment and its header inside Telegram's 4096
// characters; the button on the message opens the rest.
const commentAlertLimit = 3500

// Headings of the two comment notifications.
const (
	commentHeading = "💬 <b>Коментар до задачі</b>"
	mentionHeading = "<b>Вас згадали у задачі</b>"
)

// commentAlert renders a comment notification. The body comes from the rich-text
// editor, so it is flattened to text before it is escaped.
func commentAlert(heading, title, author, body string) string {
	text := fmt.Sprintf("%s\n\n<b>%s</b>\nВід: %s", heading, escape(title), escape(author))
	if body = linkedHTML(plainText(body), commentAlertLimit); body != "" {
		text += "\n\n" + body
	}
	return text
}

// sendCommentAlert sends a comment notification with a way to the task: its
// card in the bot, and the task itself in the web app.
func (b *Bot) sendCommentAlert(chatIDStr, taskID, text string) {
	var chatID int64
	if _, err := fmt.Sscan(chatIDStr, &chatID); err != nil {
		return
	}
	b.sendView(chatID, view{text: text, rows: b.commentAlertRows(taskID)})
}

func (b *Bot) commentAlertRows(taskID string) [][]tgbotapi.InlineKeyboardButton {
	rows := openTaskRows(taskID)
	if web := b.webButton("Відкрити в OpsCore ↗", "/task/"+tasks.ShortTaskRef(taskID)); web != nil {
		rows = append(rows, web)
	}
	return rows
}

// chatsFor resolves emails to their linked chats, once per chat.
func chatsFor(chats map[string]string, emails []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, e := range emails {
		chat := chats[auth.NormalizeEmail(e)]
		if chat == "" || seen[chat] {
			continue
		}
		seen[chat] = true
		out = append(out, chat)
	}
	return out
}

func (b *Bot) sendHTML(chatIDStr, text string) {
	var chatID int64
	if _, err := fmt.Sscan(chatIDStr, &chatID); err != nil {
		return
	}
	// We can't use the plain reply helper because we want parse_mode=HTML.
	b.sendWithHTML(chatID, text)
}

// escape replaces Telegram-HTML-sensitive characters. Telegram's HTML parse
// mode honours the same entity set as standard HTML, so html.EscapeString
// covers everything we need without a hand-rolled loop.
func escape(s string) string {
	return html.EscapeString(s)
}

// NotifyDeadlineMoved tells the chiefs that a task's deadline moved: from,
// to, by whom, why, and how many times it has moved now — a task pushed for
// the third time is the thing a chief wants to catch. Quiet hours apply: the
// inbox row carries it. Safe to call on nil receiver.
func (b *Bot) NotifyDeadlineMoved(ctx context.Context, t tasks.Task, ch tasks.DeadlineChange, count int, recipients []string) {
	if b == nil || b.inQuietHours(time.Now()) {
		return
	}
	chats, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("tg.deadline_moved.users", "err", err)
		return
	}
	text := deadlineMovedText(t.Title, ch, count, b.personLabel(ctx, ch.By, ch.ByName), b.loc)
	for _, chat := range chatsFor(chats, recipients) {
		b.sendTaskAlert(chat, t, text)
	}
}

// deadlineMovedText renders the deadline-moved alert.
func deadlineMovedText(title string, ch tasks.DeadlineChange, count int, who string, loc *time.Location) string {
	const layout = "02.01.2006 15:04"
	from := "—"
	if ch.From != nil {
		from = ch.From.In(loc).Format(layout)
	}
	text := fmt.Sprintf("📅 <b>Перенесено дедлайн</b>\n\n<b>%s</b>\n%s → <b>%s</b>\nХто: %s\nПереносів: %d",
		escape(title), from, ch.To.In(loc).Format(layout), escape(who), count)
	if ch.Reason != "" {
		text += "\nПричина: " + escape(ch.Reason)
	}
	return text
}

// NotifyPeopleChanged tells the people an edit of accepted work put on a task
// (added) or took off it (removed), each in their own words. Quiet hours
// apply: the inbox row carries it. Safe to call on nil receiver.
func (b *Bot) NotifyPeopleChanged(ctx context.Context, t tasks.Task, ch tasks.PeopleChange, added, removed []string) {
	if b == nil || b.inQuietHours(time.Now()) || len(added)+len(removed) == 0 {
		return
	}
	chats, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("tg.people_changed.users", "err", err)
		return
	}
	who := b.personLabel(ctx, ch.By, ch.ByName)
	for _, chat := range chatsFor(chats, added) {
		b.sendTaskAlert(chat, t, peopleChangedText(t.Title, ch.Field, true, who))
	}
	for _, chat := range chatsFor(chats, removed) {
		b.sendTaskAlert(chat, t, peopleChangedText(t.Title, ch.Field, false, who))
	}
}

var _ tasks.PeopleChangedNotifier = (*Bot)(nil)

// peopleRoleLabels words tasks.PeopleChange.Field for the person concerned.
var peopleRoleLabels = map[string]string{
	tasks.PeopleResponsible:  "виконавця",
	tasks.PeopleReviewer:     "перевіряючого",
	tasks.PeopleParticipants: "спостерігача",
}

// peopleChangedText renders the alert for one person put on a task or taken
// off it.
func peopleChangedText(title, field string, added bool, who string) string {
	role := peopleRoleLabels[field]
	if added {
		return fmt.Sprintf("👤 <b>Вас додано до задачі як %s</b>\n\n<b>%s</b>\nХто: %s", role, escape(title), escape(who))
	}
	return fmt.Sprintf("👤 <b>Вас знято з задачі як %s</b>\n\n<b>%s</b>\nХто: %s", role, escape(title), escape(who))
}

var _ tasks.TimerStopNotifier = (*Bot)(nil)

// NotifyTimerAutoStopped tells someone the end of the working day stopped
// their clock, when, and how much was recorded. Quiet hours apply: the inbox
// row carries it. Safe to call on nil receiver.
func (b *Bot) NotifyTimerAutoStopped(ctx context.Context, t tasks.Task, e tasks.TimeEntry, recipient string) {
	if b == nil || b.inQuietHours(time.Now()) || e.EndedAt == nil {
		return
	}
	chats, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("tg.timer_stopped.users", "err", err)
		return
	}
	text := timerStoppedText(t.Title, e.EndedAt.In(b.loc).Format("15:04"), e.Minutes)
	for _, chat := range chatsFor(chats, []string{recipient}) {
		b.sendTaskAlert(chat, t, text)
	}
}

// timerStoppedText renders the end-of-day stop alert.
func timerStoppedText(title, at string, minutes int) string {
	return fmt.Sprintf("⏹ <b>Лічильник часу зупинено о %s</b>\n\n<b>%s</b>\nЗаписано: %s\n\nЯкщо працювали довше — додайте час вручну в задачі.",
		at, escape(title), hoursMinutes(minutes))
}

// hoursMinutes words a duration as «2 год 15 хв».
func hoursMinutes(m int) string {
	h, mm := m/60, m%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d хв", mm)
	case mm == 0:
		return fmt.Sprintf("%d год", h)
	}
	return fmt.Sprintf("%d год %d хв", h, mm)
}

// NotifyAcceptance pushes an acceptance event to whoever of the recipients has
// Telegram linked: a task sent to them to accept, taken back by its author,
// accepted by everyone, or sent back with a reason. Quiet hours apply: the
// inbox row and the morning digest carry it. Safe to call on nil receiver.
func (b *Bot) NotifyAcceptance(ctx context.Context, t tasks.Task, e tasks.AcceptanceEvent, recipients []string) {
	if b == nil || b.inQuietHours(time.Now()) {
		return
	}
	chats, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("tg.acceptance.users", "err", err)
		return
	}
	text := acceptanceAlert(t, e, b.personLabel(ctx, e.By, e.ByName), b.loc)
	if text == "" {
		return
	}
	for _, chat := range chatsFor(chats, recipients) {
		b.sendTaskAlert(chat, t, text)
	}
}

// acceptanceAlert words one acceptance event; "" for an event nobody is told
// about in Telegram. The return comment stays out of a restricted task's
// message, like the rest of its contents.
func acceptanceAlert(t tasks.Task, e tasks.AcceptanceEvent, who string, loc *time.Location) string {
	title := escape(t.Title)
	switch e.Kind {
	case tasks.AcceptanceSent:
		deadline := ""
		if t.Deadline != nil {
			deadline = "\nДо: " + t.Deadline.In(loc).Format("02.01.2006 15:04")
		}
		if len(e.Edited) > 0 {
			return fmt.Sprintf("✏️ <b>Задачу змінено — прийміть її ще раз</b>\n\n<b>%s</b>%s\nЗмінив(ла): %s\nЩо змінилось: %s\n\nПопереднє прийняття скинуто, бо задача вже не та, яку ви приймали. Це не збій: перегляньте зміни й прийміть або поверніть на доопрацювання.",
				title, deadline, escape(who), escape(editedLabels(e.Edited)))
		}
		heading := "📥 <b>Задача чекає вашого прийняття</b>"
		if e.Round > 1 {
			heading = fmt.Sprintf("📥 <b>Задача доопрацьована й чекає вашого прийняття</b> (раунд %d)", e.Round)
		}
		return fmt.Sprintf("%s\n\n<b>%s</b>%s\nВід: %s\n\nПрочитайте й прийміть або поверніть на доопрацювання.",
			heading, title, deadline, escape(who))
	case tasks.AcceptanceRecalled:
		return fmt.Sprintf("↪️ <b>Автор відкликав задачу</b>\n\n<b>%s</b>\nВід: %s", title, escape(who))
	case tasks.AcceptanceAccepted:
		if t.Status != tasks.StatusAwaitingStart {
			return ""
		}
		return fmt.Sprintf("✅ <b>Задачу прийнято</b>\n\n<b>%s</b>\nОстаннім прийняв(ла): %s", title, escape(who))
	case tasks.AcceptanceReturned:
		text := fmt.Sprintf("↩️ <b>Задачу повернули на доопрацювання</b>\n\n<b>%s</b>\nХто: %s\nПричина: %s",
			title, escape(who), escape(returnReasonLabels[e.Reason]))
		if t.Closed() {
			return text + "\n\n🔒 Коментар — в OpsCore."
		}
		return text + "\n\n" + linkedHTML(e.Note, commentAlertLimit)
	}
	return ""
}

// editedFieldLabels words tasks.EditedFields.
var editedFieldLabels = map[string]string{
	"title":           "назва",
	"description":     "опис",
	"why":             "навіщо",
	"successCriteria": "критерій успіху",
	"priority":        "пріоритет",
	"deadline":        "дедлайн",
	"startDate":       "дата початку",
	"howTo":           "як зробити",
	"resources":       "ресурси",
	"reportTo":        "кому звітувати",
	"targetMetrics":   "цільові метрики",
	"checkpoints":     "контрольні точки",
	"kpiBonus":        "KPI-бонус",
}

func editedLabels(fields []string) string {
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if l := editedFieldLabels[f]; l != "" {
			out = append(out, l)
		} else {
			out = append(out, f)
		}
	}
	return strings.Join(out, ", ")
}

// NotifyOneCAudit tells one owner of «Аудит 1С» that an object waits for
// them: the plan of checks (plan true) or the conclusions. Quiet hours apply:
// the inbox row carries it. Safe to call on nil receiver.
func (b *Bot) NotifyOneCAudit(ctx context.Context, recipientEmail, objectID, objectKey string, plan bool) {
	if b == nil || recipientEmail == "" || b.inQuietHours(time.Now()) {
		return
	}
	u, err := b.users.FindByEmail(ctx, auth.NormalizeEmail(recipientEmail))
	if err != nil || !u.TelegramActive() {
		return
	}
	heading := "Аудит 1С: висновки чекають на приймання"
	if plan {
		heading = "Аудит 1С: план перевірок чекає на затвердження"
	}
	text := fmt.Sprintf("<b>%s</b>\n\n%s", escape(heading), escape(objectKey))
	if b.publicURL != "" {
		text += "\n" + escape(b.publicURL+"/onec-audit/"+objectID)
	}
	b.sendHTML(u.TelegramChatID, text)
}

// NotifyNotice mirrors a notice an external system raised (package notices)
// to one recipient whose chat is linked: subject, text, the object's key and
// the sender's link. A text over Telegram's limit goes out as several
// messages cut between lines, the subject heading each. Quiet hours apply —
// the inbox row carries it. Safe to call on nil receiver.
func (b *Bot) NotifyNotice(ctx context.Context, recipientEmail, subject, text, objectKey, link string) {
	if b == nil || recipientEmail == "" || b.inQuietHours(time.Now()) {
		return
	}
	u, err := b.users.FindByEmail(ctx, auth.NormalizeEmail(recipientEmail))
	if err != nil || !u.TelegramActive() {
		return
	}
	for _, msg := range noticeMessages(subject, text, objectKey, link) {
		b.sendHTML(u.TelegramChatID, msg)
	}
}

// maxMessage is Telegram's limit on a message, in characters of the text
// after entities are parsed; kept a little under to leave room for the tags.
const maxMessage = 4000

// noticeMessages renders a notice as one HTML message, or as several when
// its text is over maxMessage: each part carries the subject (with "i/n"),
// the key and link close the last, and the text is cut between lines — a
// single line longer than a message is cut inside it.
func noticeMessages(subject, text, objectKey, link string) []string {
	var foot string
	if objectKey != "" {
		foot += "\n\n<code>" + escape(objectKey) + "</code>"
	}
	if link != "" {
		foot += "\n" + escape(link)
	}
	size := func(s string) int { return utf8.RuneCountInString(html.UnescapeString(s)) }
	one := "<b>" + escape(subject) + "</b>"
	if text != "" {
		one += "\n\n" + escape(text)
	}
	if size(one+foot) <= maxMessage {
		return []string{one + foot}
	}
	room := maxMessage - utf8.RuneCountInString(subject) - utf8.RuneCountInString(objectKey+link) - 32
	var parts []string
	var cur []string
	n := 0
	for _, line := range strings.Split(text, "\n") {
		for r := []rune(line); ; {
			cut := r
			if len(cut) > room {
				cut = r[:room]
			}
			if n > 0 && n+1+len(cut) > room {
				parts = append(parts, strings.Join(cur, "\n"))
				cur, n = nil, 0
			}
			cur = append(cur, string(cut))
			if n > 0 {
				n++
			}
			n += len(cut)
			if len(cut) == len(r) {
				break
			}
			r = r[len(cut):]
		}
	}
	parts = append(parts, strings.Join(cur, "\n"))
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = fmt.Sprintf("<b>%s</b> (%d/%d)\n\n%s", escape(subject), i+1, len(parts), escape(p))
	}
	out[len(out)-1] += foot
	return out
}
