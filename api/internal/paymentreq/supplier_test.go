package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	codeA = "14360570" // valid ЄДРПОУ
	ibanA = "UA213223130000026007233566001"
	ibanB = "UA903052992990004149123456789"
)

// fake1C answers 1C's choices from a small base. Counterparties in closed are
// missing from an author's (employee) search, as 1C's restriction does.
type fake1C struct {
	counterparties []counterpartyRow
	accounts       map[string][]string // iban -> owner refs
	closed         map[string]bool
	err            error
	calls          int
}

func (f *fake1C) Choices(_ context.Context, kind string, q url.Values) (json.RawMessage, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	var items []any
	switch kind {
	case "account":
		for _, ref := range f.accounts[q.Get("q")] {
			items = append(items, map[string]any{"iban": q.Get("q"), "owner": map[string]string{"ref": ref, "name": ref}})
		}
	case "counterparty":
		needle := q.Get("q")
		owners := f.accounts[needle]
		for _, c := range f.counterparties {
			if slices.Contains(owners, c.Ref) && !(q.Has("employee") && f.closed[c.Ref]) {
				items = append(items, c)
				continue
			}
			if q.Has("employee") && f.closed[c.Ref] {
				continue
			}
			if needle != "" && (strings.Contains(c.EDRPOU, needle) || strings.Contains(c.INN, needle) || strings.Contains(c.Name, needle)) {
				items = append(items, c)
			}
		}
	default:
		return nil, errors.New("unexpected list " + kind)
	}
	raw, _ := json.Marshal(map[string]any{"items": items})
	return raw, nil
}

func TestCheckSupplier(t *testing.T) {
	base := func() *fake1C {
		return &fake1C{
			counterparties: []counterpartyRow{
				{Ref: "a", Name: "Ромашка", EDRPOU: codeA},
				{Ref: "b", Name: "Ромашка-Плюс", EDRPOU: "31316718"},
			},
			accounts: map[string][]string{ibanA: {"a"}},
		}
	}
	tests := []struct {
		name       string
		f          func() *fake1C
		code, iban string
		nm, phone  string
		want       string
		wantRef    string
		wantCands  int
		wantNo1C   bool
		wantCode   Check
	}{
		{"1: code and IBAN of one", base, codeA, ibanA, "", "", SupplierExisting, "a", 0, false, CheckPassed},
		{"1: code only", base, codeA, "", "", "", SupplierExisting, "a", 0, false, CheckPassed},
		{"1: IBAN only", base, "", ibanA, "", "", SupplierExisting, "a", 0, false, CheckSkipped},
		{"2: code known, IBAN new", base, codeA, ibanB, "", "", SupplierAddAccount, "a", 0, false, CheckPassed},
		{"4: code of one, IBAN of another", base, "31316718", ibanA, "", "", SupplierConflict, "", 0, false, CheckPassed},
		{"4: several with the code", func() *fake1C {
			f := base()
			f.counterparties = append(f.counterparties, counterpartyRow{Ref: "c", Name: "Дубль", EDRPOU: codeA})
			return f
		}, codeA, "", "", "", SupplierConflict, "", 0, false, CheckPassed},
		{"4: new code, IBAN someone's", base, "43968079", ibanA, "", "", SupplierConflict, "", 0, false, CheckPassed},
		{"4: found but closed to the author", func() *fake1C {
			f := base()
			f.closed = map[string]bool{"a": true}
			return f
		}, codeA, "", "", "", SupplierConflict, "", 0, false, CheckPassed},
		{"5: only the name", base, "43968079", ibanB, "Ромашка", "", SupplierCandidates, "", 2, false, CheckPassed},
		{"5: closed candidates are not offered", func() *fake1C {
			f := base()
			f.closed = map[string]bool{"b": true}
			return f
		}, "", "", "Ромашка", "", SupplierCandidates, "", 1, false, CheckSkipped},
		{"6: nothing", base, "43968079", ibanB, "Лютик", "", SupplierNew, "", 0, false, CheckPassed},
		{"bad code checksum stays out of 1C", base, "14360571", ibanA, "", "", "", "", 0, true, CheckFailed},
		{"bad IBAN stays out of 1C", base, codeA, "UA213223130000026007233566002", "", "", "", "", 0, true, CheckPassed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.f()
			got, err := CheckSupplier(context.Background(), f, "emp", tc.code, tc.iban, tc.nm, tc.phone)
			if err != nil {
				t.Fatal(err)
			}
			if got.Outcome != tc.want || got.Code != tc.wantCode || len(got.Candidates) != tc.wantCands {
				t.Fatalf("got %+v", got)
			}
			if (got.Counterparty == nil) != (tc.wantRef == "") || (got.Counterparty != nil && got.Counterparty.Ref != tc.wantRef) {
				t.Errorf("counterparty %+v, want %q", got.Counterparty, tc.wantRef)
			}
			if tc.want == SupplierConflict && (got.Counterparty != nil || len(got.Candidates) > 0) {
				t.Errorf("a conflict names no one: %+v", got)
			}
			if tc.wantNo1C != (f.calls == 0) {
				t.Errorf("1C calls %d", f.calls)
			}
		})
	}
}

func TestCheckSupplierWhen1CIsDown(t *testing.T) {
	_, err := CheckSupplier(context.Background(), &fake1C{err: unavailable(ReasonUnreachable, errors.New("x"))}, "emp", codeA, "", "", "")
	if !errors.Is(err, ErrOneCUnavailable) {
		t.Errorf("err %v", err)
	}
}

func TestDraftChecksNewSupplier(t *testing.T) {
	base := func() DraftFields {
		return DraftFields{Firm: &Pick{Ref: "f"}, Operation: OperationSupplier, PayMethod: PayAccount, Amount: "10",
			Analytics: &Pick{Ref: "x"}, Account: &Pick{Ref: "acc"}}
	}
	fields := func(f DraftFields) map[string]string {
		f.Normalize()
		out := map[string]string{}
		for _, e := range f.Check() {
			out[e.Field] = e.Message
		}
		return out
	}

	f := base()
	f.NewSupplier = &NewSupplier{Name: " ТОВ ", Code: "14360571", IBAN: "ua21 3223 1300 0002 6007 2335 6600 2"}
	got := fields(f)
	if got["supplier.type"] != "required" || got["supplier.kind"] != "required" || got["supplier.code"] != "checksum" ||
		got["supplier.iban"] != "checksum" || got["analytics"] != "" || got["account"] != "" {
		t.Errorf("errors %v", got)
	}

	f = base()
	f.NewSupplier = &NewSupplier{Type: &Pick{Ref: "t"}, Kind: &Pick{Ref: "k"}, Name: "ТОВ", Code: codeA, IBAN: ibanA}
	if got := fields(f); len(got) != 0 {
		t.Errorf("a complete supplier: %v", got)
	}
	f.Normalize()
	if f.Analytics != nil || f.Account != nil {
		t.Errorf("a new supplier replaces the pick: %+v", f)
	}

	f = base()
	f.NewSupplier = &NewSupplier{Type: &Pick{Ref: "t"}, Kind: &Pick{Ref: "k"}, Name: "ТОВ"}
	f.PayMethod = PayCard
	if got := fields(f); got["payMethod"] != "new_supplier_card" {
		t.Errorf("card for a new supplier: %v", got)
	}

	f = base()
	f.NewAccount = "ua21 3223 1300 0002 6007 2335 6600 1"
	f.Normalize()
	if f.NewAccount != ibanA || f.Account != nil || len(f.Check()) != 0 {
		t.Errorf("new account: %+v %v", f, f.Check())
	}
	f.Operation = OperationExpense
	f.Normalize()
	if f.NewAccount != "" || f.NewSupplier != nil {
		t.Errorf("expense keeps no new account: %+v", f)
	}
}

func TestPayloadCarriesNewSupplierAndAccount(t *testing.T) {
	s := &Sender{}
	d := Draft{ID: "d1", EmployeeRef: "e1", DraftFields: DraftFields{
		Operation: OperationSupplier, PayMethod: PayAccount, Amount: "10",
		NewSupplier: &NewSupplier{Type: &Pick{Ref: "t"}, Kind: &Pick{Ref: "k"}, Name: "ТОВ", Code: codeA, IBAN: ibanA},
	}}
	p, err := s.payload(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	nc, _ := got["new_counterparty"].(map[string]any)
	if nc == nil || nc["type"] != "t" || nc["kind"] != "k" || nc["code"] != codeA || nc["iban"] != ibanA || got["analytics"] != nil {
		t.Errorf("payload %s", raw)
	}

	d.NewSupplier, d.Analytics, d.NewAccount = nil, &Pick{Ref: "a"}, ibanB
	p, _ = s.payload(context.Background(), d)
	if p.NewAccount != ibanB || p.NewCounterparty != nil || p.Analytics == nil {
		t.Errorf("payload %+v", p)
	}
	if row, _ := provisionalRequest(Draft{DraftFields: DraftFields{NewSupplier: &NewSupplier{Name: "ТОВ"}}}, OneCRequest{Ref: "r", Number: "1"}, time.Now()); row.Recipient != "ТОВ" {
		t.Errorf("provisional recipient %q", row.Recipient)
	}
}

func TestCheckSupplierFullPageIsUnsure(t *testing.T) {
	f := &fake1C{}
	for i := 0; i < codeScan; i++ {
		f.counterparties = append(f.counterparties, counterpartyRow{Ref: "r" + strconv.Itoa(i), Name: "x", INN: "1" + codeA})
	}
	got, err := CheckSupplier(context.Background(), f, "emp", codeA, "", "", "")
	if err != nil || got.Outcome != SupplierConflict {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestNormalizeKeepsAccountWhenNewAccountDoesNotApply(t *testing.T) {
	f := DraftFields{Operation: OperationExpense, PayMethod: PayAccount, Account: &Pick{Ref: "acc"}, NewAccount: ibanA}
	f.Normalize()
	if f.Account == nil || f.NewAccount != "" {
		t.Errorf("fields %+v", f)
	}
}
