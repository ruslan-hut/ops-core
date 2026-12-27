package influence

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
)

// adsRouter mounts the ad routes the screen calls, so path ids resolve.
func adsRouter(h *Handler) http.Handler {
	r := chi.NewRouter()
	r.Get("/influence/ads", h.Ads)
	r.Post("/influence/ads", h.CreateAd)
	r.Put("/influence/ads/{id}", h.UpdateAd)
	r.Delete("/influence/ads/{id}", h.CancelAd)
	r.Post("/influence/ads/{id}/extra", h.AddExtra)
	r.Post("/influence/ads/{id}/decide", h.DecideExtra)
	r.Post("/influence/ads/{id}/page-ok", h.ResolvePage)
	return r
}

func call(t *testing.T, srv http.Handler, method, path string, body any, want int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, httptest.NewRequest(method, path, &buf))
	if w.Code != want {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	return w.Body.Bytes()
}

type listed struct {
	Ads []struct {
		Ad
		MovedOut bool         `json:"movedOut"`
		Package  *PackageInfo `json:"package"`
	} `json:"ads"`
	Summary adSummary `json:"summary"`
}

func listMonth(t *testing.T, srv http.Handler, month string) listed {
	t.Helper()
	var out listed
	if err := json.Unmarshal(call(t, srv, http.MethodGet, "/influence/ads?month="+month, nil, http.StatusOK), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func fees(t *testing.T, r *Repo, pkg string) map[string]float64 {
	t.Helper()
	ads, err := r.ListAds(context.Background(), AdQuery{PackageIDs: []string{pkg}})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, a := range ads {
		if a.Live() {
			out[a.ID] = a.Fee
		}
	}
	return out
}

func allFees(t *testing.T, got map[string]float64, n int, want float64, when string) {
	t.Helper()
	if len(got) != n {
		t.Fatalf("%s: live ads = %d, want %d (%v)", when, len(got), n, got)
	}
	for id, f := range got {
		if f != want {
			t.Errorf("%s: fee of %s = %v, want %v", when, id, f, want)
		}
	}
}

// A package of three for 9000, as the pult's pkgDecide divides it: created
// in one call with 3000 each; two extras wait without a share; confirming
// the first divides over every live ad, the second pending one included —
// five at 1800; rejecting the second leaves four at 2250.
func TestPackageExtraDecide(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if err := h.repo.SaveBlogger(ctx, Blogger{ID: "BL1", Handle: "olena", Country: "PL"}); err != nil {
		t.Fatal(err)
	}
	srv := adsRouter(h)

	var first Ad
	body := call(t, srv, http.MethodPost, "/influence/ads", map[string]any{
		"bloggerId": "BL1", "month": "2026-12", "plannedDate": "2026-12-20", "planFrom": "2026-12-05",
		"brandPage": PageWorld, "expectedViews": 20000, "count": 3, "packageTotal": 9000,
	}, http.StatusCreated)
	if err := json.Unmarshal(body, &first); err != nil {
		t.Fatal(err)
	}
	if first.PackageID != first.ID {
		t.Fatalf("the package is not named by its first ad: %+v", first)
	}
	allFees(t, fees(t, h.repo, first.ID), 3, 3000, "created")

	var extra, second Ad
	if err := json.Unmarshal(call(t, srv, http.MethodPost, "/influence/ads/"+first.ID+"/extra", nil, http.StatusCreated), &extra); err != nil {
		t.Fatal(err)
	}
	if !extra.Extra || extra.ExtraState != ExtraPending || extra.Fee != 0 || extra.Month != "2026-12" {
		t.Errorf("extra = %+v", extra)
	}
	if err := json.Unmarshal(call(t, srv, http.MethodPost, "/influence/ads/"+first.ID+"/extra", nil, http.StatusCreated), &second); err != nil {
		t.Fatal(err)
	}
	if got := fees(t, h.repo, first.ID); got[first.ID] != 3000 || got[extra.ID] != 0 || got[second.ID] != 0 {
		t.Errorf("a pending extra moved the price: %v", got)
	}
	list := listMonth(t, srv, "2026-12")
	if p := list.Ads[0].Package; p == nil || p.Planned != 3 || p.Extra != 2 || p.Pending != 2 || p.Counted != 5 {
		t.Errorf("package on the list = %+v", p)
	}
	if list.Summary.PlannedBudget != 9000 {
		t.Errorf("planned budget = %v, want 9000 (a pending extra costs nothing yet)", list.Summary.PlannedBudget)
	}

	var decided struct {
		Package PackageInfo `json:"package"`
		Share   float64     `json:"share"`
	}
	if err := json.Unmarshal(call(t, srv, http.MethodPost, "/influence/ads/"+extra.ID+"/decide", map[string]bool{"ok": true}, http.StatusOK), &decided); err != nil {
		t.Fatal(err)
	}
	if decided.Share != 1800 || decided.Package.Counted != 5 || decided.Package.Pending != 1 {
		t.Errorf("decide = %+v", decided)
	}
	allFees(t, fees(t, h.repo, first.ID), 5, 1800, "after confirming the first")
	if list := listMonth(t, srv, "2026-12"); list.Summary.PlannedBudget != 9000 {
		t.Errorf("planned budget = %v, want 9000", list.Summary.PlannedBudget)
	}
	call(t, srv, http.MethodPost, "/influence/ads/"+extra.ID+"/decide", map[string]bool{"ok": true}, http.StatusConflict)
	call(t, srv, http.MethodPost, "/influence/ads/"+first.ID+"/decide", map[string]bool{"ok": true}, http.StatusConflict)

	call(t, srv, http.MethodPost, "/influence/ads/"+second.ID+"/decide", map[string]bool{"ok": false}, http.StatusOK)
	rejected, _ := h.repo.GetAd(ctx, second.ID)
	if rejected.Stage != StageCanceled || rejected.ExtraState != ExtraRejected {
		t.Errorf("rejected = %+v", rejected)
	}
	allFees(t, fees(t, h.repo, first.ID), 4, 2250, "after rejecting the second")
}

// Cancelling an ad of a package leaves the others' prices alone, as in the
// pult: three at 2000, one cancelled, two at 2000 and 4000 in the sums.
func TestPackageCancelKeepsPrices(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	if err := h.repo.SaveBlogger(ctx, Blogger{ID: "BL1", Handle: "olena", Country: "PL"}); err != nil {
		t.Fatal(err)
	}
	srv := adsRouter(h)
	var first Ad
	if err := json.Unmarshal(call(t, srv, http.MethodPost, "/influence/ads", map[string]any{
		"bloggerId": "BL1", "month": "2026-12", "count": 3, "packageTotal": 6000,
	}, http.StatusCreated), &first); err != nil {
		t.Fatal(err)
	}
	allFees(t, fees(t, h.repo, first.ID), 3, 2000, "created")

	call(t, srv, http.MethodDelete, "/influence/ads/"+first.ID, nil, http.StatusNoContent)
	allFees(t, fees(t, h.repo, first.ID), 2, 2000, "after cancelling one")
	if list := listMonth(t, srv, "2026-12"); list.Summary.PlannedBudget != 4000 {
		t.Errorf("planned budget = %v, want 4000", list.Summary.PlannedBudget)
	}
}

// Two decisions at once on one package must each see the other: the lock
// keeps the split from being made over a stale count.
func TestDecisionsRaceUnderTheLock(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	_ = h.repo.SaveBlogger(ctx, Blogger{ID: "BL1", Handle: "olena", Country: "PL"})
	srv := adsRouter(h)
	var first Ad
	_ = json.Unmarshal(call(t, srv, http.MethodPost, "/influence/ads", map[string]any{
		"bloggerId": "BL1", "month": "2026-12", "count": 2, "packageTotal": 8000,
	}, http.StatusCreated), &first)
	var ids []string
	for range 2 {
		var x Ad
		_ = json.Unmarshal(call(t, srv, http.MethodPost, "/influence/ads/"+first.ID+"/extra", nil, http.StatusCreated), &x)
		ids = append(ids, x.ID)
	}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/influence/ads/"+id+"/decide", bytes.NewBufferString(`{"ok":true}`)))
		}()
	}
	wg.Wait()
	for id, f := range fees(t, h.repo, first.ID) {
		if f != 2000 {
			t.Errorf("fee of %s = %v, want 2000", id, f)
		}
	}
}

// An ad whose plan moves into the next month: counted there, a grey row in
// the month it left, and the sums of the two months never hold it twice.
func TestMovedAdShowsInBothMonths(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	_ = h.repo.SaveBlogger(ctx, Blogger{ID: "BL1", Handle: "olena", Country: "PL"})
	srv := adsRouter(h)
	var a Ad
	_ = json.Unmarshal(call(t, srv, http.MethodPost, "/influence/ads", map[string]any{
		"bloggerId": "BL1", "month": "2026-11", "plannedDate": "2026-11-30", "fee": 1000, "expectedViews": 10000,
	}, http.StatusCreated), &a)
	stay := Ad{ID: "stay", BloggerID: "BL1", Country: "PL", Month: "2026-11", Stage: StagePlanned, Fee: 500, ExpectedViews: 5000}
	if err := h.repo.SaveAd(ctx, stay); err != nil {
		t.Fatal(err)
	}

	// The card's save carries no month: the server moves it, as the pult does.
	call(t, srv, http.MethodPut, "/influence/ads/"+a.ID, map[string]any{
		"bloggerId": "BL1", "stage": StagePlanned, "plannedDate": "2026-12-10", "fee": 1000, "expectedViews": 10000,
	}, http.StatusOK)
	moved, _ := h.repo.GetAd(ctx, a.ID)
	if moved.Month != "2026-12" || moved.MovedFrom != "2026-11" || moved.MovedAt == nil {
		t.Fatalf("moved = month %s from %s at %v", moved.Month, moved.MovedFrom, moved.MovedAt)
	}

	nov, dec := listMonth(t, srv, "2026-11"), listMonth(t, srv, "2026-12")
	if len(nov.Ads) != 2 || nov.Ads[1].ID != a.ID || !nov.Ads[1].MovedOut || nov.Ads[0].MovedOut {
		t.Errorf("November rows = %+v", nov.Ads)
	}
	if nov.Summary.Ads != 1 || nov.Summary.PlannedBudget != 500 || nov.Summary.Table.Ads != 1 {
		t.Errorf("November counts the moved ad: %+v", nov.Summary)
	}
	if len(dec.Ads) != 1 || dec.Ads[0].MovedOut || dec.Summary.PlannedBudget != 1000 {
		t.Errorf("December = %+v / %+v", dec.Ads, dec.Summary)
	}
	year := listMonth(t, srv, "2026")
	if len(year.Ads) != 2 || year.Summary.PlannedBudget != 1500 {
		t.Errorf("the year holds it twice: %d rows, budget %v", len(year.Ads), year.Summary.PlannedBudget)
	}

	// A table save sends the month it shows: no move. Moving back clears it.
	call(t, srv, http.MethodPut, "/influence/ads/"+a.ID, map[string]any{
		"bloggerId": "BL1", "month": "2026-12", "stage": StagePlanned, "plannedDate": "2026-12-10", "fee": 1200, "expectedViews": 10000,
	}, http.StatusOK)
	if got, _ := h.repo.GetAd(ctx, a.ID); got.Month != "2026-12" || got.MovedFrom != "2026-11" {
		t.Errorf("a table save moved it: %+v", got)
	}
	call(t, srv, http.MethodPut, "/influence/ads/"+a.ID, map[string]any{
		"bloggerId": "BL1", "stage": StagePlanned, "plannedDate": "2026-11-28", "fee": 1200, "expectedViews": 10000,
	}, http.StatusOK)
	if got, _ := h.repo.GetAd(ctx, a.ID); got.Month != "2026-11" || got.MovedFrom != "" || got.MovedAt != nil {
		t.Errorf("moved back = %+v", got)
	}
}

// «Вирішено» on the wrong-page flag hides it on the list.
func TestResolvePage(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	_ = h.repo.SaveBlogger(ctx, Blogger{ID: "BL1", Handle: "olena", Country: "PL"})
	srv := adsRouter(h)
	ad := Ad{ID: "AD1", BloggerID: "BL1", Country: "PL", Month: "2026-11", Stage: StagePublished, TagPage: "brand"}
	if err := h.repo.SaveAd(ctx, ad); err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Ads []struct {
			PageIssue *PageIssue `json:"pageIssue"`
		} `json:"ads"`
	}
	_ = json.Unmarshal(call(t, srv, http.MethodGet, "/influence/ads?month=2026-11", nil, http.StatusOK), &raw)
	if raw.Ads[0].PageIssue == nil || raw.Ads[0].PageIssue.Expected != PageWorld {
		t.Fatalf("page issue = %+v", raw.Ads[0].PageIssue)
	}
	call(t, srv, http.MethodPost, "/influence/ads/AD1/page-ok", nil, http.StatusOK)
	raw.Ads = nil
	_ = json.Unmarshal(call(t, srv, http.MethodGet, "/influence/ads?month=2026-11", nil, http.StatusOK), &raw)
	if raw.Ads[0].PageIssue != nil {
		t.Errorf("resolved flag still listed: %+v", raw.Ads[0].PageIssue)
	}
	call(t, srv, http.MethodPost, "/influence/ads/AD1/page-ok", nil, http.StatusConflict)
}
