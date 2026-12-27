package paymentreq

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOutcomeOf(t *testing.T) {
	next := Request{Ref: "r1", Number: "42", ApplicantRef: "e1", Status: "Утверждено", StatusComment: "ok"}

	t.Run("a new record is silent, so the first load notifies nobody", func(t *testing.T) {
		got := outcomeOf(nil, next)
		if !got.Created || got.Change != nil {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("same status is not an event", func(t *testing.T) {
		got := outcomeOf(&prevState{Status: "Утверждено", Active: true}, next)
		if got.Created || got.Change != nil {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("a live record changing status is the event", func(t *testing.T) {
		got := outcomeOf(&prevState{Status: "Подготовка", Active: true}, next)
		if got.Change == nil {
			t.Fatal("want a status change")
		}
		c := *got.Change
		if c.From != "Подготовка" || c.To != "Утверждено" || c.ApplicantRef != "e1" || c.Comment != "ok" {
			t.Fatalf("got %+v", c)
		}
	})
	t.Run("1C's first push over a provisional row is the creation", func(t *testing.T) {
		got := outcomeOf(&prevState{Status: "Подготовка", Active: true, Provisional: true}, next)
		if !got.Created || got.Change != nil {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("a retired record coming back is not an event", func(t *testing.T) {
		got := outcomeOf(&prevState{Status: "Подготовка", Active: false}, next)
		if got.Created || got.Change != nil {
			t.Fatalf("got %+v", got)
		}
	})
}

// Default JSON must never carry payment details: the fields reach a person only
// through a response built behind an access check.
func TestDefaultJSONOmitsPaymentDetails(t *testing.T) {
	raw, err := json.Marshal(Request{
		Ref:        "r1",
		Account:    "UA000000000000000000000000000",
		BankName:   "secret-bank",
		CardNumber: "4111111111111111",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"UA0000", "secret-bank", "4111"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("JSON exposes %q: %s", leak, raw)
		}
	}
}
