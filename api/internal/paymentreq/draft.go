package paymentreq

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// A draft is a payment request an employee prepares in OpsCore. It lives only
// here until it is sent: sending writes and posts the request in 1C (status
// Подготовка, "sent for approval" there), after which 1C owns it and the
// mirror shows it like any other request. The draft keeps the 1C ref and
// number as the link.
//
// Statuses:
//
//	draft   — editable by its author; also where a draft returns when 1C
//	          refused it, with the reasons in Errors
//	queued  — the author pressed Send; waiting for the sender (first try or a
//	          retry after 1C was unreachable). Not editable
//	sending — claimed by the sender, lease until LeaseUntil
//	sent    — 1C created the request; read-only for good
const (
	DraftEditing = "draft"
	DraftQueued  = "queued"
	DraftSending = "sending"
	DraftSent    = "sent"
	// DraftDispute waits on finance's decision (dispute.go); the author
	// gets it back once finance has decided.
	DraftDispute = "dispute"
)

// Operations the form offers (owner's decision: supplier payment and expense).
const (
	OperationSupplier = "supplier"
	OperationExpense  = "expense"
)

// Analytics types and pay methods, as 1C's service names them.
const (
	AnalyticsCounterparty = "counterparty"
	AnalyticsCostArticle  = "cost_article"

	PayAccount = "account"
	PayCard    = "card"
	PayCash    = "cash"
	PayLink    = "link"
)

// ErrDraftNotFound means no draft has this id (or the caller may not see it).
var ErrDraftNotFound = errors.New("payment request draft not found")

// ErrDraftLocked means the draft is no longer editable: queued, sending or sent.
var ErrDraftLocked = errors.New("payment request draft is not editable")

// Pick is a value chosen from a 1C list: its ref and the name shown when it was
// picked, so a draft reads without asking 1C again.
type Pick struct {
	Ref  string `bson:"ref"            json:"ref"`
	Name string `bson:"name,omitempty" json:"name,omitempty"`
	// Code is the counterparty's ЄДРПОУ or РНОКПП as 1C listed it, kept so
	// the duplicate check names the payee by code without asking 1C again.
	Code string `bson:"code,omitempty" json:"code,omitempty"`
}

func (p *Pick) ref() string {
	if p == nil {
		return ""
	}
	return p.Ref
}

// NewSupplier is a counterparty not in 1C yet, as the author typed it. 1C
// creates it, and its account, in the same transaction as the request when
// the draft is sent; an abandoned draft leaves nothing in 1C. Which fields a
// type needs is 1C's rule (choices/supplier_fields), checked there on write.
type NewSupplier struct {
	Type     *Pick  `bson:"type,omitempty"      json:"type,omitempty"`
	Kind     *Pick  `bson:"kind,omitempty"      json:"kind,omitempty"`
	Name     string `bson:"name,omitempty"      json:"name,omitempty"`
	FullName string `bson:"full_name,omitempty" json:"fullName,omitempty"`
	Code     string `bson:"code,omitempty"      json:"code,omitempty"`
	INN      string `bson:"inn,omitempty"       json:"inn,omitempty"`
	Phone    string `bson:"phone,omitempty"     json:"phone,omitempty"`
	IBAN     string `bson:"iban,omitempty"      json:"iban,omitempty"`
}

func (n *NewSupplier) normalize() {
	n.Name = strings.TrimSpace(n.Name)
	n.FullName = strings.TrimSpace(n.FullName)
	n.Code = strings.Join(strings.Fields(n.Code), "")
	n.INN = strings.Join(strings.Fields(n.INN), "")
	n.Phone = strings.TrimSpace(n.Phone)
	n.IBAN = normalIBAN(n.IBAN)
	if n.Type != nil && n.Type.Ref == "" {
		n.Type = nil
	}
	if n.Kind != nil && n.Kind.Ref == "" {
		n.Kind = nil
	}
}

func normalIBAN(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

// DraftFields is what the author fills in — the request body of create/patch.
type DraftFields struct {
	Cash          *Pick  `bson:"cash,omitempty"           json:"cash,omitempty"`
	Firm          *Pick  `bson:"firm,omitempty"           json:"firm,omitempty"`
	Operation     string `bson:"operation,omitempty"      json:"operation,omitempty"`
	AnalyticsType string `bson:"analytics_type,omitempty" json:"analyticsType,omitempty"`
	Analytics     *Pick  `bson:"analytics,omitempty"      json:"analytics,omitempty"`
	Warehouse     *Pick  `bson:"warehouse,omitempty"      json:"warehouse,omitempty"`
	PayMethod     string `bson:"pay_method,omitempty"     json:"payMethod,omitempty"`
	Account       *Pick  `bson:"account,omitempty"        json:"account,omitempty"`
	Card          *Pick  `bson:"card,omitempty"           json:"card,omitempty"`
	// PaymentURL is the page the money is paid on (an invoice's or a
	// service's cabinet), only with PayLink.
	PaymentURL string `bson:"payment_url,omitempty" json:"paymentUrl,omitempty"`
	Purpose    string `bson:"purpose,omitempty"        json:"purpose,omitempty"`
	// Amount is a decimal string ("1234.50"), never a float: money is 1C's.
	Amount  string `bson:"amount,omitempty"  json:"amount,omitempty"`
	Comment string `bson:"comment,omitempty" json:"comment,omitempty"`

	// NewSupplier replaces Analytics when the recipient is not in 1C yet.
	NewSupplier *NewSupplier `bson:"new_supplier,omitempty" json:"newSupplier,omitempty"`
	// NewAccount is an IBAN the author typed for a counterparty from 1C that
	// has no such account there yet; it replaces Account.
	NewAccount string `bson:"new_account,omitempty" json:"newAccount,omitempty"`

	// Document is the supplier's document this request pays; what the
	// duplicate check compares.
	Document *DocumentRef `bson:"document,omitempty" json:"document,omitempty"`

	// FromDocument marks a draft whose document was parsed: from then on it
	// is sent only with the critical values confirmed (unconfirmed). The
	// parse sets it on the server (MarkFromDocument); a save never clears it.
	FromDocument bool       `bson:"from_document,omitempty" json:"fromDocument,omitempty"`
	Confirmed    *Confirmed `bson:"confirmed,omitempty"     json:"confirmed,omitempty"`
	// ParseNote is what the form made of the parsed payee in 1C (linked, a
	// new supplier, …), kept so a reopened draft says it again. The form's
	// word, not checked here; cleared with Parse.
	ParseNote string `bson:"parse_note,omitempty" json:"parseNote,omitempty"`
}

// Draft is one prepared request.
type Draft struct {
	ID          string `bson:"_id"          json:"id"`
	AuthorID    string `bson:"author_id"    json:"-"`
	AuthorEmail string `bson:"author_email" json:"-"`
	// EmployeeRef is the author's 1C employee — the applicant 1C fills the
	// request for. Taken from the profile when the draft is made.
	EmployeeRef string `bson:"employee_ref" json:"-"`
	// UnitRef is the org unit of the author's post when they pressed Send:
	// what the provisional mirror row is filed under, so the chiefs above
	// see it as they will see 1C's own row.
	UnitRef string `bson:"unit_ref,omitempty" json:"-"`

	DraftFields `bson:",inline"`
	// DocKey is DocumentKey() as of the last save, kept for the duplicate lookup.
	DocKey *DocKey `bson:"doc_key,omitempty" json:"-"`
	// Parse is the last reading of the draft's document, written by the parse
	// and dropped when a file is taken off the draft: a reopened draft shows
	// what was read, and never a reading of a file it no longer has.
	Parse *ParseResult `bson:"parse,omitempty" json:"parse,omitempty"`

	Status string       `bson:"status"           json:"status"`
	Errors []FieldError `bson:"errors,omitempty" json:"errors,omitempty"`
	// LastError is why the last attempt did not reach 1C (shown while queued).
	LastError     string     `bson:"last_error,omitempty"      json:"lastError,omitempty"`
	Attempts      int        `bson:"attempts,omitempty"        json:"attempts,omitempty"`
	QueuedAt      *time.Time `bson:"queued_at,omitempty"       json:"queuedAt,omitempty"`
	NextAttemptAt *time.Time `bson:"next_attempt_at,omitempty" json:"nextAttemptAt,omitempty"`
	LeaseUntil    *time.Time `bson:"lease_until,omitempty"     json:"-"`

	// SentHashes fingerprint the bodies of the attempts 1C may have taken
	// without OpsCore hearing back (a timeout, a lost answer). 1C keys the
	// request by the draft id alone, so a send after an edit can be answered
	// with the request an earlier body made; these tell that apart from a
	// plain retry. Cleared when 1C answers that it made nothing.
	SentHashes []string `bson:"sent_hashes,omitempty" json:"-"`
	// EditsUnconfirmed: 1C answered with a request it already had, made
	// from a body other than the draft's last, so the author's later edits
	// may not be in it (Tb3835f8c).
	EditsUnconfirmed bool `bson:"edits_unconfirmed,omitempty" json:"editsUnconfirmed,omitempty"`

	OneCRef    string     `bson:"onec_ref,omitempty"    json:"onecRef,omitempty"`
	OneCNumber string     `bson:"onec_number,omitempty" json:"onecNumber,omitempty"`
	SentAt     *time.Time `bson:"sent_at,omitempty"     json:"sentAt,omitempty"`
	// Dispute is the draft's appeal to finance, open or decided.
	Dispute *Dispute `bson:"dispute,omitempty" json:"dispute,omitempty"`
	// Fill is what 1C did with the counterparty's card on Send.
	Fill *FillResult `bson:"fill,omitempty" json:"fill,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// Editable reports whether the author may still change the draft.
func (d Draft) Editable() bool { return d.Status == DraftEditing }

var amountRe = regexp.MustCompile(`^\d{1,10}(\.\d{1,2})?$`)

// MaxPurposeLen mirrors 1C's РеквизитыОплатыНазначениеПлатежа (Строка 200).
const MaxPurposeLen = 200

// Normalize trims text fields and drops what does not belong to the chosen
// operation and pay method, so a stale pick cannot ride along to 1C.
func (f *DraftFields) Normalize() {
	f.Purpose = strings.TrimSpace(f.Purpose)
	f.Comment = strings.TrimSpace(f.Comment)
	if f.Document != nil {
		f.Document.normalize()
		if f.Document.empty() {
			f.Document = nil
		}
	}
	if f.Analytics != nil {
		f.Analytics.Code = strings.Join(strings.Fields(f.Analytics.Code), "")
	}
	if f.Confirmed != nil {
		f.Confirmed.normalize()
	}
	f.Amount = strings.ReplaceAll(strings.TrimSpace(f.Amount), ",", ".")
	if f.Cash != nil && f.Cash.Ref == "" {
		f.Cash = nil
	}
	if f.Cash != nil {
		// The cash desk decides the firm in 1C (Касса.Владелец).
		f.Firm = nil
	}
	switch f.Operation {
	case OperationSupplier:
		f.AnalyticsType = AnalyticsCounterparty
		f.Warehouse = nil
	case OperationExpense:
		f.AnalyticsType = AnalyticsCostArticle
	}
	if f.Operation != OperationSupplier {
		f.NewSupplier = nil
	}
	if f.NewSupplier != nil {
		f.NewSupplier.normalize()
		f.Analytics = nil
		f.NewAccount = ""
		if f.PayMethod != PayAccount {
			f.NewSupplier.IBAN = ""
		}
	}
	f.NewAccount = normalIBAN(f.NewAccount)
	if f.PayMethod != PayAccount || f.AnalyticsType != AnalyticsCounterparty {
		f.NewAccount = ""
	}
	if f.NewAccount != "" || f.NewSupplier != nil {
		f.Account = nil
	}
	if f.PayMethod != PayAccount {
		f.Account = nil
	}
	if f.PayMethod != PayCard {
		f.Card = nil
	}
	f.PaymentURL = strings.TrimSpace(f.PaymentURL)
	if f.PayMethod != PayLink {
		f.PaymentURL = ""
	}
}

// Check returns what the form must have before Send. 1C checks again, with
// its own rules (pay methods allowed for the recipient, the counterparty card,
// the applicant's rights); this only spares a round-trip for empty fields.
func (f DraftFields) Check() []FieldError {
	var errs []FieldError
	add := func(field, msg string) { errs = append(errs, FieldError{Field: field, Message: msg}) }
	if f.Cash.ref() == "" && f.Firm.ref() == "" {
		add("firm", "required")
	}
	if f.Operation != OperationSupplier && f.Operation != OperationExpense {
		add("operation", "required")
	}
	if s := f.NewSupplier; s != nil {
		if s.Type.ref() == "" {
			add("supplier.type", "required")
		}
		if s.Kind.ref() == "" {
			add("supplier.kind", "required")
		}
		if s.Name == "" {
			add("supplier.name", "required")
		}
		// Only what the author typed is checked here; 1C checks the rest.
		if CheckTaxCode(s.Code) == CheckFailed {
			add("supplier.code", "checksum")
		}
	} else if f.Analytics.ref() == "" {
		add("analytics", "required")
	}
	switch f.PayMethod {
	case PayAccount:
		switch {
		case f.NewSupplier != nil:
			if f.NewSupplier.IBAN == "" {
				add("supplier.iban", "required")
			} else if CheckIBAN(f.NewSupplier.IBAN) == CheckFailed {
				add("supplier.iban", "checksum")
			}
		case f.NewAccount != "":
			if CheckIBAN(f.NewAccount) == CheckFailed {
				add("account", "checksum")
			}
		case f.Account.ref() == "":
			add("account", "required")
		}
	case PayCard:
		if f.NewSupplier != nil {
			add("payMethod", "new_supplier_card")
		} else if f.Card.ref() == "" {
			add("card", "required")
		}
	case PayCash:
	case PayLink:
		if f.PaymentURL == "" {
			add("paymentUrl", "required")
		} else if !validPaymentURL(f.PaymentURL) {
			add("paymentUrl", "bad_url")
		}
	default:
		if f.Operation == OperationSupplier {
			add("payMethod", "required")
		}
	}
	if !amountRe.MatchString(f.Amount) || strings.Trim(f.Amount, "0.") == "" {
		add("amount", "invalid")
	}
	if len([]rune(f.Purpose)) > MaxPurposeLen {
		add("purpose", "too_long")
	}
	return append(errs, f.unconfirmed()...)
}

// validPaymentURL is what 1C's HTTP.CheckURL takes at posting: an http or
// https address with a host and no spaces.
func validPaymentURL(s string) bool {
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// DraftRepo stores drafts in payment_request_drafts.
type DraftRepo struct {
	coll *mongo.Collection
}

// NewDraftRepo binds the repo.
func NewDraftRepo(db *mongo.Database) *DraftRepo {
	return &DraftRepo{coll: db.Collection("payment_request_drafts")}
}

// EnsureIndexes creates the author and sender indexes.
func (r *DraftRepo) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "author_id", Value: 1}, {Key: "updated_at", Value: -1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "status", Value: 1}, {Key: "next_attempt_at", Value: 1}}},
		{Keys: bson.D{{Key: "doc_key.number", Value: 1}, {Key: "doc_key.date", Value: 1}}},
	})
	return err
}

// Insert stores a new draft.
func (r *DraftRepo) Insert(ctx context.Context, d Draft) error {
	_, err := r.coll.InsertOne(ctx, d)
	return err
}

// Get returns one draft.
func (r *DraftRepo) Get(ctx context.Context, id string) (Draft, error) {
	var d Draft
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Draft{}, ErrDraftNotFound
	}
	return d, err
}

type draftCursor struct {
	at time.Time
	id string
}

// ListByAuthor pages through the author's drafts, newest first.
func (r *DraftRepo) ListByAuthor(ctx context.Context, authorID string, openOnly bool, after draftCursor, limit int64) ([]Draft, error) {
	filter := bson.M{"author_id": authorID}
	if openOnly {
		filter["status"] = bson.M{"$ne": DraftSent}
	}
	if after.id != "" {
		filter["$or"] = bson.A{
			bson.M{"updated_at": bson.M{"$lt": after.at}},
			bson.M{"updated_at": after.at, "_id": bson.M{"$lt": after.id}},
		}
	}
	cur, err := r.coll.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "_id", Value: -1}}).
		SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Draft{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveFields replaces the fields of an editable draft and clears the errors of
// the last attempt.
func (r *DraftRepo) SaveFields(ctx context.Context, id string, f DraftFields) (Draft, error) {
	return r.updateWhere(ctx, bson.M{"_id": id, "status": DraftEditing}, bson.M{
		"$set": bson.M{
			"cash": f.Cash, "firm": f.Firm, "operation": f.Operation,
			"analytics_type": f.AnalyticsType, "analytics": f.Analytics, "warehouse": f.Warehouse,
			"pay_method": f.PayMethod, "account": f.Account, "card": f.Card, "payment_url": f.PaymentURL,
			"purpose": f.Purpose, "amount": f.Amount, "comment": f.Comment,
			"new_supplier": f.NewSupplier, "new_account": f.NewAccount,
			"document": f.Document, "doc_key": docKeyOf(f), "confirmed": f.Confirmed,
			"parse_note": f.ParseNote,
			"updated_at": time.Now().UTC(),
		},
		// true outranks false: once filled from a document, always so.
		"$max":   bson.M{"from_document": f.FromDocument},
		"$unset": bson.M{"errors": ""},
	})
}

// docKeyOf is the key stored with a draft; nil when it names no document.
func docKeyOf(f DraftFields) *DocKey {
	if k, ok := f.DocumentKey(); ok {
		return &k
	}
	return nil
}

// ByDocument returns drafts of any author that carry a document with this
// number key and date, newest first. Nothing is narrowed by author: the
// caller decides what to reveal.
func (r *DraftRepo) ByDocument(ctx context.Context, number, date string, limit int64) ([]Draft, error) {
	cur, err := r.coll.Find(ctx, bson.M{"doc_key.number": number, "doc_key.date": date},
		options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Draft{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveParse keeps a parse's reading on an editable draft. A reading that found
// anything also marks the draft filled from a document: from then on it is
// sent only with the critical values confirmed. Set here, by the server, so a
// client cannot skip the confirmation by leaving the flag out.
func (r *DraftRepo) SaveParse(ctx context.Context, id string, res ParseResult) error {
	set := bson.M{"parse": res}
	if len(res.Methods) > 0 {
		set["from_document"] = true
	}
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "status": DraftEditing}, bson.M{"$set": set})
	return err
}

// ClearParse drops the reading of an editable draft's document and the
// form's note on it. from_document stays: once filled from a document,
// always so.
func (r *DraftRepo) ClearParse(ctx context.Context, id string) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "status": DraftEditing},
		bson.M{"$unset": bson.M{"parse": "", "parse_note": ""}})
	return err
}

// Delete removes an editable draft.
func (r *DraftRepo) Delete(ctx context.Context, id string) error {
	// A draft waiting on finance is still nobody's request: its author may
	// drop it. The appeal stays in 1C for finance to close.
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id, "status": bson.M{"$in": bson.A{DraftEditing, DraftDispute}}})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrDraftLocked
	}
	return nil
}

// Queue moves an editable draft to the sender: due now.
func (r *DraftRepo) Queue(ctx context.Context, id, unitRef string) (Draft, error) {
	now := time.Now().UTC()
	return r.updateWhere(ctx, bson.M{"_id": id, "status": DraftEditing}, bson.M{
		"$set": bson.M{"status": DraftQueued, "next_attempt_at": now, "queued_at": now, "attempts": 0,
			"unit_ref": unitRef, "updated_at": now},
		"$unset": bson.M{"errors": "", "last_error": ""},
	})
}

// Unqueue returns a queued draft to its author (they cancelled sending). A
// draft being sent right now is not taken back: ErrDraftLocked.
func (r *DraftRepo) Unqueue(ctx context.Context, id string) (Draft, error) {
	return r.updateWhere(ctx, bson.M{"_id": id, "status": DraftQueued}, bson.M{
		"$set":   bson.M{"status": DraftEditing, "updated_at": time.Now().UTC()},
		"$unset": bson.M{"next_attempt_at": "", "queued_at": "", "lease_until": ""},
	})
}

// Claim takes one draft for sending: the given one if it is due, or (id "")
// the oldest due draft, including one whose sender died mid-send. The lease
// keeps two senders off the same draft, so 1C never sees parallel PUTs with
// one key.
func (r *DraftRepo) Claim(ctx context.Context, id string, lease time.Duration) (Draft, error) {
	now := time.Now().UTC()
	filter := bson.M{"$or": bson.A{
		bson.M{"status": DraftQueued, "next_attempt_at": bson.M{"$lte": now}},
		bson.M{"status": DraftSending, "lease_until": bson.M{"$lt": now}},
	}}
	if id != "" {
		filter["_id"] = id
	}
	until := now.Add(lease)
	var d Draft
	err := r.coll.FindOneAndUpdate(ctx, filter,
		bson.M{"$set": bson.M{"status": DraftSending, "lease_until": until}, "$inc": bson.M{"attempts": 1}},
		options.FindOneAndUpdate().
			SetSort(bson.D{{Key: "next_attempt_at", Value: 1}}).
			SetReturnDocument(options.After)).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Draft{}, ErrDraftNotFound
	}
	return d, err
}

// claimed matches the draft only while this attempt still holds it: the
// attempt count is the claim's token, so a sender whose lease expired and
// was re-claimed cannot overwrite the newer attempt's outcome.
func claimed(id string, attempt int) bson.M {
	return bson.M{"_id": id, "status": DraftSending, "attempts": attempt}
}

// NoteAttempt records the body this attempt is about to send, before it goes:
// if the process dies mid-call, 1C may hold a request made from it.
func (r *DraftRepo) NoteAttempt(ctx context.Context, id string, attempt int, hash string) error {
	_, err := r.updateWhere(ctx, claimed(id, attempt), bson.M{"$addToSet": bson.M{"sent_hashes": hash}})
	return err
}

// MarkSent records the request 1C made; editsUnconfirmed when it was one 1C
// already had from an earlier body.
func (r *DraftRepo) MarkSent(ctx context.Context, id string, attempt int, q OneCRequest, editsUnconfirmed bool) (Draft, error) {
	now := time.Now().UTC()
	set := bson.M{"status": DraftSent, "onec_ref": q.Ref, "onec_number": q.Number,
		"sent_at": now, "updated_at": now}
	if editsUnconfirmed {
		set["edits_unconfirmed"] = true
	}
	if f := q.fillResult(); f != nil {
		set["fill"] = f
	}
	return r.updateWhere(ctx, claimed(id, attempt), bson.M{
		"$set":   set,
		"$unset": bson.M{"lease_until": "", "next_attempt_at": "", "queued_at": "", "last_error": "", "errors": ""},
	})
}

// MarkDisputed parks a draft 1C refused because finance has an open appeal on
// it (DISPUTE_OPEN): it waits for the decision, not in the retry queue.
func (r *DraftRepo) MarkDisputed(ctx context.Context, id string, attempt int, d Dispute) (Draft, error) {
	return r.updateWhere(ctx, claimed(id, attempt), bson.M{
		"$set":   bson.M{"status": DraftDispute, "dispute": d, "updated_at": time.Now().UTC()},
		"$unset": bson.M{"lease_until": "", "next_attempt_at": "", "queued_at": "", "last_error": "", "errors": ""},
	})
}

// OpenDispute parks an editable draft on finance's open appeal.
func (r *DraftRepo) OpenDispute(ctx context.Context, id string, d Dispute) (Draft, error) {
	return r.updateWhere(ctx, bson.M{"_id": id, "status": DraftEditing}, bson.M{
		"$set":   bson.M{"status": DraftDispute, "dispute": d, "updated_at": time.Now().UTC()},
		"$unset": bson.M{"errors": "", "last_error": ""},
	})
}

// NoteDispute records an appeal finance has already decided on an editable
// draft, which stays the author's.
func (r *DraftRepo) NoteDispute(ctx context.Context, id string, d Dispute) (Draft, error) {
	return r.updateWhere(ctx, bson.M{"_id": id, "status": DraftEditing}, bson.M{
		"$set": bson.M{"dispute": d, "updated_at": time.Now().UTC()},
	})
}

// ResolveDispute gives a draft waiting on finance back to its author with
// finance's decision.
func (r *DraftRepo) ResolveDispute(ctx context.Context, id, comment string, at time.Time) (Draft, error) {
	return r.updateWhere(ctx, bson.M{"_id": id, "status": DraftDispute}, bson.M{
		"$set": bson.M{"status": DraftEditing, "dispute.status": DisputeResolved, "dispute.comment": comment,
			"dispute.resolved_at": at.UTC(), "updated_at": time.Now().UTC()},
	})
}

// ListDisputed returns the drafts waiting on finance, oldest first.
func (r *DraftRepo) ListDisputed(ctx context.Context) ([]Draft, error) {
	cur, err := r.coll.Find(ctx, bson.M{"status": DraftDispute}, options.Find().SetSort(bson.D{{Key: "updated_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Draft{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// MarkRefused returns the draft to its author with the reasons. answered
// means 1C's service itself refused, which it does only when it holds no
// request under the draft's key: the bodies sent before no longer matter.
func (r *DraftRepo) MarkRefused(ctx context.Context, id string, attempt int, errs []FieldError, answered bool) (Draft, error) {
	unset := bson.M{"lease_until": "", "next_attempt_at": "", "queued_at": "", "last_error": ""}
	if answered {
		unset["sent_hashes"] = ""
	}
	return r.updateWhere(ctx, claimed(id, attempt), bson.M{
		"$set":   bson.M{"status": DraftEditing, "errors": errs, "updated_at": time.Now().UTC()},
		"$unset": unset,
	})
}

// MarkRetry puts the draft back in the queue for a later attempt.
func (r *DraftRepo) MarkRetry(ctx context.Context, id string, attempt int, reason string, at time.Time) (Draft, error) {
	return r.updateWhere(ctx, claimed(id, attempt), bson.M{
		"$set": bson.M{"status": DraftQueued, "last_error": reason, "next_attempt_at": at.UTC(),
			"updated_at": time.Now().UTC()},
		"$unset": bson.M{"lease_until": ""},
	})
}

func (r *DraftRepo) updateWhere(ctx context.Context, filter, update bson.M) (Draft, error) {
	var d Draft
	err := r.coll.FindOneAndUpdate(ctx, filter, update,
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		if _, gerr := r.Get(ctx, filter["_id"].(string)); errors.Is(gerr, ErrDraftNotFound) {
			return Draft{}, ErrDraftNotFound
		}
		return Draft{}, ErrDraftLocked
	}
	return d, err
}
