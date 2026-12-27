package notifications

import (
	"context"
	"log/slog"
	"strings"

	"github.com/google/uuid"
)

// Broadcaster is the realtime hub hook for per-recipient notification
// pushes. Optional — when nil, the sink writes the row and clients
// pick it up on the next polling fetch.
type Broadcaster interface {
	BroadcastTo(email, typ string, payload any)
}

// MentionTGPusher mirrors a @-mention into Telegram for one recipient.
// Optional — when nil (TG bot disabled or mention_push config off) the
// inbox row still lands; the TG push is best-effort. Implemented by
// *tg.Bot via NotifyMention; declared as an interface so the
// notifications package doesn't import tg (would cycle: tg→tasks→
// notifications). Called in a goroutine per recipient so a slow
// Telegram API doesn't block the comment-create response.
type MentionTGPusher interface {
	NotifyMention(ctx context.Context, recipientEmail, taskID, taskTitle, actorEmail, actorName, text string)
}

// InboxSink is the canonical write surface for the in-app inbox.
// One sink, one method per Kind. The tasks / cron / future packages
// dial in via narrow interfaces that match exactly the method they
// need — see e.g. tasks.InboxSink in tasks/handler.go which embeds
// only what the task lifecycle uses.
//
// Errors are logged at the sink boundary, not returned to the
// caller's caller. An inbox hiccup never fails a user-facing
// mutation (the comment / the assignment / the field edit always
// lands; the notification is best-effort).
type InboxSink struct {
	repo *Repo
	bus  Broadcaster     // optional, broadcasts notification.created per row
	tg   MentionTGPusher // optional, mirrors @mentions into Telegram
}

func NewInboxSink(repo *Repo, bus Broadcaster) *InboxSink {
	return &InboxSink{repo: repo, bus: bus}
}

// WithTelegram wires the optional Telegram pusher so @-mentions are
// mirrored into Telegram for any recipient who has a chat linked.
// Chainable. Pass nil to disable (also the default).
func (s *InboxSink) WithTelegram(tg MentionTGPusher) *InboxSink {
	if s != nil {
		s.tg = tg
	}
	return s
}

// WriteMentions — one notification per @mentioned recipient.
// Audience-validated upstream by tasks.AddComment. When a TG pusher is
// wired (WithTelegram), every recipient also gets a Telegram DM if
// they have a chat linked — fired in goroutines so a slow Telegram API
// doesn't block the comment-create HTTP response. The inbox row carries the
// excerpt, the Telegram message the whole comment.
func (s *InboxSink) WriteMentions(
	ctx context.Context,
	taskID, taskTitle, actorEmail, actorName, excerpt, text string,
	recipients []string,
) error {
	if err := s.writeMany(ctx, KindMention, taskID, recipients, Payload{
		Title:      taskTitle,
		TaskID:     taskID,
		ActorEmail: actorEmail,
		ActorName:  actorName,
		Excerpt:    excerpt,
	}); err != nil {
		return err
	}
	if s == nil || s.tg == nil {
		return nil
	}
	// Mirror to Telegram in the background. Each recipient is its own
	// goroutine so one slow Telegram round-trip can't hold the others
	// (and certainly can't hold the caller). Errors are swallowed
	// inside NotifyMention — the inbox row is the source of truth.
	seen := map[string]bool{}
	for _, r := range recipients {
		e := strings.ToLower(strings.TrimSpace(r))
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		go s.tg.NotifyMention(context.WithoutCancel(ctx), e, taskID, taskTitle, actorEmail, actorName, text)
	}
	return nil
}

// WriteComment — fires when somebody comments on a task. Recipients
// are usually the creator (and optionally responsibles), excluding
// the comment author and anyone already getting a KindMention for
// this comment (the mention is a stronger signal). Caller is
// responsible for the exclusion logic; this sink just persists +
// fans out.
func (s *InboxSink) WriteComment(
	ctx context.Context,
	taskID, taskTitle, actorEmail, actorName, excerpt string,
	recipients []string,
) error {
	return s.writeMany(ctx, KindComment, taskID, recipients, Payload{
		Title:      taskTitle,
		TaskID:     taskID,
		ActorEmail: actorEmail,
		ActorName:  actorName,
		Excerpt:    excerpt,
	})
}

// WriteAssigned — fires when a user is newly added to responsible[]
// or participants[] on a task (Create or Patch). The `role` arg is
// "responsible" or "participant"; it travels as a change key so
// the renderer says "added you as responsible" in the reader's own
// language rather than printing the bare code.
func (s *InboxSink) WriteAssigned(
	ctx context.Context,
	taskID, taskTitle, actorEmail, actorName, role string,
	recipients []string,
) error {
	return s.writeMany(ctx, KindAssigned, taskID, recipients, Payload{
		Title:      taskTitle,
		TaskID:     taskID,
		ActorEmail: actorEmail,
		ActorName:  actorName,
		ChangeKey:  changeRole,
		ChangeArgs: map[string]string{"role": role},
	})
}

// WriteChanged — fires when a responsible's task changes in a way
// they'd want to know about (deadline shifted, status moved, etc.).
// Participants are intentionally excluded per Stage-1 spec 2.5#3
// to avoid the every-edit-spam problem.
//
// What changed is described by `changeKey` (one of the Change*
// constants) plus its `args`, not by a sentence — the server does not
// know which language the reader will open the inbox in, and codes
// like "in_progress" are not a label. See Payload.ChangeKey.
func (s *InboxSink) WriteChanged(
	ctx context.Context,
	taskID, taskTitle, actorEmail, actorName, changeKey string,
	args map[string]string,
	recipients []string,
) error {
	return s.writeMany(ctx, KindChanged, taskID, recipients, Payload{
		Title:      taskTitle,
		TaskID:     taskID,
		ActorEmail: actorEmail,
		ActorName:  actorName,
		ChangeKey:  changeKey,
		ChangeArgs: args,
	})
}

// WriteDeadlineSoon — cron-driven, fires once per task per
// deadline crossing 24h-ahead. No actor — the system itself
// raised the flag.
func (s *InboxSink) WriteDeadlineSoon(
	ctx context.Context,
	taskID, taskTitle string,
	recipients []string,
) error {
	return s.writeMany(ctx, KindDeadlineSoon, taskID, recipients, Payload{
		Title:  taskTitle,
		TaskID: taskID,
	})
}

// WriteDeadlinePassed — cron-driven, fires once per task per
// deadline going past with the task still open. Twin of
// WriteDeadlineSoon — same shape, different Kind.
func (s *InboxSink) WriteDeadlinePassed(
	ctx context.Context,
	taskID, taskTitle string,
	recipients []string,
) error {
	return s.writeMany(ctx, KindDeadlinePassed, taskID, recipients, Payload{
		Title:  taskTitle,
		TaskID: taskID,
	})
}

// WriteSnoozeDue — cron-driven, fires once when a task's snooze runs out and
// tasks.SnoozeSweeper wakes it. No actor: the person who deferred the task is
// among the recipients, not the author of the event. `note` is what they
// wrote down to come back and do, carried in Excerpt so the inbox row says
// what the reminder was for.
func (s *InboxSink) WriteSnoozeDue(
	ctx context.Context,
	taskID, taskTitle, note string,
	recipients []string,
) error {
	return s.writeMany(ctx, KindSnoozeDue, taskID, recipients, Payload{
		Title:   taskTitle,
		TaskID:  taskID,
		Excerpt: note,
	})
}

// WritePaymentRequestStatus tells the author of a payment request that 1C moved
// it to a new status. The caller has already checked they may see the request.
func (s *InboxSink) WritePaymentRequestStatus(
	ctx context.Context,
	ref, number, status, comment, recipient string,
) error {
	changeKey := "paymentRequestStatus"
	args := map[string]string{"paymentStatus": status}
	if comment != "" {
		changeKey = "paymentRequestStatusComment"
		args["comment"] = comment
	}
	return s.writeRows(ctx, KindPaymentRequestStatus, "payment_request", ref, []string{recipient}, Payload{
		Title:             number,
		PaymentRequestRef: ref,
		ChangeKey:         changeKey,
		ChangeArgs:        args,
	})
}

// WritePaymentRequestDeleted tells the author of a payment request that 1C
// marked it for deletion. The caller has already checked they may see it.
func (s *InboxSink) WritePaymentRequestDeleted(ctx context.Context, ref, number, recipient string) error {
	return s.writeRows(ctx, KindPaymentRequestStatus, "payment_request", ref, []string{recipient}, Payload{
		Title:             number,
		PaymentRequestRef: ref,
		ChangeKey:         "paymentRequestDeleted",
	})
}

// WritePaymentDisputeResolved tells the author of a draft that finance decided
// their appeal (number is 1C's document of it) and the draft is theirs again.
func (s *InboxSink) WritePaymentDisputeResolved(ctx context.Context, draftID, number, comment, recipient string) error {
	changeKey := "paymentDisputeResolved"
	var args map[string]string
	if comment != "" {
		changeKey = "paymentDisputeResolvedComment"
		args = map[string]string{"comment": comment}
	}
	return s.writeRows(ctx, KindPaymentRequestStatus, "payment_request_draft", draftID, []string{recipient}, Payload{
		Title:                 number,
		PaymentRequestDraftID: draftID,
		ChangeKey:             changeKey,
		ChangeArgs:            args,
	})
}

// WriteOneCAudit tells the section's owners that an object of «Аудит 1С»
// waits for them: kind is KindOneCAuditPlan or KindOneCAuditConclusions,
// title the object's metadata key. The caller picked the recipients among
// the people the section admits.
func (s *InboxSink) WriteOneCAudit(ctx context.Context, kind Kind, objectID, objectKey string, recipients []string) error {
	return s.writeRows(ctx, kind, "onec_audit", objectID, recipients, Payload{
		Title:         objectKey,
		AuditObjectID: objectID,
	})
}

// WriteNotice delivers a notice an external system raised (package notices)
// to the recipients set for its type.
func (s *InboxSink) WriteNotice(ctx context.Context, typ, dedupKey, subject, text, objectKey, link string, recipients []string) error {
	return s.writeRows(ctx, KindNotice, "notice", dedupKey, recipients, Payload{
		Title:      subject,
		Excerpt:    text,
		NoticeType: typ,
		ObjectKey:  objectKey,
		Link:       link,
	})
}

// writeMany is the shared row-fanout: build N notifications, persist
// in one InsertMany call, broadcast per-recipient on the realtime
// hub. Recipients are lower-cased + deduped here so callers can pass
// raw lists without worrying about normalisation.
func (s *InboxSink) writeMany(
	ctx context.Context,
	kind Kind,
	taskID string,
	recipients []string,
	payload Payload,
) error {
	return s.writeRows(ctx, kind, "task", taskID, recipients, payload)
}

// writeRows is writeMany for any source.
func (s *InboxSink) writeRows(
	ctx context.Context,
	kind Kind,
	sourceType, sourceID string,
	recipients []string,
	payload Payload,
) error {
	if s == nil || s.repo == nil || len(recipients) == 0 {
		return nil
	}
	seen := map[string]bool{}
	rows := make([]Notification, 0, len(recipients))
	for _, r := range recipients {
		e := strings.ToLower(strings.TrimSpace(r))
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		rows = append(rows, Notification{
			ID:             "n" + uuid.NewString(),
			RecipientEmail: e,
			Kind:           kind,
			SourceID:       sourceID,
			SourceType:     sourceType,
			Payload:        payload,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	if err := s.repo.InsertMany(ctx, rows); err != nil {
		slog.Error("notifications.write", "kind", kind, "err", err, "recipients", len(rows))
		return err
	}
	if s.bus != nil {
		for _, n := range rows {
			s.bus.BroadcastTo(n.RecipientEmail, "notification.created", n)
		}
	}
	return nil
}

// MentionSink is the legacy export name — kept as an alias to avoid
// rewriting every test / wiring point. New code should use InboxSink.
//
// Deprecated: use InboxSink directly.
type MentionSink = InboxSink

// NewMentionSink is the legacy constructor — same shape as
// NewInboxSink. Kept so main.go's wiring doesn't have to change in
// the same commit that introduces the broader sink. Future cleanup
// can drop this once nothing references it.
//
// Deprecated: use NewInboxSink directly.
func NewMentionSink(repo *Repo, bus Broadcaster) *InboxSink {
	return NewInboxSink(repo, bus)
}
