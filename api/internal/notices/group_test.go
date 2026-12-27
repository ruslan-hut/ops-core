package notices

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompose(t *testing.T) {
	a := Event{Type: TypeStockLow, Subject: "Мало: A", Text: "UA 3", ObjectKey: "A", URL: "https://x/a", DedupKey: "a"}
	b := Event{Type: TypeStockLow, Subject: "Мало: B", ObjectKey: "A", URL: "https://x/b", DedupKey: "b"}

	in, tg := compose(TypeStockLow, []Event{a})
	if in != (message{a.Subject, a.Text, a.ObjectKey, a.URL}) || tg != in {
		t.Errorf("single = %+v / %+v", in, tg)
	}

	in, tg = compose(TypeStockLow, []Event{a, b})
	want := message{"На мінімальних залишках: 2", "Мало: A — UA 3\nМало: B", "A", ""}
	if in != want || tg != want {
		t.Errorf("group = %+v / %+v, want %+v", in, tg, want)
	}
}

func stockEv(t *testing.T, typ, sku, name, warehouse string, available, threshold float64) Event {
	t.Helper()
	e, err := Event{Type: typ, DedupKey: sku + "|" + warehouse + "|" + typ,
		Stock: &Stock{SKU: sku, Name: name, Warehouse: warehouse,
			Available: num(available), Threshold: num(threshold), Day: "2026-12-04"}}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestComposeStock(t *testing.T) {
	const b2b, pl = "Склад B2B Україна", "Склад PL"
	base := stockEv(t, TypeStockLow, "DPRO0930", "DARK Pro Base 09, 30 мл", b2b, 154, 159.9)
	gel := stockEv(t, TypeStockLow, "DG012", "Гель-лак 012", b2b, 3.4, 10)
	noSKU := stockEv(t, TypeStockLow, "", "Пилка 180/240", b2b, 0.5, 2.5)
	plGel := stockEv(t, TypeStockLow, "DG012", "Гель-лак 012", pl, 7, 9.49)
	back := stockEv(t, TypeStockBackInStock, "DG012", "Гель-лак 012", b2b, 120, 100)

	tests := []struct {
		name          string
		typ           string
		evs           []Event
		subject, text string
		objectKey     string
	}{
		{"one", TypeStockLow, []Event{base},
			"На мінімальних залишках: DARK Pro Base 09, 30 мл (DPRO0930)",
			"Склад B2B Україна: 154 шт. (поріг 160)", "DPRO0930"},
		{"one back in stock", TypeStockBackInStock, []Event{back},
			"Знову в наявності: Гель-лак 012 (DG012)", "Склад B2B Україна: 120 шт. (поріг 100)", "DG012"},
		{"one without sku, rounded", TypeStockLow, []Event{noSKU},
			"На мінімальних залишках: Пилка 180/240", "Склад B2B Україна: 1 шт. (поріг 3)", ""},
		{"group on one warehouse", TypeStockLow, []Event{base, gel, noSKU},
			"На мінімальних залишках — Склад B2B Україна: 3",
			"DARK Pro Base 09, 30 мл (DPRO0930) — 154 шт. (поріг 160)\n" +
				"Гель-лак 012 (DG012) — 3 шт. (поріг 10)\n" +
				"Пилка 180/240 — 1 шт. (поріг 3)", ""},
		{"group across warehouses", TypeStockLow, []Event{gel, plGel},
			"На мінімальних залишках: 2",
			"Гель-лак 012 (DG012) — Склад B2B Україна: 3 шт. (поріг 10)\n" +
				"Гель-лак 012 (DG012) — Склад PL: 7 шт. (поріг 9)", "DG012"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in, tg := compose(tc.typ, tc.evs)
			if in.subject != tc.subject || in.text != tc.text || in.objectKey != tc.objectKey {
				t.Errorf("got %q / %q / %q\nwant %q / %q / %q", in.subject, in.text, in.objectKey, tc.subject, tc.text, tc.objectKey)
			}
			if tg != in {
				t.Errorf("telegram %+v differs from inbox %+v", tg, in)
			}
		})
	}
}

func TestCapLines(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		max   int
		want  string
	}{
		{"fits", []string{"aa", "bb"}, 10, "aa\nbb"},
		{"cut whole lines", []string{"aaaa", "bbbb", "cccc", "dddd"}, 15, "aaaa\n… і ще 3"},
		{"last line needs no tail", []string{"aaaa", "bbbb"}, 9, "aaaa\nbbbb"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := capLines(tc.lines, tc.max); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	// The real limit: nothing goes over it and every line is accounted for.
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = strings.Repeat("я", 100)
	}
	got := capLines(lines, maxGroupExcerpt)
	if utf8.RuneCountInString(got) > maxGroupExcerpt {
		t.Errorf("over the limit: %d", utf8.RuneCountInString(got))
	}
	kept := strings.Count(got, "\n")
	if !strings.HasSuffix(got, "… і ще "+strconv.Itoa(200-kept)) {
		t.Errorf("tail = %q, kept %d", got[len(got)-40:], kept)
	}
}
