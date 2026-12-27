package influence

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Sales made with a blogger's promo code, one row per 1C document (C8), and
// the ROMI they add up to over a period a person picks by hand (Z10).
//
// Three things decide the shape:
//
//   - A return is an ordinary row with negative revenue and cost, so a sum
//     over a period nets it out by itself. Nothing here subtracts.
//   - The link between a code and a blogger lives in OpsCore (C9), so a code
//     nobody holds is stored all the same and surfaces in health: the sale
//     happened, and losing it would be worse than not knowing whose it is.
//   - Who sees what (F3): ROMI is for everyone in the section, the gross
//     profit and the cost of sales behind it for a head of department and
//     above. The split is in the handler, not here.

// Document kinds 1C sends.
const (
	SaleDocument   = "Реализация"
	ReturnDocument = "Возврат"
)

// PromoSale is one 1C document carrying a promo code.
type PromoSale struct {
	Ref    string    `bson:"_id"              json:"ref"`
	Kind   string    `bson:"kind"             json:"kind"`
	Number string    `bson:"number,omitempty" json:"number,omitempty"`
	Date   time.Time `bson:"date"             json:"date"`
	// Promo is the code as the document was written; the blogger it belongs
	// to is resolved on read, because a card may be renamed or arrive later.
	Promo string `bson:"promo" json:"promo"`
	// Revenue is without VAT, Cost is what 1C computed for the movements,
	// both in UAH (P11, F2). A return carries them negative.
	Revenue   float64   `bson:"revenue"            json:"revenue"`
	Cost      float64   `bson:"cost"               json:"cost"`
	Channel   string    `bson:"channel,omitempty"  json:"channel,omitempty"`
	Retired   bool      `bson:"retired,omitempty"  json:"retired,omitempty"`
	ChangedAt time.Time `bson:"changed_at"         json:"changedAt"`
	SyncedAt  time.Time `bson:"synced_at"          json:"syncedAt"`
}

// Profit is the gross profit of one document: revenue less the cost of the
// goods. OpsCore computes it; 1C sends the two numbers.
func (s PromoSale) Profit() float64 { return s.Revenue - s.Cost }

// UpsertPromoSale stores one document, under the same ordering rule as the
// catalogue: a row older than the stored one changes nothing.
func (r *Repo) UpsertPromoSale(ctx context.Context, s PromoSale) (Outcome, error) {
	set := bson.M{
		"kind": s.Kind, "number": s.Number, "date": s.Date, "promo": s.Promo,
		"revenue": s.Revenue, "cost": s.Cost, "channel": s.Channel,
		"retired": s.Retired, "changed_at": s.ChangedAt, "synced_at": s.SyncedAt,
	}
	res, err := r.promoSales.UpdateOne(ctx,
		bson.M{"_id": s.Ref, "changed_at": bson.M{"$lte": s.ChangedAt}},
		bson.M{"$set": set},
		options.UpdateOne().SetUpsert(true),
	)
	switch {
	case mongo.IsDuplicateKeyError(err):
		return Outcome{Stale: true}, nil
	case err != nil:
		return Outcome{}, err
	}
	return Outcome{Created: res.UpsertedID != nil}, nil
}

// PromoTotals is what a period's sales add up to for one code.
type PromoTotals struct {
	Promo     string    `json:"promo"`
	Revenue   float64   `json:"revenue"`
	Cost      float64   `json:"cost"`
	Profit    float64   `json:"profit"`
	Documents int       `json:"documents"`
	Returns   int       `json:"returns"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
}

// PromoTotalsFor sums a period's documents for one promo code. Returns are
// ordinary rows with negative numbers, so they net out here without a rule
// of their own.
func (r *Repo) PromoTotalsFor(ctx context.Context, promo string, from, to time.Time) (PromoTotals, error) {
	out := PromoTotals{Promo: promo, From: from, To: to}
	if promo == "" {
		return out, nil
	}
	cur, err := r.promoSales.Find(ctx, bson.M{
		"promo":   promo,
		"retired": bson.M{"$ne": true},
		"date":    bson.M{"$gte": from, "$lte": to},
	})
	if err != nil {
		return out, err
	}
	rows := []PromoSale{}
	if err := cur.All(ctx, &rows); err != nil {
		return out, err
	}
	out = SumPromoSales(rows)
	out.Promo, out.From, out.To = promo, from, to
	return out, nil
}

// SumPromoSales adds a set of documents up. A return is an ordinary row with
// negative numbers, so it nets out here by itself — nothing subtracts.
func SumPromoSales(rows []PromoSale) PromoTotals {
	var out PromoTotals
	for _, s := range rows {
		if s.Retired {
			continue
		}
		out.Revenue += s.Revenue
		out.Cost += s.Cost
		out.Documents++
		if s.Kind == ReturnDocument {
			out.Returns++
		}
	}
	out.Profit = out.Revenue - out.Cost
	return out
}

// ROMIValue is (gross profit − what the ads cost) ÷ what the ads cost × 100.
// Known is false with nothing to divide by, which is a different answer from
// "zero return".
func ROMIValue(profit, adCost float64) (float64, bool) {
	if !(adCost > 0) {
		return 0, false
	}
	return (profit - adCost) / adCost * 100, true
}

// UnknownPromos lists the codes 1C sold against that no live blogger holds.
// The sales are kept; this is how the gap becomes visible.
func (r *Repo) UnknownPromos(ctx context.Context) ([]string, error) {
	cur, err := r.promoSales.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"retired": bson.M{"$ne": true}}}},
		{{Key: "$group", Value: bson.M{"_id": "$promo"}}},
		{{Key: "$lookup", Value: bson.M{
			"from": "influence_bloggers", "localField": "_id",
			"foreignField": "promo_code", "as": "blogger",
		}}},
		{{Key: "$match", Value: bson.M{"blogger": bson.M{"$size": 0}}}},
		{{Key: "$limit", Value: unknownAdsCap}},
	})
	if err != nil {
		return nil, err
	}
	rows := []struct {
		Promo string `bson:"_id"`
	}{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	var out []string
	for _, row := range rows {
		if row.Promo != "" {
			out = append(out, row.Promo)
		}
	}
	return out, nil
}

// ROMI is one blogger's return over a period: what the promo code's sales
// earned against what the ads cost.
type ROMIResult struct {
	BloggerID string      `json:"bloggerId"`
	Promo     string      `json:"promo,omitempty"`
	From      time.Time   `json:"from"`
	To        time.Time   `json:"to"`
	Sales     PromoTotals `json:"sales"`
	// AdCost is what the period's ads cost, the same cost the score uses.
	AdCost float64 `json:"adCost"`
	Ads    int     `json:"ads"`
	// Value is (profit − cost) ÷ cost × 100; Known is false when there is
	// nothing to divide by, which is a different answer from "zero".
	Value float64 `json:"value,omitempty"`
	Known bool    `json:"known"`
}

// BloggerROMI sums a blogger's promo sales and ad costs over a period. The
// ads counted are the ones that came out inside it: an ad still to be
// published has not earned anything yet, and counting its cost would make
// every month start deep in the red.
func (r *Repo) BloggerROMI(ctx context.Context, b Blogger, from, to time.Time) (ROMIResult, error) {
	out := ROMIResult{BloggerID: b.ID, Promo: b.PromoCode, From: from, To: to}
	totals, err := r.PromoTotalsFor(ctx, b.PromoCode, from, to)
	if err != nil {
		return out, err
	}
	out.Sales = totals

	ads, err := r.ListAds(ctx, AdQuery{BloggerID: b.ID, Limit: 5000})
	if err != nil {
		return out, err
	}
	rev, err := r.currentSettings(ctx)
	if err != nil {
		return out, err
	}
	s := rev.Settings
	s.Base = "UAH" // Promo documents report profit in UAH.
	out.AdCost, out.Ads = PublishedCost(s.adsInBase(ads), from, to)
	out.Value, out.Known = ROMIValue(totals.Profit, out.AdCost)
	return out, nil
}

// PublishedCost is what the adverts that came out inside a period cost, and
// how many they are.
func PublishedCost(ads []Ad, from, to time.Time) (cost float64, n int) {
	for _, a := range ads {
		if !a.Counted() || a.PublishedAt == nil || a.PublishedAt.Before(from) || a.PublishedAt.After(to) {
			continue
		}
		cost += a.Cost()
		n++
	}
	return cost, n
}

// ErrNoPromo means the blogger holds no promo code, so there is nothing to
// sum sales against.
var ErrNoPromo = errors.New("the blogger has no promo code")
