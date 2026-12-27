package influence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// requestCounterID is the document holding the last request number. A parcel
// is quoted by its number on the phone and in 1C, so the numbers are a plain
// sequence rather than an id nobody can read out.
const requestCounterID = "request_number"

// NextRequestID reserves the next number. The $inc is the whole of the
// locking: two managers pressing "new request" at once get two numbers.
func (r *Repo) NextRequestID(ctx context.Context) (string, error) {
	var row struct {
		N int64 `bson:"n"`
	}
	err := r.meta.FindOneAndUpdate(ctx,
		bson.M{"_id": requestCounterID},
		bson.M{"$inc": bson.M{"n": 1}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After),
	).Decode(&row)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("INF-%06d", row.N), nil
}

// SaveRequest inserts or replaces a request.
func (r *Repo) SaveRequest(ctx context.Context, req Request) error {
	_, err := r.requests.ReplaceOne(ctx, bson.M{"_id": req.ID}, req, options.Replace().SetUpsert(true))
	return err
}

// GetRequest returns one request.
func (r *Repo) GetRequest(ctx context.Context, id string) (Request, error) {
	var req Request
	err := r.requests.FindOne(ctx, bson.M{"_id": id}).Decode(&req)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Request{}, ErrNotFound
	}
	return req, err
}

// RequestsByID reads the parcels the ads name, keyed by id.
func (r *Repo) RequestsByID(ctx context.Context, ids []string) (map[string]Request, error) {
	out := map[string]Request{}
	if len(ids) == 0 {
		return out, nil
	}
	cur, err := r.requests.Find(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return nil, err
	}
	rows := []Request{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	for _, q := range rows {
		out[q.ID] = q
	}
	return out, nil
}

// DeleteRequest removes a request outright. Only a draft ever reaches this:
// once 1C has seen a request it is history, and history is not deleted.
func (r *Repo) DeleteRequest(ctx context.Context, id string) error {
	res, err := r.requests.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// RequestQuery narrows a request list.
type RequestQuery struct {
	BloggerID string
	Status    string
	Limit     int64
}

// ListRequests returns requests newest first.
func (r *Repo) ListRequests(ctx context.Context, q RequestQuery) ([]Request, error) {
	filter := bson.M{}
	if q.BloggerID != "" {
		filter["blogger_id"] = q.BloggerID
	}
	if q.Status != "" {
		filter["status"] = q.Status
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	cur, err := r.requests.Find(ctx, filter,
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Request{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// RecentSends returns what this blogger has already been sent, or is about to
// be sent, since `since`, by product. Drafts count: a product already in an
// unsent parcel is spoken for, and the manager should see that before adding
// it twice (Z7).
func (r *Repo) RecentSends(ctx context.Context, bloggerID string, since time.Time, exclude string) (map[string][]Sent, error) {
	filter := bson.M{
		"blogger_id": bloggerID,
		"created_at": bson.M{"$gte": since},
		"status":     bson.M{"$ne": RequestCanceled},
	}
	if exclude != "" {
		filter["_id"] = bson.M{"$ne": exclude}
	}
	cur, err := r.requests.Find(ctx, filter,
		options.Find().SetProjection(bson.M{"items.product_ref": 1, "created_at": 1, "status": 1}))
	if err != nil {
		return nil, err
	}
	rows := []Request{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := map[string][]Sent{}
	for _, req := range rows {
		for _, it := range req.Items {
			out[it.ProductRef] = append(out[it.ProductRef], Sent{
				RequestID: req.ID, At: req.CreatedAt,
				Planned: req.Status == RequestDraft || req.Status == RequestReady,
			})
		}
	}
	return out, nil
}

// ProductsByRef reads the products a request mentions, keyed by ref.
func (r *Repo) ProductsByRef(ctx context.Context, refs []string) (map[string]Product, error) {
	out := map[string]Product{}
	if len(refs) == 0 {
		return out, nil
	}
	cur, err := r.products.Find(ctx, bson.M{"_id": bson.M{"$in": refs}})
	if err != nil {
		return nil, err
	}
	rows := []Product{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	for _, p := range rows {
		out[p.Ref] = p
	}
	return out, nil
}
