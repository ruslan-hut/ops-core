package influence

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

func TestCountryPartnersLifecycle(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	if err := repo.SaveCountry(ctx, Country{Code: "UA"}); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(repo, nil)
	const header = "ID партнера;Країна;Партнер;Магазин;Контакт;Повідомили;Дата повідомлення;Додано\n"
	const row = "cp1;UA;Name;A;так;так;2026-10-27T12:15:00Z;2026-10-25\n"
	for _, tc := range []struct {
		apply                       bool
		created, unchanged, applied int
	}{
		{false, 1, 1, 0}, {true, 1, 1, 1}, {true, 0, 2, 0},
	} {
		p, err := h.planCountryPartners(ctx, []byte(header+row+row), tc.apply)
		if err != nil || p.Create != tc.created || p.Unchanged != tc.unchanged || p.Applied != tc.applied {
			t.Fatalf("transfer: %+v, %v", p, err)
		}
	}
	p, err := h.planCountryPartners(ctx, []byte(header+"cp1;;;Changed;;;;\n"), true)
	if err != nil || p.Update != 1 {
		t.Fatalf("partial transfer: %+v, %v", p, err)
	}

	accessRepo := sections.NewRepo(repo.partners.Database())
	if err := accessRepo.Put(ctx, sections.Rule{Key: sections.Influence, UserIDs: []string{"marketing"}}); err != nil {
		t.Fatal(err)
	}
	access := sections.NewService(accessRepo, nil)
	if err := access.Load(ctx); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Use(sections.Require(access, sections.Influence))
	path := "/influence/countries/{code}/partners"
	r.Get(path, h.CountryPartners)
	r.Post(path, h.CountryPartners)
	r.Patch(path+"/{id}", h.CountryPartners)
	r.Delete(path+"/{id}", h.CountryPartners)
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/influence/countries/"+path, strings.NewReader(body))
		r.ServeHTTP(w, req.WithContext(httpx.WithClaims(ctx, &httpx.Claims{UserID: "marketing"})))
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var created countryPartner
	if err := json.Unmarshal(call("POST", "UA/partners", `{"shop":"Only shop"}`, 201), &created); err != nil {
		t.Fatal(err)
	}
	call("POST", "UA/partners", `{"name":" "}`, 422)
	call("PATCH", "PL/partners/cp1", `{"contact":false}`, 404)
	call("DELETE", "PL/partners/cp1", "", 404)
	var rows []countryPartner
	if err := json.Unmarshal(call("GET", "UA/partners", "", 200), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != "cp1" || rows[0].Shop != "Changed" || rows[0].Name != "Name" || !rows[0].Contact || rows[0].NotifiedAt != "2026-10-27T12:15:00.000Z" {
		t.Fatalf("list: %+v", rows)
	}
	var updated countryPartner
	if err := json.Unmarshal(call("PATCH", "UA/partners/cp1", `{"notified":false}`, 200), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Notified || updated.NotifiedAt != "" {
		t.Fatalf("unmark: %+v", updated)
	}
	call("DELETE", "UA/partners/"+created.ID, "", 204)
	call("DELETE", "UA/partners/"+created.ID, "", 404)
}
