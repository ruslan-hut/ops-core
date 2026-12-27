package paymentreq

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// A push stored and answered, then the process died before anything acted on
// the change: the next process's outbox still delivers it, once, in order.
func TestStatusOutboxSurvivesRestart(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	q := Request{Ref: "r1", Number: "42", Date: now, Status: "Подготовка", ApplicantRef: "e1", UnitRef: "u1", Amount: "10.00", SyncedAt: now}

	if _, err := r.Upsert(ctx, q); err != nil {
		t.Fatal(err)
	}
	if rows, _ := r.PendingStatus(ctx, 10); len(rows) != 0 {
		t.Fatalf("a created row has nothing to deliver: %+v", rows)
	}
	for i, st := range []string{"Утверждено", StatusAccepted} {
		q.Status, q.StatusComment, q.ChangedAt = st, "c"+st, now.Add(time.Duration(i+1)*time.Second)
		// A purpose that looks like a field path must be stored as written.
		q.Purpose = "$amount"
		if out, err := r.Upsert(ctx, q); err != nil || out.Change == nil {
			t.Fatalf("push %s: %+v, %v", st, out, err)
		}
	}
	got, err := r.Get(ctx, "r1")
	if err != nil || got.Purpose != "$amount" || got.Status != StatusAccepted {
		t.Fatalf("stored %+v, %v", got, err)
	}

	// The "restart": a fresh outbox over the same database.
	var delivered []StatusChange
	fail := true
	o := NewStatusOutbox(r, func(_ context.Context, c StatusChange) error {
		if c.To == StatusAccepted && fail {
			fail = false
			return errors.New("mongo blinked")
		}
		delivered = append(delivered, c)
		return nil
	})
	o.Drain(ctx)
	if len(delivered) != 1 || delivered[0].From != "Подготовка" || delivered[0].To != "Утверждено" {
		t.Fatalf("first pass: %+v", delivered)
	}
	rows, _ := r.PendingStatus(ctx, 10)
	if len(rows) != 1 || len(rows[0].Entries) != 1 || rows[0].Entries[0].To != StatusAccepted {
		t.Fatalf("the failed change must stay pending: %+v", rows)
	}
	o.Drain(ctx)
	if len(delivered) != 2 {
		t.Fatalf("second pass: %+v", delivered)
	}
	c := delivered[1]
	if c.From != "Утверждено" || c.To != StatusAccepted || c.ApplicantRef != "e1" || c.Number != "42" ||
		c.Comment != "c"+StatusAccepted || c.ID == "" || c.At.IsZero() {
		t.Fatalf("delivered %+v", c)
	}
	o.Drain(ctx)
	if len(delivered) != 2 {
		t.Fatalf("delivered again after the ack: %+v", delivered)
	}

	// A deletion mark goes the same way, once.
	if _, _, err := r.Retire(ctx, "r1", now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Retire(ctx, "r1", now); err != nil {
		t.Fatal(err)
	}
	o.Drain(ctx)
	if len(delivered) != 3 || !delivered[2].Deleted || delivered[2].ApplicantRef != "e1" || delivered[2].Number != "42" {
		t.Fatalf("deletion: %+v", delivered)
	}
}

// A late push (older ДатаИзменения) changes nothing, so it adds nothing to
// deliver; neither does 1C's first push over OpsCore's provisional row.
func TestStatusOutboxSkipsStaleAndProvisional(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := r.InsertProvisional(ctx, Request{Ref: "p1", Number: "1", Status: "Подготовка", SyncedAt: now}); err != nil {
		t.Fatal(err)
	}
	q := Request{Ref: "p1", Number: "1", Status: "Утверждено", ChangedAt: now, SyncedAt: now}
	if _, err := r.Upsert(ctx, q); err != nil {
		t.Fatal(err)
	}
	q.Status, q.ChangedAt = "Отказано", now.Add(-time.Minute)
	if out, err := r.Upsert(ctx, q); err != nil || !out.Stale {
		t.Fatalf("late push: %+v, %v", out, err)
	}
	if rows, _ := r.PendingStatus(ctx, 10); len(rows) != 0 {
		t.Fatalf("pending %+v", rows)
	}
}

// dupFlows is memFlows with MongoDB's answer to an event id stored twice.
type dupFlows struct{ *memFlows }

func (d dupFlows) Record(ctx context.Context, e Event) error {
	d.mu.Lock()
	for _, x := range d.events {
		if !e.ID.IsZero() && x.ID == e.ID {
			d.mu.Unlock()
			return mongo.WriteException{WriteErrors: []mongo.WriteError{{Code: 11000}}}
		}
	}
	d.mu.Unlock()
	return d.memFlows.Record(ctx, e)
}

// A change delivered twice (the process died after acting, before the ack)
// neither bumps the submission again nor writes its history line twice.
func TestObserveOneRepeatIsHarmless(t *testing.T) {
	r := newRig()
	flows := dupFlows{r.flows}
	r.p.flows = flows
	ctx := context.Background()
	r.p.Observe(ctx, []StatusChange{{Ref: "r1", From: "Утверждено", To: StatusAccepted}})
	r.p.Observe(ctx, []StatusChange{{Ref: "r1", From: StatusAccepted, To: StatusRework}})

	back := StatusChange{ID: bson.NewObjectID().Hex(), At: time.Now().UTC(), Ref: "r1", From: StatusRework, To: StatusAccepted}
	for range 2 {
		if err := r.p.ObserveOne(ctx, back); err != nil {
			t.Fatal(err)
		}
	}
	f := r.flow(t)
	if f.Version != 2 || f.LastChange != back.ID {
		t.Fatalf("flow %+v", f)
	}
	n := 0
	for _, e := range r.flows.events {
		if e.Kind == EventResubmitted {
			n++
		}
		if e.ID.Hex() == back.ID && !e.At.Equal(back.At) {
			t.Errorf("event time %v, want the push's %v", e.At, back.At)
		}
	}
	if n != 1 {
		t.Fatalf("resubmitted %d times: %v", n, r.flows.kinds())
	}
	if err := r.p.RecordOne(ctx, back); err != nil {
		t.Fatalf("recording a stored change again: %v", err)
	}
}
