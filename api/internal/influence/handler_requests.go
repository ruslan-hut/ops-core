package influence

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Putting a parcel together. Every rule here is a warning the manager may
// override with a reason; what the server refuses is an override nobody
// explained, and more than one decorative box (Z8).

// itemReq is one line as the screen sends it.
type itemReq struct {
	ProductRef string  `json:"productRef"`
	Qty        float64 `json:"qty"`
	Box        bool    `json:"box"`
	// Reason explains every warning this product raises. One reason covers
	// the product's warnings: the manager is answering "why this product",
	// not "why each rule".
	Reason string `json:"reason"`
}

// requestReq is the editable part of a request.
type requestReq struct {
	WarehouseRef string    `json:"warehouseRef"`
	Warehouse    string    `json:"warehouse"`
	AssemblyNote string    `json:"assemblyNote"`
	Items        []itemReq `json:"items"`
}

// itemView is a line with everything the screen needs to show it.
type itemView struct {
	RequestItem
	Name     string    `json:"name,omitempty"`
	Article  string    `json:"article,omitempty"`
	Warnings []Warning `json:"warnings,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Recent   []Sent    `json:"recent,omitempty"`
}

// requestView is a request as it is read back.
type requestView struct {
	Request
	Blogger struct {
		ID      string `json:"id"`
		Handle  string `json:"handle"`
		Name    string `json:"name,omitempty"`
		Country string `json:"country,omitempty"`
		Market  string `json:"market,omitempty"`
	} `json:"blogger"`
	Lines []itemView `json:"lines"`
}

// CreateRequest handles POST /influence/requests.
func (h *Handler) CreateRequest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BloggerID    string `json:"bloggerId"`
		WarehouseRef string `json:"warehouseRef"`
		Warehouse    string `json:"warehouse"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	blogger, err := h.repo.GetBlogger(r.Context(), strings.TrimSpace(body.BloggerID))
	if errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_blogger", "no such blogger", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	id, err := h.repo.NextRequestID(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not reserve a number", nil)
		return
	}
	req := Request{
		ID: id, BloggerID: blogger.ID, Status: RequestDraft,
		WarehouseRef: strings.TrimSpace(body.WarehouseRef),
		Warehouse:    strings.TrimSpace(body.Warehouse),
		Items:        []RequestItem{}, CreatedAt: time.Now().UTC(),
	}
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		req.CreatedBy = c.Email
	}
	if err := h.repo.SaveRequest(r.Context(), req); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	view, err := h.viewRequest(r.Context(), req)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
		return
	}
	httpx.JSON(w, http.StatusCreated, view)
}

// Requests handles GET /influence/requests.
func (h *Handler) Requests(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.ListRequests(r.Context(), RequestQuery{
		BloggerID: strings.TrimSpace(r.URL.Query().Get("blogger")),
		Status:    strings.TrimSpace(r.URL.Query().Get("status")),
		Limit:     limitParam(r, 100),
	})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"requests": rows})
}

// GetRequest handles GET /influence/requests/{id}: the request with every
// line's warnings recomputed against the data as it is now. They are never
// stored — stock moves, a product is retired, and a warning from last week
// would be a lie.
func (h *Handler) GetRequest(w http.ResponseWriter, r *http.Request) {
	req, err := h.repo.GetRequest(r.Context(), httpx.PathParam(r, "id"))
	if h.requestFailed(w, err) {
		return
	}
	view, err := h.viewRequest(r.Context(), req)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, view)
}

// UpdateRequest handles PUT /influence/requests/{id}.
func (h *Handler) UpdateRequest(w http.ResponseWriter, r *http.Request) {
	var body requestReq
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	req, err := h.repo.GetRequest(r.Context(), httpx.PathParam(r, "id"))
	if h.requestFailed(w, err) {
		return
	}
	if req.Status != RequestDraft {
		httpx.Error(w, http.StatusConflict, "not_a_draft",
			"the request has been handed on; it is read-only here", nil)
		return
	}

	next := req
	next.WarehouseRef = strings.TrimSpace(body.WarehouseRef)
	next.Warehouse = strings.TrimSpace(body.Warehouse)
	next.AssemblyNote = strings.TrimSpace(body.AssemblyNote)
	next.Items = make([]RequestItem, 0, len(body.Items))
	boxes := 0
	for _, it := range body.Items {
		ref := strings.TrimSpace(it.ProductRef)
		if ref == "" {
			continue
		}
		if it.Qty <= 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_qty",
				"a line needs a quantity above zero", map[string]string{"productRef": ref})
			return
		}
		if it.Box {
			boxes++
		}
		next.Items = append(next.Items, RequestItem{ProductRef: ref, Qty: it.Qty, Box: it.Box})
	}
	if boxes > 1 {
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_boxes",
			"one decorative box per parcel; the transport box is the warehouse's", nil)
		return
	}

	// Recompute every line's warnings and keep only the reasons that are
	// still needed: a reason for a rule that no longer fires is noise in the
	// paperwork the warehouse reads.
	lines, err := h.lines(r.Context(), next, reasonsOf(body.Items))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	who := ""
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		who = c.Email
	}
	now := time.Now().UTC()
	var missing []map[string]any
	next.Overrides = nil
	for _, line := range lines {
		unexplained := Unexplained(line.ProductRef, line.Warnings, overridesFor(line, who, now))
		if len(unexplained) > 0 {
			rules := make([]string, 0, len(unexplained))
			for _, u := range unexplained {
				rules = append(rules, u.Rule)
			}
			missing = append(missing, map[string]any{"productRef": line.ProductRef, "rules": rules})
			continue
		}
		next.Overrides = append(next.Overrides, overridesFor(line, who, now)...)
	}
	if len(missing) > 0 {
		httpx.Error(w, http.StatusUnprocessableEntity, "reason_required",
			"a line the rules warn about needs a reason", map[string]any{"items": missing})
		return
	}

	next.UpdatedAt, next.UpdatedBy = &now, who
	if err := h.repo.SaveRequest(r.Context(), next); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	view, err := h.viewRequest(r.Context(), next)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, view)
}

// ReadyRequest handles POST /influence/requests/{id}/ready: from here 1C
// picks it up, so nothing may be missing.
func (h *Handler) ReadyRequest(w http.ResponseWriter, r *http.Request) {
	req, err := h.repo.GetRequest(r.Context(), httpx.PathParam(r, "id"))
	if h.requestFailed(w, err) {
		return
	}
	if req.Status != RequestDraft {
		httpx.Error(w, http.StatusConflict, "not_a_draft", "the request is not a draft", nil)
		return
	}
	if len(req.Items) == 0 {
		httpx.Error(w, http.StatusUnprocessableEntity, "empty_request", "the parcel has no products in it", nil)
		return
	}
	if req.WarehouseRef == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "no_warehouse", "say which warehouse ships it", nil)
		return
	}
	blogger, err := h.repo.GetBlogger(r.Context(), req.BloggerID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	// Without an address the warehouse has nowhere to send it, and the
	// request would be refused by 1C a poll later with nobody watching.
	if blogger.ShipEnc == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "no_shipping",
			"the blogger has no delivery details", nil)
		return
	}
	now := time.Now().UTC()
	req.Status, req.ReadyAt, req.UpdatedAt = RequestReady, &now, &now
	if c, _ := httpx.FromContext(r.Context()); c != nil {
		req.UpdatedBy = c.Email
	}
	if err := h.repo.SaveRequest(r.Context(), req); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "save failed", nil)
		return
	}
	view, err := h.viewRequest(r.Context(), req)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "reload failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, view)
}

// DeleteRequest handles DELETE /influence/requests/{id}; drafts only.
func (h *Handler) DeleteRequest(w http.ResponseWriter, r *http.Request) {
	req, err := h.repo.GetRequest(r.Context(), httpx.PathParam(r, "id"))
	if h.requestFailed(w, err) {
		return
	}
	if req.Status != RequestDraft {
		httpx.Error(w, http.StatusConflict, "not_a_draft",
			"a request 1C has seen is history; cancel it instead", nil)
		return
	}
	if err := h.repo.DeleteRequest(r.Context(), req.ID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CheckProduct handles GET /influence/requests/check: what the rules say
// about one product for one blogger, before it is added. The picker asks
// this as the manager types, so adding a product is never a surprise.
func (h *Handler) CheckProduct(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	blogger, err := h.repo.GetBlogger(r.Context(), strings.TrimSpace(q.Get("blogger")))
	if errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_blogger", "no such blogger", nil)
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	ref := strings.TrimSpace(q.Get("product"))
	products, err := h.repo.ProductsByRef(r.Context(), []string{ref})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	product, ok := products[ref]
	if !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "unknown_product", "no such product", nil)
		return
	}
	stock, err := h.repo.StockFor(r.Context(), []string{ref})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	recent, err := h.repo.RecentSends(r.Context(), blogger.ID, time.Now().UTC().Add(-RepeatWindow),
		strings.TrimSpace(q.Get("request")))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	qty, _ := number(q.Get("qty"))
	warnings := Check(CheckInput{
		Product: product, Stock: stock[ref], WarehouseRef: strings.TrimSpace(q.Get("warehouse")),
		BloggerCountry: blogger.Country, Qty: qty, Recent: recent[ref],
	})
	httpx.JSON(w, http.StatusOK, map[string]any{
		"product":  product,
		"warnings": warnings,
		"recent":   recent[ref],
		"market":   MarketOf(blogger.Country),
	})
}

// ---------- plumbing ----------

// lines builds every line of a request with its warnings, reading the
// products, the stock and the blogger's recent parcels once.
func (h *Handler) lines(ctx context.Context, req Request, reasons map[string]string) ([]itemView, error) {
	refs := make([]string, 0, len(req.Items))
	for _, it := range req.Items {
		refs = append(refs, it.ProductRef)
	}
	products, err := h.repo.ProductsByRef(ctx, refs)
	if err != nil {
		return nil, err
	}
	stock, err := h.repo.StockFor(ctx, refs)
	if err != nil {
		return nil, err
	}
	blogger, err := h.repo.GetBlogger(ctx, req.BloggerID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	recent, err := h.repo.RecentSends(ctx, req.BloggerID, time.Now().UTC().Add(-RepeatWindow), req.ID)
	if err != nil {
		return nil, err
	}

	out := make([]itemView, 0, len(req.Items))
	for _, it := range req.Items {
		p := products[it.ProductRef]
		line := itemView{
			RequestItem: it, Name: p.Name, Article: p.Article,
			Recent: recent[it.ProductRef], Reason: reasons[it.ProductRef],
		}
		line.Warnings = Check(CheckInput{
			Product: p, Stock: stock[it.ProductRef], WarehouseRef: req.WarehouseRef,
			BloggerCountry: blogger.Country, Qty: it.Qty, Recent: recent[it.ProductRef],
		})
		out = append(out, line)
	}
	return out, nil
}

// viewRequest reads a request back with its lines and the reasons already
// stored on it.
func (h *Handler) viewRequest(ctx context.Context, req Request) (requestView, error) {
	stored := map[string]string{}
	for _, o := range req.Overrides {
		stored[o.ProductRef] = o.Reason
	}
	lines, err := h.lines(ctx, req, stored)
	if err != nil {
		return requestView{}, err
	}
	out := requestView{Request: req, Lines: lines}
	if blogger, err := h.repo.GetBlogger(ctx, req.BloggerID); err == nil {
		out.Blogger.ID, out.Blogger.Handle = blogger.ID, blogger.Handle
		out.Blogger.Name, out.Blogger.Country = blogger.Name, blogger.Country
		out.Blogger.Market = MarketOf(blogger.Country)
	}
	return out, nil
}

// overridesFor turns one line's reason into an override per warning: the
// warehouse reads them rule by rule, and a rule that fires later without a
// reason has to stand out.
func overridesFor(line itemView, who string, now time.Time) []Override {
	reason := strings.TrimSpace(line.Reason)
	if reason == "" {
		return nil
	}
	out := make([]Override, 0, len(line.Warnings))
	for _, w := range line.Warnings {
		out = append(out, Override{ProductRef: line.ProductRef, Rule: w.Rule, Reason: reason, By: who, At: now})
	}
	return out
}

func reasonsOf(items []itemReq) map[string]string {
	out := map[string]string{}
	for _, it := range items {
		if r := strings.TrimSpace(it.Reason); r != "" {
			out[strings.TrimSpace(it.ProductRef)] = r
		}
	}
	return out
}

func (h *Handler) requestFailed(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "no such request", nil)
	default:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
	}
	return true
}
