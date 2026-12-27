package onecsync

// The shipment hand-off: 1C pulls the parcels the influence manager marked
// ready, acknowledges each with the document it made, and pushes that
// document back on every change.
//
// The pull is deliberately a *pull*: 1C decides when it can book a document,
// and a push would have us retrying into a system that may be mid-close. The
// acknowledgement is what makes it safe against a crash in between — the
// same request comes back on the next poll, and repeating the same `accept`
// is a no-op.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/influence"
)

// maxShipmentDocBatch bounds a push of documents: each is one request read
// and one write, and 1C sends them as they change rather than in bulk.
const maxShipmentDocBatch = 500

// ShipmentStore is what the hand-off needs of the influence module.
type ShipmentStore interface {
	Pending(ctx context.Context, limit int64) ([]influence.Request, error)
	Accept(ctx context.Context, id, docKey, docNo string, docDate *time.Time, miKey, counterparty string) (influence.Request, error)
	Reject(ctx context.Context, id, reason string) (influence.Request, error)
	RequestByNumber(ctx context.Context, number string) (influence.Request, error)
	ApplyShipmentDoc(ctx context.Context, req influence.Request, doc influence.ShipmentDoc) (influence.Outcome, error)
	// ShippingOf opens a blogger's sealed delivery details. They are
	// decrypted in this one answer and nowhere else.
	ShippingOf(ctx context.Context, bloggerID string) (influence.Blogger, influence.Shipping, error)
	ProductsByRef(ctx context.Context, refs []string) (map[string]influence.Product, error)
}

// WithShipments sets the store behind the hand-off.
func (s *Syncer) WithShipments(store ShipmentStore) *Syncer {
	s.shipments = store
	return s
}

// ---------- the queue 1C polls ----------

// ShipmentRequests handles GET /integrations/onec/shipment-requests.
func (h *Handler) ShipmentRequests(w http.ResponseWriter, r *http.Request) {
	store := h.sync.shipments
	if store == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "module_unavailable",
			"the influence module is not configured on this server", nil)
		return
	}
	reqs, err := store.Pending(r.Context(), 100)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}

	out := make([]map[string]any, 0, len(reqs))
	for _, req := range reqs {
		blogger, shipping, err := store.ShippingOf(r.Context(), req.BloggerID)
		if err != nil {
			// A parcel whose address cannot be read is not shippable, and
			// handing 1C a request without one would have it refuse a poll
			// later. Leave it in the queue and say so in the log.
			slog.Warn("influence.shipment_request_skipped", "request", req.ID, "err", err)
			continue
		}
		refs := make([]string, 0, len(req.Items))
		for _, it := range req.Items {
			refs = append(refs, it.ProductRef)
		}
		products, _ := store.ProductsByRef(r.Context(), refs)

		goods := make([]map[string]any, 0, len(req.Items))
		for _, it := range req.Items {
			line := map[string]any{"Товар_Key": it.ProductRef, "Количество": it.Qty}
			if it.Box {
				line["Коробка"] = true
			}
			if p, ok := products[it.ProductRef]; ok {
				line["Наименование"] = p.Name
			}
			goods = append(goods, line)
		}
		warnings := make([]map[string]string, 0, len(req.Overrides))
		for _, o := range req.Overrides {
			warnings = append(warnings, map[string]string{
				"Товар_Key": o.ProductRef, "Правило": o.Rule, "Причина": o.Reason,
			})
		}
		out = append(out, map[string]any{
			"id":        req.ID,
			"Дата":      req.ReadyAt,
			"Склад_Key": req.WarehouseRef,
			"Блогер": map[string]any{
				"id": blogger.ID, "Ник": "@" + blogger.Handle,
				"Контрагент_Key": blogger.CounterpartyKey,
			},
			"Получатель": map[string]any{
				"ФИО": recipientName(shipping), "Телефон": shipping.Phone,
				"Страна": shipping.Country, "Город": shipping.City,
				"Индекс": shipping.Zip, "Адрес": shipping.Addr,
			},
			"Товары":            goods,
			"УказанияДляСборки": req.AssemblyNote,
			"Предупреждения":    warnings,
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"shipment-requests": out})
}

func recipientName(s influence.Shipping) string {
	return strings.TrimSpace(strings.TrimSpace(s.Name) + " " + strings.TrimSpace(s.Surname))
}

// ---------- the acknowledgement ----------

type wireAccept struct {
	DocumentKey  string `json:"Документ_Key"`
	Number       string `json:"Номер"`
	Date         string `json:"Дата"`
	Counterparty string `json:"Контрагент_Key"`
	MIKey        string `json:"ЗаявкаМИ_Key"`
}

// AcceptShipmentRequest handles POST …/shipment-requests/{id}/accept.
func (h *Handler) AcceptShipmentRequest(w http.ResponseWriter, r *http.Request) {
	store := h.sync.shipments
	if store == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "module_unavailable", "the influence module is not configured", nil)
		return
	}
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	var body wireAccept
	if err := json.Unmarshal(raw, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_json", "body is not a valid acknowledgement", nil)
		return
	}
	docKey := normRef(body.DocumentKey)
	if docKey == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_document", "Документ_Key is required", nil)
		return
	}
	id := strings.TrimSpace(httpx.PathParam(r, "id"))

	h.run(w, r, "influence_shipment_requests", "accept", 1, func(dry bool) (Result, error) {
		res := Result{DryRun: dry}
		if dry {
			res.Updated++
			return res, nil
		}
		_, err := store.Accept(r.Context(), id, docKey, strings.TrimSpace(body.Number),
			optionalTime(parseOneCTime(body.Date)), normRef(body.MIKey), normRef(body.Counterparty))
		if err != nil {
			return res, err
		}
		res.Updated++
		return res, nil
	})
}

// RejectShipmentRequest handles POST …/shipment-requests/{id}/reject.
func (h *Handler) RejectShipmentRequest(w http.ResponseWriter, r *http.Request) {
	store := h.sync.shipments
	if store == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "module_unavailable", "the influence module is not configured", nil)
		return
	}
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"Причина"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_json", "body is not a valid rejection", nil)
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		// A rejection without a reason would put the parcel back on the
		// manager's desk with nothing to act on.
		httpx.Error(w, http.StatusUnprocessableEntity, "reason_required", "Причина is required", nil)
		return
	}
	id := strings.TrimSpace(httpx.PathParam(r, "id"))

	h.run(w, r, "influence_shipment_requests", "reject", 1, func(dry bool) (Result, error) {
		res := Result{DryRun: dry}
		if dry {
			res.Updated++
			return res, nil
		}
		if _, err := store.Reject(r.Context(), id, reason); err != nil {
			return res, err
		}
		res.Updated++
		return res, nil
	})
}

// ---------- the document ----------

type wireShipmentLine struct {
	Table     string      `json:"Таблица"`
	ProductID string      `json:"Товар_Key"`
	Name      string      `json:"Наименование"`
	Qty       json.Number `json:"Количество"`
	Cost      json.Number `json:"Себестоимость"`
}

type wireShipmentDoc struct {
	DocumentKey string             `json:"Документ_Key"`
	RequestID   string             `json:"ИДЗаявкиOpsCore"`
	Number      string             `json:"Номер"`
	Date        string             `json:"Дата"`
	StatusKey   string             `json:"Статус_Key"`
	Status      string             `json:"Статус"`
	Stage       string             `json:"Стадия"`
	Posted      bool               `json:"Проведен"`
	Deletion    bool               `json:"DeletionMark"`
	TTN         string             `json:"НомерТТН"`
	Lines       []wireShipmentLine `json:"Товары"`
	CostTotal   json.Number        `json:"СебестоимостьИтого"`
	ChangedAt   string             `json:"ДатаИзменения"`
}

// toDoc maps one pushed document.
func (w wireShipmentDoc) toDoc(now time.Time) (influence.ShipmentDoc, error) {
	key := normRef(w.DocumentKey)
	if key == "" {
		return influence.ShipmentDoc{}, errors.New("Документ_Key is required")
	}
	if strings.TrimSpace(w.Status) == "" && normRef(w.StatusKey) == "" {
		return influence.ShipmentDoc{}, errors.New("Статус is required")
	}
	changed := parseOneCTime(w.ChangedAt)
	if changed.IsZero() {
		return influence.ShipmentDoc{}, errors.New("ДатаИзменения is required")
	}
	doc := influence.ShipmentDoc{
		Key: key, Number: strings.TrimSpace(w.Number),
		Date:      optionalTime(parseOneCTime(w.Date)),
		StatusKey: normRef(w.StatusKey), Status: strings.TrimSpace(w.Status),
		Stage: strings.TrimSpace(w.Stage), Posted: w.Posted, Deleted: w.Deletion,
		TTN: strings.TrimSpace(w.TTN), ChangedAt: changed, SyncedAt: now,
	}
	var sum float64
	for _, l := range w.Lines {
		ref := normRef(l.ProductID)
		if ref == "" {
			return influence.ShipmentDoc{}, errors.New("a line has no Товар_Key")
		}
		qty, err := optionalNumber(l.Qty, "Количество")
		if err != nil {
			return influence.ShipmentDoc{}, err
		}
		cost, err := optionalNumber(l.Cost, "Себестоимость")
		if err != nil {
			return influence.ShipmentDoc{}, err
		}
		sum += cost
		doc.Lines = append(doc.Lines, influence.ShipmentLine{
			Table: strings.TrimSpace(l.Table), ProductRef: ref,
			Name: strings.TrimSpace(l.Name), Qty: qty, Cost: cost,
		})
	}
	total, err := optionalNumber(w.CostTotal, "СебестоимостьИтого")
	if err != nil {
		return influence.ShipmentDoc{}, err
	}
	doc.CostTotal = total
	// The total is what the accountants booked, so it wins; the difference
	// is recorded rather than quietly absorbed.
	if total > 0 && sum > 0 && !nearly(total, sum) {
		doc.CostNote = "lines add up to " + trimFloat(sum) + ", the document says " + trimFloat(total)
	}
	if total == 0 && sum > 0 {
		doc.CostTotal = sum
	}
	return doc, nil
}

// UpsertShipmentDocs mirrors the РасходнаяНакладная 1C made for a parcel.
func (h *Handler) UpsertShipmentDocs(w http.ResponseWriter, r *http.Request) {
	raw, ok := h.readBody(w, r)
	if !ok {
		return
	}
	rows, err := decodeRows[wireShipmentDoc](raw)
	if err != nil {
		h.decodeError(w, err)
		return
	}
	if !h.checkBatch(w, len(rows), maxShipmentDocBatch) {
		return
	}
	h.run(w, r, "influence_shipment_documents", "upsert", len(rows), func(dry bool) (Result, error) {
		return h.sync.UpsertShipmentDocs(r.Context(), rows, dry)
	})
}

// UpsertShipmentDocs applies the documents.
func (s *Syncer) UpsertShipmentDocs(ctx context.Context, rows []wireShipmentDoc, dryRun bool) (Result, error) {
	res := Result{DryRun: dryRun}
	if s.shipments == nil {
		return res, errInfluenceUnavailable
	}
	now := time.Now().UTC()

	for i, row := range rows {
		doc, err := row.toDoc(now)
		if err != nil {
			res.skip(rowLabel(i, row.DocumentKey) + ": " + err.Error())
			continue
		}
		number := strings.TrimSpace(row.RequestID)
		req, err := s.shipments.RequestByNumber(ctx, number)
		if errors.Is(err, influence.ErrNotFound) {
			res.skip(rowLabel(i, row.DocumentKey) + ": unknown_request " + number)
			continue
		}
		if err != nil {
			return res, err
		}
		// One request, one document (P8). A second key for the same parcel
		// is a bug on the 1C side, not something to overwrite.
		if req.DocumentKey != "" && req.DocumentKey != doc.Key {
			res.skip(rowLabel(i, row.DocumentKey) + ": already_accepted with another document")
			continue
		}
		if dryRun {
			res.Updated++
			continue
		}
		out, err := s.shipments.ApplyShipmentDoc(ctx, req, doc)
		if err != nil {
			return res, err
		}
		switch {
		case out.Stale:
			res.skip(rowLabel(i, row.DocumentKey) + ": ДатаИзменения is older than the stored document")
		case out.Created:
			res.Created++
		default:
			res.Updated++
		}
		if doc.CostNote != "" {
			res.note(rowLabel(i, row.DocumentKey) + ": " + doc.CostNote)
		}
	}
	return res, nil
}

// nearly compares two sums of money to the kopiyka.
func nearly(a, b float64) bool {
	d := a - b
	return d < 0.01 && d > -0.01
}

func trimFloat(v float64) string { return influence.TrimNumber(v) }
