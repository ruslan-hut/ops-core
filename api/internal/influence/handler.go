package influence

import (
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// maxProductLimit caps one page of products. The catalogue is a few thousand
// rows; the screen pages through it rather than loading the lot.
const maxProductLimit = 1000

// Handler serves the module's reads. Every route sits behind
// sections.Require(sections.Influence): who may open the section is the
// admin's rule, not a role, so there is no further gate here. Cost is part of
// the answer — everyone with the section sees it (gross profit by promo code
// is the one figure kept narrower, and it lives elsewhere).
type Handler struct {
	repo      *Repo
	contentMu sync.Mutex // Serialises content edits, promotion and imports.
	// cipher seals bloggers' delivery details. Nil means no key is
	// configured: the details are then neither stored nor read, rather than
	// stored in the clear.
	cipher *PersonalCipher
	// samples reads the product team's «Є зразок» column; nil when no sheet
	// is configured.
	samples *SampleWorker
	// pkgLocks serialises the writes to one package: a re-split reads every
	// ad of it and writes their fees back, and two decisions racing would
	// each split over the other's stale count. Keyed by package id.
	pkgLocks sync.Map // map[string]*sync.Mutex
	// mergeMu serialises blogger saves: a rename that merges reads two cards
	// and writes three collections, and a second save between the read and
	// the writes would fold into a card that no longer looks like that.
	mergeMu sync.Mutex
}

// lockPackage takes a package's lock and returns its release.
func (h *Handler) lockPackage(id string) func() {
	v, _ := h.pkgLocks.LoadOrStore(id, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// WithSamples attaches the sample-sheet worker, so the screen can ask for a
// run and see when the last one happened.
func (h *Handler) WithSamples(w *SampleWorker) *Handler {
	h.samples = w
	return h
}

// NewHandler wires the handler. A nil cipher leaves delivery details unstored.
func NewHandler(repo *Repo, cipher *PersonalCipher) *Handler {
	return &Handler{repo: repo, cipher: cipher}
}

// productRow is a product with the stock known for it and the two answers a
// manager actually asks of a novelty (Z13): may we order content for it, and
// may we send it to a blogger. They are computed, never stored — a stored
// copy would go stale the moment a stock row lands.
type productRow struct {
	Product
	Stock []Stock `json:"stock,omitempty"`
	// ReadyForContent: a sample exists, so a shoot can be ordered even
	// before the goods reach the warehouse.
	ReadyForContent bool `json:"readyForContent"`
	// ReadyForAds: something is free on a warehouse, so it can be shipped.
	ReadyForAds bool `json:"readyForAds"`
}

// readiness answers the two questions for one product.
func readiness(p Product, stock []Stock) (content, ads bool) {
	for _, s := range stock {
		if s.Free > 0 {
			ads = true
			break
		}
	}
	return p.HasSample, ads
}

// Products handles GET /influence/products.
func (h *Handler) Products(w http.ResponseWriter, r *http.Request) {
	q := Query{
		Text:           strings.TrimSpace(r.URL.Query().Get("q")),
		Market:         strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("market"))),
		MarketingOnly:  flag(r, "marketing"),
		IncludeRetired: flag(r, "retired"),
		Limit:          limitParam(r, 200),
	}
	products, err := h.repo.ListProducts(r.Context(), q)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	refs := make([]string, 0, len(products))
	for _, p := range products {
		refs = append(refs, p.Ref)
	}
	stock, err := h.repo.StockFor(r.Context(), refs)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "stock read failed", nil)
		return
	}
	rows := make([]productRow, 0, len(products))
	for _, p := range products {
		content, ads := readiness(p, stock[p.Ref])
		rows = append(rows, productRow{
			Product: p, Stock: stock[p.Ref],
			ReadyForContent: content, ReadyForAds: ads,
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"products": rows})
}

// Stock handles GET /influence/stock?product=<ref>: every warehouse's stock
// of one product.
func (h *Handler) Stock(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("product"))
	if ref == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_product", "product query param is required", nil)
		return
	}
	byProduct, err := h.repo.StockFor(r.Context(), []string{ref})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "stock read failed", nil)
		return
	}
	rows := byProduct[ref]
	if rows == nil {
		rows = []Stock{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"stock": rows})
}

// flag reads a bare or truthy query flag ("?marketing", "?marketing=1").
func flag(r *http.Request, name string) bool {
	if !r.URL.Query().Has(name) {
		return false
	}
	switch r.URL.Query().Get(name) {
	case "", "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func limitParam(r *http.Request, def int64) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("limit")), 10, 64)
	if err != nil || n <= 0 {
		return def
	}
	if n > maxProductLimit {
		return maxProductLimit
	}
	return n
}

// Samples handles GET /influence/samples: when the «Є зразок» column was last
// read and what did not match.
func (h *Handler) Samples(w http.ResponseWriter, r *http.Request) {
	rep, err := h.repo.SampleReport(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"configured": h.samples != nil && h.samples.sync.Configured(),
		"report":     rep,
	})
}

// SyncSamples handles POST /influence/samples/sync — the "refresh now" button
// beside the scheduled run.
func (h *Handler) SyncSamples(w http.ResponseWriter, r *http.Request) {
	if h.samples == nil || !h.samples.sync.Configured() {
		httpx.Error(w, http.StatusServiceUnavailable, "samples_not_configured",
			"no product sheet is configured on this server", nil)
		return
	}
	rep, err := h.samples.Once(r.Context())
	if err != nil {
		// The report carries the reason, and it has been stored: answer 200
		// with it rather than a bare 500, so the screen can show what broke.
		httpx.JSON(w, http.StatusOK, map[string]any{"configured": true, "report": rep})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"configured": true, "report": rep})
}

// Warehouses handles GET /influence/warehouses: where a parcel can ship from.
func (h *Handler) Warehouses(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.Warehouses(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"warehouses": rows})
}
