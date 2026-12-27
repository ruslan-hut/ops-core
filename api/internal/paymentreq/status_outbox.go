package paymentreq

import (
	"context"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// A status change 1C pushes (Tb3835f8c) is kept on the mirror row itself, in
// status_outbox, by the same write that stores the new status: answering 1C
// and losing the change to a restart can no longer both happen. StatusOutbox
// delivers the entries in order, per row, and takes each off once delivered;
// a failed or interrupted delivery is repeated, so delivery is at least once
// and the consumers make a repeat harmless (statusEvent's id, Flow.LastChange).

// outboxEntry is one undelivered change as stored on the row.
type outboxEntry struct {
	ID           bson.ObjectID `bson:"id"`
	At           time.Time     `bson:"at"`
	From         string        `bson:"from,omitempty"`
	To           string        `bson:"to,omitempty"`
	Comment      string        `bson:"comment,omitempty"`
	Number       string        `bson:"number,omitempty"`
	ApplicantRef string        `bson:"applicant_ref,omitempty"`
	UnitRef      string        `bson:"unit_ref,omitempty"`
	ApproverRef  string        `bson:"approver_ref,omitempty"`
	Deleted      bool          `bson:"deleted,omitempty"`
}

func (e outboxEntry) change(ref string) StatusChange {
	return StatusChange{
		ID: e.ID.Hex(), At: e.At, Ref: ref, Number: e.Number,
		ApplicantRef: e.ApplicantRef, UnitRef: e.UnitRef, ApproverRef: e.ApproverRef,
		From: e.From, To: e.To, Comment: e.Comment, Deleted: e.Deleted,
	}
}

func lit(v any) bson.M { return bson.M{"$literal": v} }

// appendOutbox is the pipeline expression adding entry to the row's outbox
// when cond holds on the row as it was before the write.
func appendOutbox(cond bson.M, entry bson.M) bson.M {
	return bson.M{"$cond": bson.A{
		cond,
		bson.M{"$concatArrays": bson.A{bson.M{"$ifNull": bson.A{"$status_outbox", bson.A{}}}, bson.A{entry}}},
		"$status_outbox",
	}}
}

// PendingStatus is a row with changes not delivered yet, oldest first.
type PendingStatus struct {
	Ref     string        `bson:"_id"`
	Entries []outboxEntry `bson:"status_outbox"`
}

// Changes are the row's pending changes in the order 1C made them.
func (p PendingStatus) Changes() []StatusChange {
	out := make([]StatusChange, len(p.Entries))
	for i, e := range p.Entries {
		out[i] = e.change(p.Ref)
	}
	return out
}

// PendingStatus returns up to limit rows that hold undelivered changes.
func (r *Repo) PendingStatus(ctx context.Context, limit int64) ([]PendingStatus, error) {
	cur, err := r.requests.Find(ctx, bson.M{"status_outbox.id": bson.M{"$exists": true}},
		options.Find().SetProjection(bson.M{"status_outbox": 1}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []PendingStatus{}
	return out, cur.All(ctx, &out)
}

// AckStatus takes a delivered change off the row.
func (r *Repo) AckStatus(ctx context.Context, ref, id string) error {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return err
	}
	_, err = r.requests.UpdateOne(ctx, bson.M{"_id": ref},
		bson.M{"$pull": bson.M{"status_outbox": bson.M{"id": oid}}})
	return err
}

type outboxStore interface {
	PendingStatus(ctx context.Context, limit int64) ([]PendingStatus, error)
	AckStatus(ctx context.Context, ref, id string) error
}

// DeliverFunc carries out one change: the history and the automatic check,
// then the author's notice. An error leaves the change to be delivered again.
type DeliverFunc func(ctx context.Context, c StatusChange) error

// StatusOutbox delivers the changes kept on the mirror rows.
type StatusOutbox struct {
	store   outboxStore
	deliver DeliverFunc
	kick    chan struct{}
}

// outboxBatch is how many rows one pass reads.
const outboxBatch = 100

// NewStatusOutbox wires the delivery.
func NewStatusOutbox(store outboxStore, deliver DeliverFunc) *StatusOutbox {
	return &StatusOutbox{store: store, deliver: deliver, kick: make(chan struct{}, 1)}
}

// Kick asks for a pass now (a push has just stored changes). It never blocks.
func (o *StatusOutbox) Kick() {
	select {
	case o.kick <- struct{}{}:
	default:
	}
}

// Run delivers on every Kick and every interval — the interval picks up what
// a restart or a failed delivery left — until ctx is cancelled. It drains
// once at start.
func (o *StatusOutbox) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		o.Drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-o.kick:
		}
	}
}

// Drain delivers what is pending. A row whose change fails keeps it and the
// changes after it, so the next pass resumes in order.
func (o *StatusOutbox) Drain(ctx context.Context) {
	for ctx.Err() == nil {
		rows, err := o.store.PendingStatus(ctx, outboxBatch)
		if err != nil {
			slog.Error("paymentreq.outbox_read_failed", "err", err)
			return
		}
		failed := false
		for _, row := range rows {
			if !o.drainRow(ctx, row) {
				failed = true
			}
		}
		if failed || len(rows) < outboxBatch {
			return
		}
	}
}

func (o *StatusOutbox) drainRow(ctx context.Context, row PendingStatus) bool {
	for _, c := range row.Changes() {
		if err := o.deliver(ctx, c); err != nil {
			slog.Error("paymentreq.status_delivery_failed", "ref", c.Ref, "change", c.ID, "err", err)
			return false
		}
		if err := o.store.AckStatus(ctx, c.Ref, c.ID); err != nil {
			slog.Error("paymentreq.status_ack_failed", "ref", c.Ref, "change", c.ID, "err", err)
			return false
		}
	}
	return true
}

// recordOnce stores a status event; a repeat of one already stored (same
// change id) is not an error.
func recordOnce(ctx context.Context, flows flowStore, e Event) error {
	if err := flows.Record(ctx, e); err != nil && !mongo.IsDuplicateKeyError(err) {
		return err
	}
	return nil
}
