package influence

import (
	"context"
	"slices"
	"testing"
	"time"
)

// A month the file names is the month's whole table: a country the pult
// removed with × goes here too, its hand-typed fact with it. A month the file
// doesn't name, the period budgets and the team's notes stay as they are.
func TestTransferPlansDropsCountriesTheMonthLeftOut(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	dec := Plan{Month: "2026-12", Currency: "UAH", CreatedAt: &now, Order: []string{"UA", "ES", "PL", "FR"}, Rows: map[string]PlanRow{
		"ES": {Count: 40, Reach: 266667, Budget: 40000},
		"PL": {Count: 40, Reach: 266667, Budget: 40000},
		"UA": {Budget: 17000, FBudget: 5000},
		"FR": {Budget: 26333},
	}}
	jan := Plan{Month: "2027-01", Currency: "UAH", CreatedAt: &now, Order: []string{"UA", "ES"}, Rows: map[string]PlanRow{
		"ES": {Budget: 40000},
		"UA": {Budget: 17000},
	}}
	for _, p := range []Plan{dec, jan} {
		if err := h.repo.SavePlan(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	quarter := Quarter{ID: "2026-12-2027-02-UA", Country: "UA", Months: []string{"2026-12", "2027-01", "2027-02"}, Total: 51000, Currency: "UAH"}
	if err := h.repo.SaveQuarter(ctx, quarter); err != nil {
		t.Fatal(err)
	}
	if err := h.repo.SaveCountryNote(ctx, CountryNote{ID: "2026-12_UA", Month: "2026-12", Country: "UA", Text: "пауза"}); err != nil {
		t.Fatal(err)
	}

	file := "Місяць,Країна,Перегляди,Бюджет,Валюта\n" +
		"2026-12,ES,266667,40000,UAH\n" +
		"2026-12,PL,266667,40000,UAH\n"

	preview := postTransfer(t, h.TransferPreview, "plans", map[string]string{"file": file})
	if preview.Delete != 2 || preview.DeletedFacts != 1 || preview.Unchanged != 2 || preview.Applied != 0 {
		t.Fatalf("preview %+v", preview)
	}
	var deleted []string
	for _, r := range preview.Rows {
		if r.Action == ActionDelete {
			deleted = append(deleted, r.Key)
		}
	}
	if want := []string{"2026-12 FR", "2026-12 UA"}; !slices.Equal(deleted, want) {
		t.Errorf("deleted %v; want %v", deleted, want)
	}
	if got, err := h.repo.GetPlan(ctx, "2026-12"); err != nil || len(got.Rows) != 4 || len(got.Order) != 4 {
		t.Fatalf("a preview wrote: %+v, %v", got, err)
	}

	commit := postTransfer(t, h.TransferCommit, "plans", map[string]string{"file": file})
	if commit.Delete != 2 || commit.DeletedFacts != 1 || commit.Applied != 1 {
		t.Fatalf("commit %+v", commit)
	}
	got, err := h.repo.GetPlan(ctx, "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 2 || got.Rows["ES"] != dec.Rows["ES"] || got.Rows["PL"] != dec.Rows["PL"] {
		t.Errorf("December rows %+v", got.Rows)
	}
	if want := []string{"ES", "PL"}; !slices.Equal(got.Order, want) {
		t.Errorf("December order %v; want %v", got.Order, want)
	}

	if got, err := h.repo.GetPlan(ctx, "2027-01"); err != nil || len(got.Rows) != 2 || !slices.Equal(got.Order, jan.Order) {
		t.Errorf("January, not in the file, changed: %+v, %v", got, err)
	}
	quarters, err := h.repo.ListQuarters(ctx)
	if err != nil || len(quarters) != 1 || quarters[0].Total != quarter.Total {
		t.Errorf("quarters %+v, %v", quarters, err)
	}
	notes, err := h.repo.ListCountryNotes(ctx, []string{"2026-12"})
	if err != nil || len(notes) != 1 || notes[0].Text != "пауза" {
		t.Errorf("notes %+v, %v", notes, err)
	}

	again := postTransfer(t, h.TransferCommit, "plans", map[string]string{"file": file})
	if again.Delete != 0 || again.Applied != 0 || again.Unchanged != 2 {
		t.Errorf("the same file twice: %+v", again)
	}
}
