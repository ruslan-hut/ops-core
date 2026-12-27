package notices

import (
	"errors"
	"strings"
	"testing"
)

func num(v float64) *float64 { return &v }

func TestNormalize(t *testing.T) {
	good := Event{Type: " stock_low ", DedupKey: " SKU1|UA|stock_low ",
		Subject: "ignored", Text: "ignored", ObjectKey: "ignored",
		URL: "https://b2b.example.com/p/SKU1",
		Stock: &Stock{SKU: " DPRO0930 ", Name: " DARK Pro Base 09,  30 мл ", Warehouse: " Склад B2B Україна ",
			Available: num(154), Threshold: num(159.9), Day: "2026-12-04"}}
	got, err := good.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != TypeStockLow || got.DedupKey != "SKU1|UA|stock_low" {
		t.Errorf("not trimmed: %+v", got)
	}
	if got.Subject != "На мінімальних залишках: DARK Pro Base 09, 30 мл (DPRO0930)" ||
		got.Text != "Склад B2B Україна: 154 шт. (поріг 160)" || got.ObjectKey != "DPRO0930" {
		t.Errorf("wording = %q / %q / %q", got.Subject, got.Text, got.ObjectKey)
	}
	if good.Stock.SKU != " DPRO0930 " {
		t.Error("Normalize changed the caller's Stock")
	}

	cases := []struct {
		name  string
		edit  func(*Event)
		field string
		code  string
	}{
		{"no type", func(e *Event) { e.Type = "" }, "type", "required"},
		{"unknown type", func(e *Event) { e.Type = "stock_gone" }, "type", "unknown_type"},
		{"no dedup key", func(e *Event) { e.DedupKey = "" }, "dedupKey", "required"},
		{"no stock", func(e *Event) { e.Stock = nil }, "stock", "required"},
		{"no name", func(e *Event) { e.Stock.Name = " " }, "stock.name", "required"},
		{"no warehouse", func(e *Event) { e.Stock.Warehouse = "" }, "stock.warehouse", "required"},
		{"no available", func(e *Event) { e.Stock.Available = nil }, "stock.available", "required"},
		{"no threshold", func(e *Event) { e.Stock.Threshold = nil }, "stock.threshold", "required"},
		{"negative threshold", func(e *Event) { e.Stock.Threshold = num(-1) }, "stock.threshold", "invalid_number"},
		{"huge available", func(e *Event) { e.Stock.Available = num(1e15) }, "stock.available", "invalid_number"},
		{"no day", func(e *Event) { e.Stock.Day = "" }, "stock.day", "required"},
		{"bad day", func(e *Event) { e.Stock.Day = "04.12.2026" }, "stock.day", "invalid_date"},
		{"long sku", func(e *Event) { e.Stock.SKU = strings.Repeat("a", maxSKU+1) }, "stock.sku", "too_long"},
		{"long name", func(e *Event) { e.Stock.Name = strings.Repeat("я", maxName+1) }, "stock.name", "too_long"},
		{"long warehouse", func(e *Event) { e.Stock.Warehouse = strings.Repeat("я", maxWarehouse+1) }, "stock.warehouse", "too_long"},
		{"javascript link", func(e *Event) { e.URL = "javascript:alert(1)" }, "url", "invalid_url"},
		{"relative link", func(e *Event) { e.URL = "/p/SKU1" }, "url", "invalid_url"},
		{"link with credentials", func(e *Event) { e.URL = "https://user:pw@b2b.example.com/" }, "url", "invalid_url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := good
			st := *good.Stock
			e.Stock = &st
			tc.edit(&e)
			_, err := e.Normalize()
			var inv *Invalid
			if !errors.As(err, &inv) || !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v", err)
			}
			if inv.Field != tc.field || inv.Code != tc.code {
				t.Errorf("got %s/%s, want %s/%s", inv.Field, inv.Code, tc.field, tc.code)
			}
		})
	}

	// The name at the limit, counted in characters rather than bytes; the
	// title built from it is not held to the sender's subject limit.
	e := good
	st := *good.Stock
	st.Name = strings.Repeat("я", maxName)
	e.Stock = &st
	if _, err := e.Normalize(); err != nil {
		t.Errorf("name of %d Cyrillic characters refused: %v", maxName, err)
	}
}

// A type without data keeps the sender's wording; the rules for it stay.
func TestNormalizeWithoutStock(t *testing.T) {
	saved := stockTypes
	stockTypes = map[string]bool{}
	t.Cleanup(func() { stockTypes = saved })

	good := Event{Type: TypeStockLow, Subject: " Мало ", DedupKey: "k", Stock: &Stock{Name: "x"}}
	got, err := good.Normalize()
	if err != nil || got.Subject != "Мало" || got.Stock != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, tc := range []struct {
		name  string
		edit  func(*Event)
		field string
		code  string
	}{
		{"no subject", func(e *Event) { e.Subject = " " }, "subject", "required"},
		{"long subject", func(e *Event) { e.Subject = strings.Repeat("я", maxSubject+1) }, "subject", "too_long"},
		{"long text", func(e *Event) { e.Text = strings.Repeat("a", maxText+1) }, "text", "too_long"},
		{"long key", func(e *Event) { e.ObjectKey = strings.Repeat("a", maxObjectKey+1) }, "objectKey", "too_long"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := good
			tc.edit(&e)
			var inv *Invalid
			if _, err := e.Normalize(); !errors.As(err, &inv) || inv.Field != tc.field || inv.Code != tc.code {
				t.Errorf("err = %v", err)
			}
		})
	}
}
