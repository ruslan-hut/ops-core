package paymentreq

import (
	"context"
	"strings"
)

// A request filled from a parsed document is sent only once its author has
// checked the values a wrong reading would pay the wrong party or the wrong
// sum with — the amount, the IBAN and the payee's code — against the
// document (owner's decision 2026-11-03). A confirmation holds the value as
// confirmed, so changing the value afterwards takes it back.

// Confirmed is what the author confirmed against the document.
type Confirmed struct {
	Amount string `bson:"amount,omitempty" json:"amount,omitempty"`
	IBAN   string `bson:"iban,omitempty"   json:"iban,omitempty"`
	Code   string `bson:"code,omitempty"   json:"code,omitempty"`
}

// critical are the values a confirmation must match: the amount, the IBAN
// paid to (typed for a new supplier, typed for a counterparty, or the
// account picked from 1C, whose pick is named by its IBAN) and the payee's
// code (the document's own, the typed supplier's or 1C's for the counterparty).
func (f DraftFields) critical() Confirmed {
	out := Confirmed{Amount: amountKey(f.Amount)}
	if f.PayMethod == PayAccount {
		switch {
		case f.NewSupplier != nil:
			out.IBAN = f.NewSupplier.IBAN
		case f.NewAccount != "":
			out.IBAN = f.NewAccount
		case f.Account != nil:
			out.IBAN = normalIBAN(f.Account.Name)
		}
	}
	switch {
	case f.Document != nil && f.Document.RecipientCode != "":
		out.Code = f.Document.RecipientCode
	case f.NewSupplier != nil:
		out.Code = f.NewSupplier.Code
	case f.Analytics != nil && f.AnalyticsType == AnalyticsCounterparty:
		out.Code = f.Analytics.Code
	}
	return out
}

func (c *Confirmed) normalize() {
	c.Amount = amountKey(strings.ReplaceAll(strings.TrimSpace(c.Amount), ",", "."))
	c.IBAN = normalIBAN(c.IBAN)
	c.Code = strings.Join(strings.Fields(c.Code), "")
}

// unconfirmed lists the critical fields of a draft filled from a document
// whose confirmation is missing or is for another value.
func (f DraftFields) unconfirmed() []FieldError {
	if !f.FromDocument {
		return nil
	}
	var c Confirmed
	if f.Confirmed != nil {
		c = *f.Confirmed
	}
	want := f.critical()
	var errs []FieldError
	if want.Amount == "" || c.Amount != want.Amount {
		errs = append(errs, FieldError{Field: "confirm.amount", Message: "unconfirmed"})
	}
	if want.IBAN != "" && c.IBAN != want.IBAN {
		errs = append(errs, FieldError{Field: "confirm.iban", Message: "unconfirmed"})
	}
	if want.Code != "" && c.Code != want.Code {
		errs = append(errs, FieldError{Field: "confirm.code", Message: "unconfirmed"})
	}
	return errs
}

// fill is what goes to 1C for the card of a counterparty picked from 1C: the
// payee's code read off the document and confirmed by the author against it.
// Nothing for a cost article, a new supplier, a typed draft or an unconfirmed
// code. The code is ЄДРПОУ, or a person's РНОКПП, which 1C keeps in the same
// field. The name read off a document is never confirmed, so it is not sent.
func (f DraftFields) fill() *payloadFill {
	if !f.FromDocument || f.NewSupplier != nil || f.AnalyticsType != AnalyticsCounterparty || f.Analytics.ref() == "" {
		return nil
	}
	if f.Document == nil || f.Confirmed == nil {
		return nil
	}
	code := f.Document.RecipientCode
	if code == "" || f.Confirmed.Code != code || CheckTaxCode(code) == CheckFailed {
		return nil
	}
	return &payloadFill{EDRPOU: code}
}

// Disputes a send is refused for: finance decides them (case 4), the form
// says so and the draft waits.
const (
	DisputeSupplier = "supplier_conflict"
	DisputeIBAN     = "iban_other"
)

// dispute asks 1C whether what the author typed points at someone else: the
// typed supplier's code and IBAN at different counterparties (or the code at
// several), or a typed IBAN at another counterparty than the one picked. The
// form shows the same answers; this keeps a draft from reaching 1C past them.
// An error means 1C could not be asked, and the draft is not sent.
func dispute(ctx context.Context, onec accountChoices, employeeRef string, f DraftFields) (string, error) {
	switch {
	case f.NewSupplier != nil:
		s := f.NewSupplier
		out, err := CheckSupplier(ctx, onec, employeeRef, s.Code, s.IBAN, s.Name, s.Phone)
		if err != nil {
			return "", err
		}
		if out.Outcome == SupplierConflict {
			return DisputeSupplier, nil
		}
	case f.NewAccount != "" && f.Analytics != nil:
		out, err := CheckTypedIBAN(ctx, onec, f.NewAccount, f.Analytics.Ref)
		if err != nil {
			return "", err
		}
		if out.Owner == IBANOwnerOther {
			return DisputeIBAN, nil
		}
	}
	return "", nil
}
