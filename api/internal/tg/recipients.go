package tg

import (
	"context"
	"log/slog"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// ZoneResolver is the org-tree view the bot needs. Satisfied by
// *orgstructure.Resolver; aliased to auth.OrgLookup so there is one definition
// of the shape rather than a per-package copy.
type ZoneResolver = auth.OrgLookup

// Audience names a recipient set for task-related notifications. Resolved
// at send time by recipientsForTask, which dedupes per Telegram chat ID
// and skips users without a linked chat.
type Audience int

const (
	// AudResponsible: responsible[]. Used for L1 auto-escalation and any
	// other "people directly working on this task" alert.
	AudResponsible Audience = iota
	// AudOnTask: responsible[] + owner + reviewer. Used for automatic L2/L3
	// escalations, which add the doer's team lead and chief by name
	// (tasks.EscalationManagers). Heading a unit covering the task or being a
	// system admin adds nothing: those reach a chief as the department line of
	// the morning digest.
	AudOnTask
	// AudManualL3: AudOnTask + whoever heads a unit covering the task. Someone
	// raised it by hand to get it above the people working on it.
	AudManualL3
	// AudReviewer: the reviewer alone — a review that waited past its due time
	// is theirs. A task in review with no reviewer waits on its responsible.
	AudReviewer
)

// recipientsForTask resolves the audience, plus the extra addresses, to a slice
// of users with linked Telegram chats, deduped per chat. Logs and returns nil on
// DB errors so the bot never blocks a write path.
func (b *Bot) recipientsForTask(ctx context.Context, t tasks.Task, aud Audience, extra ...string) []auth.User {
	if b == nil {
		return nil
	}
	users, err := b.users.List(ctx)
	if err != nil {
		slog.Error("tg.recipients.listUsers", "err", err)
		return nil
	}

	emails := audienceEmails(t, aud)
	for _, e := range extra {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			emails[e] = true
		}
	}
	out := make([]auth.User, 0, len(users))
	seenChat := map[string]bool{}
	for _, u := range users {
		if !u.TelegramActive() || seenChat[u.TelegramChatID] {
			continue
		}
		want := emails[strings.ToLower(strings.TrimSpace(u.Email))]
		if !want && aud == AudManualL3 {
			want = b.userCoversTask(u, t)
		}
		if !want {
			continue
		}
		out = append(out, u)
		seenChat[u.TelegramChatID] = true
	}
	return out
}

// audienceEmails is the people named on the task for this audience, as
// normalized addresses.
func audienceEmails(t tasks.Task, aud Audience) map[string]bool {
	emails := map[string]bool{}
	add := func(e string) {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			emails[e] = true
		}
	}
	if aud == AudReviewer && t.Reviewer != nil {
		add(t.Reviewer.Email)
		return emails
	}
	for _, p := range t.Responsible {
		add(p.Email)
	}
	if aud != AudResponsible {
		add(t.OwnerEmail)
		if t.Reviewer != nil {
			add(t.Reviewer.Email)
		}
	}
	return emails
}

// escalationManagers is who an automatic escalation of this level reaches above
// the task (tasks.EscalationManagers), through the tree when it can answer.
func (b *Bot) escalationManagers(t tasks.Task, level int) []string {
	var leadOf, chiefOf func(string) string
	if ll, ok := b.org.(tasks.LeadLookup); ok {
		leadOf = ll.TeamLeadOfEmail
	}
	if cl, ok := b.org.(tasks.ChiefLookup); ok {
		chiefOf = cl.ChiefOfEmail
	}
	return tasks.EscalationManagers(t, level, leadOf, chiefOf)
}

// reviewEscalationManager is who an overdue review reaches above its reviewer
// (tasks.ReviewEscalationManager), through the tree when it can answer.
func (b *Bot) reviewEscalationManager(t tasks.Task) string {
	var leadOf, chiefOf func(string) string
	if ll, ok := b.org.(tasks.LeadLookup); ok {
		leadOf = ll.TeamLeadOfEmail
	}
	if cl, ok := b.org.(tasks.ChiefLookup); ok {
		chiefOf = cl.ChiefOfEmail
	}
	return tasks.ReviewEscalationManager(t, leadOf, chiefOf)
}

// userCoversTask reports whether u counts as management for this task.
// Delegates to auth.UserCoversTask so tg, me and calendar all answer the zone
// question the same way — they used to carry three separate copies of it.
func (b *Bot) userCoversTask(u auth.User, t tasks.Task) bool {
	return auth.UserCoversTask(u, taskUnit(t), b.org)
}

func taskUnit(t tasks.Task) auth.TaskUnit {
	return auth.TaskUnit{
		UnitID:     t.UnitID,
		Restricted: t.Closed(),
	}
}
