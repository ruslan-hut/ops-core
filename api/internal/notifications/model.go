// Package notifications implements the in-app notifications inbox —
// the persistent counterpart to the realtime hub. Each row is a
// per-recipient delivery (a single source event spawns N rows when N
// users need to know).
//
// Visibility model: a user only ever sees their own notifications.
// The list endpoint filters by recipient_email taken from the JWT —
// no cross-user lookup is supported by design.
//
// Storage rationale: Mongo collection rather than reusing the realtime
// hub because (a) recipients sign in from new devices and need history,
// (b) the hub is stateless / drops messages on disconnect, and (c)
// Telegram fan-out is orthogonal — the inbox is the canonical "did the
// user see this" source of truth, while Telegram is a courtesy push.
package notifications

import "time"

// Kind enumerates the trigger types from Stage-1 spec 2.5. New kinds
// are added by extending this list and the renderer on the frontend
// (which keys notification.kind to a label + icon). The string values
// are stable over the wire; renaming requires a migration.
type Kind string

const (
	// KindMention — someone @-mentioned the recipient in a comment.
	// Server already validates the audience; this kind reflects the
	// validated mention only.
	KindMention Kind = "mention"
	// KindAssigned — recipient was newly added to responsible[] or
	// participants[] on a task. Excerpt carries the role ("responsible"
	// or "participant") so the renderer can phrase the line correctly.
	KindAssigned Kind = "assigned"
	// KindChanged — a task the recipient is responsible for changed in
	// a way they'd want to know about (deadline shifted, status moved).
	// Participants are intentionally excluded per Stage-1 spec 2.5#3.
	KindChanged Kind = "changed"
	// KindDeadlineSoon — cron-driven, fires once per task per deadline
	// crossing 24h-ahead.
	KindDeadlineSoon Kind = "deadline_soon"
	// KindDeadlinePassed — cron-driven, fires once per task per
	// deadline going past with the task still open.
	KindDeadlinePassed Kind = "deadline_passed"
	// KindComment — somebody commented on a task and the recipient
	// is the creator (or an interested party who wasn't @mentioned
	// directly — mentioned users get KindMention instead). Fires per
	// new comment, excerpt = first 140 chars of the body.
	KindComment Kind = "comment"
	// KindPaymentRequestStatus — a mirrored payment request moved to a new
	// status in 1C or was marked there for deletion, addressed to its author.
	// Carries no payment details.
	KindPaymentRequestStatus Kind = "payment_request_status"
	// KindSnoozeDue — cron-driven, fires once when a deferred task's snooze
	// runs out. Excerpt carries the note whoever deferred it left, which is
	// the only place that note is ever pushed at anyone.
	KindSnoozeDue Kind = "snooze_due"
	// KindOneCAuditPlan — the 1C audit agent proposed checks that wait for
	// the section's owner to approve or reject them.
	KindOneCAuditPlan Kind = "onec_audit_plan"
	// KindOneCAuditConclusions — the agent's conclusions on an object wait
	// for the owner to accept or return them.
	KindOneCAuditConclusions Kind = "onec_audit_conclusions"
	// KindNotice — an external system (1C) raised a notice of a type the
	// recipient is set for (package notices). Title is its subject, Excerpt
	// its text; NoticeType, ObjectKey and Link carry the rest. Several events
	// of one type from one batch are one row: a heading with the count and a
	// line per event in Excerpt.
	KindNotice Kind = "notice"
)

// Notification is the persisted inbox row. Payload is open-shape so
// the backend can stash whatever the frontend renderer needs without
// a schema migration each time we add a kind. Today: title, taskId,
// optional commenter / actor.
type Notification struct {
	ID             string    `bson:"_id"             json:"id"`
	RecipientEmail string    `bson:"recipient_email" json:"recipientEmail"`
	Kind           Kind      `bson:"kind"            json:"kind"`
	Payload        Payload   `bson:"payload"         json:"payload"`
	SourceID       string    `bson:"source_id,omitempty"   json:"sourceId,omitempty"`
	SourceType     string    `bson:"source_type,omitempty" json:"sourceType,omitempty"`
	CreatedAt      time.Time `bson:"created_at"      json:"createdAt"`
	// ReadAt is nil until the recipient marks the row read. The
	// frontend dot indicator and the unread-count count nil here.
	ReadAt *time.Time `bson:"read_at,omitempty" json:"readAt,omitempty"`
}

// Payload carries the human-readable bits the frontend needs to
// render the row without re-fetching the source. Strings only, on
// purpose — keeps the doc small and TTL-prunable later.
type Payload struct {
	Title      string `bson:"title,omitempty"    json:"title,omitempty"`
	TaskID     string `bson:"task_id,omitempty"  json:"taskId,omitempty"`
	ActorEmail string `bson:"actor_email,omitempty" json:"actorEmail,omitempty"`
	ActorName  string `bson:"actor_name,omitempty"  json:"actorName,omitempty"`
	// PaymentRequestRef opens the request's card. Kept apart from TaskID: the
	// orphan sweep deletes rows whose task_id matches no task.
	PaymentRequestRef string `bson:"payment_request_ref,omitempty" json:"paymentRequestRef,omitempty"`
	// PaymentRequestDraftID opens the author's own draft of a request (an
	// appeal finance has decided): there is no request in 1C yet.
	PaymentRequestDraftID string `bson:"payment_request_draft_id,omitempty" json:"paymentRequestDraftId,omitempty"`
	// AuditObjectID opens an object of the «Аудит 1С» section.
	AuditObjectID string `bson:"audit_object_id,omitempty" json:"auditObjectId,omitempty"`
	// NoticeType, ObjectKey and Link belong to KindNotice: the notice type
	// code, the sender's key of the object (an SKU) and an http(s) link the
	// sender gave, opened in a new tab.
	NoticeType string `bson:"notice_type,omitempty" json:"noticeType,omitempty"`
	ObjectKey  string `bson:"object_key,omitempty"  json:"objectKey,omitempty"`
	Link       string `bson:"link,omitempty"        json:"link,omitempty"`
	Excerpt    string `bson:"excerpt,omitempty"     json:"excerpt,omitempty"`

	// ChangeKey / ChangeArgs describe *what* changed in terms the
	// renderer resolves, instead of a sentence the server wrote.
	//
	// The server used to stuff a pre-rendered English line into Excerpt
	// ("status → in_progress", "title, deadline"), which put an
	// untranslatable string and a raw enum code straight on the user's
	// screen. The key names an entry under `notifications.change.*` in
	// the dictionaries; the args are its interpolation values, and the
	// few whose value is itself a code (a task status, an assignment
	// role) are looked up by the renderer in their own namespace.
	//
	// The vocabulary, and the args each key takes:
	//
	//   status            — a status move. `status` is a task status code.
	//   fields            — fields were edited. `fields` is a
	//                       comma-separated list of field codes.
	//   role              — the recipient was put on the task. `role` is
	//                       "responsible" or "participant".
	//   deadlineRequested — somebody asked to move the deadline. `date`
	//                       is RFC-3339 (the client formats it in its own
	//                       locale), `reason` is free user text.
	//   deadlineApproved  — that request was granted. No args.
	//   deadlineRejected  — that request was declined. No args.
	//   returnedToPrep    — a chief took accepted work back to preparation.
	//                       `status` is the task status it went to (draft
	//                       or awaiting_acceptance), `reason` free text.
	//   paymentRequestStatus — a payment request changed status.
	//                       `paymentStatus` is 1C's status name.
	//   paymentRequestStatusComment — the same with `comment`, free text.
	//   paymentRequestDeleted — 1C marked the request for deletion. No args.
	//
	// Both stay empty for the kinds that carry real user text
	// (mention / comment keep using Excerpt), and rows written before
	// this field existed still render from Excerpt.
	ChangeKey  string            `bson:"change_key,omitempty"  json:"changeKey,omitempty"`
	ChangeArgs map[string]string `bson:"change_args,omitempty" json:"changeArgs,omitempty"`
}

// changeRole is the only change key this package picks itself — every
// other one is chosen by the caller that knows what happened. The whole
// vocabulary is listed on Payload.ChangeKey.
const changeRole = "role"
