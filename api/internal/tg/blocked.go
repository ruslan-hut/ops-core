package tg

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// chatBlocked reports whether Telegram refused a message because the chat
// can't receive from the bot: it was blocked, the account was deleted, or the
// person never started it. Telegram answers all of these with 403.
func chatBlocked(err error) bool {
	var te *tgbotapi.Error
	return errors.As(err, &te) && te.Code == http.StatusForbidden
}

// sendFailed logs a refused message. A blocked chat pauses its link, so the
// fan-out stops writing to it; only the first refusal is logged as such.
func (b *Bot) sendFailed(op string, chatID int64, err error) {
	if !chatBlocked(err) {
		slog.Error(op, "chat", chatID, "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	paused, perr := b.users.PauseBlockedChat(ctx, strconv.FormatInt(chatID, 10), time.Now().UTC())
	switch {
	case perr != nil:
		slog.Error("tg.blocked.pause", "chat", chatID, "err", perr)
	case paused:
		slog.Warn("tg.blocked", "chat", chatID, "err", err)
	}
}

// chatBack resumes a link the bot paused on a block: the person wrote to the
// bot, so it can reach them again.
func (b *Bot) chatBack(ctx context.Context, chatID int64) {
	if err := b.users.ResumeBlockedChat(ctx, strconv.FormatInt(chatID, 10)); err != nil {
		slog.Error("tg.blocked.resume", "chat", chatID, "err", err)
		return
	}
	slog.Info("tg.blocked.resumed", "chat", chatID)
}
