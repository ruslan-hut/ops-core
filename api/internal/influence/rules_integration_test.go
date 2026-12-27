package influence

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestRulesTransferAndHistory(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	h := NewHandler(repo, nil)
	for _, tc := range []struct {
		entity TransferEntity
		data   string
	}{
		{TransferSettings, "Налаштування;evalDays;rate.EUR;rate.USD\nmain;21;50;\n"},
		{TransferExamples, "ID прикладу;Посилання;Коментар;Додано;Автор\nsx1;instagram.com/p/a;light;2026-10-25T10:00:00Z;mvp\n"},
	} {
		for _, step := range []struct {
			apply bool
			want  int
		}{{false, 0}, {true, 1}, {true, 0}} {
			plan, err := h.planRules(ctx, tc.entity, []byte(tc.data), "importer", step.apply)
			if err != nil || plan.Applied != step.want {
				t.Fatal(plan, err)
			}
		}
	}
	cur, err := repo.currentSettings(ctx)
	if err != nil || cur.Version != 1 || cur.Before.EvalDays != 14 || cur.Settings.EvalDays != 21 || cur.By != "importer" || cur.At.IsZero() {
		t.Fatal(cur, err)
	}
	_, err = h.planRules(ctx, TransferExamples, []byte("ID прикладу;Посилання;Коментар\nsx1;;updated\n"), "user", true)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.listExamples(ctx)
	if err != nil || len(rows) != 1 || rows[0].URL != "https://instagram.com/p/a" || rows[0].Note != "updated" || rows[0].By != "mvp" {
		t.Fatal(rows, err)
	}
	// Concurrent patches preserve both changes and form an unbroken audit trail.
	var wg sync.WaitGroup
	for k, val := range map[string]string{"graceDays": "0", "startDays": "7"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := repo.changeSettings(ctx, settingsPatch{k: json.RawMessage(val)}, "manager", "", true)
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	cur, err = repo.currentSettings(ctx)
	if err != nil || cur.Version != 3 || cur.Settings.GraceDays != 0 || cur.Settings.StartDays != 7 {
		t.Fatal(cur, err)
	}
	nextDay := time.Now().In(kyivTime).AddDate(0, 0, 1).Format(time.DateOnly)
	p := settingsPatch{"rates": json.RawMessage(`{"EUR":55}`)}
	_, _, err = repo.changeSettings(ctx, p, "NBU", nextDay, true)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = repo.changeSettings(ctx, settingsPatch{"rates": json.RawMessage(`{"EUR":54}`)}, "manager", "", true)
	if err != nil {
		t.Fatal(err)
	}
	s, changed, err := repo.changeSettings(ctx, p, "NBU", nextDay, true)
	if err != nil || changed || s.Rates["EUR"] != 54 {
		t.Fatal(s, err)
	}
}

func TestRulesMemberEndpoints(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	svc := sections.NewService(sections.NewRepo(repo.meta.Database()), nil)
	if _, err := svc.Set(ctx, sections.Influence, nil, []string{"member"}, "owner"); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	router.Use(sections.Require(svc, sections.Influence))
	NewHandler(repo, nil).RulesRoutes(router)
	call := func(method, path, data string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(data))
		r = r.WithContext(httpx.WithClaims(ctx, &httpx.Claims{UserID: "member", Email: "member@example.test"}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call("GET", "/influence/rules", "", 200)
	call("PATCH", "/influence/rules/settings", `{"evalDays":20}`, 200)
	cur, err := repo.currentSettings(ctx)
	if err != nil || cur.By != "member@example.test" {
		t.Fatal(cur, err)
	}
	var history struct{ Revisions []settingsRevision }
	if err = json.Unmarshal([]byte(call("GET", "/influence/rules/history", "", 200)), &history); err != nil || len(history.Revisions) != 1 || history.Revisions[0].Before.EvalDays != 14 || history.Revisions[0].Settings.EvalDays != 20 {
		t.Fatal(history, err)
	}
	var x styleExample
	err = json.Unmarshal([]byte(call("POST", "/influence/rules/examples", `{"url":"instagram.com/p/a","note":"lighting"}`, 201)), &x)
	if err != nil || x.ID == "" {
		t.Fatal(x, err)
	}
	call("DELETE", "/influence/rules/examples/"+x.ID, "", 204)
	n, err := repo.examples().CountDocuments(ctx, bson.M{})
	if err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestPatchRulesChangesAds(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	h := NewHandler(repo, nil)
	router := chi.NewRouter()
	h.RulesRoutes(router)
	router.Get("/influence/ads", h.Ads)
	ad := Ad{ID: "A", Country: "PL", Month: "2026-10", PublishedAt: day("2026-10-01"), Stage: StagePublished, Price: 100, Currency: "EUR", Snaps: []DaySnap{{Day: 7, Views: 700, HasViews: true}, {Day: 14, Views: 1400, HasViews: true}}}
	if err := repo.SaveAd(ctx, ad); err != nil {
		t.Fatal(err)
	}
	read := func(wantDay int, wantViews, wantCost float64) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/influence/ads?month=2026-10&country=PL", nil))
		var response struct {
			Ads     []adView
			Summary adSummary
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Ads) != 1 {
			t.Fatal(w.Code, w.Body.String())
		}
		v := response.Ads[0]
		if v.EvalDate == nil || v.EvalDate.Day() != wantDay || v.MeasuredFact.Views != wantViews || !near(float64(v.Cost), wantCost) || !near(float64(response.Summary.SpentBudget), wantCost) {
			t.Fatal(w.Body.String())
		}
	}
	read(15, 1400, 5057.66)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("PATCH", "/influence/rules/settings", strings.NewReader(`{"evalDays":7,"snapDays":[1,7],"base":"USD","rates":{"USD":40,"EUR":50}}`)))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	read(8, 700, 125)
	got, err := repo.GetAd(ctx, "A")
	if err != nil || len(got.Snaps) != 2 || got.Snaps[1].Views != 1400 || got.Fact.Views != 0 {
		t.Fatal(got, err)
	}
}
