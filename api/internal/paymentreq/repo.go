package paymentreq

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrNotFound means no request has this ref.
var ErrNotFound = errors.New("payment request not found")

// accessDocID is the single document holding the list 1C last sent.
const accessDocID = "onec"

// Repo persists mirrored requests and the access list 1C sends.
type Repo struct {
	requests *mongo.Collection
	access   *mongo.Collection
	log      *mongo.Collection
	scan     *mongo.Collection
	cards    *CardCipher
	// scanSince is where the reading of the requests' files starts
	// (StartFileScan); zero marks nothing.
	scanSince time.Time
}

// NewRepo binds the repo to its collections. A nil cipher means card numbers
// are not stored.
func NewRepo(db *mongo.Database, cards *CardCipher) *Repo {
	return &Repo{
		requests: db.Collection("payment_requests"),
		access:   db.Collection("payment_request_access"),
		log:      db.Collection("payment_request_access_log"),
		scan:     db.Collection("payment_request_scan"),
		cards:    cards,
	}
}

// Upsert stores the full state of one request and reports what changed. Every
// field is written, including empty ones: 1C sends the whole document, so an
// empty value means it was cleared there. A push older than the stored row
// (ДатаИзменения before its changed_at) is a late retry and changes nothing:
// Outcome.Stale. A push without ДатаИзменения, and the provisional row OpsCore
// wrote itself, are always replaced.
func (r *Repo) Upsert(ctx context.Context, q Request) (Outcome, error) {
	cardEnc, cardDropped, err := r.sealCard(q)
	if err != nil {
		return Outcome{}, err
	}

	filter := bson.M{"_id": q.Ref}
	if !q.ChangedAt.IsZero() {
		filter["$or"] = bson.A{
			bson.M{"changed_at": bson.M{"$lte": q.ChangedAt}},
			bson.M{"changed_at": bson.M{"$exists": false}},
			bson.M{"changed_at": nil},
			bson.M{"provisional": true},
		}
	}
	fields := bson.M{
		"number":         q.Number,
		"date":           q.Date,
		"status":         q.Status,
		"status_comment": q.StatusComment,
		"amount":         q.Amount,
		"currency":       q.Currency,
		"firm":           q.Firm,
		"applicant_ref":  q.ApplicantRef,
		"unit_ref":       q.UnitRef,
		"approver_ref":   q.ApproverRef,
		"recipient":      q.Recipient,
		"recipient_kind": q.RecipientKind,
		"recipient_ref":  q.RecipientRef,
		"recipient_code": q.RecipientCode,
		"operation_kind": q.OperationKind,
		"pay_method":     q.PayMethod,
		"purpose":        q.Purpose,
		"account":        q.Account,
		"payment_url":    q.PaymentURL,
		"bank_name":      q.BankName,
		"card_enc":       cardEnc,
		"cash_ref":       q.CashRef,
		"cash":           q.Cash,
		"cash_iban":      q.CashIBAN,
		"basis":          q.Basis,
		"ad_ids":         q.AdIDs,
		"paid":           q.Paid,
		"paid_at":        q.PaidAt,
		"paid_uah":       q.PaidUAH,
		"changed_at":     q.ChangedAt,
		"active":         true,
		"synced_at":      q.SyncedAt,
	}
	for k, v := range fields {
		// A pipeline reads a string starting with $ as a field path.
		fields[k] = bson.M{"$literal": v}
	}
	// The status change goes into the row's outbox in the same write as the
	// row itself, under the same rule as outcomeOf: a push can't be answered
	// with its change lost to a restart.
	entry := bson.M{
		"id": bson.NewObjectID(), "at": time.Now().UTC(), "from": "$status",
		"to": lit(q.Status), "comment": lit(q.StatusComment), "number": lit(q.Number),
		"applicant_ref": lit(q.ApplicantRef), "unit_ref": lit(q.UnitRef), "approver_ref": lit(q.ApproverRef),
	}
	isChange := bson.M{"$and": bson.A{
		bson.M{"$eq": bson.A{"$active", true}},
		bson.M{"$ne": bson.A{"$provisional", true}},
		bson.M{"$ne": bson.A{"$status", lit(q.Status)}},
	}}
	before := bson.M{"status_outbox": appendOutbox(isChange, entry)}
	if mark := r.filesDueMark(q, time.Now().UTC()); mark != nil {
		before["files_due"], before["files_tries"] = mark.due, mark.tries
	}
	var prev prevState
	err = r.requests.FindOneAndUpdate(ctx,
		filter,
		mongo.Pipeline{
			{{Key: "$set", Value: before}},
			{{Key: "$set", Value: fields}},
			{{Key: "$unset", Value: bson.A{"provisional", "deleted_at"}}},
		},
		options.FindOneAndUpdate().
			SetUpsert(true).
			SetReturnDocument(options.Before).
			SetProjection(bson.M{"status": 1, "active": 1, "provisional": 1}),
	).Decode(&prev)

	var out Outcome
	switch {
	case mongo.IsDuplicateKeyError(err):
		// The row exists and is newer: the filter missed it and the upsert's
		// insert collided with its _id.
		return Outcome{Stale: true}, nil
	case errors.Is(err, mongo.ErrNoDocuments):
		out = outcomeOf(nil, q)
	case err != nil:
		return Outcome{}, err
	default:
		out = outcomeOf(&prev, q)
	}
	out.CardDropped = cardDropped
	return out, nil
}

// InsertProvisional writes a request OpsCore built itself from a draft 1C has
// just accepted, only when the mirror has no row for that ref yet: a push
// that got there first is never overwritten, and the next push replaces this
// row whole (Upsert sets every field and drops the mark). Reports whether the
// row was written.
func (r *Repo) InsertProvisional(ctx context.Context, q Request) (bool, error) {
	q.Provisional, q.Active = true, true
	q.CardNumber, q.CardEnc = "", ""
	res, err := r.requests.UpdateOne(ctx,
		bson.M{"_id": q.Ref},
		bson.M{"$setOnInsert": q},
		options.UpdateOne().SetUpsert(true))
	if err != nil {
		return false, err
	}
	return res.UpsertedCount > 0, nil
}

// sealCard encrypts the incoming card number. With no key it reports the number
// as dropped: the mirror stays useful, and nothing is written in the clear.
func (r *Repo) sealCard(q Request) (enc string, dropped bool, err error) {
	if q.CardNumber == "" {
		return "", false, nil
	}
	if r.cards == nil {
		return "", true, nil
	}
	enc, err = r.cards.encrypt(q.CardNumber, q.Ref)
	return enc, false, err
}

// CardNumber returns the decrypted card number of one request, empty when it has
// none. Callers must have checked the viewer's access first.
func (r *Repo) CardNumber(ctx context.Context, ref string) (string, error) {
	var doc struct {
		CardEnc string `bson:"card_enc"`
	}
	err := r.requests.FindOne(ctx, bson.M{"_id": ref},
		options.FindOne().SetProjection(bson.M{"card_enc": 1})).Decode(&doc)
	if err != nil {
		return "", err
	}
	if doc.CardEnc == "" {
		return "", nil
	}
	if r.cards == nil {
		return "", ErrCardUnreadable
	}
	return r.cards.decrypt(doc.CardEnc, ref)
}

// visibleFilter is Viewer.CanView as a query. Reports false
// when the viewer can reach nothing, so the caller skips the query: an empty $or
// is an error in MongoDB, and a missing one would match everything.
func visibleFilter(v Viewer) (bson.M, bool) {
	if v.ViewAll {
		return bson.M{}, true
	}
	var or bson.A
	scope := make([]string, 0, len(v.Scope))
	for _, unit := range v.Scope {
		if unit != "" {
			scope = append(scope, unit)
		}
	}
	if len(scope) > 0 {
		or = append(or, bson.M{"unit_ref": bson.M{"$in": scope}})
	}
	if v.EmployeeRef != "" {
		or = append(or, bson.M{"approver_ref": v.EmployeeRef})
		if v.HasRight() {
			or = append(or, bson.M{"applicant_ref": v.EmployeeRef})
		}
	}
	if len(or) == 0 {
		return nil, false
	}
	return bson.M{"$or": or}, true
}

// ListFilter narrows the list within what the viewer may see. A zero field
// filters nothing.
type ListFilter struct {
	// From and To bound the request date; To is exclusive.
	From, To     time.Time
	ApplicantRef string
	// CashRef is the cash desk the request is paid from.
	CashRef string
	// Status is 1C's status, as it sends it.
	Status string
	// Recipient is a substring of the recipient, matched without case.
	Recipient string
	// Query is the list's search: a substring of the number or of the
	// recipient, or the amount (1 200,00 · 1200 · 1200.5).
	Query string
	// WithDeleted adds the requests 1C marked for deletion.
	WithDeleted bool
	// Refs, when not nil, keeps only these requests; empty matches none.
	Refs []string
}

func (f ListFilter) apply(m bson.M) {
	if !f.WithDeleted {
		m["active"] = true
	}
	date := bson.M{}
	if !f.From.IsZero() {
		date["$gte"] = f.From
	}
	if !f.To.IsZero() {
		date["$lt"] = f.To
	}
	if len(date) > 0 {
		m["date"] = date
	}
	if f.ApplicantRef != "" {
		m["applicant_ref"] = f.ApplicantRef
	}
	if f.CashRef != "" {
		m["cash_ref"] = f.CashRef
	}
	if f.Status != "" {
		m["status"] = f.Status
	}
	if f.Recipient != "" {
		m["recipient"] = bson.M{"$regex": regexp.QuoteMeta(f.Recipient), "$options": "i"}
	}
	if f.Refs != nil {
		m["_id"] = bson.M{"$in": f.Refs}
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		// $and, so the viewer's own $or is left as it is.
		m["$and"] = bson.A{bson.M{"$or": queryClauses(q)}}
	}
}

// queryClauses match the search against the number, the recipient and,
// when the text reads as a sum, the amount.
func queryClauses(q string) bson.A {
	sub := bson.M{"$regex": regexp.QuoteMeta(q), "$options": "i"}
	out := bson.A{bson.M{"number": sub}, bson.M{"recipient": sub}}
	if re := amountPattern(q); re != "" {
		out = append(out, bson.M{"amount": bson.M{"$regex": re}})
	}
	return out
}

// amountPattern matches the stored decimal text of the sum q names, whatever
// trailing zeros either side has: "1 200,00" finds "1200", "1200.0" and
// "1200.00". "" when q is no sum.
func amountPattern(q string) string {
	n := normalAmount(q)
	if !amountRe.MatchString(n) {
		return ""
	}
	whole, frac, _ := strings.Cut(n, ".")
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	frac = strings.TrimRight(frac, "0")
	if frac == "" {
		return `^0*` + whole + `(\.0*)?$`
	}
	return `^0*` + whole + `\.` + frac + `0*$`
}

// ListVisible returns one page of the requests the viewer may see that pass the
// filter, newest first, with the total across all pages.
func (r *Repo) ListVisible(ctx context.Context, v Viewer, f ListFilter, limit, offset int64) ([]Request, int64, error) {
	filter, ok := visibleFilter(v)
	if !ok {
		return []Request{}, 0, nil
	}
	f.apply(filter)
	total, err := r.requests.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	cur, err := r.requests.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "date", Value: -1}, {Key: "_id", Value: -1}}).
		SetSkip(offset).
		SetLimit(limit).
		SetProjection(bson.M{"account": 0, "bank_name": 0, "card_enc": 0}))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]Request, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// VisibleApplicants returns the applicants of the live requests the viewer may
// see, for the list's filter.
func (r *Repo) VisibleApplicants(ctx context.Context, v Viewer) ([]string, error) {
	filter, ok := visibleFilter(v)
	if !ok {
		return []string{}, nil
	}
	ListFilter{}.apply(filter)
	out := []string{}
	if err := r.requests.Distinct(ctx, "applicant_ref", filter).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// VisibleStatuses returns the statuses of the live requests the viewer may
// see, for the list's filter.
func (r *Repo) VisibleStatuses(ctx context.Context, v Viewer) ([]string, error) {
	filter, ok := visibleFilter(v)
	if !ok {
		return []string{}, nil
	}
	ListFilter{}.apply(filter)
	out := []string{}
	if err := r.requests.Distinct(ctx, "status", filter).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// CashDesk is one choice of the list's cash desk filter.
type CashDesk struct {
	Ref  string `bson:"_id"  json:"ref"`
	Name string `bson:"name" json:"name,omitempty"`
}

// VisibleCashDesks returns the cash desks of the live requests the viewer may
// see, for the list's filter. A renamed desk goes by its newest request.
func (r *Repo) VisibleCashDesks(ctx context.Context, v Viewer) ([]CashDesk, error) {
	filter, ok := visibleFilter(v)
	if !ok {
		return []CashDesk{}, nil
	}
	ListFilter{}.apply(filter)
	filter["cash_ref"] = bson.M{"$gt": ""}
	cur, err := r.requests.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$sort", Value: bson.D{{Key: "date", Value: 1}, {Key: "_id", Value: 1}}}},
		{{Key: "$group", Value: bson.M{"_id": "$cash_ref", "name": bson.M{"$last": "$cash"}}}},
	})
	if err != nil {
		return nil, err
	}
	out := []CashDesk{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns one request with its payment details, a deleted one included:
// the deletion mark does not take it from the people who could read it.
// Callers must check the viewer's access before using it.
func (r *Repo) Get(ctx context.Context, ref string) (Request, error) {
	var q Request
	err := r.requests.FindOne(ctx, bson.M{"_id": ref}).Decode(&q)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Request{}, ErrNotFound
	}
	return q, err
}

// ToRecipient returns live requests to this recipient, matched whole and
// without case, dated from since on, newest first. Payment details are left
// out. Nothing is narrowed by viewer: the caller decides what to reveal.
func (r *Repo) ToRecipient(ctx context.Context, recipient string, since time.Time, limit int64) ([]Request, error) {
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return []Request{}, nil
	}
	cur, err := r.requests.Find(ctx, bson.M{
		"active":    true,
		"recipient": bson.M{"$regex": "^" + regexp.QuoteMeta(recipient) + "$", "$options": "i"},
		"date":      bson.M{"$gte": since},
	}, options.Find().
		SetSort(bson.D{{Key: "date", Value: -1}, {Key: "_id", Value: -1}}).
		SetLimit(limit).
		SetProjection(bson.M{"account": 0, "bank_name": 0, "card_enc": 0}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]Request, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ByBasisDate returns requests whose basis document is dated that day, live
// or deleted, newest first. Payment details are left out. Nothing is narrowed
// by viewer: the caller decides what to reveal.
func (r *Repo) ByBasisDate(ctx context.Context, day time.Time, limit int64) ([]Request, error) {
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	cur, err := r.requests.Find(ctx, bson.M{
		"basis.date": bson.M{"$gte": from, "$lt": from.AddDate(0, 0, 1)},
	}, options.Find().
		SetSort(bson.D{{Key: "date", Value: -1}, {Key: "_id", Value: -1}}).
		SetLimit(limit).
		SetProjection(bson.M{"account": 0, "bank_name": 0, "card_enc": 0}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]Request, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// IsNamedApprover reports whether a live request names this employee as approver.
func (r *Repo) IsNamedApprover(ctx context.Context, employeeRef string) (bool, error) {
	if employeeRef == "" {
		return false, nil
	}
	n, err := r.requests.CountDocuments(ctx,
		bson.M{"active": true, "approver_ref": employeeRef},
		options.Count().SetLimit(1))
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// Retire marks a request deleted after 1C marked it for deletion. It stays
// readable; the list shows it only on request. Reports false when the ref is
// unknown, and the change to tell the author about when a live request was
// marked just now. A repeat keeps the first mark's date. A later Upsert brings
// it back.
func (r *Repo) Retire(ctx context.Context, ref string, now time.Time) (bool, *StatusChange, error) {
	var prev struct {
		Number       string `bson:"number"`
		ApplicantRef string `bson:"applicant_ref"`
		UnitRef      string `bson:"unit_ref"`
		ApproverRef  string `bson:"approver_ref"`
		Active       bool   `bson:"active"`
	}
	err := r.requests.FindOneAndUpdate(ctx,
		bson.M{"_id": ref},
		mongo.Pipeline{{{Key: "$set", Value: bson.M{
			"status_outbox": appendOutbox(bson.M{"$eq": bson.A{"$active", true}}, bson.M{
				"id": bson.NewObjectID(), "at": now, "deleted": true, "number": "$number",
				"applicant_ref": "$applicant_ref", "unit_ref": "$unit_ref", "approver_ref": "$approver_ref",
			}),
			// A row retired before deleted_at existed has its mark's time in synced_at.
			"deleted_at": bson.M{"$cond": bson.A{
				bson.M{"$eq": bson.A{"$active", true}},
				now,
				bson.M{"$ifNull": bson.A{"$deleted_at", "$synced_at"}},
			}},
			"active":    false,
			"synced_at": now,
		}}}},
		options.FindOneAndUpdate().
			SetReturnDocument(options.Before).
			SetProjection(bson.M{"number": 1, "applicant_ref": 1, "unit_ref": 1, "approver_ref": 1, "active": 1}),
	).Decode(&prev)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	if !prev.Active {
		return true, nil, nil
	}
	return true, &StatusChange{
		Ref:          ref,
		Number:       prev.Number,
		ApplicantRef: prev.ApplicantRef,
		UnitRef:      prev.UnitRef,
		ApproverRef:  prev.ApproverRef,
		Deleted:      true,
	}, nil
}

// SyncRow is the read-back shape: enough for 1C to reconcile, and deliberately
// free of amounts, people and payment details.
type SyncRow struct {
	Ref    string `bson:"_id"    json:"Ref_Key"`
	Status string `bson:"status" json:"СтатусЗаявки"`
	Active bool   `bson:"active" json:"active"`
}

// ListForSync returns every mirrored request in the read-back shape.
func (r *Repo) ListForSync(ctx context.Context) ([]SyncRow, error) {
	// A provisional row is left out: 1C must not take it for one it pushed.
	cur, err := r.requests.Find(ctx, bson.M{"provisional": bson.M{"$ne": true}},
		options.Find().SetProjection(bson.M{"status": 1, "active": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]SyncRow, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// HasOneCAccess reports whether 1C's last list names this employee.
func (r *Repo) HasOneCAccess(ctx context.Context, employeeRef string) (bool, error) {
	if employeeRef == "" {
		return false, nil
	}
	n, err := r.access.CountDocuments(ctx, bson.M{"_id": accessDocID, "employees": employeeRef})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// OneCAccessRefs is 1C's last list of employees holding the role, for reading
// everyone's access at once (the admin console's matrix).
func (r *Repo) OneCAccessRefs(ctx context.Context) ([]string, error) {
	var doc struct {
		Employees []string `bson:"employees"`
	}
	err := r.access.FindOne(ctx, bson.M{"_id": accessDocID}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return doc.Employees, err
}

// NamedApproverRefs lists every employee 1C named as approver on a live
// request — IsNamedApprover for everyone at once.
func (r *Repo) NamedApproverRefs(ctx context.Context) ([]string, error) {
	var refs []string
	err := r.requests.Distinct(ctx, "approver_ref", bson.M{"active": true, "approver_ref": bson.M{"$ne": ""}}).Decode(&refs)
	return refs, err
}

// RemoveOneCAccess takes one employee off the list until 1C sends them again.
func (r *Repo) RemoveOneCAccess(ctx context.Context, employeeRef string, now time.Time) error {
	if employeeRef == "" {
		return nil
	}
	_, err := r.access.UpdateOne(ctx,
		bson.M{"_id": accessDocID, "employees": employeeRef},
		bson.M{"$pull": bson.M{"employees": employeeRef}, "$set": bson.M{"updated_at": now}},
	)
	return err
}

// RecordAccessChange appends to the journal of who changed whose access. Rows are
// only ever added: the fields on the user keep just the latest change.
func (r *Repo) RecordAccessChange(ctx context.Context, c AccessChange) error {
	_, err := r.log.InsertOne(ctx, c)
	return err
}

// AccessChanges returns a person's latest journal rows, newest first.
func (r *Repo) AccessChanges(ctx context.Context, userID string, limit int64) ([]AccessChange, error) {
	cur, err := r.log.Find(ctx, bson.M{"user_id": userID},
		options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []AccessChange{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetOneCAccess replaces the list of employees whose access comes from 1C.
// Refs are kept as sent, so an employee who has not arrived yet gets access as
// soon as they do.
func (r *Repo) SetOneCAccess(ctx context.Context, employeeRefs []string, now time.Time) error {
	_, err := r.access.ReplaceOne(ctx,
		bson.M{"_id": accessDocID},
		bson.M{"employees": employeeRefs, "updated_at": now},
		options.Replace().SetUpsert(true),
	)
	return err
}
