// Package tg wraps the Telegram bot (go-telegram-bot-api/v5).
//
// Responsibilities:
//   - Receive incoming DMs, handle /start and email-linking so a user can
//     map their chat_id to an OpsCore account.
//   - Expose notifier methods that the rest of the app calls on events
//     worth DMing about (L3 escalations, the morning digest).
//   - Serve the task menu: the Today sections, task cards and their moves
//     (menu.go).
//
// The bot is entirely optional: if Telegram.BotToken is empty in config,
// New returns nil and every notifier method becomes a no-op.
package tg

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/bp"
	"github.com/ruslan-hut/ops-core/api/internal/mailer"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type Bot struct {
	api       *tgbotapi.BotAPI
	users     *auth.Repo
	tasks     *tasks.Repo
	bps       *bp.Repo
	links     *LinkCodeRepo
	mail      *mailer.Client
	loc       *time.Location
	ownerName string // bot user name for logs

	// notif — optional inbox reader for the morning digest. Nil when
	// main.go didn't wire it; the digest then omits the inbox line.
	notif NotifInbox
	// org — optional org tree, used to decide who counts as management for
	// a task's unit. Nil falls back to the legacy process-role codes.
	org ZoneResolver
	// publicURL — base URL for deep links in outbound messages
	// (e.g. the /today link under the digest). Empty = no link.
	publicURL string
	// quiet — the local-time hours bounding the do-not-disturb window for
	// event-driven pushes (mentions), read on every push so an admin's change
	// applies at once. The window may wrap midnight (21 → 8); equal hours
	// disable it. Nil = no quiet hours. Cron digests ignore this — they fire
	// at their scheduled hour.
	quiet func() (from, to int)
	// push — optional per-user realtime channel. Lets the /me card show a
	// portal-delivered code the moment it is issued and flip to "linked"
	// once the chat confirms. Nil = the card only refreshes on reload.
	push UserPusher
	// mover — applies a task card's moves as the person who pressed the
	// button. Nil leaves the cards read-only.
	mover TaskMover
	// scopes — resolves a person's org scope for permission checks on
	// menu clicks. Nil yields an empty scope, as before the first 1C sync.
	scopes auth.ScopeResolver
	// guide — optional bot-guide engine behind /guide … /stop. Nil = the
	// commands answer "not available".
	guide GuideEngine
	// guideBusy — chats with a question in flight (chat id → marker).
	guideBusy sync.Map
	// health — what the Bot API has answered since started (Status).
	health  *apiHealth
	started time.Time
}

// UserPusher is the slice of realtime.Hub the bot needs: a push to every
// open tab of one user.
type UserPusher interface {
	BroadcastTo(email, typ string, payload any)
}

// Realtime events pushed to the user whose account is being linked.
const (
	EventTelegramLinkPending = "telegram.link_pending"
	EventTelegramLinked      = "telegram.linked"
)

// WithRealtime wires the per-user push used by the linking flow. Nil-safe.
func (b *Bot) WithRealtime(p UserPusher) *Bot {
	if b != nil {
		b.push = p
	}
	return b
}

// Username is the bot's @handle without the "@", as Telegram reported it
// at startup (getMe). Empty when the bot is disabled — the UI then hides
// every "connect Telegram" affordance.
func (b *Bot) Username() string {
	if b == nil {
		return ""
	}
	return b.ownerName
}

// WithNotifications wires the inbox reader used by the morning
// digest. Chainable; nil-safe.
func (b *Bot) WithNotifications(n NotifInbox) *Bot {
	if b != nil {
		b.notif = n
	}
	return b
}

// WithPublicURL sets the base URL for deep links in messages.
func (b *Bot) WithPublicURL(u string) *Bot {
	if b != nil {
		b.publicURL = strings.TrimRight(u, "/")
	}
	return b
}

// WithOrgTree attaches the org structure used to resolve who counts as
// management for a given task's unit. Nil-safe.
func (b *Bot) WithOrgTree(org ZoneResolver) *Bot {
	if b != nil {
		b.org = org
	}
	return b
}

// WithQuietHours sets the do-not-disturb window for event-driven pushes,
// read on every push. Hours are local (bot TZ); the window may wrap
// midnight. Nil-safe.
func (b *Bot) WithQuietHours(window func() (from, to int)) *Bot {
	if b != nil {
		b.quiet = window
	}
	return b
}

// inQuietHours reports whether t falls inside the configured DND
// window. Handles the wrap-around case (e.g. 21 → 8 spans midnight).
func (b *Bot) inQuietHours(t time.Time) bool {
	if b == nil || b.quiet == nil {
		return false
	}
	from, to := b.quiet()
	if from == to {
		return false
	}
	h := t.In(b.loc).Hour()
	if from < to {
		return h >= from && h < to
	}
	return h >= from || h < to
}

// New initialises the Telegram client. If token is empty it returns (nil, nil)
// so callers can treat "no bot" uniformly.
//
// links + mail are optional. When either is nil the bot falls back to the
// legacy "send email and you're linked" flow without code verification —
// noisy log warning so this state isn't silently shipped to production.
func New(token string, users *auth.Repo, tasksRepo *tasks.Repo, bpRepo *bp.Repo, links *LinkCodeRepo, mail *mailer.Client, tz string) (*Bot, error) {
	if strings.TrimSpace(token) == "" {
		slog.Info("telegram bot disabled (no token)")
		return nil, nil
	}
	health := &apiHealth{}
	api, err := newBotAPI(token, health)
	if err != nil {
		return nil, fmt.Errorf("telegram init: %w", err)
	}
	api.Debug = false
	loc, err := time.LoadLocation(tz)
	if err != nil || loc == nil {
		loc = time.UTC
	}
	if links == nil {
		slog.Warn("telegram chat linking will skip verification (links repo unavailable)")
	} else if !mail.Enabled() {
		slog.Warn("telegram link codes will be shown in the portal only (mailer unavailable)")
	}
	slog.Info("telegram bot authorised",
		"as", api.Self.UserName, "tz", loc.String())
	return &Bot{
		api:       api,
		users:     users,
		tasks:     tasksRepo,
		bps:       bpRepo,
		links:     links,
		mail:      mail,
		loc:       loc,
		ownerName: api.Self.UserName,
		health:    health,
		started:   time.Now(),
	}, nil
}

// linkCodePattern accepts the 6 digits with optional spaces or dashes
// between them — the portal shows the code as "590 649" for readability and
// people type (or paste) it back exactly like that.
var linkCodePattern = regexp.MustCompile(`^\d(?:[\s-]*\d){5}$`)

// normalizeLinkCode strips the separators linkCodePattern tolerates.
func normalizeLinkCode(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// RunUpdates blocks until ctx is cancelled, draining the updates channel.
func (b *Bot) RunUpdates(ctx context.Context) {
	if b == nil {
		return
	}
	cmds := tgbotapi.NewSetMyCommands(
		tgbotapi.BotCommand{Command: "today", Description: "Мої задачі"},
		tgbotapi.BotCommand{Command: "status", Description: "Статус прив'язки"},
	)
	if _, err := b.api.Request(cmds); err != nil {
		slog.Warn("tg set commands", "err", err)
	}
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	updates := b.api.GetUpdatesChan(u)

	for {
		select {
		case <-ctx.Done():
			b.api.StopReceivingUpdates()
			return
		case update, ok := <-updates:
			if !ok {
				return
			}
			if !fromPrivateChat(update) {
				continue
			}
			if update.CallbackQuery != nil {
				b.handleCallback(ctx, update.CallbackQuery)
				continue
			}
			if update.Message == nil {
				continue
			}
			b.handleMessage(ctx, update.Message)
		}
	}
}

// fromPrivateChat keeps the bot to direct messages. Linking a group would send
// one person's tasks and digests to everyone in it, and the menu would answer
// anyone there as that person.
func fromPrivateChat(u tgbotapi.Update) bool {
	switch {
	case u.CallbackQuery != nil:
		return u.CallbackQuery.Message != nil && u.CallbackQuery.Message.Chat != nil && u.CallbackQuery.Message.Chat.IsPrivate()
	case u.Message != nil:
		return u.Message.Chat != nil && u.Message.Chat.IsPrivate()
	}
	return false
}

func (b *Bot) handleMessage(ctx context.Context, msg *tgbotapi.Message) {
	text := strings.TrimSpace(msg.Text)
	chatID := msg.Chat.ID

	// The menu is the answer to anything a linked person says that isn't a
	// command or a step of re-linking. An unlinked chat gets the linking flow.
	linked, _ := b.userByChat(ctx, chatID)
	isLinked := linked.Email != "" && linked.CanLogin()
	if linked.TelegramBlockedAt != nil {
		b.chatBack(ctx, chatID)
	}

	// Guide commands come before the menu: /stop must work even while a
	// link code is pending, and a plain message in an open guide dialog is
	// a question, not a request for the menu, an email or a code.
	if b.guideCommand(ctx, chatID, text) {
		return
	}
	if isLinked && b.guide != nil && text != "" && !strings.HasPrefix(text, "/") && b.guide.Active(ctx, guideKey(chatID)) {
		b.guideAsk(ctx, chatID, linked, text)
		return
	}

	switch {
	case isLinked && (text == "/start" || text == "/today"):
		b.showMenu(ctx, chatID, linked)
	case text == "/today":
		b.reply(chatID, "Чат не прив'язаний. Надішли свій email.")
	// "/start link" arrives from the t.me deep link on the /me card.
	case text == "/start" || strings.HasPrefix(text, "/start "):
		b.reply(chatID,
			"Привіт! Надішли свій OpsCore email, щоб прив'язати цей чат до акаунту.\n\n"+
				"Далі обери, куди надіслати код підтвердження — на пошту або в OpsCore "+
				"(сторінка «Мій профіль»). Поверни код сюди, і чат буде прив'язано. "+
				"Після цього сюди приходитимуть ранкове зведення та ескалації.")
	case text == "/status":
		u, err := b.userByChat(ctx, chatID)
		if err != nil || u.Email == "" {
			b.reply(chatID, "Чат не прив'язаний. Надішли свій email.")
		} else {
			b.reply(chatID, "Прив'язано до: "+u.Email+" ("+u.SystemRole+")"+b.guideState(ctx, chatID))
		}
	case linkCodePattern.MatchString(text):
		b.tryVerify(ctx, chatID, normalizeLinkCode(text))
	case strings.Contains(text, "@") && !strings.HasPrefix(text, "/"):
		b.tryStartLink(ctx, chatID, msg.From, text)
	case strings.HasPrefix(text, "/"):
		cmds := "/today, /status, /start"
		if b.guide != nil && b.guide.Enabled() {
			cmds += ", /guide, /reset, /stop"
		}
		b.reply(chatID, "Невідома команда. Доступні: "+cmds)
	default:
		// If they have a code in flight, nudge them toward it; otherwise the
		// happy path is to send an email to start verification.
		if b.links != nil && b.links.PendingFor(ctx, chatID) {
			b.reply(chatID, "Очікую код з 6 цифр — з листа або зі сторінки «Мій профіль» в OpsCore.")
		} else if b.links != nil && b.links.Awaiting(ctx, chatID) {
			b.reply(chatID, "Обери вище, куди надіслати код.")
		} else if isLinked {
			b.showMenu(ctx, chatID, linked)
		} else {
			b.reply(chatID, "Надішли email у форматі user@example.com щоб почати прив'язку.")
		}
	}
}

// Inline-button payloads for the delivery question.
const (
	cbDeliverEmail  = "link:email"
	cbDeliverPortal = "link:portal"
)

// tryStartLink records the claimed email and asks where the code should go.
// An unknown email gets the same question so the bot can't be used to
// enumerate accounts, and the answer to it is equally non-committal. With
// no mailer the question is skipped and the code goes to the portal.
func (b *Bot) tryStartLink(ctx context.Context, chatID int64, from *tgbotapi.User, text string) {
	email := strings.ToLower(strings.TrimSpace(text))
	u, err := b.users.FindByEmail(ctx, email)
	if err != nil && !errors.Is(err, auth.ErrNotFound) {
		slog.Error("tg.link.lookup", "err", err)
		b.reply(chatID, "Внутрішня помилка. Спробуй пізніше.")
		return
	}
	if !u.CanLogin() {
		// Answered like an unknown address: no code, no mail.
		u = auth.User{}
	}

	// No codes repo at all — legacy direct link, loudly logged.
	if b.links == nil {
		if u.ID == "" {
			b.reply(chatID, "Акаунт з такою адресою не знайдено.")
			return
		}
		slog.Warn("tg.link.unverified", "email", email, "chat_id", chatID,
			"reason", "links repo unavailable")
		if err := b.linkChat(ctx, u.ID, chatID); err != nil {
			slog.Error("tg.link.update", "err", err)
			b.reply(chatID, "Не вдалося зберегти. Спробуй пізніше.")
			return
		}
		b.reply(chatID, "Чат прив'язано до "+u.Email+" (без перевірки).")
		return
	}

	if err := b.links.Prepare(ctx, chatID, u.ID, email, requesterName(from)); err != nil {
		slog.Error("tg.link.prepare", "err", err)
		b.reply(chatID, "Внутрішня помилка. Спробуй пізніше.")
		return
	}
	if !b.mail.Enabled() {
		b.deliver(ctx, chatID, DeliveryPortal)
		return
	}
	msg := tgbotapi.NewMessage(chatID, "Куди надіслати код підтвердження?")
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("На пошту", cbDeliverEmail),
			tgbotapi.NewInlineKeyboardButtonData("В OpsCore", cbDeliverPortal),
		),
	)
	if _, err := b.api.Send(msg); err != nil {
		b.sendFailed("tg send", chatID, err)
	}
}

// handleCallback routes a button press. The delivery buttons only ever pick a
// channel for the chat's own prepared row, so a forged payload gains nothing;
// the rest is the task menu, which authorises every click itself.
func (b *Bot) handleCallback(ctx context.Context, q *tgbotapi.CallbackQuery) {
	if q.Data != cbDeliverEmail && q.Data != cbDeliverPortal {
		b.handleMenuCallback(ctx, q)
		return
	}
	// Stop the button's loading spinner whatever happens next.
	b.toast(q.ID, "")
	if q.Message == nil || b.links == nil {
		return
	}
	chatID := q.Message.Chat.ID
	switch q.Data {
	case cbDeliverEmail:
		b.deliver(ctx, chatID, DeliveryEmail)
	case cbDeliverPortal:
		b.deliver(ctx, chatID, DeliveryPortal)
	}
}

// deliver issues the code over the chosen channel and tells the chat where
// to look.
func (b *Bot) deliver(ctx context.Context, chatID int64, delivery string) {
	if delivery == DeliveryEmail && !b.mail.Enabled() {
		delivery = DeliveryPortal
	}
	row, code, err := b.links.Deliver(ctx, chatID, delivery)
	if err != nil {
		switch {
		case errors.Is(err, ErrLinkNoPending), errors.Is(err, ErrLinkExpired):
			b.reply(chatID, "Час вийшов. Надішли свій email ще раз, щоб почати.")
		case errors.Is(err, ErrLinkLocked):
			b.reply(chatID, "Забагато кодів за добу. Спробуй завтра або звернись до адміністратора.")
		default:
			slog.Error("tg.link.deliver", "err", err)
			b.reply(chatID, "Внутрішня помилка. Спробуй пізніше.")
		}
		return
	}
	minutes := int(LinkCodeTTL / time.Minute)

	if delivery == DeliveryPortal {
		if row.UserID != "" && b.push != nil {
			b.push.BroadcastTo(row.Email, EventTelegramLinkPending, map[string]any{})
		}
		where := "сторінку «Мій профіль» в OpsCore"
		if b.publicURL != "" {
			where += " (" + b.publicURL + "/me#telegram)"
		}
		b.reply(chatID, fmt.Sprintf(
			"Якщо акаунт існує, код уже чекає на тебе. Відкрий %s під своїм акаунтом "+
				"і надішли сюди 6 цифр. Код діє %d хвилин.", where, minutes))
		return
	}

	if row.UserID != "" {
		u, err := b.users.FindByID(ctx, row.UserID)
		if err != nil {
			slog.Error("tg.link.lookup", "err", err)
			b.reply(chatID, "Внутрішня помилка. Спробуй пізніше.")
			return
		}
		if err := b.mail.SendTemplate(ctx, "tg-verify",
			[]mailer.Recipient{{Email: u.Email, Name: u.Name}},
			map[string]any{
				"Name":             u.Name,
				"Code":             code,
				"ExpiresInMinutes": minutes,
			},
			"tg-verify",
		); err != nil {
			slog.Error("tg.link.send", "email", u.Email, "err", err)
			b.reply(chatID, "Не вдалося надіслати лист. Спробуй ще раз або обери «В OpsCore».")
			return
		}
	}
	// Same wording for a real and an unknown address.
	b.reply(chatID, fmt.Sprintf(
		"Якщо акаунт існує, я надіслав код на %s. Поверни його сюди (6 цифр). Код діє %d хвилин.",
		row.Email, minutes))
}

// requesterName is how the portal names the Telegram account that asked for
// a code, so a user who didn't start the linking can tell and ignore it.
func requesterName(u *tgbotapi.User) string {
	if u == nil {
		return ""
	}
	if u.UserName != "" {
		return "@" + u.UserName
	}
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

// tryVerify consumes a 6-digit code and finalises the chat ↔ user link on
// match. Wrong-code / expired / locked / no-pending all surface as coarse
// messages — we don't tell the sender which one it is.
func (b *Bot) tryVerify(ctx context.Context, chatID int64, code string) {
	if b.links == nil {
		b.reply(chatID, "Перевірка коду недоступна. Надішли спершу email.")
		return
	}
	userID, email, err := b.links.Verify(ctx, chatID, code)
	if err != nil {
		switch {
		case errors.Is(err, ErrLinkNoPending):
			b.reply(chatID, "Немає активного коду. Надішли свій email, щоб почати.")
		case errors.Is(err, ErrLinkExpired):
			b.reply(chatID, "Термін дії коду минув. Надішли email ще раз, щоб отримати новий.")
		case errors.Is(err, ErrLinkLocked):
			b.reply(chatID, "Забагато невдалих спроб. Надішли email ще раз, щоб отримати новий код.")
		case errors.Is(err, ErrLinkBadCode):
			b.reply(chatID, "Код невірний. Спробуй ще раз.")
		default:
			slog.Error("tg.link.verify", "err", err)
			b.reply(chatID, "Внутрішня помилка. Спробуй пізніше.")
		}
		return
	}
	if err := b.linkChat(ctx, userID, chatID); err != nil {
		slog.Error("tg.link.update", "err", err)
		b.reply(chatID, "Не вдалося зберегти. Спробуй пізніше.")
		return
	}
	slog.Info("tg linked", "email", email, "chat_id", chatID)
	if b.push != nil {
		b.push.BroadcastTo(email, EventTelegramLinked, map[string]any{})
	}
	b.reply(chatID, "Чат прив'язано до "+email+". Нагадування приходитимуть сюди, твої задачі — за командою /today.")
}

// linkChat sets telegram_chat_id on userID and detaches the same chat from
// any other user that previously claimed it. Without the detach step a user
// re-linking a recycled Telegram account would leave two user docs both
// pointing at the same chat id, and notifications would fan out twice.
func (b *Bot) linkChat(ctx context.Context, userID string, chatID int64) error {
	cid := fmt.Sprintf("%d", chatID)
	if err := b.users.UnlinkChat(ctx, cid); err != nil {
		return err
	}
	username, err := b.chatUsername(chatID)
	if err != nil {
		// Not worth failing the link over: the daily sync picks it up.
		slog.Warn("tg.link.username", "err", err)
	}
	return b.users.Update(ctx, userID, bson.M{
		"telegram_chat_id":    cid,
		"telegram_paused":     false,
		"telegram_username":   username,
		"telegram_blocked_at": nil,
	})
}

// ------- helpers -------

func (b *Bot) reply(chatID int64, text string) {
	if b == nil {
		return
	}
	msg := tgbotapi.NewMessage(chatID, text)
	msg.DisableWebPagePreview = true
	if _, err := b.api.Send(msg); err != nil {
		b.sendFailed("tg send", chatID, err)
	}
}

func (b *Bot) sendWithHTML(chatID int64, text string) {
	if b == nil {
		return
	}
	msg := tgbotapi.NewMessage(chatID, text)
	msg.ParseMode = "HTML"
	msg.DisableWebPagePreview = true
	if _, err := b.api.Send(msg); err != nil {
		b.sendFailed("tg send html", chatID, err)
	}
}

func (b *Bot) send(chatIDStr, text string) {
	if b == nil || chatIDStr == "" {
		return
	}
	var chatID int64
	if _, err := fmt.Sscan(chatIDStr, &chatID); err != nil {
		return
	}
	b.reply(chatID, text)
}

func (b *Bot) userByChat(ctx context.Context, chatID int64) (auth.User, error) {
	want := fmt.Sprintf("%d", chatID)
	u, err := b.users.FindByTelegramChatID(ctx, want)
	if errors.Is(err, auth.ErrNotFound) {
		return auth.User{}, nil
	}
	return u, err
}
