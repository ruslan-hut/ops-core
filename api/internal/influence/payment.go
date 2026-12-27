package influence

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Paying for an ad. The manager raises an invoice or a service act in 1C
// with the ad's id on it; 1C pushes the payment request as it always did,
// now carrying that document and its own answer to "was it actually paid" —
// a posted cash order, not a status, because «Оплачено по контракту» is not
// among the statuses it has (P12).
//
// OpsCore confirms nothing by hand (F1): the ad is paid when 1C says the
// money left, and the sum it says is the sum the ad costs (Z16, F2).

// AdPayment is what 1C says about paying for one ad.
type AdPayment struct {
	// RequestRef is the ЗаявкаНаОплату this came from.
	RequestRef  string     `bson:"request_ref,omitempty"  json:"requestRef,omitempty"`
	BasisKind   string     `bson:"basis_kind,omitempty"   json:"basisKind,omitempty"`
	BasisNumber string     `bson:"basis_number,omitempty" json:"basisNumber,omitempty"`
	BasisDate   *time.Time `bson:"basis_date,omitempty"   json:"basisDate,omitempty"`
	Status      string     `bson:"status,omitempty"       json:"status,omitempty"`
	Paid        bool       `bson:"paid,omitempty"         json:"paid,omitempty"`
	PaidAt      *time.Time `bson:"paid_at,omitempty"      json:"paidAt,omitempty"`
	// PaidUAH is this ad's share of what was paid. One invoice often covers
	// a month of ads with one blogger, and it is split between them exactly
	// as a parcel is — equally, because nothing in the document says
	// otherwise.
	PaidUAH float64 `bson:"paid_uah,omitempty" json:"paidUah,omitempty"`
	// Shared is how many ads that payment covered, so the screen can say
	// "a third of invoice 17" rather than an unexplained number.
	Shared int `bson:"shared,omitempty" json:"shared,omitempty"`
}

// Payment is one payment request as the module reads it.
type Payment struct {
	RequestRef  string
	Status      string
	BasisKind   string
	BasisNumber string
	BasisDate   *time.Time
	AdIDs       []string
	Paid        bool
	PaidAt      *time.Time
	// PaidUAH is the whole payment; each ad gets its share.
	PaidUAH float64
}

// unknownAdsCap bounds the sample of unmatched ad ids kept for health.
const unknownAdsCap = 25

// ApplyPayment writes a payment onto every ad it names and returns the ids
// that match no ad. Those are kept rather than dropped: the money was paid
// either way, and a typo in the 1C document should be visible, not silent.
func (r *Repo) ApplyPayment(ctx context.Context, p Payment) ([]string, error) {
	if len(p.AdIDs) == 0 {
		return nil, nil
	}
	// The sum is split by what the document lists, not by how many ids we
	// could match: an id may name an ad that has not been created yet, and
	// a share that changed depending on when you looked would be
	// irreproducible. A typo instead shows up as unknown_ad in health, and
	// correcting the document in 1C re-sends the request and fixes every
	// share at once.
	share := p.PaidUAH
	if n := len(p.AdIDs); n > 1 {
		share = p.PaidUAH / float64(n)
	}
	payment := AdPayment{
		RequestRef: p.RequestRef, BasisKind: p.BasisKind, BasisNumber: p.BasisNumber,
		BasisDate: p.BasisDate, Status: p.Status, Paid: p.Paid, PaidAt: p.PaidAt,
		PaidUAH: share, Shared: len(p.AdIDs),
	}

	var unknown []string
	for _, id := range p.AdIDs {
		res, err := r.ads.UpdateOne(ctx, bson.M{"_id": id},
			bson.M{"$set": bson.M{"payment": payment}})
		if err != nil {
			return unknown, err
		}
		if res.MatchedCount == 0 {
			unknown = append(unknown, id)
		}
	}
	if err := r.noteUnknownAds(ctx, unknown); err != nil {
		return unknown, err
	}
	return unknown, nil
}

// noteUnknownAds records ids that matched no ad, for the ingest health
// report. The list is capped and simply replaced: it is a sample of what is
// wrong now, not a journal.
func (r *Repo) noteUnknownAds(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > unknownAdsCap {
		ids = ids[:unknownAdsCap]
	}
	_, err := r.meta.UpdateOne(ctx,
		bson.M{"_id": "payments"},
		bson.M{"$set": bson.M{"unknown_ads": ids, "at": time.Now().UTC()}},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}

// UnknownAds returns the ad ids 1C last paid against that OpsCore doesn't
// hold.
func (r *Repo) UnknownAds(ctx context.Context) ([]string, error) {
	var row struct {
		IDs []string `bson:"unknown_ads"`
	}
	err := r.meta.FindOne(ctx, bson.M{"_id": "payments"}).Decode(&row)
	if err != nil {
		return nil, nil // nothing recorded yet is not a problem
	}
	return row.IDs, nil
}
