package onecsync

// The influence module's share of the 1C contour: products and stock.
// Everything specific to it lives here — wire shapes, mapping and the two
// upserts — so the org-structure ingest above stays readable.
//
// Same rules as the rest of the contour: 1C pushes, writes accept what
// arrives, nothing is hard-deleted, and a row older than what is stored is
// skipped rather than applied (the ordering key is ДатаИзменения for a
// product and ДатаРасчета for a stock row).

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/influence"
	"github.com/ruslan-hut/ops-core/api/internal/paymentreq"
)

// Batch caps. Both rows are a single indexed upsert each, so the cap is about
// response size and memory, as with units.
const (
	maxProductBatch = 2000
	maxStockBatch   = 2000
)

// errProductNotFound means 1C retired a product OpsCore never received.
var errProductNotFound = errors.New("product not found")

// InfluenceStore is the influence module's storage, as an interface so these
// rules can be tested without a database.
type InfluenceStore interface {
	// ApplyPayment writes a payment request onto the ads it names and
	// returns the ids that match no ad.
	ApplyPayment(ctx context.Context, p influence.Payment) ([]string, error)
	UpsertProduct(ctx context.Context, p influence.Product) (influence.Outcome, error)
	RetireProduct(ctx context.Context, ref string, now time.Time) (bool, error)
	UpsertStock(ctx context.Context, s influence.Stock) (influence.Outcome, error)
	UpsertPromoSale(ctx context.Context, s influence.PromoSale) (influence.Outcome, error)
	Stats(ctx context.Context) (influence.Stats, error)
	// ListProductsForSync and ListStockForSync are the read-back the daily
	// reconciliation needs: what OpsCore still holds as live.
	ListProductsForSync(ctx context.Context) ([]influence.SyncProduct, error)
	ListStockForSync(ctx context.Context) ([]influence.SyncStock, error)
}

// WithInfluence sets the influence module's store. Without it the module's
// endpoints answer 503 rather than pretending to store the push.
func (s *Syncer) WithInfluence(store InfluenceStore) *Syncer {
	s.influence = store
	return s
}

// ---------- wire ----------

type wireProduct struct {
	RefKey      string      `json:"Ref_Key"`
	Code        string      `json:"Code"`
	Article     string      `json:"Артикул"`
	Description string      `json:"Description"`
	ParentKey   string      `json:"Parent_Key"`
	Group       string      `json:"Группа"`
	Status      string      `json:"СтатусЖЦ"`
	StatusDate  string      `json:"ДатаСтатусаЖЦ"`
	Markets     []string    `json:"Рынки"`
	EUCert      string      `json:"СертификацияEU"`
	NoForeign   bool        `json:"ДоставкаЗаГраницуЗапрещена"`
	Marketing   bool        `json:"ТоварМаркетинга"`
	Cost        json.Number `json:"Себестоимость"`
	DeletionMrk bool        `json:"DeletionMark"`
	ChangedAt   string      `json:"ДатаИзменения"`
}

// wirePromoSale is one РасходнаяНакладная carrying a promo code; a return is
// the same document with ВидДокумента = Возврат and negative sums (P10).
type wirePromoSale struct {
	RefKey    string      `json:"Документ_Key"`
	Kind      string      `json:"ВидДокумента"`
	Number    string      `json:"Номер"`
	Date      string      `json:"Дата"`
	Promo     string      `json:"Промокод"`
	Revenue   json.Number `json:"Выручка"`
	Cost      json.Number `json:"Себестоимость"`
	Channel   string      `json:"Канал"`
	Deletion  bool        `json:"DeletionMark"`
	ChangedAt string      `json:"ДатаИзменения"`
}

func (w wirePromoSale) toPromoSale(now time.Time) (influence.PromoSale, error) {
	ref := normRef(w.RefKey)
	if ref == "" {
		return influence.PromoSale{}, errors.New("Документ_Key is required")
	}
	kind := strings.TrimSpace(w.Kind)
	if kind != influence.SaleDocument && kind != influence.ReturnDocument {
		return influence.PromoSale{}, errors.New("ВидДокумента must be Реализация or Возврат")
	}
	date := parseOneCTime(w.Date)
	if date.IsZero() {
		return influence.PromoSale{}, errors.New("Дата is required")
	}
	changed := parseOneCTime(w.ChangedAt)
	if changed.IsZero() {
		return influence.PromoSale{}, errors.New("ДатаИзменения is required")
	}
	promo := NormPromoCode(w.Promo)
	if promo == "" {
		return influence.PromoSale{}, errors.New("Промокод is required")
	}
	revenue, err := requiredNumber(w.Revenue, "Выручка")
	if err != nil {
		return influence.PromoSale{}, err
	}
	cost, err := requiredNumber(w.Cost, "Себестоимость")
	if err != nil {
		return influence.PromoSale{}, err
	}
	return influence.PromoSale{
		Ref: ref, Kind: kind, Number: strings.TrimSpace(w.Number), Date: date,
		Promo: promo, Revenue: revenue, Cost: cost,
		Channel: strings.TrimSpace(w.Channel), Retired: w.Deletion,
		ChangedAt: changed, SyncedAt: now,
	}, nil
}

// NormPromoCode is influence.NormPromo, named here so the mapping reads in
// one place.
func NormPromoCode(s string) string { return influence.NormPromo(s) }

type wireStock struct {
	ProductKey   string      `json:"Товар_Key"`
	WarehouseKey string      `json:"Склад_Key"`
	Warehouse    string      `json:"Склад"`
	Free         json.Number `json:"СвободныйОстаток"`
	ThreeWeeks   json.Number `json:"ЗапасТриНедели"`
	CalculatedAt string      `json:"ДатаРасчета"`
}

// toProduct maps one pushed row. costDropped is true when a cost arrived on a
// row that is not a marketing item: the cost of the regular range is not kept
// per product (decision Р2), so the value is left out and the caller notes it.
func (w wireProduct) toProduct(now time.Time) (p influence.Product, costDropped bool, warn string, err error) {
	ref := normRef(w.RefKey)
	if ref == "" {
		return p, false, "", errors.New("Ref_Key is required")
	}
	name := strings.TrimSpace(w.Description)
	if name == "" {
		return p, false, "", errors.New("Description is required")
	}
	changed := parseOneCTime(w.ChangedAt)
	if changed.IsZero() {
		return p, false, "", errors.New("ДатаИзменения is required")
	}
	status := strings.TrimSpace(w.Status)
	if status == "" {
		return p, false, "", errors.New("СтатусЖЦ is required")
	}
	cert := strings.TrimSpace(w.EUCert)
	switch {
	case !influence.KnownStatus(status):
		warn = "unknown СтатусЖЦ " + strconv.Quote(status) + ", stored as sent"
	case cert != "" && !influence.KnownCert(cert):
		warn = "unknown СертификацияEU " + strconv.Quote(cert) + ", stored as sent"
	}

	var cost float64
	if raw := strings.TrimSpace(w.Cost.String()); raw != "" {
		v, convErr := strconv.ParseFloat(raw, 64)
		if convErr != nil {
			return p, false, "", errors.New("Себестоимость is not a number")
		}
		if w.Marketing {
			cost = v
		} else if v != 0 {
			costDropped = true
		}
	}

	return influence.Product{
		Ref:               ref,
		Code:              strings.TrimSpace(w.Code),
		Article:           strings.TrimSpace(w.Article),
		Name:              name,
		ParentRef:         normRef(w.ParentKey),
		Group:             strings.TrimSpace(w.Group),
		Status:            status,
		StatusAt:          optionalTime(parseOneCTime(w.StatusDate)),
		Markets:           influence.NormMarkets(w.Markets),
		EUCert:            cert,
		NoForeignShipping: w.NoForeign,
		Marketing:         w.Marketing,
		Cost:              cost,
		Retired:           w.DeletionMrk,
		ChangedAt:         changed,
		SyncedAt:          now,
	}, costDropped, warn, nil
}

func (w wireStock) toStock(now time.Time) (influence.Stock, error) {
	product := normRef(w.ProductKey)
	if product == "" {
		return influence.Stock{}, errors.New("Товар_Key is required")
	}
	warehouse := normRef(w.WarehouseKey)
	if warehouse == "" {
		return influence.Stock{}, errors.New("Склад_Key is required")
	}
	calculated := parseOneCTime(w.CalculatedAt)
	if calculated.IsZero() {
		return influence.Stock{}, errors.New("ДатаРасчета is required")
	}
	free, err := requiredNumber(w.Free, "СвободныйОстаток")
	if err != nil {
		return influence.Stock{}, err
	}
	// A product with no minimum stock record is 0, not unknown (P5).
	three, err := optionalNumber(w.ThreeWeeks, "ЗапасТриНедели")
	if err != nil {
		return influence.Stock{}, err
	}
	return influence.Stock{
		ID:           influence.StockID(product, warehouse),
		ProductRef:   product,
		WarehouseRef: warehouse,
		Warehouse:    strings.TrimSpace(w.Warehouse),
		Free:         free,
		ThreeWeeks:   three,
		CalculatedAt: calculated,
		SyncedAt:     now,
	}, nil
}

func requiredNumber(n json.Number, field string) (float64, error) {
	if strings.TrimSpace(n.String()) == "" {
		return 0, errors.New(field + " is required")
	}
	return optionalNumber(n, field)
}

func optionalNumber(n json.Number, field string) (float64, error) {
	raw := strings.TrimSpace(n.String())
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, errors.New(field + " is not a number")
	}
	return v, nil
}

// ---------- apply ----------

// UpsertProducts applies Catalog.Товары rows.
func (s *Syncer) UpsertProducts(ctx context.Context, rows []wireProduct, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	if s.influence == nil {
		return res, errInfluenceUnavailable
	}
	now := time.Now().UTC()

	for i, row := range rows {
		p, costDropped, warn, err := row.toProduct(now)
		if err != nil {
			res.skip(rowLabel(i, row.RefKey) + ": " + err.Error())
			continue
		}
		if warn != "" {
			res.note(rowLabel(i, row.RefKey) + ": " + warn)
		}
		if costDropped {
			res.note(rowLabel(i, row.RefKey) + ": Себестоимость not stored, ТоварМаркетинга is false")
		}
		if dryRun {
			res.Updated++
			continue
		}
		out, err := s.influence.UpsertProduct(ctx, p)
		if err != nil {
			return res, err
		}
		switch {
		case out.Stale:
			res.skip(rowLabel(i, row.RefKey) + ": ДатаИзменения is older than the stored row")
		case out.Created:
			res.Created++
		default:
			res.Updated++
		}
	}
	return res, nil
}

// RetireProduct hides a product 1C marked for deletion.
func (s *Syncer) RetireProduct(ctx context.Context, ref string, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	if s.influence == nil {
		return res, errInfluenceUnavailable
	}
	ref = normRef(ref)
	if ref == "" {
		return res, errProductNotFound
	}
	if dryRun {
		res.Retired++
		return res, nil
	}
	found, err := s.influence.RetireProduct(ctx, ref, time.Now().UTC())
	if err != nil {
		return res, err
	}
	if !found {
		return res, errProductNotFound
	}
	res.Retired++
	return res, nil
}

// UpsertStock applies stock rows. A row for a product OpsCore doesn't hold
// yet is stored anyway and surfaces in health as unknownProducts.
func (s *Syncer) UpsertStock(ctx context.Context, rows []wireStock, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	if s.influence == nil {
		return res, errInfluenceUnavailable
	}
	now := time.Now().UTC()

	for i, row := range rows {
		st, err := row.toStock(now)
		if err != nil {
			res.skip(rowLabel(i, row.ProductKey) + ": " + err.Error())
			continue
		}
		if dryRun {
			res.Updated++
			continue
		}
		out, err := s.influence.UpsertStock(ctx, st)
		if err != nil {
			return res, err
		}
		switch {
		case out.Stale:
			res.skip(rowLabel(i, row.ProductKey) + ": ДатаРасчета is older than the stored row")
		case out.Created:
			res.Created++
		default:
			res.Updated++
		}
	}
	return res, nil
}

// UpsertPromoSales applies sales and returns carrying a promo code. A code
// no blogger holds is stored all the same: the sale happened, and it surfaces
// as unknown_promo in health rather than being dropped.
func (s *Syncer) UpsertPromoSales(ctx context.Context, rows []wirePromoSale, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	if s.influence == nil {
		return res, errInfluenceUnavailable
	}
	now := time.Now().UTC()

	for i, row := range rows {
		sale, err := row.toPromoSale(now)
		if err != nil {
			res.skip(rowLabel(i, row.RefKey) + ": " + err.Error())
			continue
		}
		if dryRun {
			res.Updated++
			continue
		}
		out, err := s.influence.UpsertPromoSale(ctx, sale)
		if err != nil {
			return res, err
		}
		switch {
		case out.Stale:
			res.skip(rowLabel(i, row.RefKey) + ": ДатаИзменения is older than the stored row")
		case out.Created:
			res.Created++
		default:
			res.Updated++
		}
	}
	return res, nil
}

// errInfluenceUnavailable means the module's store was not wired.
var errInfluenceUnavailable = errors.New("influence module is not configured")

// linkAdPayment carries one payment request into the influence module. A
// request with no ad ids is not the module's business and costs nothing to
// skip; a failure here must not fail the push, because the payment itself is
// already recorded in the mirror.
func (s *Syncer) linkAdPayment(ctx context.Context, q paymentreq.Request) {
	if s.influence == nil || len(q.AdIDs) == 0 {
		return
	}
	paid, _ := strconv.ParseFloat(strings.TrimSpace(q.PaidUAH), 64)
	p := influence.Payment{
		RequestRef: q.Ref, Status: q.Status, AdIDs: q.AdIDs,
		Paid: q.Paid, PaidAt: q.PaidAt, PaidUAH: paid,
	}
	if q.Basis != nil {
		p.BasisKind, p.BasisNumber, p.BasisDate = q.Basis.Kind, q.Basis.Number, q.Basis.Date
	}
	unknown, err := s.influence.ApplyPayment(ctx, p)
	if err != nil {
		slog.Warn("influence.payment_link_failed", "request", q.Ref, "err", err)
		return
	}
	if len(unknown) > 0 {
		slog.Warn("influence.payment_unknown_ads", "request", q.Ref, "ids", unknown)
	}
}

// InfluenceStats reports the module's counts and freshness for health.
func (s *Syncer) InfluenceStats(ctx context.Context) (influence.Stats, error) {
	if s.influence == nil {
		return influence.Stats{}, errInfluenceUnavailable
	}
	return s.influence.Stats(ctx)
}

// ---------- handlers ----------

// UpsertProducts mirrors Catalog.Товары rows.
func (h *Handler) UpsertProducts(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[wireProduct](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxProductBatch) {
		return
	}
	h.run(w, r, "influence_products", "upsert", len(rows), func(dry bool) (Result, error) {
		return h.sync.UpsertProducts(r.Context(), rows, dry)
	})
}

// DeleteProduct retires a product marked for deletion in 1C.
func (h *Handler) DeleteProduct(w http.ResponseWriter, r *http.Request) {
	ref := httpx.PathParam(r, "ref")

	h.run(w, r, "influence_products", "delete", 1, func(dry bool) (Result, error) {
		return h.sync.RetireProduct(r.Context(), ref, dry)
	})
}

// UpsertPromoSales mirrors sales and returns made with a promo code.
func (h *Handler) UpsertPromoSales(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[wirePromoSale](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxProductBatch) {
		return
	}
	h.run(w, r, "influence_promo_sales", "upsert", len(rows), func(dry bool) (Result, error) {
		return h.sync.UpsertPromoSales(r.Context(), rows, dry)
	})
}

// UpsertStock mirrors free and minimum stock per product and warehouse.
func (h *Handler) UpsertStock(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[wireStock](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxStockBatch) {
		return
	}
	h.run(w, r, "influence_stock", "upsert", len(rows), func(dry bool) (Result, error) {
		return h.sync.UpsertStock(r.Context(), rows, dry)
	})
}

// ---------- read-back ----------

// Products answers GET /integrations/onec/products: the live catalogue keys
// OpsCore holds. 1C sends its own selection in full, then retires here what
// this list has and the selection doesn't — a product marked for deletion,
// moved into production or into a deleted group. Without the read-back that
// pass has nothing to compare against and the rows stay live forever.
func (h *Handler) Products(w http.ResponseWriter, r *http.Request) {
	store, ok := h.influenceStore(w)
	if !ok {
		return
	}
	rows, err := store.ListProductsForSync(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"products": rows})
}

// Stock answers GET /integrations/onec/stock, keyed on the pair the push
// uses. Rows of a retired product are left out with the product itself.
func (h *Handler) Stock(w http.ResponseWriter, r *http.Request) {
	store, ok := h.influenceStore(w)
	if !ok {
		return
	}
	rows, err := store.ListStockForSync(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"stock": rows})
}

// influenceStore answers 503 rather than an empty list when the module is
// not wired: an empty list would read as "nothing is live here" and have 1C
// retire the whole catalogue.
func (h *Handler) influenceStore(w http.ResponseWriter) (InfluenceStore, bool) {
	if h.sync == nil || h.sync.influence == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "module_unavailable",
			"the influence module is not configured on this server", nil)
		return nil, false
	}
	return h.sync.influence, true
}
