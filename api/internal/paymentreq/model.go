// Package paymentreq is OpsCore's mirror of 1C's ЗаявкаНаОплату document.
//
// 1C owns the document: rights, statuses, approval and payment all live there,
// so nothing in OpsCore changes a status. The mirror exists so that an author
// without 1C access can see where their request stands.
package paymentreq

import (
	"strings"
	"time"
)

// Request is one mirrored document. A push always carries its full current
// state, so an empty optional field means 1C cleared it.
//
// The payment details the person filling the request answers for (account and
// card) are excluded from default JSON: a screen that needs them has to build
// its own response behind an access check, so a new list endpoint or a log line
// cannot expose them by accident.
// Basis is the invoice or act a payment request stands on.
type Basis struct {
	// Kind is 1C's СчетНаОплату or ПриобретениеУслуг (the service act, P12).
	Kind     string     `bson:"kind"               json:"kind"`
	Ref      string     `bson:"ref,omitempty"      json:"ref,omitempty"`
	Number   string     `bson:"number,omitempty"   json:"number,omitempty"`
	Date     *time.Time `bson:"date,omitempty"     json:"date,omitempty"`
	Amount   string     `bson:"amount,omitempty"   json:"amount,omitempty"`
	Currency string     `bson:"currency,omitempty" json:"currency,omitempty"`
}

type Request struct {
	Ref    string    `bson:"_id"    json:"ref"`
	Number string    `bson:"number" json:"number"`
	Date   time.Time `bson:"date"   json:"date"`

	Status        string `bson:"status"         json:"status"`
	StatusComment string `bson:"status_comment" json:"statusComment,omitempty"`

	// Amount keeps 1C's decimal text exactly; money must not pass through a float.
	Amount   string `bson:"amount"   json:"amount,omitempty"`
	Currency string `bson:"currency" json:"currency,omitempty"`
	Firm     string `bson:"firm"     json:"firm,omitempty"`

	ApplicantRef string `bson:"applicant_ref" json:"applicantRef"`
	UnitRef      string `bson:"unit_ref"      json:"unitRef"`
	ApproverRef  string `bson:"approver_ref"  json:"approverRef,omitempty"`

	Recipient     string `bson:"recipient"      json:"recipient,omitempty"`
	RecipientKind string `bson:"recipient_kind" json:"recipientKind,omitempty"`
	// RecipientRef and RecipientCode are the counterparty and its ЄДРПОУ or
	// РНОКПП, when 1C sends them; the duplicate check names the payee by them.
	RecipientRef  string `bson:"recipient_ref,omitempty"  json:"-"`
	RecipientCode string `bson:"recipient_code,omitempty" json:"-"`
	OperationKind string `bson:"operation_kind" json:"operationKind,omitempty"`
	PayMethod     string `bson:"pay_method"     json:"payMethod,omitempty"`
	Purpose       string `bson:"purpose"        json:"purpose,omitempty"`

	Account string `bson:"account"   json:"-"`
	// PaymentURL is the page a link-paid request is paid on; the card
	// shows it, lists don't.
	PaymentURL string `bson:"payment_url,omitempty" json:"-"`
	BankName   string `bson:"bank_name" json:"-"`

	// Cash is the request's cash desk (Касса) — the company's account the
	// money leaves from — and CashIBAN that account's number. Empty until 1C
	// sends them.
	CashRef  string `bson:"cash_ref,omitempty"  json:"-"`
	Cash     string `bson:"cash,omitempty"      json:"cash,omitempty"`
	CashIBAN string `bson:"cash_iban,omitempty" json:"cashIban,omitempty"`

	// CardNumber is the plain number on its way in; it is never stored as is.
	// CardEnc is what the database holds, see CardCipher.
	CardNumber string `bson:"-"        json:"-"`
	CardEnc    string `bson:"card_enc" json:"-"`

	// Basis is the document the request stands on — an invoice or a service
	// act the influence manager raised in 1C (Z11, C10). Absent when 1C's
	// ДокументОснование is empty, which is the normal case outside marketing.
	Basis *Basis `bson:"basis,omitempty" json:"basis,omitempty"`
	// AdIDs are the OpsCore ads this payment covers, from the request's own
	// «ID реклами» table. An id that matches no ad is kept all the same and
	// surfaces in health: the money was paid either way.
	AdIDs []string `bson:"ad_ids,omitempty" json:"adIds,omitempty"`
	// Paid is 1C's own answer: a posted cash order entered from this request
	// (F1, P12). «Оплачено по контракту» is not among its statuses, so the
	// fact travels as its own field.
	Paid bool `bson:"paid,omitempty" json:"paid,omitempty"`
	// PaidAt is the date of the latest such order, PaidUAH their total — what
	// an ad's cost is taken from (Z16, F2).
	PaidAt  *time.Time `bson:"paid_at,omitempty"  json:"paidAt,omitempty"`
	PaidUAH string     `bson:"paid_uah,omitempty" json:"paidUah,omitempty"`

	// ChangedAt is when 1C last changed the document; zero when 1C did not say.
	ChangedAt time.Time `bson:"changed_at" json:"changedAt,omitempty"`

	// Active is false once 1C marked the document for deletion. Such a
	// request stays readable to the same people, under the list's own filter.
	Active   bool      `bson:"active"    json:"active"`
	SyncedAt time.Time `bson:"synced_at" json:"syncedAt"`
	// DeletedAt is when the deletion mark arrived; nil on a live request.
	DeletedAt *time.Time `bson:"deleted_at,omitempty" json:"deletedAt,omitempty"`

	// Provisional marks a row OpsCore wrote itself from a draft 1C has just
	// accepted, so the link to it works before 1C's next push. Any push of
	// the same ref replaces it whole; see Repo.InsertProvisional.
	Provisional bool `bson:"provisional,omitempty" json:"provisional,omitempty"`
}

// cashOnly is whether the request's cash desk is cash in hand: 1C named a
// cash desk, and it has no bank account.
func (q Request) cashOnly() bool {
	return q.CashIBAN == "" && (q.CashRef != "" || q.Cash != "")
}

// recipientKindAccount is the 1C catalog of bank accounts, one of the types 1C
// allows in the recipient field.
const recipientKindAccount = "РасчетныеСчета"

// RecipientText returns the recipient as stored. The text of a bank account may
// be its number, and account numbers are shown only behind the card's own access
// check, so that text is not kept in a field that lists show.
func RecipientText(kind, text string) string {
	if kind == recipientKindAccount {
		return ""
	}
	return strings.TrimSpace(text)
}

// StatusChange is an existing, live request moving to a new status, or being
// marked for deletion in 1C: the event its author is told about.
type StatusChange struct {
	// ID names the change in the row's outbox (an ObjectID in hex), At when
	// the push stored it; both empty on a change not read from the outbox.
	ID           string
	At           time.Time
	Ref          string
	Number       string
	ApplicantRef string
	UnitRef      string
	ApproverRef  string
	From         string
	To           string
	Comment      string
	// Deleted means 1C marked the request for deletion; From and To are empty.
	Deleted bool
}

// Outcome is what an upsert did.
type Outcome struct {
	Created bool
	// Stale means the stored row is newer than the push: nothing was written.
	Stale  bool
	Change *StatusChange
	// CardDropped means a card number arrived with no encryption key configured,
	// so it was not stored.
	CardDropped bool
}

// prevState is the part of the stored document an upsert needs to compare.
type prevState struct {
	Status      string `bson:"status"`
	Active      bool   `bson:"active"`
	Provisional bool   `bson:"provisional"`
}

// outcomeOf decides what an upsert means. Separate from the write so the rule
// can be tested without a database.
//
// Creating a record is deliberately silent: the first load brings in months of
// old requests, and none of that is news to anyone. A retired record coming
// back is restored data, not a status event, so it is silent too. A
// provisional row is OpsCore's own guess, so 1C's first push over it counts
// as the creation it is.
func outcomeOf(prev *prevState, next Request) Outcome {
	if prev == nil || prev.Provisional {
		return Outcome{Created: true}
	}
	if !prev.Active || prev.Status == next.Status {
		return Outcome{}
	}
	return Outcome{Change: &StatusChange{
		Ref:          next.Ref,
		Number:       next.Number,
		ApplicantRef: next.ApplicantRef,
		UnitRef:      next.UnitRef,
		ApproverRef:  next.ApproverRef,
		From:         prev.Status,
		To:           next.Status,
		Comment:      next.StatusComment,
	}}
}
