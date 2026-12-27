package influence

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Handing a parcel to 1C, and taking back what 1C made of it.
//
// 1C pulls the ready requests on its own schedule, books each one as a
// ЗаявкаНаПроведенняМІ and creates the РасходнаяНакладная «Маркетинг» from
// it, then acknowledges. From the acknowledgement on the request is
// read-only here: the document is 1C's, and what is edited there wins (C11).

// Errors the accept path answers with.
var (
	// ErrAlreadyAccepted means another document was already booked for this
	// request. Two documents for one parcel is a bug on the 1C side, and
	// overwriting the first silently would hide it.
	ErrAlreadyAccepted = errors.New("the request was already accepted with another document")
	// ErrRequestCancelled means the manager cancelled it after 1C read it.
	ErrRequestCancelled = errors.New("the request was cancelled")
	// ErrNotReady means the request is not waiting for 1C at all.
	ErrNotReady = errors.New("the request is not ready to be taken")
)

// Pending returns the requests waiting for 1C, oldest first — the queue it
// polls. A request 1C already took is not here: it answers for it now.
func (r *Repo) Pending(ctx context.Context, limit int64) ([]Request, error) {
	if limit <= 0 {
		limit = 100
	}
	cur, err := r.requests.Find(ctx, bson.M{"status": RequestReady},
		options.Find().SetSort(bson.D{{Key: "ready_at", Value: 1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Request{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Accept records the document 1C made. Repeating the same acknowledgement is
// a no-op, which is what makes the pull safe against a crash between making
// the documents and acknowledging them: the next poll returns the same
// request, 1C finds what it already made and simply says so again.
func (r *Repo) Accept(ctx context.Context, id, docKey, docNo string, docDate *time.Time, miKey, counterparty string) (Request, error) {
	req, err := r.GetRequest(ctx, id)
	if err != nil {
		return Request{}, err
	}
	switch {
	case req.Status == RequestCanceled:
		return req, ErrRequestCancelled
	case req.Status == RequestTaken && req.DocumentKey != "" && req.DocumentKey != docKey:
		return req, ErrAlreadyAccepted
	case req.Status == RequestTaken && req.DocumentKey == docKey:
		return req, nil // the same acknowledgement again
	case req.Status != RequestReady:
		return req, ErrNotReady
	}

	now := time.Now().UTC()
	// An earlier rejection is history once the parcel is taken: leaving it
	// on the screen beside "in 1C" would read as a problem that is still
	// open.
	req.RejectReason, req.RejectedAt = "", nil
	req.Status, req.TakenAt = RequestTaken, &now
	req.DocumentKey, req.DocumentNo, req.DocumentDate = docKey, docNo, docDate
	req.MIKey, req.UpdatedAt, req.UpdatedBy = miKey, &now, "1c"
	if err := r.SaveRequest(ctx, req); err != nil {
		return req, err
	}
	// 1C creates the counterparty for a blogger it has never shipped to and
	// returns its key; keeping it saves the next request the same work (C5).
	if counterparty != "" {
		_, _ = r.bloggers.UpdateOne(ctx, bson.M{"_id": req.BloggerID},
			bson.M{"$set": bson.M{"counterparty_key": counterparty}})
	}
	return req, nil
}

// Reject sends the request back to the manager with 1C's reason. It becomes
// a draft again: the reason usually means a line has to change, and a draft
// is the only state in which it can.
func (r *Repo) Reject(ctx context.Context, id, reason string) (Request, error) {
	req, err := r.GetRequest(ctx, id)
	if err != nil {
		return Request{}, err
	}
	if req.Status == RequestTaken {
		return req, ErrAlreadyAccepted
	}
	now := time.Now().UTC()
	req.Status, req.RejectReason, req.RejectedAt = RequestDraft, reason, &now
	req.ReadyAt, req.UpdatedAt, req.UpdatedBy = nil, &now, "1c"
	return req, r.SaveRequest(ctx, req)
}

// RequestByNumber finds a request by the number 1C quotes (INF-000123).
func (r *Repo) RequestByNumber(ctx context.Context, number string) (Request, error) {
	return r.GetRequest(ctx, number)
}

// ApplyShipmentDoc stores the document 1C sent and carries its write-off
// cost onto the ads that parcel served. It reports whether anything was
// written: an older document than the stored one changes nothing.
func (r *Repo) ApplyShipmentDoc(ctx context.Context, req Request, doc ShipmentDoc) (Outcome, error) {
	if req.Doc != nil && doc.ChangedAt.Before(req.Doc.ChangedAt) {
		return Outcome{Stale: true}, nil
	}
	created := req.Doc == nil
	req.Doc = &doc
	// A document deleted in 1C leaves the parcel with the manager again:
	// nothing is being shipped, and the request must be re-raised.
	if doc.Deleted {
		req.Status = RequestDraft
		req.RejectReason = "the document was deleted in 1C"
		req.ReadyAt = nil
	}
	now := time.Now().UTC()
	req.UpdatedAt, req.UpdatedBy = &now, "1c"
	if err := r.SaveRequest(ctx, req); err != nil {
		return Outcome{}, err
	}
	if err := r.applyParcelCost(ctx, req); err != nil {
		return Outcome{Created: created}, err
	}
	return Outcome{Created: created}, nil
}

// applyParcelCost writes the parcel's write-off cost onto the ads it served,
// split between them (Z9). Which ads those are is the ads' own say: each
// names the request it came in.
func (r *Repo) applyParcelCost(ctx context.Context, req Request) error {
	if req.Doc == nil || !req.Doc.Posted {
		// Before the document is posted the cost is provisional; writing it
		// onto an ad would make its score move for no reason anyone could
		// explain.
		return nil
	}
	boxes := map[string]bool{}
	for _, it := range req.Items {
		if it.Box {
			boxes[it.ProductRef] = true
		}
	}
	goods, box := req.Doc.GoodsAndBox(boxes)

	cur, err := r.ads.Find(ctx, bson.M{"shipment_id": req.ID})
	if err != nil {
		return err
	}
	ads := []Ad{}
	if err := cur.All(ctx, &ads); err != nil {
		return err
	}
	if len(ads) == 0 {
		return nil
	}
	for _, a := range ads {
		if _, err := r.ads.UpdateOne(ctx, bson.M{"_id": a.ID}, bson.M{"$set": bson.M{
			"goods_cost": goods, "box_cost": box, "block_size": len(ads),
		}}); err != nil {
			return err
		}
	}
	return nil
}

// StaleRequests lists requests 1C accepted but never sent a document for,
// older than `age` — the gap the health report has to show, because nothing
// else would ever mention it.
func (r *Repo) StaleRequests(ctx context.Context, age time.Duration) ([]string, error) {
	cutoff := time.Now().UTC().Add(-age)
	cur, err := r.requests.Find(ctx, bson.M{
		"status":   RequestTaken,
		"doc":      bson.M{"$exists": false},
		"taken_at": bson.M{"$lt": cutoff},
	}, options.Find().SetLimit(unknownAdsCap).SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, err
	}
	rows := []struct {
		ID string `bson:"_id"`
	}{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	var out []string
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out, nil
}

// ShipmentStore is the hand-off's view of the module: the repo plus the key
// that opens a blogger's delivery details. It exists so that the one place
// addresses are decrypted for 1C is this one, rather than the ingest package
// holding a cipher of its own.
type ShipmentStore struct {
	*Repo
	cipher *PersonalCipher
}

// NewShipmentStore wires the hand-off's store.
func NewShipmentStore(repo *Repo, cipher *PersonalCipher) *ShipmentStore {
	return &ShipmentStore{Repo: repo, cipher: cipher}
}

// ShippingOf opens a blogger's delivery details for the one answer 1C needs
// them in. Without a key, or with details that do not open, the parcel is
// not shippable and the caller leaves it in the queue.
func (s *ShipmentStore) ShippingOf(ctx context.Context, bloggerID string) (Blogger, Shipping, error) {
	b, err := s.GetBlogger(ctx, bloggerID)
	if err != nil {
		return Blogger{}, Shipping{}, err
	}
	if b.ShipEnc == "" {
		return b, Shipping{}, errors.New("the blogger has no delivery details")
	}
	if s.cipher == nil {
		return b, Shipping{}, errors.New("this server has no key to read delivery details")
	}
	plain, err := s.cipher.Open(b.ShipEnc, b.ID)
	if err != nil {
		return b, Shipping{}, err
	}
	var out Shipping
	if err := decodeShipping(plain, &out); err != nil {
		return b, Shipping{}, err
	}
	return b, out, nil
}
