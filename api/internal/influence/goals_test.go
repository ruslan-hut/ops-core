package influence

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestCountBloggers(t *testing.T) {
	all, out := countBloggers([]Ad{
		{BloggerID: "a", Stage: StagePublished}, {BloggerID: "a", Stage: StageEvaluated},
		{BloggerID: "b"}, {BloggerID: "c", Stage: StageCanceled}, {BloggerID: "d", Kind: KindContent, Stage: StagePublished},
	})
	if all != 2 || out != 1 {
		t.Fatalf("got %d, %d", all, out)
	}
}

func TestGoalsPatchAndTotals(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	h := NewHandler(repo, nil)
	r := chi.NewRouter()
	r.Patch("/plans/{month}/rows/{country}", h.PatchGoal)
	r.Get("/goals", h.AdGoals)
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s %s %s: %d %s", method, path, body, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	if err := repo.SavePlan(ctx, Plan{Month: "2026-12", Currency: "UAH", Goals: "keep",
		Rows: map[string]PlanRow{"PL": {Reach: 100, Budget: 50, CPV: 0.3}}}); err != nil {
		t.Fatal(err)
	}
	call("PATCH", "/plans/2026-12/rows/pl", `{"reach":200}`, 200)
	call("PATCH", "/plans/2026-12/rows/ES", `{"reach":1000,"budget":100}`, 200)
	call("PATCH", "/plans/2026-12/rows/UA", `{"budget":70}`, 200)
	call("PATCH", "/plans/2026-12/rows/UA", `{"budget":null}`, 200)
	for _, bad := range []string{`{}`, `{"cpv":1}`, `{"reach":-1}`} {
		call("PATCH", "/plans/2026-12/rows/PL", bad, 422)
	}
	call("PATCH", "/plans/2026/rows/PL", `{"reach":1}`, 422)
	call("PATCH", "/plans/2026-12/rows/POL", `{"reach":1}`, 422)
	call("PATCH", "/plans/2027-01/rows/PL", `{"reach":5}`, 200)

	p, err := repo.GetPlan(ctx, "2026-12")
	if err != nil || p.Goals != "keep" || p.Rows["PL"] != (PlanRow{Reach: 200, Budget: 50, CPV: 0.3}) || p.Rows["UA"] != (PlanRow{}) {
		t.Fatalf("plan: %+v, %v", p, err)
	}
	if next, err := repo.GetPlan(ctx, "2027-01"); err != nil || next.Currency == "" || next.CreatedAt == nil {
		t.Fatalf("new month: %+v, %v", next, err)
	}
	if err := repo.SaveAd(ctx, Ad{ID: "1", BloggerID: "b", Country: "PL", Month: "2026-12", Stage: StagePublished}); err != nil {
		t.Fatal(err)
	}

	var got struct {
		PlanCurrency string  `json:"planCurrency"`
		UpdatedAt    *string `json:"updatedAt"`
		Rows         []goalRow
		Total        goalRow
	}
	if err := json.Unmarshal(call("GET", "/goals?month=2026-12", "", 200), &got); err != nil {
		t.Fatal(err)
	}
	if got.PlanCurrency != "UAH" || got.UpdatedAt == nil || len(got.Rows) != 3 {
		t.Fatalf("goals: %+v", got)
	}
	if got.Total.GoalViews != 1200 || got.Total.PlanBudget != 150 || got.Total.Bloggers != 1 || got.Total.OutBloggers != 1 {
		t.Errorf("total: %+v", got.Total)
	}
	for _, row := range got.Rows {
		if row.Country == "PL" && (row.PlanBudget != 50 || row.PlanCPV != 0.25) {
			t.Errorf("PL: %+v", row)
		}
	}
}
