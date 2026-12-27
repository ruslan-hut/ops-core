package influence

import (
	"context"
	"slices"
	"testing"
)

// The pult's «3 плани» section, as the bundle «DARK для OpsCore усе …json»
// carries it (transfer-bundle.ts hands it on as it is), goes in whole:
// every new column lands on the month's row, the order on the month, and the
// same file again changes nothing.
func TestTransferPultPlansSection(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	// The bundle's sections start with a BOM, as the pult writes them.
	section := "\ufeff" + pultPlansHeader + "\n" +
		"2027-01,DE,400000,60000,UAH,20,,3,,,,,,,\n" +
		"2027-01,ES,400000,60000,UAH,20,,2,18,350000,paid,52000,,,\n" +
		"2027-01,GB,400000,60000,UAH,20,0.145,1,15,300000,mixed,45000,12,250000,41000\n" +
		"2027-02,GB,,,UAH,20,,1,,,,,,,\n"

	preview := postTransfer(t, h.TransferPreview, "plans", map[string]string{"file": section})
	commit := postTransfer(t, h.TransferCommit, "plans", map[string]string{"file": section})
	if preview.Create != 4 || commit.Create != 4 || commit.Applied != 2 {
		t.Fatalf("preview %+v, commit %+v", preview, commit)
	}

	jan, err := h.repo.GetPlan(ctx, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"GB", "ES", "DE"}; !slices.Equal(jan.Order, want) {
		t.Errorf("order %v; want %v", jan.Order, want)
	}
	gb := PlanRow{Reach: 400000, Budget: 60000, CPV: 0.145, Count: 20, SCount: 15, SReach: 300000, SFmt: "mixed", SBudget: 45000, FCount: 12, FReach: 250000, FBudget: 41000}
	if jan.Rows["GB"] != gb {
		t.Errorf("GB %+v; want %+v", jan.Rows["GB"], gb)
	}
	if jan.Rows["DE"] != (PlanRow{Reach: 400000, Budget: 60000, Count: 20}) {
		t.Errorf("DE %+v", jan.Rows["DE"])
	}
	if jan.Currency != "UAH" {
		t.Errorf("currency %q", jan.Currency)
	}

	again := postTransfer(t, h.TransferCommit, "plans", map[string]string{"file": section})
	if again.Applied != 0 || again.Unchanged != 4 {
		t.Errorf("the same section twice: %+v", again)
	}

	// A hand-typed fact the file leaves empty stays.
	if err := h.repo.PatchPlanRow(ctx, "2027-02", "GB", map[string]any{"fReach": 1000.0}, "UAH", "t", jan.CreatedAt.UTC()); err != nil {
		t.Fatal(err)
	}
	postTransfer(t, h.TransferCommit, "plans", map[string]string{"file": section})
	feb, err := h.repo.GetPlan(ctx, "2027-02")
	if err != nil {
		t.Fatal(err)
	}
	if feb.Rows["GB"].FReach != 1000 || feb.Rows["GB"].Count != 20 {
		t.Errorf("February GB %+v", feb.Rows["GB"])
	}
}
