package tg

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The task menu: the Today screen as Telegram buttons, plus "В роботі". Menu →
// section (5 tasks at most) → task card with the moves the person may make.
// Navigation edits one message in place; a button on an alert opens a new one,
// so the alert stays readable. Everything that needs typing stays in the web.
//
// A button stays clickable forever and its payload is not signed, so every
// click resolves the person from the chat and re-reads the task. Moves replay
// the REST handler as that person (TaskMover), with all its gates and effects.

// sectionKind names a menu section. It travels in callback data, hence short.
type sectionKind string

const (
	secOverdue  sectionKind = "o"
	secDueToday sectionKind = "d"
	secReview   sectionKind = "r"
	secBlocked  sectionKind = "b"
	secStart    sectionKind = "s"
	secWork     sectionKind = "w"
	// secAccept: sent to the person, waiting for them to accept or return it.
	secAccept sectionKind = "a"
	// secReturned: the person's own draft, sent back to them to rework.
	secReturned sectionKind = "x"
	// secInbox is the odd one out: its tasks come from the person's unread
	// notifications, not from the task's own state, so buildSections never
	// produces it — see inboxSection.
	secInbox sectionKind = "i"
	secNone  sectionKind = "-"
)

// sectionOrder is the display order, the most urgent first.
var sectionOrder = []sectionKind{secAccept, secOverdue, secDueToday, secReview, secReturned, secBlocked, secStart, secWork}

var sectionTitles = map[sectionKind]string{
	secAccept:   "📥 Чекають вашого прийняття",
	secReturned: "↩️ Повернуті вам на доопрацювання",
	secOverdue:  "🔴 Прострочено",
	secDueToday: "📅 Дедлайн сьогодні",
	secReview:   "👀 Чекають вашої перевірки",
	secBlocked:  "⛔️ Заблоковано",
	secStart:    "▶️ Можна починати",
	secWork:     "🛠 В роботі",
	secInbox:    "🔔 Задачі зі сповіщень",
}

var statusLabels = map[string]string{
	tasks.StatusDraft:              "Чернетка",
	tasks.StatusAwaitingAcceptance: "Очікує прийняття",
	tasks.StatusAwaitingStart:      "Очікує початку",
	tasks.StatusInProgress:         "В роботі",
	tasks.StatusBlocked:            "Заблокована",
	tasks.StatusAwaitingReview:     "Очікує перевірки",
	tasks.StatusClosed:             "Закрито",
	tasks.StatusArchived:           "Архів",
}

// sectionLimit caps a section's list. There is no paging: past this the work
// belongs in the web, which the section links to.
const sectionLimit = 5

type section struct {
	Kind  sectionKind
	Tasks []tasks.Task
}

// worksOn reports whether the person is on the task as responsible or
// participant. me is a normalized address.
func worksOn(t tasks.Task, me string) bool {
	if me == "" {
		return false
	}
	for _, list := range [][]tasks.Person{t.Responsible, t.Participants} {
		for _, p := range list {
			if auth.NormalizeEmail(p.Email) == me {
				return true
			}
		}
	}
	return false
}

// relatesTo is the digest's and the menu's answer to "is this task personally
// mine": responsible, participant, or the one who signs it off while it is in
// review. Authorship, ownership and watching don't count, and neither does
// access, so being a system admin adds nothing. me is a normalized address.
func relatesTo(t tasks.Task, me string) bool {
	return worksOn(t, me) || t.AwaitsSignOffBy(me)
}

func endOfDayOf(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
}

// sectionOf is the task's place in one person's menu, secNone when it has none.
// A task lands in one section only, the most urgent; the order mirrors
// buildTodayBuckets on the Today screen, with "В роботі" as the catch-all.
func sectionOf(t tasks.Task, me string, now, endOfDay time.Time) sectionKind {
	if t.Status == tasks.StatusClosed || t.Status == tasks.StatusArchived {
		return secNone
	}
	mine := worksOn(t, me)
	switch {
	case t.AwaitsAcceptanceBy(me):
		return secAccept
	case t.ReturnedTo(me):
		return secReturned
	case mine && t.OverdueForDoer(now):
		return secOverdue
	case mine && t.DeadlineOnDoer() && t.Deadline != nil && !t.Deadline.After(endOfDay):
		return secDueToday
	case t.AwaitsSignOffBy(me):
		return secReview
	case mine && t.Status == tasks.StatusBlocked:
		return secBlocked
	case mine && t.Status == tasks.StatusAwaitingStart:
		return secStart
	case mine && t.Status == tasks.StatusInProgress:
		return secWork
	}
	return secNone
}

// buildSections returns one person's non-empty sections in display order, each
// sorted by deadline with undated tasks last.
func buildSections(all []tasks.Task, email string, now time.Time) []section {
	me := auth.NormalizeEmail(email)
	if me == "" {
		return nil
	}
	endOfDay := endOfDayOf(now)
	byKind := map[sectionKind][]tasks.Task{}
	for _, t := range all {
		if k := sectionOf(t, me, now, endOfDay); k != secNone {
			byKind[k] = append(byKind[k], t)
		}
	}
	var out []section
	for _, k := range sectionOrder {
		ts := byKind[k]
		if len(ts) == 0 {
			continue
		}
		sort.SliceStable(ts, func(i, j int) bool {
			a, b := ts[i].Deadline, ts[j].Deadline
			if a == nil || b == nil {
				return a != nil
			}
			return a.Before(*b)
		})
		out = append(out, section{Kind: k, Tasks: ts})
	}
	return out
}

// ---------- callback data ----------

// Telegram caps callback data at 64 bytes. The longest form here carries a
// full task id and the longest status: "a:" + 37 + ":awaiting_review:o" = 57.
const (
	cbMenu    = "m" // menu, in place
	cbMenuNew = "n" // menu, as a new message
)

func cbSection(k sectionKind) string { return "s:" + string(k) }

// cbOpen opens a card as a new message, from an alert.
func cbOpen(id string) string { return "o:" + id }

func cbCard(id string, back sectionKind) string { return "t:" + id + ":" + string(back) }

func cbConfirm(id, status string, back sectionKind) string {
	return "c:" + id + ":" + status + ":" + string(back)
}

func cbMove(id, status string, back sectionKind) string {
	return "a:" + id + ":" + status + ":" + string(back)
}

// ---------- views ----------

// view is one screen: the message text and its buttons.
type view struct {
	text string
	rows [][]tgbotapi.InlineKeyboardButton
}

func dataButton(label, data string) tgbotapi.InlineKeyboardButton {
	return tgbotapi.NewInlineKeyboardButtonData(label, data)
}

// webButton is a row with a link into the web app. Telegram refuses a whole message over a
// button with a non-public URL, so a dev base URL yields no button at all.
func (b *Bot) webButton(label, path string) []tgbotapi.InlineKeyboardButton {
	if !strings.HasPrefix(b.publicURL, "https://") {
		return nil
	}
	return []tgbotapi.InlineKeyboardButton{tgbotapi.NewInlineKeyboardButtonURL(label, b.publicURL+path)}
}

const menuHeader = "☀️ <b>Ваш день в OpsCore</b>"

// menuRows is one button per section, with its count, and the link to Today.
func (b *Bot) menuRows(secs []section) [][]tgbotapi.InlineKeyboardButton {
	var rows [][]tgbotapi.InlineKeyboardButton
	for _, s := range secs {
		label := fmt.Sprintf("%s · %d", sectionTitles[s.Kind], len(s.Tasks))
		rows = append(rows, tgbotapi.NewInlineKeyboardRow(dataButton(label, cbSection(s.Kind))))
	}
	if web := b.webButton("Відкрити OpsCore ↗", "/today"); web != nil {
		rows = append(rows, web)
	}
	return rows
}

func (b *Bot) menuView(secs []section) view {
	text := menuHeader
	if len(secs) == 0 {
		text += "\n\nУсе спокійно: задач, що чекають на вас, немає."
	}
	return view{text: text, rows: b.menuRows(secs)}
}

// sectionPath is where the section's full list lives in the web. "В роботі" is
// not a Today bucket, so it goes to the task list, and the notification
// section to the inbox.
func sectionPath(k sectionKind) string {
	switch k {
	case secWork, secReturned:
		return "/work/list"
	case secInbox:
		return "/notifications"
	}
	return "/today"
}

func (b *Bot) sectionView(k sectionKind, secs []section) view {
	var ts []tasks.Task
	for _, s := range secs {
		if s.Kind == k {
			ts = s.Tasks
			break
		}
	}
	title := sectionTitles[k]
	back := tgbotapi.NewInlineKeyboardRow(dataButton("← Меню", cbMenu))
	if len(ts) == 0 {
		return view{text: "<b>" + title + "</b>\n\nТут порожньо.", rows: [][]tgbotapi.InlineKeyboardButton{back}}
	}
	text := fmt.Sprintf("<b>%s</b> · %d", title, len(ts))
	shown := ts
	if len(shown) > sectionLimit {
		shown = shown[:sectionLimit]
		text = fmt.Sprintf("<b>%s</b> · показано %d з %d", title, sectionLimit, len(ts))
	}
	var rows [][]tgbotapi.InlineKeyboardButton
	now := time.Now()
	for _, t := range shown {
		label := b.taskLabel(t)
		// In the reviewer's section: the review has waited past its due time.
		if k == secReview && t.ReviewOverdue(now) {
			label = "⏰ " + label
		}
		rows = append(rows, tgbotapi.NewInlineKeyboardRow(dataButton(label, cbCard(t.ID, k))))
	}
	if k == secReview {
		if n := reviewsOverdue(ts, now); n > 0 {
			text += fmt.Sprintf("\n⏰ чекають довше строку: %d", n)
		}
	}
	if len(ts) > sectionLimit || k == secInbox {
		label := "Усі в OpsCore ↗"
		if k == secInbox {
			label = "Сповіщення ↗"
		}
		if web := b.webButton(label, sectionPath(k)); web != nil {
			rows = append(rows, web)
		}
	}
	return view{text: text, rows: append(rows, back)}
}

// taskLabel is a task's button: its date and title. Plain text, not HTML.
func (b *Bot) taskLabel(t tasks.Task) string {
	label := truncateRunes(t.Title, 60)
	if t.Deadline != nil {
		label = t.Deadline.In(b.loc).Format("02.01") + " · " + label
	}
	return label
}

// actAccept stands in a taskAction's To for the acceptance decision, which is
// not a move (TaskMover.Accept).
const actAccept = "accept"

// taskAction is a move offered on a card.
type taskAction struct {
	Label   string
	To      string
	Confirm string // the question to ask first, "" for a one-tap move
}

// taskActions lists the moves this person may make right now. The list is also
// what a click is checked against, so a stale or forged payload can't request
// any other transition. Moves needing text (blocked, with its reason) and the
// rarer ones are left to the web. Closing records a bonus, so it asks first.
func taskActions(c *httpx.Claims, t tasks.Task) []taskAction {
	var candidates []taskAction
	switch t.Status {
	case tasks.StatusDraft:
		switch {
		case tasks.ReleaseNeedsAcceptance(c, t):
			candidates = []taskAction{{Label: "📤 Передати виконавцю", To: tasks.StatusAwaitingAcceptance}}
		case tasks.IsOps(t.Tags):
			candidates = []taskAction{{Label: "▶️ Почати", To: tasks.StatusInProgress}}
		default:
			candidates = []taskAction{{Label: "📤 Випустити", To: tasks.StatusAwaitingStart}}
		}
	case tasks.StatusAwaitingAcceptance:
		// Sending it back needs a reason and a comment, so that stays in the
		// web; taking it back is the author's rarer move, also there.
		if tasks.CanAccept(c, t) {
			return []taskAction{{Label: "✅ Прийняти", To: actAccept, Confirm: "Прийняти задачу? Після цього вона ваша."}}
		}
		return nil
	case tasks.StatusAwaitingStart:
		candidates = []taskAction{{Label: "▶️ Почати", To: tasks.StatusInProgress}}
	case tasks.StatusInProgress:
		if t.Reviewer == nil {
			candidates = []taskAction{{Label: "✅ Закрити", To: tasks.StatusClosed, Confirm: "Закрити задачу?"}}
		} else {
			candidates = []taskAction{{Label: "👀 На перевірку", To: tasks.StatusAwaitingReview}}
		}
	case tasks.StatusBlocked:
		candidates = []taskAction{{Label: "▶️ Продовжити", To: tasks.StatusInProgress}}
	case tasks.StatusAwaitingReview:
		// The doer takes the work back as it was; sending it back, with its new
		// deadline, is the reviewer's.
		if tasks.CanMoveAs(c, t, tasks.StatusInProgress) && !tasks.CanMoveAs(c, t, tasks.StatusClosed) {
			return []taskAction{{Label: "↩️ Забрати з перевірки", To: tasks.StatusInProgress}}
		}
		candidates = []taskAction{
			{Label: "✅ Прийняти", To: tasks.StatusClosed, Confirm: "Прийняти роботу й закрити задачу?"},
			{Label: "↩️ Повернути", To: tasks.StatusAwaitingStart},
		}
	}
	var out []taskAction
	for _, a := range candidates {
		if tasks.CanMoveAs(c, t, a.To) {
			out = append(out, a)
		}
	}
	return out
}

const cardTextLimit = 300

// deadlineLines is the card's deadline: the one in force, and the first
// commitment beside it — "без змін" when it never moved.
func (b *Bot) deadlineLines(t tasks.Task) string {
	const layout = "02.01.2006 15:04"
	if t.Deadline == nil && t.OriginalDeadline == nil {
		return ""
	}
	var sb strings.Builder
	if t.Deadline != nil {
		fmt.Fprintf(&sb, "\nАктуальний дедлайн: %s", t.Deadline.In(b.loc).Format(layout))
	}
	first := t.OriginalDeadline
	if first == nil {
		first = t.Deadline
	}
	moves := len(tasks.EffectiveMoves(t.DeadlineChanges))
	switch {
	case moves > 0:
		fmt.Fprintf(&sb, "\nПочатковий дедлайн: %s · перенесено: %d", first.In(b.loc).Format(layout), moves)
	case first != nil:
		fmt.Fprintf(&sb, "\nПочатковий дедлайн: %s · без змін", first.In(b.loc).Format(layout))
	}
	return sb.String()
}

// cardView is the task card. A restricted task keeps infrastructure details
// (IPs, paths, accounts), and Telegram is an outside service, so its card holds
// the title and the facts only and sends the reader to the web for the rest.
func (b *Bot) cardView(c *httpx.Claims, t tasks.Task, back sectionKind, canMove bool) view {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b>\n\n", escape(t.Title))
	fmt.Fprintf(&sb, "Статус: %s", escape(statusLabels[t.Status]))
	sb.WriteString(b.deadlineLines(t))
	if names := personNames(t.Responsible); names != "" {
		fmt.Fprintf(&sb, "\nВиконавець: %s", escape(names))
	}
	fmt.Fprintf(&sb, "\nID: <code>%s</code>", escape(tasks.ShortTaskRef(t.ID)))
	if t.Reviewer != nil {
		fmt.Fprintf(&sb, "\nПеревіряє: %s", escape(personNames([]tasks.Person{*t.Reviewer})))
	}
	if len(t.Steps) > 0 {
		done := 0
		for _, s := range t.Steps {
			if s.Done {
				done++
			}
		}
		fmt.Fprintf(&sb, "\nКроки: %d/%d", done, len(t.Steps))
	}
	if t.Closed() {
		sb.WriteString("\n\n🔒 Закрита задача: подробиці в OpsCore.")
	} else {
		if t.Status == tasks.StatusAwaitingAcceptance && tasks.CanAccept(c, t) {
			sb.WriteString("\n\nПрочитайте задачу й прийміть її. Якщо чогось бракує, поверніть автору на доопрацювання в OpsCore.")
		}
		if r := t.LastReturn(); r != nil {
			fmt.Fprintf(&sb, "\n\n↩️ Повернув(ла) %s: %s\n%s", escape(personLabelOf(r.ByName, r.By)),
				escape(returnReasonLabels[r.Reason]), linkedHTML(r.Note, cardTextLimit))
		}
		if t.Status == tasks.StatusBlocked && t.BlockedReason != "" {
			fmt.Fprintf(&sb, "\n\nПричина блокування: %s", linkedHTML(t.BlockedReason, cardTextLimit))
		}
		if t.Why != "" {
			fmt.Fprintf(&sb, "\n\n<i>%s</i>", linkedHTML(t.Why, cardTextLimit))
		}
		if d := plainText(t.Description); d != "" {
			fmt.Fprintf(&sb, "\n\n%s", linkedHTML(d, cardTextLimit))
		}
	}

	var rows [][]tgbotapi.InlineKeyboardButton
	if canMove {
		for _, a := range taskActions(c, t) {
			data := cbMove(t.ID, a.To, back)
			if a.Confirm != "" {
				data = cbConfirm(t.ID, a.To, back)
			}
			rows = append(rows, tgbotapi.NewInlineKeyboardRow(dataButton(a.Label, data)))
		}
	}
	if web := b.webButton("Відкрити в OpsCore ↗", "/task/"+tasks.ShortTaskRef(t.ID)); web != nil {
		rows = append(rows, web)
	}
	if back == secNone {
		rows = append(rows, tgbotapi.NewInlineKeyboardRow(dataButton("← Меню", cbMenu)))
	} else {
		rows = append(rows, tgbotapi.NewInlineKeyboardRow(dataButton("← Назад", cbSection(back))))
	}
	return view{text: sb.String(), rows: rows}
}

func confirmView(t tasks.Task, a taskAction, back sectionKind) view {
	return view{
		text: fmt.Sprintf("<b>%s</b>\n\n%s", escape(t.Title), escape(a.Confirm)),
		rows: [][]tgbotapi.InlineKeyboardButton{
			tgbotapi.NewInlineKeyboardRow(dataButton(a.Label, cbMove(t.ID, a.To, back))),
			tgbotapi.NewInlineKeyboardRow(dataButton("Скасувати", cbCard(t.ID, back))),
		},
	}
}

func personNames(ps []tasks.Person) string {
	names := make([]string, 0, len(ps))
	for _, p := range ps {
		if p.Name != "" {
			names = append(names, p.Name)
		} else if p.Email != "" {
			names = append(names, p.Email)
		}
	}
	return strings.Join(names, ", ")
}

func truncateRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

var (
	htmlTag    = regexp.MustCompile(`<[^>]*>`)
	whitespace = regexp.MustCompile(`\s+`)
	htmlLink   = regexp.MustCompile(`(?is)<a\b[^>]*\bhref="(https?://[^"]+)"[^>]*>(.*?)</a>`)
)

// plainText turns a rich-text description into one line of text. Telegram's
// HTML mode refuses most of the tags the editor writes. An outside link keeps
// its address, as a markdown link or a bare address for linkedHTML to render;
// an in-app link keeps only its text, its path means nothing in Telegram.
func plainText(s string) string {
	s = htmlLink.ReplaceAllStringFunc(s, func(a string) string {
		m := htmlLink.FindStringSubmatch(a)
		label := strings.TrimSpace(htmlTag.ReplaceAllString(m[2], ""))
		if label == "" || label == m[1] {
			return m[1]
		}
		return "[" + label + "](" + m[1] + ")"
	})
	s = htmlTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(whitespace.ReplaceAllString(s, " "))
}

// ---------- clicks ----------

// MoveRefused is a move the task handler turned down; Code is its error code.
type MoveRefused struct{ Code string }

func (e *MoveRefused) Error() string { return "move refused: " + e.Code }

// TaskMover moves a task as the given person, through the same handler the web
// uses. Satisfied by a replay adapter in main.go.
type TaskMover interface {
	Move(ctx context.Context, c *httpx.Claims, taskID, status string) (tasks.Task, error)
	// Accept takes a task sent to the person (POST /tasks/{id}/acceptance).
	Accept(ctx context.Context, c *httpx.Claims, taskID string) (tasks.Task, error)
}

// WithTaskMover enables the moves on task cards; without it cards are read-only.
// Nil-safe.
func (b *Bot) WithTaskMover(m TaskMover) *Bot {
	if b != nil {
		b.mover = m
	}
	return b
}

// WithScopes attaches what the bot needs to build a person's permissions.
// Nil-safe.
func (b *Bot) WithScopes(res auth.ScopeResolver) *Bot {
	if b != nil {
		b.scopes = res
	}
	return b
}

// parseCallback splits menu callback data; ok is false for anything else.
func parseCallback(data string) (kind string, id string, status string, back sectionKind, ok bool) {
	parts := strings.Split(data, ":")
	switch {
	case data == cbMenu || data == cbMenuNew:
		return data, "", "", secNone, true
	case parts[0] == "s" && len(parts) == 2 && sectionTitles[sectionKind(parts[1])] != "":
		return "s", "", "", sectionKind(parts[1]), true
	case parts[0] == "o" && len(parts) == 2 && parts[1] != "":
		return "o", parts[1], "", secNone, true
	case parts[0] == "t" && len(parts) == 3 && parts[1] != "":
		return "t", parts[1], "", backSection(parts[2]), true
	case (parts[0] == "c" || parts[0] == "a") && len(parts) == 4 && parts[1] != "":
		return parts[0], parts[1], parts[2], backSection(parts[3]), true
	}
	return "", "", "", secNone, false
}

// backSection reads the section a card returns to; anything else means the menu.
func backSection(s string) sectionKind {
	if k := sectionKind(s); sectionTitles[k] != "" {
		return k
	}
	return secNone
}

// refusalText words a refused move for the toast under the button.
func refusalText(err error) string {
	var r *MoveRefused
	if errors.As(err, &r) {
		switch r.Code {
		case "illegal_transition":
			return "Статус задачі вже змінився"
		case "deps_not_satisfied":
			return "Спершу треба закрити задачі, від яких залежить ця"
		case "not_awaiting_acceptance", "acceptance_changed":
			return "Задача вже не чекає прийняття"
		case "not_authorized", "forbidden":
			return "Немає прав на цю дію"
		}
	}
	return "Не вдалося виконати. Спробуй в OpsCore"
}

// handleMenuCallback serves a click on a menu button.
func (b *Bot) handleMenuCallback(ctx context.Context, q *tgbotapi.CallbackQuery) {
	kind, id, status, back, ok := parseCallback(q.Data)
	if !ok || q.Message == nil {
		b.toast(q.ID, "")
		return
	}
	chatID, msgID := q.Message.Chat.ID, q.Message.MessageID

	u, err := b.userByChat(ctx, chatID)
	if err != nil || u.Email == "" || !u.CanLogin() {
		b.toast(q.ID, "Чат не прив'язаний до акаунту")
		return
	}

	if kind == cbMenu || kind == cbMenuNew || kind == "s" {
		all, err := b.allTasks(ctx)
		if err != nil {
			slog.Error("tg.menu.tasks", "err", err)
			b.toast(q.ID, "Внутрішня помилка. Спробуй пізніше")
			return
		}
		secs := b.sectionsFor(ctx, all, u)
		b.toast(q.ID, "")
		switch kind {
		case cbMenu:
			b.editView(chatID, msgID, b.menuView(secs))
		case cbMenuNew:
			b.sendView(chatID, b.menuView(secs))
		default:
			b.editView(chatID, msgID, b.sectionView(back, secs))
		}
		return
	}

	claims := auth.ClaimsFor(u, b.scopes)
	t, err := b.tasks.Get(ctx, id)
	if err != nil || !tasks.CanView(&claims, t) {
		b.toast(q.ID, "Задачу не знайдено")
		return
	}
	canMove := b.mover != nil

	switch kind {
	case "o":
		b.toast(q.ID, "")
		b.sendView(chatID, b.cardView(&claims, t, secNone, canMove))
	case "t":
		b.toast(q.ID, "")
		b.editView(chatID, msgID, b.cardView(&claims, t, back, canMove))
	case "c", "a":
		action, allowed := findAction(&claims, t, status)
		if !canMove || !allowed {
			b.toast(q.ID, "Статус задачі вже змінився")
			b.editView(chatID, msgID, b.cardView(&claims, t, back, canMove))
			return
		}
		if kind == "c" {
			b.toast(q.ID, "")
			b.editView(chatID, msgID, confirmView(t, action, back))
			return
		}
		var moved tasks.Task
		if action.To == actAccept {
			moved, err = b.mover.Accept(ctx, &claims, t.ID)
		} else {
			moved, err = b.mover.Move(ctx, &claims, t.ID, action.To)
		}
		if err != nil {
			var refused *MoveRefused
			if !errors.As(err, &refused) {
				slog.Error("tg.menu.move", "task", t.ID, "to", action.To, "err", err)
			}
			b.toast(q.ID, refusalText(err))
			if fresh, gerr := b.tasks.Get(ctx, t.ID); gerr == nil {
				t = fresh
			}
			b.editView(chatID, msgID, b.cardView(&claims, t, back, canMove))
			return
		}
		b.toast(q.ID, "Готово: "+statusLabels[moved.Status])
		b.editView(chatID, msgID, b.cardView(&claims, moved, back, canMove))
	}
}

// returnReasonLabels words the acceptance return codes (tasks.ReturnReasons).
var returnReasonLabels = map[string]string{
	tasks.ReturnUnclear:     "незрозуміло, що зробити",
	tasks.ReturnMissingData: "бракує даних або доступів",
	tasks.ReturnNoCriteria:  "немає критерію результату",
	tasks.ReturnDeadline:    "нереальний строк",
	tasks.ReturnNotMine:     "не мій профіль",
	tasks.ReturnOther:       "інше",
}

// personLabelOf is a name, or the address when there is none.
func personLabelOf(name, email string) string {
	if name != "" {
		return name
	}
	return email
}

func findAction(c *httpx.Claims, t tasks.Task, to string) (taskAction, bool) {
	for _, a := range taskActions(c, t) {
		if a.To == to {
			return a, true
		}
	}
	return taskAction{}, false
}

// sectionsFor is a person's whole menu: the sections their tasks' own state
// puts them in, plus the tasks their unread notifications are about.
func (b *Bot) sectionsFor(ctx context.Context, all []tasks.Task, u auth.User) []section {
	secs := buildSections(all, u.Email, time.Now().In(b.loc))
	claims := auth.ClaimsFor(u, b.scopes)
	if s := b.inboxSectionFor(ctx, &claims, u.Email); s != nil {
		secs = append(secs, *s)
	}
	return secs
}

// showMenu sends the menu as a new message to a linked chat.
func (b *Bot) showMenu(ctx context.Context, chatID int64, u auth.User) {
	all, err := b.allTasks(ctx)
	if err != nil {
		slog.Error("tg.menu.tasks", "err", err)
		b.reply(chatID, "Внутрішня помилка. Спробуй пізніше.")
		return
	}
	b.sendView(chatID, b.menuView(b.sectionsFor(ctx, all, u)))
}

// ---------- transport ----------

// toast answers a click, which also stops the button's spinner. Empty text
// shows nothing.
func (b *Bot) toast(queryID, text string) {
	if _, err := b.api.Request(tgbotapi.NewCallback(queryID, text)); err != nil {
		slog.Warn("tg callback ack", "err", err)
	}
}

func (b *Bot) sendView(chatID int64, v view) {
	msg := tgbotapi.NewMessage(chatID, v.text)
	msg.ParseMode = "HTML"
	msg.DisableWebPagePreview = true
	if len(v.rows) > 0 {
		msg.ReplyMarkup = tgbotapi.InlineKeyboardMarkup{InlineKeyboard: v.rows}
	}
	if _, err := b.api.Send(msg); err != nil {
		b.sendFailed("tg send view", chatID, err)
	}
}

// editView replaces a message in place. An unchanged screen is not an error;
// any other failure falls back to a new message so the click isn't lost.
func (b *Bot) editView(chatID int64, msgID int, v view) {
	edit := tgbotapi.NewEditMessageText(chatID, msgID, v.text)
	edit.ParseMode = "HTML"
	edit.DisableWebPagePreview = true
	if len(v.rows) > 0 {
		edit.ReplyMarkup = &tgbotapi.InlineKeyboardMarkup{InlineKeyboard: v.rows}
	}
	_, err := b.api.Send(edit)
	if err == nil || strings.Contains(err.Error(), "message is not modified") {
		return
	}
	slog.Warn("tg edit view", "chat", chatID, "err", err)
	b.sendView(chatID, v)
}

// sendTaskAlert sends an alert with a button that opens the task's card.
func (b *Bot) sendTaskAlert(chatIDStr string, t tasks.Task, text string) {
	var chatID int64
	if _, err := fmt.Sscan(chatIDStr, &chatID); err != nil {
		return
	}
	b.sendView(chatID, view{text: text, rows: openTaskRows(t.ID)})
}

func openTaskRows(id string) [][]tgbotapi.InlineKeyboardButton {
	return [][]tgbotapi.InlineKeyboardButton{
		tgbotapi.NewInlineKeyboardRow(dataButton("Відкрити задачу", cbOpen(id))),
	}
}

// ---------- new task ----------

// releaseRecipient is one person to tell about a released task.
type releaseRecipient struct {
	Chat string
	Role string
}

// releaseRecipients is the task's responsible and participants with a linked
// chat, once per chat, without whoever released it.
func releaseRecipients(chat map[string]string, t tasks.Task, actorEmail string) []releaseRecipient {
	actor := auth.NormalizeEmail(actorEmail)
	var out []releaseRecipient
	seen := map[string]bool{}
	add := func(people []tasks.Person, role string) {
		for _, p := range people {
			email := auth.NormalizeEmail(p.Email)
			c := chat[email]
			if c == "" || email == actor || seen[c] {
				continue
			}
			seen[c] = true
			out = append(out, releaseRecipient{Chat: c, Role: role})
		}
	}
	add(t.Responsible, "виконавець")
	add(t.Participants, "спостерігач")
	return out
}

// NotifyTaskReleased tells the responsible and participants that a task has
// come to them: it moved from draft to "можна починати". Quiet hours apply; the
// responsible find it in the morning digest. Safe to call on nil receiver.
func (b *Bot) NotifyTaskReleased(ctx context.Context, t tasks.Task, actorEmail, actorName string) {
	if b == nil || b.inQuietHours(time.Now()) {
		return
	}
	chat, _, err := b.chatLookup(ctx)
	if err != nil {
		slog.Error("tg.release.users", "err", err)
		return
	}
	var deadline string
	if t.Deadline != nil {
		deadline = "До: " + t.Deadline.In(b.loc).Format("02.01.2006 15:04") + "\n"
	}
	for _, r := range releaseRecipients(chat, t, actorEmail) {
		text := fmt.Sprintf("🆕 <b>Нова задача</b>\n\n<b>%s</b>\n%sВід: %s\nВи: %s",
			escape(t.Title), deadline, escape(b.personLabel(ctx, actorEmail, actorName)), r.Role)
		b.sendTaskAlert(r.Chat, t, text)
	}
}

// reviewsOverdue counts the reviews that have waited past their due time
// (tasks.Task.ReviewOverdue).
func reviewsOverdue(ts []tasks.Task, now time.Time) int {
	n := 0
	for _, t := range ts {
		if t.ReviewOverdue(now) {
			n++
		}
	}
	return n
}
