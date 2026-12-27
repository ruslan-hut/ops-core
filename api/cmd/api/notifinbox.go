package main

import (
	"context"

	"github.com/ruslan-hut/ops-core/api/internal/notifications"
	"github.com/ruslan-hut/ops-core/api/internal/tg"
)

// notifInbox adapts the notifications repo to what the Telegram digest
// reads. The mapping lives here because tg can't import notifications
// (tg→tasks→notifications would cycle) and notifications shouldn't know
// about the bot.
type notifInbox struct{ repo *notifications.Repo }

func (n notifInbox) CountUnread(ctx context.Context, email string) (int64, error) {
	return n.repo.CountUnread(ctx, email)
}

func (n notifInbox) UnreadRecent(ctx context.Context, email string, limit int) ([]tg.NotifRow, error) {
	rows, err := n.repo.ListForUser(ctx, email, true, limit)
	if err != nil {
		return nil, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]tg.NotifRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, tg.NotifRow{
			Kind:       string(r.Kind),
			TaskID:     r.Payload.TaskID,
			Title:      r.Payload.Title,
			Actor:      actorLabel(r.Payload),
			Excerpt:    r.Payload.Excerpt,
			ChangeKey:  r.Payload.ChangeKey,
			ChangeArgs: r.Payload.ChangeArgs,
		})
	}
	return out, nil
}

// actorLabel prefers the name the event carried and falls back to the
// address, the way the bot's own person labels do.
func actorLabel(p notifications.Payload) string {
	if p.ActorName != "" {
		return p.ActorName
	}
	return p.ActorEmail
}
