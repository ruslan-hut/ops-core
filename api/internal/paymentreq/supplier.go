package paymentreq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// What a typed supplier turns out to be in 1C, by finance's rules for a new
// supplier (2026-11-02).
const (
	// SupplierExisting: 1C has this counterparty (by code, or by IBAN when no
	// code was typed) and the author may use it — pick it instead (case 1).
	SupplierExisting = "existing"
	// SupplierAddAccount: 1C has the counterparty by code, the IBAN is new —
	// pick it, the account is added to it on send (case 2).
	SupplierAddAccount = "add_account"
	// SupplierConflict: the code and the IBAN point at different
	// counterparties, several share the code, or the one found is closed to
	// the author. Finance decides; the form does not send (case 4).
	SupplierConflict = "conflict"
	// SupplierCandidates: only the name or the phone matched. The author picks
	// one or goes on with a new supplier; nothing is linked for them (case 5).
	SupplierCandidates = "candidates"
	// SupplierNew: nothing matched; 1C creates it on send (case 6).
	SupplierNew = "new"
)

// SupplierCheck is the answer for a supplier being typed. A counterparty is
// named only when the author may use it; a conflict names no one.
type SupplierCheck struct {
	Code         Check  `json:"code"`
	IBAN         Check  `json:"iban"`
	Outcome      string `json:"outcome"`
	Counterparty *Pick  `json:"counterparty,omitempty"`
	Candidates   []Pick `json:"candidates,omitempty"`
}

// counterpartyRow is the part of 1C's counterparty row the check reads.
type counterpartyRow struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	EDRPOU string `json:"edrpou"`
	INN    string `json:"inn"`
}

const (
	candidatesLimit = 10
	// codeScan is the most rows 1C's search gives (its own cap is 50).
	codeScan = 50
)

// CheckSupplier runs the checks in finance's order: checksums first, so a
// mistyped value never reaches 1C; then 1C by code and IBAN over every
// counterparty, not only the author's (a duplicate must not be created just
// because the author cannot see the original); then name and phone among the
// counterparties the author may use.
func CheckSupplier(ctx context.Context, onec accountChoices, employeeRef, code, iban, name, phone string) (SupplierCheck, error) {
	code = strings.Join(strings.Fields(code), "")
	out := SupplierCheck{Code: CheckTaxCode(code), IBAN: CheckIBAN(iban)}
	if out.Code == CheckFailed || out.IBAN == CheckFailed {
		return out, nil
	}

	var byCode []counterpartyRow
	if code != "" {
		rows, err := counterparties(ctx, onec, "", code, codeScan)
		if err != nil {
			return out, err
		}
		// 1C matches the digits anywhere (codes, phones), so a full page may
		// hide the exact one: unsure means finance looks, not a duplicate.
		if len(rows) >= codeScan {
			out.Outcome = SupplierConflict
			return out, nil
		}
		for _, r := range rows {
			if strings.EqualFold(strings.TrimSpace(r.EDRPOU), code) || strings.EqualFold(strings.TrimSpace(r.INN), code) {
				byCode = append(byCode, r)
			}
		}
	}
	var owners []Pick
	if out.IBAN == CheckPassed {
		var err error
		if owners, err = ibanOwners(ctx, onec, normalIBAN(iban)); err != nil {
			return out, err
		}
	}

	var found *Pick
	switch {
	case len(byCode) > 1:
		out.Outcome = SupplierConflict
		return out, nil
	case len(byCode) == 1:
		found = &Pick{Ref: byCode[0].Ref, Name: byCode[0].Name}
		for _, o := range owners {
			if !strings.EqualFold(o.Ref, found.Ref) {
				out.Outcome = SupplierConflict
				return out, nil
			}
		}
		out.Outcome = SupplierExisting
		if out.IBAN == CheckPassed && len(owners) == 0 {
			out.Outcome = SupplierAddAccount
		}
	case len(owners) > 1:
		out.Outcome = SupplierConflict
		return out, nil
	case len(owners) == 1:
		if code != "" {
			// The code is nowhere in 1C, yet the account is someone's.
			out.Outcome = SupplierConflict
			return out, nil
		}
		found, out.Outcome = &owners[0], SupplierExisting
	}

	if found != nil {
		q := code
		if q == "" {
			q = normalIBAN(iban)
		}
		ok, err := usable(ctx, onec, employeeRef, found.Ref, q)
		if err != nil {
			return out, err
		}
		if !ok {
			out.Outcome = SupplierConflict
			return out, nil
		}
		out.Counterparty = found
		return out, nil
	}

	cands, err := candidates(ctx, onec, employeeRef, name, phone)
	if err != nil {
		return out, err
	}
	out.Candidates = cands
	out.Outcome = SupplierNew
	if len(cands) > 0 {
		out.Outcome = SupplierCandidates
	}
	return out, nil
}

// counterparties searches 1C; without an employee the search is not narrowed
// to the author's counterparties.
func counterparties(ctx context.Context, onec accountChoices, employeeRef, q string, limit int) ([]counterpartyRow, error) {
	v := url.Values{"q": {q}, "limit": {strconv.Itoa(limit)}}
	if employeeRef != "" {
		v.Set("employee", employeeRef)
	}
	raw, err := onec.Choices(ctx, "counterparty", v)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []counterpartyRow `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, unavailable(ReasonUnreadable, err)
	}
	return list.Items, nil
}

func ibanOwners(ctx context.Context, onec accountChoices, iban string) ([]Pick, error) {
	raw, err := onec.Choices(ctx, "account", url.Values{"q": {iban}, "limit": {"50"}})
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []accountOwner `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, unavailable(ReasonUnreadable, err)
	}
	var out []Pick
	for _, it := range list.Items {
		if it.Owner == nil || slices.ContainsFunc(out, func(p Pick) bool { return strings.EqualFold(p.Ref, it.Owner.Ref) }) {
			continue
		}
		out = append(out, *it.Owner)
	}
	return out, nil
}

// usable reports whether the author's own search by the code or the IBAN finds
// the counterparty: the same list the form offers them, so 1C's restriction
// decides, not a copy of it.
func usable(ctx context.Context, onec accountChoices, employeeRef, ref, q string) (bool, error) {
	rows, err := counterparties(ctx, onec, employeeRef, q, 50)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(rows, func(r counterpartyRow) bool { return strings.EqualFold(r.Ref, ref) }), nil
}

// candidates are the author's counterparties whose name or phone matches.
func candidates(ctx context.Context, onec accountChoices, employeeRef, name, phone string) ([]Pick, error) {
	var out []Pick
	add := func(rows []counterpartyRow) {
		for _, r := range rows {
			if len(out) < candidatesLimit && !slices.ContainsFunc(out, func(p Pick) bool { return strings.EqualFold(p.Ref, r.Ref) }) {
				out = append(out, Pick{Ref: r.Ref, Name: r.Name})
			}
		}
	}
	if name = strings.TrimSpace(name); len([]rune(name)) >= 3 {
		rows, err := counterparties(ctx, onec, employeeRef, name, candidatesLimit)
		if err != nil {
			return nil, err
		}
		add(rows)
	}
	// A phone is matched by its last digits: 1C keeps numbers in many formats.
	if digits := onlyDigits(phone); len(digits) >= 9 {
		rows, err := counterparties(ctx, onec, employeeRef, digits[len(digits)-9:], candidatesLimit)
		if err != nil {
			return nil, err
		}
		add(rows)
	}
	return out, nil
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FormSupplierCheck answers CheckSupplier for the caller as the applicant.
func (h *DraftHandler) FormSupplierCheck(w http.ResponseWriter, r *http.Request) {
	_, v, ok := h.writer(w, r)
	if !ok || !h.connected(w) {
		return
	}
	q := r.URL.Query()
	out, err := CheckSupplier(r.Context(), h.onec, v.EmployeeRef, q.Get("code"), q.Get("iban"), q.Get("name"), q.Get("phone"))
	if err != nil {
		h.relay(w, nil, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// FormIBANCheck answers CheckTypedIBAN for an IBAN the author typed for a
// counterparty from 1C.
func (h *DraftHandler) FormIBANCheck(w http.ResponseWriter, r *http.Request) {
	_, _, ok := h.writer(w, r)
	if !ok || !h.connected(w) {
		return
	}
	q := r.URL.Query()
	out, err := CheckTypedIBAN(r.Context(), h.onec, q.Get("iban"), q.Get("counterparty"))
	if err != nil {
		h.relay(w, nil, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
