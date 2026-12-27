package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"testing"
)

type fakeAccounts struct {
	answer string
	err    error
	calls  []url.Values
}

func (f *fakeAccounts) Choices(_ context.Context, kind string, q url.Values) (json.RawMessage, error) {
	if kind != "account" {
		return nil, errors.New("unexpected list " + kind)
	}
	f.calls = append(f.calls, q)
	return json.RawMessage(f.answer), f.err
}

func TestCheckTypedIBAN(t *testing.T) {
	const iban = "UA213223130000026007233566001"
	owned := func(refs ...string) string {
		items := make([]map[string]any, 0, len(refs))
		for _, ref := range refs {
			items = append(items, map[string]any{"iban": iban, "owner": map[string]string{"ref": ref, "name": "ТОВ " + ref}})
		}
		raw, _ := json.Marshal(map[string]any{"items": items})
		return string(raw)
	}
	tests := []struct {
		name         string
		in           string
		counterparty string
		answer       string
		err          error
		want         IBANCheck
		wantErr      bool
		asks1C       bool
	}{
		{"not in 1C", iban, "c1", owned(), nil, IBANCheck{CheckPassed, IBANOwnerNew}, false, true},
		{"already the counterparty's", iban, "c1", owned("C1"), nil, IBANCheck{CheckPassed, IBANOwnerSame}, false, true},
		{"another counterparty's", iban, "c1", owned("c2"), nil, IBANCheck{CheckPassed, IBANOwnerOther}, false, true},
		{"also another's", iban, "c1", owned("c1", "c2"), nil, IBANCheck{CheckPassed, IBANOwnerOther}, false, true},
		{"new supplier, number known", iban, "", owned("c2"), nil, IBANCheck{CheckPassed, IBANOwnerOther}, false, true},
		{"new supplier, new number", iban, "", owned(), nil, IBANCheck{CheckPassed, IBANOwnerNew}, false, true},
		{"typo never reaches 1C", "UA213223130000026007233566002", "c1", "", nil, IBANCheck{Checksum: CheckFailed}, false, false},
		{"empty", "", "c1", "", nil, IBANCheck{Checksum: CheckSkipped}, false, false},
		{"1C down", iban, "c1", "", unavailable(ReasonUnreachable, errors.New("x")), IBANCheck{Checksum: CheckPassed}, true, true},
		{"1C answer unreadable", iban, "c1", "<html>", nil, IBANCheck{Checksum: CheckPassed}, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeAccounts{answer: tc.answer, err: tc.err}
			got, err := CheckTypedIBAN(context.Background(), f, tc.in, tc.counterparty)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Errorf("got %+v, %v; want %+v, error %v", got, err, tc.want, tc.wantErr)
			}
			if (len(f.calls) > 0) != tc.asks1C {
				t.Errorf("asked 1C: %v", f.calls)
			}
			if len(f.calls) > 0 && f.calls[0].Get("q") != iban {
				t.Errorf("searched for %q", f.calls[0].Get("q"))
			}
		})
	}
}

func TestCheckTypedIBANSendsTheNormalisedNumber(t *testing.T) {
	f := &fakeAccounts{answer: `{"items":[]}`}
	if _, err := CheckTypedIBAN(context.Background(), f, "ua21 3223 1300 0002 6007 2335 6600 1", "c1"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0].Get("q") != "UA213223130000026007233566001" || f.calls[0].Has("owner") {
		t.Errorf("query %v", f.calls)
	}
}
