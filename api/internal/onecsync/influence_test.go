package onecsync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/influence"
	"github.com/ruslan-hut/ops-core/api/internal/paymentreq"
)

// fakeInfluence stands in for the module's store: it remembers what it was
// given and can be told to call a row stale, which is how the repo reports a
// row older than the stored one.
type fakeInfluence struct {
	products   []influence.Product
	stock      []influence.Stock
	payments   []influence.Payment
	sales      []influence.PromoSale
	unknownAds []string
	stale      bool
	created    bool
	err        error
}

func (f *fakeInfluence) UpsertProduct(_ context.Context, p influence.Product) (influence.Outcome, error) {
	if f.err != nil {
		return influence.Outcome{}, f.err
	}
	f.products = append(f.products, p)
	return influence.Outcome{Created: f.created, Stale: f.stale}, nil
}

func (f *fakeInfluence) RetireProduct(_ context.Context, ref string, _ time.Time) (bool, error) {
	return ref == "P1", f.err
}

func (f *fakeInfluence) UpsertStock(_ context.Context, s influence.Stock) (influence.Outcome, error) {
	if f.err != nil {
		return influence.Outcome{}, f.err
	}
	f.stock = append(f.stock, s)
	return influence.Outcome{Created: f.created, Stale: f.stale}, nil
}

// payments records what the module was asked to link, so the test can show
// that a payment request with ad ids reaches it.
func (f *fakeInfluence) ApplyPayment(_ context.Context, p influence.Payment) ([]string, error) {
	f.payments = append(f.payments, p)
	return f.unknownAds, f.err
}

func (f *fakeInfluence) UpsertPromoSale(_ context.Context, s influence.PromoSale) (influence.Outcome, error) {
	if f.err != nil {
		return influence.Outcome{}, f.err
	}
	f.sales = append(f.sales, s)
	return influence.Outcome{Created: f.created, Stale: f.stale}, nil
}

func (f *fakeInfluence) Stats(context.Context) (influence.Stats, error) {
	return influence.Stats{Products: int64(len(f.products))}, f.err
}

// The read-back is the repo's filter in the test's hands: only the rows the
// store calls live, in the shape the handler must hand to 1C.
func (f *fakeInfluence) ListProductsForSync(context.Context) ([]influence.SyncProduct, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]influence.SyncProduct, 0, len(f.products))
	for _, p := range f.products {
		if p.Retired {
			continue
		}
		out = append(out, influence.SyncProduct{
			Ref: p.Ref, Code: p.Code, Article: p.Article, Name: p.Name,
		})
	}
	return out, nil
}

func (f *fakeInfluence) ListStockForSync(context.Context) ([]influence.SyncStock, error) {
	if f.err != nil {
		return nil, f.err
	}
	retired := map[string]bool{}
	for _, p := range f.products {
		retired[p.Ref] = p.Retired
	}
	out := make([]influence.SyncStock, 0, len(f.stock))
	for _, st := range f.stock {
		if retired[st.ProductRef] {
			continue
		}
		out = append(out, influence.SyncStock{
			ProductRef: st.ProductRef, WarehouseRef: st.WarehouseRef, Warehouse: st.Warehouse,
		})
	}
	return out, nil
}

func goodProductRow() wireProduct {
	return wireProduct{
		RefKey:      " P1 ",
		Code:        "000123",
		Article:     "ART-1",
		Description: " Гель-лак ",
		Status:      influence.StatusActive,
		Markets:     []string{"ua", " EU ", "UA", ""},
		EUCert:      influence.CertCertified,
		Marketing:   true,
		Cost:        json.Number("120.50"),
		ChangedAt:   "2026-11-13T10:00:00",
	}
}

func goodStockRow() wireStock {
	return wireStock{
		ProductKey:   " P1 ",
		WarehouseKey: " W1 ",
		Warehouse:    "Маркетинг (Польща)",
		Free:         json.Number("12"),
		ThreeWeeks:   json.Number("20"),
		CalculatedAt: "2026-11-13T10:05:00",
	}
}

func TestToProduct(t *testing.T) {
	now := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)

	p, dropped, warn, err := goodProductRow().toProduct(now)
	if err != nil {
		t.Fatal(err)
	}
	if p.Ref != "P1" || p.Name != "Гель-лак" || p.Cost != 120.50 || !p.SyncedAt.Equal(now) {
		t.Errorf("got %+v", p)
	}
	if dropped || warn != "" {
		t.Errorf("clean row warned: dropped=%v warn=%q", dropped, warn)
	}
	if got := strings.Join(p.Markets, ","); got != "UA,EU" {
		t.Errorf("markets = %q, want UA,EU (upper-cased, de-duplicated, order kept)", got)
	}

	required := []struct {
		field string
		clear func(*wireProduct)
	}{
		{"Ref_Key", func(w *wireProduct) { w.RefKey = " " }},
		{"Description", func(w *wireProduct) { w.Description = "" }},
		{"СтатусЖЦ", func(w *wireProduct) { w.Status = "" }},
		{"ДатаИзменения", func(w *wireProduct) { w.ChangedAt = "0001-01-01T00:00:00" }},
	}
	for _, tc := range required {
		t.Run("requires "+tc.field, func(t *testing.T) {
			row := goodProductRow()
			tc.clear(&row)
			if _, _, _, err := row.toProduct(now); err == nil {
				t.Fatalf("missing %s accepted", tc.field)
			}
		})
	}
}

// A cost may only be stored for a marketing item: the cost of the regular
// range is not kept per product (decision Р2).
func TestToProductDropsCostOfRegularGoods(t *testing.T) {
	row := goodProductRow()
	row.Marketing = false

	p, dropped, _, err := row.toProduct(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if p.Cost != 0 || !dropped {
		t.Fatalf("cost = %v, dropped = %v; want 0, true", p.Cost, dropped)
	}
}

// An unknown code is stored as it came — a market or a status 1C adds before
// we do must not become "no status at all" — but it is reported.
func TestToProductWarnsOnUnknownStatus(t *testing.T) {
	row := goodProductRow()
	row.Status = "retired_by_1c"

	p, _, warn, err := row.toProduct(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != "retired_by_1c" || warn == "" {
		t.Fatalf("status = %q, warn = %q", p.Status, warn)
	}
}

func TestToStock(t *testing.T) {
	now := time.Now().UTC()

	s, err := goodStockRow().toStock(now)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != influence.StockID("P1", "W1") || s.Free != 12 || s.ThreeWeeks != 20 {
		t.Errorf("got %+v", s)
	}
	if !s.Low() {
		t.Error("free below the three-week minimum should read as low")
	}

	required := []struct {
		field string
		clear func(*wireStock)
	}{
		{"Товар_Key", func(w *wireStock) { w.ProductKey = "" }},
		{"Склад_Key", func(w *wireStock) { w.WarehouseKey = "" }},
		{"СвободныйОстаток", func(w *wireStock) { w.Free = "" }},
		{"ДатаРасчета", func(w *wireStock) { w.CalculatedAt = "" }},
	}
	for _, tc := range required {
		t.Run("requires "+tc.field, func(t *testing.T) {
			row := goodStockRow()
			tc.clear(&row)
			if _, err := row.toStock(time.Now()); err == nil {
				t.Fatalf("missing %s accepted", tc.field)
			}
		})
	}
}

// No minimum-stock record means zero, not a rejected row (P5).
func TestToStockAcceptsMissingMinimum(t *testing.T) {
	row := goodStockRow()
	row.ThreeWeeks = ""

	s, err := row.toStock(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if s.ThreeWeeks != 0 || s.Low() {
		t.Fatalf("threeWeeks = %v, low = %v; want 0, false", s.ThreeWeeks, s.Low())
	}
}

func TestUpsertProductsCounts(t *testing.T) {
	store := &fakeInfluence{created: true}
	s := &Syncer{influence: store}

	bad := goodProductRow()
	bad.RefKey = ""
	res, err := s.UpsertProducts(context.Background(), []wireProduct{goodProductRow(), bad}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 1 || res.Skipped != 1 || len(store.products) != 1 {
		t.Fatalf("got %+v, stored %d", res, len(store.products))
	}
}

// A row the repo calls stale changed nothing: it is skipped with a reason, so
// a delayed retry can't roll data back silently.
func TestUpsertProductsReportsStale(t *testing.T) {
	store := &fakeInfluence{stale: true}
	s := &Syncer{influence: store}

	res, err := s.UpsertProducts(context.Background(), []wireProduct{goodProductRow()}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped != 1 || res.Created != 0 || res.Updated != 0 {
		t.Fatalf("got %+v", res)
	}
	if len(res.Reasons) != 1 || !strings.Contains(res.Reasons[0], "ДатаИзменения") {
		t.Fatalf("reasons = %v", res.Reasons)
	}
}

func TestUpsertStockDryRunWritesNothing(t *testing.T) {
	store := &fakeInfluence{}
	s := &Syncer{influence: store}

	res, err := s.UpsertStock(context.Background(), []wireStock{goodStockRow()}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || res.Updated != 1 || len(store.stock) != 0 {
		t.Fatalf("got %+v, stored %d", res, len(store.stock))
	}
}

// Without a store the module's endpoints say so instead of reporting a write
// that never happened.
func TestInfluenceEndpointsNeedAStore(t *testing.T) {
	s := &Syncer{}

	if _, err := s.UpsertProducts(context.Background(), []wireProduct{goodProductRow()}, false); !errors.Is(err, errInfluenceUnavailable) {
		t.Fatalf("products: %v", err)
	}
	if _, err := s.UpsertStock(context.Background(), []wireStock{goodStockRow()}, false); !errors.Is(err, errInfluenceUnavailable) {
		t.Fatalf("stock: %v", err)
	}
	if _, err := s.InfluenceStats(context.Background()); !errors.Is(err, errInfluenceUnavailable) {
		t.Fatalf("stats: %v", err)
	}
}

func TestRetireProductUnknownRef(t *testing.T) {
	s := &Syncer{influence: &fakeInfluence{}}

	if _, err := s.RetireProduct(context.Background(), "nope", false); !errors.Is(err, errProductNotFound) {
		t.Fatalf("err = %v", err)
	}
	res, err := s.RetireProduct(context.Background(), " P1 ", false)
	if err != nil || res.Retired != 1 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

// A payment request that names ads carries them into the module; one that
// names none is not its business.
func TestLinkAdPayment(t *testing.T) {
	store := &fakeInfluence{}
	s := &Syncer{influence: store}
	paidAt := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

	s.linkAdPayment(context.Background(), paymentreq.Request{
		Ref: "PR1", Status: "ПринятоКОплате", AdIDs: []string{"AD1", "AD2"},
		Paid: true, PaidAt: &paidAt, PaidUAH: "7200",
		Basis: &paymentreq.Basis{Kind: "СчетНаОплату", Number: "17"},
	})
	if len(store.payments) != 1 {
		t.Fatalf("payments = %+v", store.payments)
	}
	got := store.payments[0]
	if got.RequestRef != "PR1" || !got.Paid || got.PaidUAH != 7200 || got.BasisNumber != "17" {
		t.Errorf("got %+v", got)
	}

	s.linkAdPayment(context.Background(), paymentreq.Request{Ref: "PR2"})
	if len(store.payments) != 1 {
		t.Error("a request with no ad ids should not reach the module")
	}
}

// A failure linking a payment must not fail the push: the payment itself is
// already in the mirror, and 1C retrying the whole batch would help nobody.
func TestLinkAdPaymentSwallowsItsOwnFailure(t *testing.T) {
	store := &fakeInfluence{err: errors.New("mongo is down")}
	s := &Syncer{influence: store}

	s.linkAdPayment(context.Background(), paymentreq.Request{Ref: "PR1", AdIDs: []string{"AD1"}})
}

func goodPromoRow() wirePromoSale {
	return wirePromoSale{
		RefKey: " doc-1 ", Kind: "Реализация", Number: "РН-7",
		Date: "2026-09-20T10:00:00", Promo: " olena10 ",
		Revenue: json.Number("5000"), Cost: json.Number("2000"),
		Channel: "Інстаграм", ChangedAt: "2026-09-20T11:00:00",
	}
}

func TestToPromoSale(t *testing.T) {
	now := time.Now().UTC()

	s, err := goodPromoRow().toPromoSale(now)
	if err != nil {
		t.Fatal(err)
	}
	if s.Ref != "doc-1" || s.Promo != "OLENA10" || s.Revenue != 5000 || s.Cost != 2000 {
		t.Errorf("got %+v", s)
	}
	if s.Profit() != 3000 {
		t.Errorf("profit = %v, want 3000 — OpsCore computes it from the two numbers", s.Profit())
	}

	required := []struct {
		field string
		clear func(*wirePromoSale)
	}{
		{"Документ_Key", func(w *wirePromoSale) { w.RefKey = "" }},
		{"ВидДокумента", func(w *wirePromoSale) { w.Kind = "Чек" }},
		{"Дата", func(w *wirePromoSale) { w.Date = "" }},
		{"Промокод", func(w *wirePromoSale) { w.Promo = " " }},
		{"Выручка", func(w *wirePromoSale) { w.Revenue = "" }},
		{"Себестоимость", func(w *wirePromoSale) { w.Cost = "" }},
		{"ДатаИзменения", func(w *wirePromoSale) { w.ChangedAt = "" }},
	}
	for _, tc := range required {
		t.Run("requires "+tc.field, func(t *testing.T) {
			row := goodPromoRow()
			tc.clear(&row)
			if _, err := row.toPromoSale(now); err == nil {
				t.Fatalf("missing %s accepted", tc.field)
			}
		})
	}
}

// A return is an ordinary row with negative sums, so a period's total nets
// it out without a rule of its own (P10).
func TestToPromoSaleAcceptsReturns(t *testing.T) {
	row := goodPromoRow()
	row.Kind = "Возврат"
	row.Revenue, row.Cost = json.Number("-5000"), json.Number("-2000")

	s, err := row.toPromoSale(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if s.Kind != influence.ReturnDocument || s.Revenue != -5000 || s.Profit() != -3000 {
		t.Errorf("got %+v", s)
	}
}

func TestUpsertPromoSalesCounts(t *testing.T) {
	store := &fakeInfluence{created: true}
	s := &Syncer{influence: store}
	bad := goodPromoRow()
	bad.Promo = ""

	res, err := s.UpsertPromoSales(context.Background(), []wirePromoSale{goodPromoRow(), bad}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 1 || res.Skipped != 1 || len(store.sales) != 1 {
		t.Fatalf("got %+v, stored %d", res, len(store.sales))
	}
}

// ---------- read-back ----------

// storeWith is a syncer whose influence store already holds these rows, so a
// read-back test doesn't have to push them through the wire shapes first.
func storeWith(products []influence.Product, stock []influence.Stock) *Handler {
	return &Handler{sync: (&Syncer{}).WithInfluence(&fakeInfluence{products: products, stock: stock})}
}

func liveAndRetired() ([]influence.Product, []influence.Stock) {
	products := []influence.Product{
		{Ref: "p-live", Code: "000123", Article: "ART-1", Name: "Гель-лак"},
		{Ref: "p-gone", Code: "000999", Name: "Знятий", Retired: true},
	}
	stock := []influence.Stock{
		{ID: influence.StockID("p-live", "w-1"), ProductRef: "p-live", WarehouseRef: "w-1", Warehouse: "Маркетинг (Польща)"},
		{ID: influence.StockID("p-gone", "w-1"), ProductRef: "p-gone", WarehouseRef: "w-1", Warehouse: "Маркетинг (Польща)"},
	}
	return products, stock
}

// The 1C driver finds the list under the resource name and the key under the
// name it pushed; anything else and the reconcile is skipped with a warning
// in its log, or every product is read as missing and retired again.
func TestProductsReadBackShape(t *testing.T) {
	h := storeWith(liveAndRetired())
	rec := httptest.NewRecorder()
	h.Products(rec, httptest.NewRequest(http.MethodGet, "/products", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Products []map[string]any `json:"products"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body = %s: %v", rec.Body, err)
	}
	if len(body.Products) != 1 {
		t.Fatalf("products = %s, a retired product must not come back", rec.Body)
	}
	row := body.Products[0]
	if row["Ref_Key"] != "p-live" {
		t.Errorf("Ref_Key = %v, want p-live", row["Ref_Key"])
	}
	for field, want := range map[string]any{"Code": "000123", "Артикул": "ART-1", "Description": "Гель-лак"} {
		if row[field] != want {
			t.Errorf("%s = %v, want %v", field, row[field], want)
		}
	}
}

func TestStockReadBackShape(t *testing.T) {
	h := storeWith(liveAndRetired())
	rec := httptest.NewRecorder()
	h.Stock(rec, httptest.NewRequest(http.MethodGet, "/stock", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Stock []map[string]any `json:"stock"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body = %s: %v", rec.Body, err)
	}
	if len(body.Stock) != 1 {
		t.Fatalf("stock = %s, a retired product's stock must not come back", rec.Body)
	}
	row := body.Stock[0]
	if row["Товар_Key"] != "p-live" || row["Склад_Key"] != "w-1" {
		t.Errorf("key pair = %v / %v", row["Товар_Key"], row["Склад_Key"])
	}
}

// An unconfigured module must not answer an empty list: 1C would read it as
// "nothing is live" and retire the whole catalogue.
func TestReadBackNeedsAStore(t *testing.T) {
	h := &Handler{sync: &Syncer{}}
	for name, fn := range map[string]http.HandlerFunc{"products": h.Products, "stock": h.Stock} {
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodGet, "/"+name, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503 (body %s)", name, rec.Code, rec.Body)
		}
	}
}

func TestReadBackReportsStoreFailure(t *testing.T) {
	h := &Handler{sync: (&Syncer{}).WithInfluence(&fakeInfluence{err: errors.New("mongo is down")})}
	for name, fn := range map[string]http.HandlerFunc{"products": h.Products, "stock": h.Stock} {
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodGet, "/"+name, nil))
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s: status = %d, want 500", name, rec.Code)
		}
	}
}
