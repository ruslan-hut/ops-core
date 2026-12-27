package influence

import "testing"

func TestNormMarkets(t *testing.T) {
	got := NormMarkets([]string{" ua ", "EU", "ua", "", "gb"})
	want := []string{"UA", "EU", "GB"}

	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestKnownCodes(t *testing.T) {
	if !KnownStatus(StatusPhasingOut) || KnownStatus("Основний асортимент") {
		t.Error("lifecycle codes are the four 1C exposes, not the card's Статус")
	}
	if !KnownCert(CertNotRequired) || KnownCert("yes") {
		t.Error("certification states are the three 1C exposes")
	}
}

func TestStockLow(t *testing.T) {
	if !(Stock{Free: 5, ThreeWeeks: 20}).Low() {
		t.Error("free under the minimum is low")
	}
	if (Stock{Free: 20, ThreeWeeks: 20}).Low() {
		t.Error("free equal to the minimum is not low")
	}
	if (Stock{Free: 0, ThreeWeeks: 0}).Low() {
		t.Error("no minimum means no warning")
	}
}

func TestStockIDPairsProductAndWarehouse(t *testing.T) {
	if StockID("P", "W") == StockID("P", "W2") {
		t.Error("a product's stock is one row per warehouse")
	}
}
