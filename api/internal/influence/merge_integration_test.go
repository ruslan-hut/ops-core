package influence

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// putBlogger runs PUT /influence/bloggers/{id} through the handler.
func putBlogger(t *testing.T, h *Handler, id, query string, body bloggerReq) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPut, "/influence/bloggers/"+id+query, strings.NewReader(string(raw)))
	rc := chi.NewRouteContext()
	rc.URLParams.Add("id", id)
	ctx := context.WithValue(r.Context(), chi.RouteCtxKey, rc)
	ctx = httpx.WithClaims(ctx, &httpx.Claims{Email: "manager@opscore.local"})
	w := httptest.NewRecorder()
	h.UpdateBlogger(w, r.WithContext(ctx))
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func mergeFixture(t *testing.T, srcPromo, dstPromo string) (*Repo, *Handler, *PersonalCipher) {
	t.Helper()
	r := testRepo(t)
	cipher, err := NewPersonalCipher("ZGV2LW9ubHkta2V5LWZvci1sb2NhbC13b3JrLTMyYiE=")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sealed, err := cipher.Seal(`{"name":"Олена","city":"Kraków","addr":"ul. Długa 1"}`, "BLsrc")
	if err != nil {
		t.Fatal(err)
	}
	shipAt := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, b := range []Blogger{
		{ID: "BLsrc", Handle: "olena_old", Country: "PL", AvgViews: 7000, PromoCode: srcPromo, ShipEnc: sealed, ShipAt: &shipAt},
		{ID: "BLdst", Handle: "olena", Country: "UA", Followers: 4800, PromoCode: dstPromo},
	} {
		if err := r.SaveBlogger(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []Ad{
		{ID: "AD1", BloggerID: "BLsrc", Month: "2026-10", Stage: StagePublished},
		{ID: "AD2", BloggerID: "BLsrc", Month: "2026-11", Stage: StagePlanned},
		{ID: "AD3", BloggerID: "BLdst", Month: "2026-11", Stage: StagePlanned},
	} {
		if err := r.SaveAd(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SaveRequest(ctx, Request{ID: "INF-000001", BloggerID: "BLsrc", Status: "draft"}); err != nil {
		t.Fatal(err)
	}
	return r, NewHandler(r, cipher), cipher
}

// Renaming onto a taken handle asks first (409 with what would move), and
// with ?merge=1 folds the card in: ads, parcels, promo code, delivery details
// and the old handle all land on the target, and the source is archived with
// a pointer, not deleted.
func TestRenameOntoTakenHandleMerges(t *testing.T) {
	r, h, cipher := mergeFixture(t, "OLENA10", "")
	ctx := context.Background()
	req := bloggerReq{Handle: "@olena", Country: "PL", AvgViews: 7000, PromoCode: "OLENA10", Name: "Олена К."}

	w, body := putBlogger(t, h, "BLsrc", "", req)
	if w.Code != http.StatusConflict || body["code"] != "handle_taken" {
		t.Fatalf("without merge: %d %v", w.Code, body)
	}
	det, _ := body["details"].(map[string]any)
	if det["bloggerId"] != "BLdst" || det["ads"] != float64(2) || det["requests"] != float64(1) {
		t.Fatalf("details = %v", det)
	}
	if src, _ := r.GetBlogger(ctx, "BLsrc"); src.Archived || src.Handle != "olena_old" {
		t.Fatalf("asking changed the source: %+v", src)
	}

	w, body = putBlogger(t, h, "BLsrc", "?merge=1", req)
	if w.Code != http.StatusOK {
		t.Fatalf("merge: %d %v", w.Code, body)
	}
	if body["id"] != "BLdst" || strings.Contains(w.Body.String(), "ship_enc") || strings.Contains(w.Body.String(), "Długa") {
		t.Fatalf("answer leaks or is not the target: %s", w.Body.String())
	}

	dst, err := r.GetBlogger(ctx, "BLdst")
	if err != nil {
		t.Fatal(err)
	}
	if dst.PromoCode != "OLENA10" || dst.Name != "Олена К." || dst.Country != "UA" || dst.Followers != 4800 || dst.AvgViews != 7000 {
		t.Errorf("merged card = %+v", dst)
	}
	if len(dst.OldHandles) != 1 || dst.OldHandles[0] != "olena_old" || len(dst.MergedFrom) != 1 || dst.MergedFrom[0] != "BLsrc" {
		t.Errorf("history: old %v, merged from %v", dst.OldHandles, dst.MergedFrom)
	}
	plain, err := cipher.Open(dst.ShipEnc, "BLdst")
	if err != nil || !strings.Contains(plain, "Długa") {
		t.Errorf("delivery details not resealed under the target: %v", err)
	}
	if dst.ShipAt == nil || !dst.ShipAt.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("ship at = %v", dst.ShipAt)
	}

	src, err := r.GetBlogger(ctx, "BLsrc")
	if err != nil {
		t.Fatal(err)
	}
	if !src.Archived || src.MergedInto != "BLdst" {
		t.Errorf("source = archived %v, into %q", src.Archived, src.MergedInto)
	}
	ads, err := r.ListAds(ctx, AdQuery{BloggerID: "BLdst"})
	if err != nil || len(ads) != 3 {
		t.Errorf("target ads = %d, %v", len(ads), err)
	}
	if n, _, _ := r.CountBloggerRefs(ctx, "BLsrc"); n != 0 {
		t.Errorf("ads left on the source: %d", n)
	}
	parcel, err := r.GetRequest(ctx, "INF-000001")
	if err != nil || parcel.BloggerID != "BLdst" {
		t.Errorf("parcel = %+v, %v", parcel, err)
	}
	if b, err := r.BloggerByPromo(ctx, "OLENA10"); err != nil || b.ID != "BLdst" {
		t.Errorf("promo resolves to %q, %v", b.ID, err)
	}
}

// Two different promo codes: refused with both named, nothing written.
func TestMergeRefusesTwoPromoCodes(t *testing.T) {
	r, h, _ := mergeFixture(t, "OLENA10", "OLENA15")
	ctx := context.Background()
	w, body := putBlogger(t, h, "BLsrc", "?merge=1", bloggerReq{Handle: "olena", Country: "PL", AvgViews: 7000, PromoCode: "OLENA10"})
	if w.Code != http.StatusConflict || body["code"] != "promo_conflict" {
		t.Fatalf("got %d %v", w.Code, body)
	}
	src, _ := r.GetBlogger(ctx, "BLsrc")
	dst, _ := r.GetBlogger(ctx, "BLdst")
	if src.Archived || src.PromoCode != "OLENA10" || dst.PromoCode != "OLENA15" {
		t.Errorf("a refused merge wrote: src %+v dst %+v", src, dst)
	}
	if n, reqs, _ := r.CountBloggerRefs(ctx, "BLsrc"); n != 2 || reqs != 1 {
		t.Errorf("refs moved on a refused merge: ads %d requests %d", n, reqs)
	}
}

// Without a key the source's sealed details can't move: refuse rather than
// leave them behind on an archived card.
func TestMergeWithoutKeyKeepsDetails(t *testing.T) {
	r, _, _ := mergeFixture(t, "", "")
	h := NewHandler(r, nil)
	w, body := putBlogger(t, h, "BLsrc", "?merge=1", bloggerReq{Handle: "olena", Country: "PL", AvgViews: 7000})
	if w.Code != http.StatusServiceUnavailable || body["code"] != "no_personal_key" {
		t.Fatalf("got %d %v", w.Code, body)
	}
	if src, _ := r.GetBlogger(context.Background(), "BLsrc"); src.Archived {
		t.Error("source archived though the merge was refused")
	}
}
