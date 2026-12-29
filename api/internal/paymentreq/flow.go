package paymentreq

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// The 1C statuses the automatic check acts on.
const (
	StatusAccepted = "ПринятоКОплате"
	StatusRework   = "Доработка"
)

// Stages of a request's automatic processing. check, rework, bank and poll
// are work the worker picks up when due; idle waits for 1C's next status.
const (
	StageCheck  = "check"
	StageRework = "rework"
	StageBank   = "bank"
	StagePoll   = "poll"
	StageIdle   = "idle"
)

// Outcomes an idle flow ended its last round with.
const (
	OutcomeReturned  = "returned"
	OutcomePrepared  = "prepared"
	OutcomePaid      = "paid"
	OutcomeDeclined  = "declined"
	OutcomeManual    = "manual"
	OutcomeStale     = "stale"
	OutcomeFailed    = "failed"
	OutcomeCancelled = "cancelled"
	// OutcomeObserved: the check ran in observation mode — its remarks are
	// on the flow, nothing went to 1C or to the bank.
	OutcomeObserved = "observed"
)

// Remark is one thing the check found wrong with a request: a field whose
// value on the invoice differs (Request / Document), the invoice itself
// (FieldDocument, Code the reason), or the account the money would leave
// from (FieldSender, Code the reason).
type Remark struct {
	Field    string `bson:"field"              json:"field"`
	Request  string `bson:"request,omitempty"  json:"request,omitempty"`
	Document string `bson:"document,omitempty" json:"document,omitempty"`
	Code     string `bson:"code,omitempty"     json:"code,omitempty"`
}

// Flow is the automatic processing of one mirrored request: the check of its
// invoice, the return to its author, the payment in the bank. One document
// per request ref; 1C's statuses move it, the worker carries it out.
type Flow struct {
	Ref     string `bson:"_id"               json:"-"`
	Stage   string `bson:"stage"             json:"stage"`
	Outcome string `bson:"outcome,omitempty" json:"outcome,omitempty"`
	// Version is the submission number the bank gateway keys the payment by: 1 for
	// the first time the request reached ПринятоКОплате, +1 for each time it
	// came back after a return to Доработка.
	Version int `bson:"version" json:"version"`
	// Reworked means the request went to Доработка since this version was
	// checked, so its next ПринятоКОплате is a new submission.
	Reworked bool     `bson:"reworked" json:"-"`
	Verdict  *Verdict `bson:"verdict,omitempty" json:"-"`
	// DocName is the payee's name as the invoice prints it, which the payment
	// carries when the request names only an account.
	DocName string `bson:"doc_name,omitempty" json:"-"`
	// Remarks are what the last check of this request found; HasRemarks
	// marks it for the list's filter. They stay after the request moves on,
	// until it is checked again.
	Remarks    []Remark `bson:"remarks,omitempty" json:"remarks,omitempty"`
	HasRemarks bool     `bson:"has_remarks"       json:"-"`
	// Items are every field the last check looked at, matched or not, for
	// the request's page; absent on flows last checked before T33725aa6.
	Items []CheckItem `bson:"items,omitempty" json:"items,omitempty"`
	// Manual is why the last check had no invoice to compare when that is no
	// remark (Verdict.Manual).
	Manual string `bson:"manual,omitempty" json:"manual,omitempty"`
	// Checked fingerprints the request as its last check saw it, CheckedAt
	// when that check finished.
	Checked   string       `bson:"checked,omitempty"    json:"-"`
	CheckedAt *time.Time   `bson:"checked_at,omitempty" json:"checkedAt,omitempty"`
	Payment   *BankPayment `bson:"payment,omitempty"    json:"payment,omitempty"`
	// Handover is who handed the payment over to the bank from 1C.
	Handover *Handover `bson:"handover,omitempty" json:"handover,omitempty"`
	// Wait is the reason the current stage last waited for, so the history
	// records a wait once rather than on every retry.
	Wait       string     `bson:"wait,omitempty"        json:"wait,omitempty"`
	Attempts   int        `bson:"attempts"              json:"-"`
	NextAt     time.Time  `bson:"next_at"               json:"-"`
	LeaseUntil time.Time  `bson:"lease_until"           json:"-"`
	StageAt    time.Time  `bson:"stage_at"              json:"-"`
	ReturnedAt *time.Time `bson:"returned_at,omitempty" json:"-"`
	// LastChange is the outbox id of the last status change applied, so a
	// change delivered again is not applied twice.
	LastChange string    `bson:"last_change,omitempty" json:"-"`
	UpdatedAt  time.Time `bson:"updated_at"            json:"updatedAt"`
}

// due reports whether the flow holds work for the worker.
func (f Flow) due() bool {
	return f.Stage == StageCheck || f.Stage == StageRework || f.Stage == StageBank || f.Stage == StagePoll
}

// Event kinds of a request's history. created is not stored: the request's
// own date and applicant say it.
const (
	EventCreated     = "created"
	EventStatus      = "status"
	EventDeleted     = "deleted"
	EventResubmitted = "resubmitted"
	EventCheck       = "check"
	EventWait        = "wait"
	EventReturned    = "returned"
	EventReturnStale = "return_stale"
	EventReturnError = "return_error"
	EventBankSent    = "bank_sent"
	EventBankManual  = "bank_manual"
	EventBankError   = "bank_error"
	EventBankState   = "bank_state"
	// EventBankHanded: finance handed the payment over to the bank from 1C.
	EventBankHanded = "bank_handed"
)

// ActorOpsCore marks what OpsCore did on its own; ActorOneC (access.go) what
// 1C reported without naming a person.
const ActorOpsCore = "opscore"

// Event is one entry of a request's history.
type Event struct {
	ID    bson.ObjectID `bson:"_id"   json:"-"`
	Ref   string        `bson:"ref"   json:"-"`
	At    time.Time     `bson:"at"    json:"at"`
	Kind  string        `bson:"kind"  json:"kind"`
	Actor string        `bson:"actor" json:"actor"`
	// ActorRef is the 1C employee behind the event when 1C names one.
	ActorRef string `bson:"actor_ref,omitempty" json:"-"`
	// ActorName is filled on the way out.
	ActorName string `bson:"-" json:"actorName,omitempty"`
	// OneCUser is the 1C user's name as 1C sent it, the name shown when
	// ActorRef is no one OpsCore knows.
	OneCUser string `bson:"onec_user,omitempty" json:"-"`

	Version       int           `bson:"version,omitempty"       json:"version,omitempty"`
	From          string        `bson:"from,omitempty"          json:"from,omitempty"`
	To            string        `bson:"to,omitempty"            json:"to,omitempty"`
	Comment       string        `bson:"comment,omitempty"       json:"comment,omitempty"`
	Passed        bool          `bson:"passed,omitempty"        json:"passed,omitempty"`
	Discrepancies []Discrepancy `bson:"discrepancies,omitempty" json:"discrepancies,omitempty"`
	Notes         []Note        `bson:"notes,omitempty"         json:"notes,omitempty"`
	Methods       []string      `bson:"methods,omitempty"       json:"methods,omitempty"`
	// Remarks of a check beyond the invoice: the account the money leaves
	// from. Only on checks before T8fb5e3ed.
	Remarks []Remark `bson:"remarks,omitempty" json:"remarks,omitempty"`
	// Manual marks a check that had no invoice to compare and left the
	// request to finance: why there was none.
	Manual string `bson:"manual,omitempty" json:"manual,omitempty"`
	// Observed marks a check made in observation mode: it acted on nothing.
	Observed bool `bson:"observed,omitempty" json:"observed,omitempty"`
	// Rechecked is who ran this check again by hand; the log's, not the page's.
	Rechecked string `bson:"rechecked,omitempty" json:"-"`
	// Code is a reason: why it waits, why it went to manual payment, the
	// bank's error code.
	Code string `bson:"code,omitempty"        json:"code,omitempty"`
	// Detail is 1C's or the bank's own message: the log's, not the page's.
	Detail     string `bson:"detail,omitempty"      json:"-"`
	BankState  string `bson:"bank_state,omitempty"  json:"bankState,omitempty"`
	BankStatus string `bson:"bank_status,omitempty" json:"bankStatus,omitempty"`
}

// FlowRepo persists flows and history.
type FlowRepo struct {
	flows  *mongo.Collection
	events *mongo.Collection
}

// NewFlowRepo binds the repo.
func NewFlowRepo(db *mongo.Database) *FlowRepo {
	return &FlowRepo{
		flows:  db.Collection("payment_request_flows"),
		events: db.Collection("payment_request_events"),
	}
}

// EnsureIndexes creates the worker's and the history's indexes.
func (r *FlowRepo) EnsureIndexes(ctx context.Context) error {
	if _, err := r.flows.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "stage", Value: 1}, {Key: "next_at", Value: 1}},
	}); err != nil {
		return err
	}
	if _, err := r.flows.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "has_remarks", Value: 1}},
		Options: options.Index().SetPartialFilterExpression(bson.M{"has_remarks": true}),
	}); err != nil {
		return err
	}
	_, err := r.events.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "ref", Value: 1}, {Key: "at", Value: 1}},
	})
	return err
}

// DropNoAccess takes the cash desk's no_access off the flows checked before
// T8fb5e3ed, when it still counted as a remark, and recounts has_remarks.
// Nothing writes it any more, so it matches nothing after one pass — safe to
// call on every boot, before the worker starts.
func (r *FlowRepo) DropNoAccess(ctx context.Context) (int64, error) {
	row := bson.M{"$elemMatch": bson.M{"field": FieldSender, "code": SenderNoAccess}}
	without := func(field string) bson.M {
		return bson.M{"$filter": bson.M{
			"input": bson.M{"$ifNull": bson.A{"$" + field, bson.A{}}},
			"cond": bson.M{"$not": bson.A{bson.M{"$and": bson.A{
				bson.M{"$eq": bson.A{"$$this.field", FieldSender}},
				bson.M{"$eq": bson.A{"$$this.code", SenderNoAccess}},
			}}}},
		}}
	}
	orAbsent := func(field string) bson.M {
		return bson.M{"$cond": bson.A{bson.M{"$eq": bson.A{"$" + field, bson.A{}}}, "$$REMOVE", "$" + field}}
	}
	res, err := r.flows.UpdateMany(ctx,
		bson.M{"$or": bson.A{bson.M{"remarks": row}, bson.M{"items": row}}},
		mongo.Pipeline{
			{{Key: "$set", Value: bson.M{"remarks": without("remarks"), "items": without("items")}}},
			{{Key: "$set", Value: bson.M{"has_remarks": bson.M{"$ne": bson.A{"$remarks", bson.A{}}}}}},
			{{Key: "$set", Value: bson.M{"remarks": orAbsent("remarks"), "items": orAbsent("items")}}},
		})
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// RemarkRefs are the requests whose last check left remarks.
func (r *FlowRepo) RemarkRefs(ctx context.Context) ([]string, error) {
	return r.refsWhere(ctx, bson.M{"has_remarks": true})
}

// WithRemarks is which of refs carry remarks.
func (r *FlowRepo) WithRemarks(ctx context.Context, refs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(refs) == 0 {
		return out, nil
	}
	got, err := r.refsWhere(ctx, bson.M{"has_remarks": true, "_id": bson.M{"$in": refs}})
	for _, ref := range got {
		out[ref] = true
	}
	return out, err
}

// WithManual is which of refs the last check left to finance for want of an
// invoice.
func (r *FlowRepo) WithManual(ctx context.Context, refs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(refs) == 0 {
		return out, nil
	}
	got, err := r.refsWhere(ctx, bson.M{"_id": bson.M{"$in": refs}, "manual": bson.M{"$gt": ""}})
	for _, ref := range got {
		out[ref] = true
	}
	return out, err
}

func (r *FlowRepo) refsWhere(ctx context.Context, filter bson.M) ([]string, error) {
	cur, err := r.flows.Find(ctx, filter, options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Ref string `bson:"_id"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.Ref
	}
	return out, nil
}

// errNoFlow means the request has no flow yet.
var errNoFlow = errors.New("payment request flow not found")

// Get reads one flow.
func (r *FlowRepo) Get(ctx context.Context, ref string) (Flow, error) {
	var f Flow
	err := r.flows.FindOne(ctx, bson.M{"_id": ref}).Decode(&f)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Flow{}, errNoFlow
	}
	return f, err
}

// Save writes the flow whole and releases its lease. Callers hold the
// pipeline's per-ref lock, so there is no concurrent writer to compare with.
func (r *FlowRepo) Save(ctx context.Context, f Flow) error {
	f.LeaseUntil = time.Time{}
	_, err := r.flows.ReplaceOne(ctx, bson.M{"_id": f.Ref}, f, options.Replace().SetUpsert(true))
	return err
}

// Claim leases the earliest due flow; errNoFlow when none is due. A worker
// that died mid-step leaves a lease that runs out, and the step is retried.
func (r *FlowRepo) Claim(ctx context.Context, now time.Time, lease time.Duration) (Flow, error) {
	var f Flow
	err := r.flows.FindOneAndUpdate(ctx,
		bson.M{
			"stage":       bson.M{"$in": bson.A{StageCheck, StageRework, StageBank, StagePoll}},
			"next_at":     bson.M{"$lte": now},
			"lease_until": bson.M{"$lte": now},
		},
		bson.M{"$set": bson.M{"lease_until": now.Add(lease)}},
		options.FindOneAndUpdate().SetSort(bson.D{{Key: "next_at", Value: 1}}).SetReturnDocument(options.After),
	).Decode(&f)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Flow{}, errNoFlow
	}
	return f, err
}

// Record appends an event to the request's history.
func (r *FlowRepo) Record(ctx context.Context, e Event) error {
	if e.ID.IsZero() {
		e.ID = bson.NewObjectID()
	}
	_, err := r.events.InsertOne(ctx, e)
	return err
}

// maxHistory caps one request's history page; a request goes round a few
// times at most, so this is a guard, not a page size.
const maxHistory = 500

// History returns a request's events, oldest first.
func (r *FlowRepo) History(ctx context.Context, ref string) ([]Event, error) {
	cur, err := r.events.Find(ctx, bson.M{"ref": ref},
		options.Find().SetSort(bson.D{{Key: "at", Value: 1}, {Key: "_id", Value: 1}}).SetLimit(maxHistory))
	if err != nil {
		return nil, err
	}
	out := []Event{}
	return out, cur.All(ctx, &out)
}
