package influence

import (
	"context"
	"errors"
	"regexp"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrNotFound means no such card, country or plan.
var ErrNotFound = errors.New("not found")

// ErrHandleTaken means another live card already uses that Instagram handle.
var ErrHandleTaken = errors.New("handle already belongs to another blogger")

// ErrPromoTaken means another live card already uses that promo code: a code
// identifies one blogger, which is what makes sales attributable (C9).
var ErrPromoTaken = errors.New("promo code already belongs to another blogger")

// BloggerQuery narrows a blogger list.
type BloggerQuery struct {
	// Text matches the handle, the name or the promo code.
	Text    string
	Country string
	Status  string
	Type    string
	// IncludeArchived keeps cards that were archived.
	IncludeArchived bool
	Limit           int64
}

// ListBloggers returns cards by handle, narrowed by q. Delivery details never
// travel with a list: the sealed value is dropped and only HasShipping says
// that there is something to open. A card from here is therefore not a card
// to save — read it with GetBlogger first, or the write puts back a copy with
// no address.
func (r *Repo) ListBloggers(ctx context.Context, q BloggerQuery) ([]Blogger, error) {
	filter := bson.M{}
	if !q.IncludeArchived {
		filter["archived"] = bson.M{"$ne": true}
	}
	if q.Country != "" {
		filter["country"] = q.Country
	}
	if q.Status != "" {
		filter["status"] = q.Status
	}
	if q.Type != "" {
		filter["btype"] = q.Type
	}
	if q.Text != "" {
		rx := bson.Regex{Pattern: regexp.QuoteMeta(q.Text), Options: "i"}
		filter["$or"] = []bson.M{{"handle": rx}, {"name": rx}, {"promo_code": rx}}
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 200
	}
	cur, err := r.bloggers.Find(ctx, filter,
		options.Find().SetSort(bson.D{{Key: "handle", Value: 1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Blogger{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].HasShipping = out[i].ShipEnc != ""
		out[i].ShipEnc = ""
	}
	return out, nil
}

// GetBlogger returns one card, sealed details and all — the caller decides
// whether to open them.
func (r *Repo) GetBlogger(ctx context.Context, id string) (Blogger, error) {
	var b Blogger
	err := r.bloggers.FindOne(ctx, bson.M{"_id": id}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Blogger{}, ErrNotFound
	}
	if err != nil {
		return Blogger{}, err
	}
	b.HasShipping = b.ShipEnc != ""
	return b, nil
}

// BloggerByPromo finds the card a promo code belongs to. This is the lookup
// the sales flow does for every 1C row, which is why the code is indexed.
func (r *Repo) BloggerByPromo(ctx context.Context, code string) (Blogger, error) {
	var b Blogger
	err := r.bloggers.FindOne(ctx, bson.M{"promo_code": code, "archived": bson.M{"$ne": true}}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Blogger{}, ErrNotFound
	}
	if err != nil {
		return Blogger{}, err
	}
	b.HasShipping = b.ShipEnc != ""
	return b, nil
}

// SaveBlogger inserts or replaces a card. The handle and the promo code are
// checked against the other live cards first: both are how a person and a
// sale find their way back to this card, so neither may point at two.
func (r *Repo) SaveBlogger(ctx context.Context, b Blogger) error {
	if err := r.freeOf(ctx, "handle", b.Handle, b.ID, ErrHandleTaken); err != nil {
		return err
	}
	if b.PromoCode != "" {
		if err := r.freeOf(ctx, "promo_code", b.PromoCode, b.ID, ErrPromoTaken); err != nil {
			return err
		}
	}
	_, err := r.bloggers.ReplaceOne(ctx, bson.M{"_id": b.ID}, b, options.Replace().SetUpsert(true))
	return err
}

// freeOf reports whether another live card holds that value in field.
func (r *Repo) freeOf(ctx context.Context, field, value, selfID string, taken error) error {
	if value == "" {
		return nil
	}
	n, err := r.bloggers.CountDocuments(ctx, bson.M{
		field:      value,
		"_id":      bson.M{"$ne": selfID},
		"archived": bson.M{"$ne": true},
	}, options.Count().SetLimit(1))
	if err != nil {
		return err
	}
	if n > 0 {
		return taken
	}
	return nil
}

// ArchiveBlogger hides a card without deleting it: shipments, ads and sales
// still reference the blogger, and a card is archived far more often by
// mistake than on purpose.
func (r *Repo) ArchiveBlogger(ctx context.Context, id string, now time.Time, by string) error {
	res, err := r.bloggers.UpdateOne(ctx, bson.M{"_id": id},
		bson.M{"$set": bson.M{"archived": true, "updated_at": now, "updated_by": by}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- countries ----------

// ListCountries returns every country card, by code.
func (r *Repo) ListCountries(ctx context.Context) ([]Country, error) {
	cur, err := r.countries.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Country{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetCountry returns one country card.
func (r *Repo) GetCountry(ctx context.Context, code string) (Country, error) {
	var c Country
	err := r.countries.FindOne(ctx, bson.M{"_id": code}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Country{}, ErrNotFound
	}
	return c, err
}

// SaveCountry inserts or replaces a country card.
func (r *Repo) SaveCountry(ctx context.Context, c Country) error {
	_, err := r.countries.ReplaceOne(ctx, bson.M{"_id": c.Code}, c, options.Replace().SetUpsert(true))
	return err
}

// CountBloggersByCountry returns how many live cards each country holds — the
// number the country list shows beside each market.
func (r *Repo) CountBloggersByCountry(ctx context.Context) (map[string]int, error) {
	cur, err := r.bloggers.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"archived": bson.M{"$ne": true}}}},
		{{Key: "$group", Value: bson.M{"_id": "$country", "n": bson.M{"$sum": 1}}}},
	})
	if err != nil {
		return nil, err
	}
	rows := []struct {
		Code string `bson:"_id"`
		N    int    `bson:"n"`
	}{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, row := range rows {
		if row.Code != "" {
			out[row.Code] = row.N
		}
	}
	return out, nil
}

// ---------- plans ----------

// ListPlans returns the months stored, newest first.
func (r *Repo) ListPlans(ctx context.Context, limit int64) ([]Plan, error) {
	if limit <= 0 {
		limit = 24
	}
	cur, err := r.plans.Find(ctx, bson.M{},
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Plan{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetPlan returns one month's plan.
func (r *Repo) GetPlan(ctx context.Context, month string) (Plan, error) {
	var p Plan
	err := r.plans.FindOne(ctx, bson.M{"_id": month}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Plan{}, ErrNotFound
	}
	return p, err
}

// SavePlan inserts or replaces a month's plan.
func (r *Repo) SavePlan(ctx context.Context, p Plan) error {
	_, err := r.plans.ReplaceOne(ctx, bson.M{"_id": p.Month}, p, options.Replace().SetUpsert(true))
	return err
}
