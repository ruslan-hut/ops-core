package tg

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

// GuideEngine is the slice of guide.Engine the bot drives: a dialog per
// chat that the person opens with /guide and leaves with /stop. Declared
// here so tg never imports guide (which imports the toolset, which
// imports tasks — the same tasks that hand this bot their escalations).
type GuideEngine interface {
	// Enabled is the admin switch (Integrations screen), read live.
	Enabled() bool
	// Allowed: the person is in the guide's access rule (admins and the
	// people the knowledge-graph section names, while it is in testing).
	Allowed(u auth.User) bool
	Active(ctx context.Context, key string) bool
	Start(ctx context.Context, key string, u auth.User) error
	Stop(ctx context.Context, key string) error
	Reset(ctx context.Context, key string) error
	// Ask returns the text to show; it is always readable, even on failure.
	Ask(ctx context.Context, u auth.User, key, text string) (string, error)
}

// WithGuide wires the bot-guide. Nil-safe; without it the commands answer
// "not available".
func (b *Bot) WithGuide(g GuideEngine) *Bot {
	if b != nil {
		b.guide = g
	}
	return b
}

// guideNoAccess answers someone outside the guide's access rule.
const guideNoAccess = "Бот-гід зараз у тестуванні й відкритий не всім. Доступ дає адміністратор."

// guideKey is the session key of a chat — one dialog per chat.
func guideKey(chatID int64) string { return fmt.Sprintf("tg:%d", chatID) }

// guideCommand handles /guide, /stop, /exit, /reset. Returns false when
// the text is none of them.
func (b *Bot) guideCommand(ctx context.Context, chatID int64, text string) bool {
	cmd := strings.ToLower(strings.Fields(text + " ")[0])
	if i := strings.Index(cmd, "@"); i > 0 {
		cmd = cmd[:i] // "/guide@OpsBot" from a group-style client
	}
	switch cmd {
	case "/guide", "/ask":
		if b.guide == nil {
			b.reply(chatID, "Бот-гід у цій установці не підключений.")
			return true
		}
		if !b.guide.Enabled() {
			b.reply(chatID, "Бот-гід зараз вимкнений адміністратором.")
			return true
		}
		u, err := b.userByChat(ctx, chatID)
		if err != nil || u.Email == "" || !u.CanLogin() {
			b.reply(chatID, "Спершу прив'яжи чат до акаунту OpsCore — надішли свій email.")
			return true
		}
		if !b.guide.Allowed(u) {
			b.reply(chatID, guideNoAccess)
			return true
		}
		if err := b.guide.Start(ctx, guideKey(chatID), u); err != nil {
			slog.Error("tg.guide.start", "err", err)
			b.reply(chatID, "Не вдалося відкрити діалог. Спробуй пізніше.")
			return true
		}
		b.reply(chatID, "Режим гіда увімкнено. Питай про процеси, відповідальність і матеріали — "+
			"хто за що відповідає, де регламент, з чого почати.\n"+
			"/reset — почати діалог спочатку, /stop — вийти з режиму гіда.")
		return true
	case "/stop", "/exit":
		if b.guide == nil {
			return false
		}
		key := guideKey(chatID)
		if !b.guide.Active(ctx, key) {
			b.reply(chatID, "Режим гіда й так вимкнений. /guide — увімкнути.")
			return true
		}
		if err := b.guide.Stop(ctx, key); err != nil {
			slog.Error("tg.guide.stop", "err", err)
		}
		b.reply(chatID, "Режим гіда вимкнено. Сюди знову приходять лише нагадування. /guide — повернутися.")
		return true
	case "/reset":
		if b.guide == nil {
			return false
		}
		key := guideKey(chatID)
		if !b.guide.Active(ctx, key) {
			b.reply(chatID, "Режим гіда вимкнений. /guide — увімкнути.")
			return true
		}
		if err := b.guide.Reset(ctx, key); err != nil {
			slog.Error("tg.guide.reset", "err", err)
		}
		b.reply(chatID, "Діалог очищено. Питай.")
		return true
	}
	return false
}

// guideAsk runs one question through the engine with a per-chat busy
// guard (a second message while the first is being answered gets a short
// wait notice instead of a parallel model call) and a typing indicator.
func (b *Bot) guideAsk(ctx context.Context, chatID int64, u auth.User, text string) {
	if _, busy := b.guideBusy.LoadOrStore(chatID, struct{}{}); busy {
		b.reply(chatID, "Ще відповідаю на попереднє питання — секунду.")
		return
	}
	defer b.guideBusy.Delete(chatID)

	// Telegram shows "typing…" for ~5 s per action; renew while the model
	// works so a 30-second answer does not look like silence.
	tctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go b.typing(tctx, chatID)

	answer, err := b.guide.Ask(ctx, u, guideKey(chatID), text)
	if err != nil {
		slog.Warn("tg.guide.ask", "chat", chatID, "err", err)
	}
	cancel()
	for _, part := range splitMessage(markdownToTelegramHTML(answer), telegramMaxMessage) {
		b.sendWithHTML(chatID, part)
	}
}

func (b *Bot) typing(ctx context.Context, chatID int64) {
	t := time.NewTicker(4 * time.Second)
	defer t.Stop()
	for {
		if _, err := b.api.Request(tgbotapi.NewChatAction(chatID, tgbotapi.ChatTyping)); err != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// guideState is the /status line for the guide. Someone outside its access
// rule is not told about it at all.
func (b *Bot) guideState(ctx context.Context, chatID int64) string {
	if b.guide == nil || !b.guide.Enabled() {
		return ""
	}
	if u, err := b.userByChat(ctx, chatID); err != nil || !b.guide.Allowed(u) {
		return ""
	}
	if b.guide.Active(ctx, guideKey(chatID)) {
		return "\nРежим гіда: увімкнено (/stop — вийти)."
	}
	return "\nРежим гіда: вимкнено (/guide — увімкнути)."
}

// telegramMaxMessage is Telegram's hard limit per message; we stay under it
// so HTML entities never push a part over.
const telegramMaxMessage = 4000

// ---- rendering ----

var (
	mdBold   = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	mdCode   = regexp.MustCompile("`([^`\n]+)`")
	mdLink   = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)
	mdHeader = regexp.MustCompile(`(?m)^#{1,6}\s+(.+)$`)
	mdBullet = regexp.MustCompile(`(?m)^\s*[-*]\s+`)
)

// markdownToTelegramHTML renders the light Markdown the Мозок writes
// (bold, inline code, links, headers, bullets) as Telegram HTML. Everything
// else is escaped, so a stray "<" in a document title cannot break the
// message. Links stay verbatim — instruction §11.
func markdownToTelegramHTML(s string) string {
	// Protect links first: the URL must not be HTML-escaped twice and its
	// text must still get escaped.
	type link struct{ text, url string }
	var links []link
	s = mdLink.ReplaceAllStringFunc(s, func(m string) string {
		sub := mdLink.FindStringSubmatch(m)
		links = append(links, link{sub[1], sub[2]})
		return fmt.Sprintf("\x00L%d\x00", len(links)-1)
	})
	s = html.EscapeString(s)
	s = mdHeader.ReplaceAllString(s, "<b>$1</b>")
	s = mdBold.ReplaceAllString(s, "<b>$1</b>")
	s = mdCode.ReplaceAllString(s, "<code>$1</code>")
	s = mdBullet.ReplaceAllString(s, "• ")
	for i, l := range links {
		s = strings.Replace(s, fmt.Sprintf("\x00L%d\x00", i),
			`<a href="`+html.EscapeString(l.url)+`">`+html.EscapeString(l.text)+`</a>`, 1)
	}
	return strings.TrimSpace(s)
}

// splitMessage cuts text into parts no longer than max, preferring
// paragraph breaks, then line breaks, then a hard cut.
func splitMessage(s string, max int) []string {
	if len(s) <= max {
		return []string{s}
	}
	var parts []string
	for len(s) > max {
		cut := strings.LastIndex(s[:max], "\n\n")
		if cut < max/2 {
			cut = strings.LastIndex(s[:max], "\n")
		}
		if cut < max/2 {
			cut = max
			// Never split inside a UTF-8 sequence.
			for cut > 0 && cut < len(s) && (s[cut]&0xC0) == 0x80 {
				cut--
			}
		}
		parts = append(parts, strings.TrimSpace(s[:cut]))
		s = strings.TrimSpace(s[cut:])
	}
	if s != "" {
		parts = append(parts, s)
	}
	return parts
}
