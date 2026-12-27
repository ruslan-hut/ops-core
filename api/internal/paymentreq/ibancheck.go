package paymentreq

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
)

// Where an IBAN the author typed stands in 1C.
const (
	// IBANOwnerNew means 1C has no account with this number.
	IBANOwnerNew = "new"
	// IBANOwnerSame means 1C already holds it for the chosen counterparty:
	// the account is to be picked from the list, not typed.
	IBANOwnerSame = "same"
	// IBANOwnerOther means 1C holds it for another counterparty. Finance
	// decides such a request (owner's decision, case 4 of "Новий
	// постачальник"), so the form says so and does not send it on its own.
	IBANOwnerOther = "other"
)

// IBANCheck is what the code says about an IBAN the author typed. Only a
// value that is not in 1C yet is checked: an account picked from 1C's list is
// 1C's data and is taken as it is.
type IBANCheck struct {
	Checksum Check `json:"checksum"`
	// Owner is empty when the lookup did not run: an empty value, a failed
	// checksum, or 1C unreachable (then the error says so).
	Owner string `json:"owner,omitempty"`
}

type accountChoices interface {
	Choices(ctx context.Context, kind string, q url.Values) (json.RawMessage, error)
}

// CheckTypedIBAN checks an IBAN the author typed for counterpartyRef, which is
// empty for a supplier not in 1C yet. The checksum goes first, so a mistyped
// number never reaches 1C. The lookup is 1C's account search by number; the
// other counterparty's name is not passed on, since the author may have no
// access to it in 1C.
func CheckTypedIBAN(ctx context.Context, onec accountChoices, iban, counterpartyRef string) (IBANCheck, error) {
	out := IBANCheck{Checksum: CheckIBAN(iban)}
	if out.Checksum != CheckPassed {
		return out, nil
	}
	raw, err := onec.Choices(ctx, "account", url.Values{
		"q":     {strings.ToUpper(strings.Join(strings.Fields(iban), ""))},
		"limit": {"50"},
	})
	if err != nil {
		return out, err
	}
	var list struct {
		Items []accountOwner `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return out, unavailable(ReasonUnreadable, err)
	}
	out.Owner = ibanOwner(list.Items, counterpartyRef)
	return out, nil
}

// accountOwner is the part of 1C's account row the check reads.
type accountOwner struct {
	Owner *Pick `json:"owner"`
}

// ibanOwner reads 1C's accounts with this number: one held by anyone but the
// chosen counterparty makes it another's, whatever else is found.
func ibanOwner(items []accountOwner, counterpartyRef string) string {
	if len(items) == 0 {
		return IBANOwnerNew
	}
	for _, it := range items {
		if counterpartyRef == "" || !strings.EqualFold(it.Owner.ref(), counterpartyRef) {
			return IBANOwnerOther
		}
	}
	return IBANOwnerSame
}
