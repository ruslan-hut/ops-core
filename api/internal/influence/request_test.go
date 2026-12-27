package influence

import (
	"testing"
	"time"
)

func ruleSet(ws []Warning) map[string]string {
	out := map[string]string{}
	for _, w := range ws {
		out[w.Rule] = w.Detail
	}
	return out
}

func TestMarketOf(t *testing.T) {
	cases := map[string]string{
		"UA": MarketUA, "ua": MarketUA,
		"PL": MarketEU, "CZ": MarketEU, "DE": MarketEU,
		"GB": MarketGB, "UK": MarketGB,
		"US": "US", "": "",
	}
	for in, want := range cases {
		if got := MarketOf(in); got != want {
			t.Errorf("MarketOf(%q) = %q, want %q", in, got, want)
		}
	}
	// Great Britain has its own certification, so it must not fall into EU.
	if MarketOf("GB") == MarketEU {
		t.Error("GB is not the EU market (Z5b)")
	}
}

// A product everything is right about raises nothing: the manager should see
// warnings only when there is something to think about.
func TestCheckQuietWhenAllIsWell(t *testing.T) {
	ws := Check(CheckInput{
		Product:      Product{Status: StatusActive, Markets: []string{"UA", "EU"}, EUCert: CertCertified},
		Stock:        []Stock{{WarehouseRef: "W1", Free: 50, ThreeWeeks: 20}},
		WarehouseRef: "W1", BloggerCountry: "PL", Qty: 3,
	})
	if len(ws) != 0 {
		t.Fatalf("got %+v", ws)
	}
}

func TestCheckLifecycle(t *testing.T) {
	phasing := ruleSet(Check(CheckInput{Product: Product{Status: StatusPhasingOut, Markets: []string{"EU"}}, BloggerCountry: "PL"}))
	if _, ok := phasing[RulePhasingOut]; !ok {
		t.Error("a product on its way out should warn")
	}
	excluded := ruleSet(Check(CheckInput{Product: Product{Status: StatusExcluded, Markets: []string{"EU"}}, BloggerCountry: "PL"}))
	if _, ok := excluded[RuleExcluded]; !ok {
		t.Error("an excluded product should warn")
	}
}

func TestCheckMarkets(t *testing.T) {
	// Certified for Ukraine only, going to Poland.
	ws := ruleSet(Check(CheckInput{
		Product: Product{Status: StatusActive, Markets: []string{"UA"}}, BloggerCountry: "PL",
	}))
	if detail, ok := ws[RuleMarketNotCovered]; !ok || detail != MarketEU {
		t.Errorf("got %+v", ws)
	}

	// In the EU list but the certification is still in progress.
	ws = ruleSet(Check(CheckInput{
		Product: Product{Status: StatusActive, Markets: []string{"EU"}, EUCert: CertInProcess}, BloggerCountry: "PL",
	}))
	if _, ok := ws[RuleEUCert]; !ok {
		t.Errorf("an unfinished EU certification should warn: %+v", ws)
	}

	// "Not required" is an answer, not a gap.
	ws = ruleSet(Check(CheckInput{
		Product: Product{Status: StatusActive, Markets: []string{"EU"}, EUCert: CertNotRequired}, BloggerCountry: "PL",
	}))
	if _, ok := ws[RuleEUCert]; ok {
		t.Errorf("certification that is not required should be quiet: %+v", ws)
	}

	// The card's "no shipping abroad" flag, for anyone outside Ukraine.
	ws = ruleSet(Check(CheckInput{
		Product: Product{Status: StatusActive, Markets: []string{"UA", "EU"}, NoForeignShipping: true}, BloggerCountry: "PL",
	}))
	if _, ok := ws[RuleNoForeign]; !ok {
		t.Errorf("got %+v", ws)
	}
	ws = ruleSet(Check(CheckInput{
		Product: Product{Status: StatusActive, Markets: []string{"UA"}, NoForeignShipping: true}, BloggerCountry: "UA",
	}))
	if _, ok := ws[RuleNoForeign]; ok {
		t.Errorf("a Ukrainian blogger is not abroad: %+v", ws)
	}
}

// Stock is read on the warehouse the parcel ships from — the company may hold
// plenty elsewhere and none where the picker is standing.
func TestCheckStockIsPerWarehouse(t *testing.T) {
	stock := []Stock{
		{WarehouseRef: "W1", Free: 2, ThreeWeeks: 20},
		{WarehouseRef: "W2", Free: 500, ThreeWeeks: 20},
	}
	base := CheckInput{Product: Product{Status: StatusActive, Markets: []string{"EU"}}, Stock: stock, BloggerCountry: "PL", Qty: 3}

	from1 := base
	from1.WarehouseRef = "W1"
	if _, ok := ruleSet(Check(from1))[RuleNotEnough]; !ok {
		t.Error("two free against three asked is not enough")
	}
	from2 := base
	from2.WarehouseRef = "W2"
	if ws := ruleSet(Check(from2)); len(ws) != 0 {
		t.Errorf("the other warehouse is fine: %+v", ws)
	}
	unknown := base
	unknown.WarehouseRef = "W9"
	if _, ok := ruleSet(Check(unknown))[RuleUnknownStock]; !ok {
		t.Error("no stock row means unknown, not zero")
	}
}

func TestCheckLowStock(t *testing.T) {
	ws := ruleSet(Check(CheckInput{
		Product:      Product{Status: StatusActive, Markets: []string{"EU"}},
		Stock:        []Stock{{WarehouseRef: "W1", Free: 12, ThreeWeeks: 20}},
		WarehouseRef: "W1", BloggerCountry: "PL", Qty: 3,
	}))
	if detail, ok := ws[RuleLowStock]; !ok || detail != "12 / 20" {
		t.Errorf("got %+v", ws)
	}
}

// The repeat check reports the dates, not the word: the manager decides on
// "three weeks ago", not on "repeat".
func TestCheckRepeat(t *testing.T) {
	now := time.Now().UTC()
	ws := Check(CheckInput{
		Product:        Product{Status: StatusActive, Markets: []string{"EU"}},
		BloggerCountry: "PL",
		Recent: []Sent{
			{RequestID: "INF-000001", At: now.AddDate(0, -3, 0)},
			{RequestID: "INF-000009", At: now.AddDate(0, 0, -2), Planned: true},
		},
	})
	set := ruleSet(ws)
	detail, ok := set[RuleRepeat]
	if !ok {
		t.Fatalf("got %+v", ws)
	}
	if want := now.AddDate(0, 0, -2).Format(time.DateOnly) + " (planned)"; detail[:len(want)] != want {
		t.Errorf("newest first, planned marked: %q", detail)
	}
}

// A warning may be overridden, and only a reason overrides it.
func TestUnexplained(t *testing.T) {
	warnings := []Warning{{Rule: RuleLowStock}, {Rule: RuleRepeat}}

	if got := Unexplained("P1", warnings, nil); len(got) != 2 {
		t.Fatalf("no reason covers nothing: %+v", got)
	}
	covered := []Override{
		{ProductRef: "P1", Rule: RuleLowStock, Reason: "домовились з блогером"},
		{ProductRef: "P1", Rule: RuleRepeat, Reason: "домовились з блогером"},
	}
	if got := Unexplained("P1", warnings, covered); len(got) != 0 {
		t.Fatalf("both rules are explained: %+v", got)
	}
	blank := []Override{{ProductRef: "P1", Rule: RuleLowStock, Reason: "   "}}
	if got := Unexplained("P1", warnings, blank); len(got) != 2 {
		t.Fatalf("an empty reason explains nothing: %+v", got)
	}
	other := []Override{{ProductRef: "P2", Rule: RuleLowStock, Reason: "інший товар"}}
	if got := Unexplained("P1", warnings, other); len(got) != 2 {
		t.Fatalf("another product's reason is not this one's: %+v", got)
	}
}

func TestBoxCount(t *testing.T) {
	r := Request{Items: []RequestItem{{ProductRef: "P1", Qty: 3}, {ProductRef: "BOX", Qty: 1, Box: true}}}
	if r.BoxCount() != 1 {
		t.Errorf("box count = %d", r.BoxCount())
	}
}

func TestRepeatWindowIsSixMonths(t *testing.T) {
	if RepeatWindow < 150*24*time.Hour || RepeatWindow > 200*24*time.Hour {
		t.Errorf("the repeat window should be about six months, got %v", RepeatWindow)
	}
}
