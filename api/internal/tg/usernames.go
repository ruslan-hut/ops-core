package tg

import (
	"context"
	"log/slog"
	"strconv"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

// chatUsername asks Telegram for the @handle of a linked chat, without the "@".
// Empty when the person has none, or when the chat is not a private one: a
// group's handle does not name the person.
func (b *Bot) chatUsername(chatID int64) (string, error) {
	chat, err := b.api.GetChat(tgbotapi.ChatInfoConfig{ChatConfig: tgbotapi.ChatConfig{ChatID: chatID}})
	if err != nil {
		return "", err
	}
	if !chat.IsPrivate() {
		return "", nil
	}
	return chat.UserName, nil
}

// jobSyncUsernames brings every linked user's stored @handle up to date. A chat
// Telegram won't answer for keeps what it has.
func (b *Bot) jobSyncUsernames(ctx context.Context) {
	users, err := b.users.List(ctx)
	if err != nil {
		slog.Error("tg.usernames.list", "err", err)
		return
	}
	for _, u := range users {
		if u.TelegramChatID == "" {
			continue
		}
		chatID, err := strconv.ParseInt(u.TelegramChatID, 10, 64)
		if err != nil {
			continue
		}
		username, err := b.chatUsername(chatID)
		if err != nil {
			slog.Warn("tg.usernames.chat", "user", u.ID, "err", err)
			continue
		}
		if username == u.TelegramUsername {
			continue
		}
		if err := b.users.Update(ctx, u.ID, bson.M{"telegram_username": username}); err != nil {
			slog.Error("tg.usernames.update", "user", u.ID, "err", err)
		}
	}
}

// personLabel is how a notification names a person; see formatPerson.
func (b *Bot) personLabel(ctx context.Context, email, name string) string {
	var username string
	if u, err := b.users.FindByEmail(ctx, auth.NormalizeEmail(email)); err == nil {
		username = u.TelegramUsername
	}
	return formatPerson(username, name, email)
}

// formatPerson prefers the Telegram @handle, which opens a chat with the person,
// then the name, then the email.
func formatPerson(username, name, email string) string {
	switch {
	case username != "":
		return "@" + username
	case name != "":
		return name
	default:
		return email
	}
}
