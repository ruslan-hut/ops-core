package influence

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// A period budget lands in its months' plans and nowhere else; a month
// corrected by hand keeps the correction until the period is saved again.
func TestQuarterSpreadsIntoPlans(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	srv := goalsRouter(h)
	ctx := context.Background()

	call(t, srv, http.MethodPut, "/influence/plans/2026-11", planReq{
		Currency: "EUR", Goals: "november", Rows: map[string]PlanRow{"UA": {Reach: 5, Budget: 7}, "PL": {Reach: 900, Budget: 1}},
	}, http.StatusOK)
	body := quarterReq{Country: "PL", From: "2026-10", To: "2026-12", Total: 32000}
	call(t, srv, http.MethodPost, "/influence/quarters", body, http.StatusOK)

	month := func(m string) Plan {
		t.Helper()
		p, err := h.repo.GetPlan(ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := month("2026-10"); p.Currency != "UAH" || p.Rows["PL"] != (PlanRow{Budget: 10667}) || p.CreatedAt == nil {
		t.Errorf("a new month = %+v", p)
	}
	// No target price: the month's own views stay, and so does its currency.
	if p := month("2026-11"); p.Currency != "EUR" || p.Goals != "november" ||
		p.Rows["UA"] != (PlanRow{Reach: 5, Budget: 7}) || p.Rows["PL"] != (PlanRow{Reach: 900, Budget: 10667 / DefaultRulesSettings().Rates["EUR"]}) {
		t.Errorf("an existing month = %+v", p)
	}

	call(t, srv, http.MethodPut, "/influence/plans/2026-12", planReq{
		Currency: "UAH", Rows: map[string]PlanRow{"PL": {Budget: 20000}},
	}, http.StatusOK)
	var list struct {
		Quarters []quarterView `json:"quarters"`
	}
	if err := json.Unmarshal(call(t, srv, http.MethodGet, "/influence/quarters", nil, http.StatusOK), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Quarters) != 1 || list.Quarters[0].Total != 32000 || month("2026-12").Rows["PL"].Budget != 20000 {
		t.Errorf("after a hand correction: %+v", list.Quarters)
	}

	body.Total, body.CPV = 30000, 0.2
	call(t, srv, http.MethodPost, "/influence/quarters", body, http.StatusOK)
	if got := month("2026-12").Rows["PL"]; got != (PlanRow{Budget: 10000, CPV: 0.2, Reach: 50000}) {
		t.Errorf("saved again = %+v", got)
	}
	rows, err := h.repo.ListQuarters(ctx)
	if err != nil || len(rows) != 1 {
		t.Errorf("the same period twice: %d rows, %v", len(rows), err)
	}
}

func TestCountryNotesByMonthAndYear(t *testing.T) {
	srv := goalsRouter(NewHandler(testRepo(t), nil))
	put := func(path, text string) {
		t.Helper()
		call(t, srv, http.MethodPut, "/influence/country-notes/"+path, map[string]string{"text": text}, http.StatusOK)
	}
	put("2026-11/pl", " later ")
	put("2026-10/PL", "first")
	put("2026-10/PL", "")
	put("2027-01/PL", "next year")

	list := func(period string) []CountryNote {
		t.Helper()
		var out struct {
			Notes []CountryNote `json:"notes"`
		}
		if err := json.Unmarshal(call(t, srv, http.MethodGet, "/influence/country-notes?month="+period, nil, http.StatusOK), &out); err != nil {
			t.Fatal(err)
		}
		return out.Notes
	}
	if n := list("2026-10"); len(n) != 1 || n[0].Text != "" || n[0].UpdatedAt == nil {
		t.Errorf("a cleared comment = %+v", n)
	}
	if n := list("2026"); len(n) != 2 || n[0].Month != "2026-10" || n[1].Text != "later" {
		t.Errorf("the year = %+v", n)
	}
}

// Both files go in once, and a transferred period budget does not divide
// itself over the plans: they come with their own file.
func TestTransferGoalFilesAreRepeatable(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if err := h.repo.SavePlan(ctx, Plan{Month: "2026-10", Currency: "UAH", Rows: map[string]PlanRow{"PL": {Budget: 5}}}); err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func(bool) (TransferPlan, error){
		"quarters": func(apply bool) (TransferPlan, error) { return h.planQuarters(ctx, []byte(quartersCSV), apply) },
		"comments": func(apply bool) (TransferPlan, error) { return h.planCountryNotes(ctx, []byte(countryNotesCSV), apply) },
	} {
		preview, err := run(false)
		if err != nil || preview.Create != 1 || preview.Applied != 0 {
			t.Errorf("%s preview: %+v, %v", name, preview, err)
		}
		first, err := run(true)
		if err != nil || first.Create != 1 || first.Applied != 1 {
			t.Errorf("%s first run: %+v, %v", name, first, err)
		}
		again, err := run(true)
		if err != nil || again.Unchanged != 1 || again.Applied != 0 {
			t.Errorf("%s second run: %+v, %v", name, again, err)
		}
	}
	p, err := h.repo.GetPlan(ctx, "2026-10")
	if err != nil || p.Rows["PL"].Budget != 5 {
		t.Errorf("the plan moved: %+v, %v", p, err)
	}
}
