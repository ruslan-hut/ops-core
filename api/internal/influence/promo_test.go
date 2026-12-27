package influence

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A return is an ordinary row with negative numbers: a period's total nets
// it out by itself, and nothing in the sum subtracts (P10).
func TestSumPromoSalesNetsReturnsOut(t *testing.T) {
	rows := []PromoSale{
		{Kind: SaleDocument, Revenue: 5000, Cost: 2000},
		{Kind: SaleDocument, Revenue: 3000, Cost: 1200},
		{Kind: ReturnDocument, Revenue: -5000, Cost: -2000},
		{Kind: SaleDocument, Revenue: 9999, Cost: 1, Retired: true},
	}

	got := SumPromoSales(rows)
	if !near(got.Revenue, 3000) || !near(got.Cost, 1200) || !near(got.Profit, 1800) {
		t.Fatalf("got %+v", got)
	}
	if got.Documents != 3 || got.Returns != 1 {
		t.Errorf("counts: %d documents, %d returns", got.Documents, got.Returns)
	}
	// A document 1C marked deleted drops out of every total.
	if got.Revenue > 3000 {
		t.Error("a retired document still counted")
	}
}

func TestPromoSaleProfit(t *testing.T) {
	if got := (PromoSale{Revenue: 5000, Cost: 2000}).Profit(); !near(got, 3000) {
		t.Errorf("profit = %v, want 3000", got)
	}
	// A return's profit is negative, which is what makes a period net out.
	if got := (PromoSale{Kind: ReturnDocument, Revenue: -5000, Cost: -2000}).Profit(); !near(got, -3000) {
		t.Errorf("profit = %v, want -3000", got)
	}
}

func TestROMIValue(t *testing.T) {
	// 4500 of profit against 3000 of ads: half as much again.
	got, ok := ROMIValue(4500, 3000)
	if !ok || !near(got, 50) {
		t.Errorf("romi = %v (%v), want 50", got, ok)
	}
	// Less profit than the ads cost is a negative return, not "no answer".
	got, ok = ROMIValue(1500, 3000)
	if !ok || !near(got, -50) {
		t.Errorf("romi = %v (%v), want -50", got, ok)
	}
	// Nothing spent is a different answer from a zero return.
	if _, ok := ROMIValue(1000, 0); ok {
		t.Error("with no ad cost there is nothing to divide by")
	}
}

// The period is inclusive of its last day: a period written as 01–30 means
// the whole of the 30th, not up to its midnight.
func TestPeriodIsInclusive(t *testing.T) {
	r := requestWithQuery("from=2026-09-01&to=2026-09-30")

	from, to, ok := periodOf(r)
	if !ok {
		t.Fatal("a well-formed period should be accepted")
	}
	if from.Format(time.DateOnly) != "2026-09-01" {
		t.Errorf("from = %v", from)
	}
	sale := time.Date(2026, 9, 30, 18, 0, 0, 0, time.UTC)
	if sale.After(to) {
		t.Errorf("a sale at six in the evening on the last day fell outside the period (to = %v)", to)
	}
}

func TestPeriodRefusesNonsense(t *testing.T) {
	if _, _, ok := periodOf(requestWithQuery("from=2026-09-30&to=2026-09-01")); ok {
		t.Error("a period that ends before it starts should be refused")
	}
	if _, _, ok := periodOf(requestWithQuery("from=вересень")); ok {
		t.Error("a date that is not a date should be refused")
	}
}

// requestWithQuery is a bare request carrying only a query string.
func requestWithQuery(query string) *http.Request {
	return httptest.NewRequest(http.MethodGet, "/influence/romi?"+query, nil)
}
