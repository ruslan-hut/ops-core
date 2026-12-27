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

// unknownProductsCap bounds the health report's list of stock rows whose
// product hasn't landed yet: the count is the signal, the ids are a sample.
const unknownProductsCap = 50

// Outcome reports what one upsert did. Stale means the row was older than
// what is stored and nothing was written — a delayed retry must not roll
// data back.
type Outcome struct {
	Created bool
	Stale   bool
}

// Repo stores the module's data: the 1C-owned catalogue and the directories
// the team keeps itself (bloggers, countries, monthly plans).
type Repo struct {
	db         *mongo.Database
	products   *mongo.Collection
	stock      *mongo.Collection
	meta       *mongo.Collection
	bloggers   *mongo.Collection
	partners   *mongo.Collection
	countries  *mongo.Collection
	plans      *mongo.Collection
	requests   *mongo.Collection
	ads        *mongo.Collection
	promoSales *mongo.Collection

	quarters     *mongo.Collection
	countryNotes *mongo.Collection
}

// NewRepo binds the repo to its collections.
func NewRepo(db *mongo.Database) *Repo {
	return &Repo{
		db:         db,
		products:   db.Collection("influence_products"),
		stock:      db.Collection("influence_stock"),
		meta:       db.Collection("influence_meta"),
		bloggers:   db.Collection("influence_bloggers"),
		partners:   db.Collection("influence_country_partners"),
		countries:  db.Collection("influence_countries"),
		plans:      db.Collection("influence_plans"),
		requests:   db.Collection("influence_requests"),
		ads:        db.Collection("influence_ads"),
		promoSales: db.Collection("influence_promo_sales"),

		quarters:     db.Collection("influence_quarters"),
		countryNotes: db.Collection("influence_country_notes"),
	}
}

// UpsertProduct stores one product. The ordering rule is in the filter: a row
// whose ДатаИзменения is older than the stored one doesn't match, the upsert
// then tries to insert a duplicate _id, and that error is what "stale" is.
// An equal timestamp matches and rewrites the same values, so re-sending a
// row stays the documented no-op.
func (r *Repo) UpsertProduct(ctx context.Context, p Product) (Outcome, error) {
	set := bson.M{
		"code":                p.Code,
		"article":             p.Article,
		"name":                p.Name,
		"parent_ref":          p.ParentRef,
		"group":               p.Group,
		"status":              p.Status,
		"status_at":           p.StatusAt,
		"markets":             p.Markets,
		"eu_cert":             p.EUCert,
		"no_foreign_shipping": p.NoForeignShipping,
		"marketing":           p.Marketing,
		"cost":                p.Cost,
		"retired":             p.Retired,
		"changed_at":          p.ChangedAt,
		"synced_at":           p.SyncedAt,
	}
	res, err := r.products.UpdateOne(ctx,
		bson.M{"_id": p.Ref, "changed_at": bson.M{"$lte": p.ChangedAt}},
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

// RetireProduct marks a product gone, as DeletionMark = true does. Nothing is
// hard-deleted: shipment history still references retired products.
func (r *Repo) RetireProduct(ctx context.Context, ref string, now time.Time) (bool, error) {
	res, err := r.products.UpdateOne(ctx,
		bson.M{"_id": ref},
		bson.M{"$set": bson.M{"retired": true, "synced_at": now}},
	)
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}

// SetSample records the product team's «є зразок» flag. It comes from their
// sheet, so it is written apart from the 1C push and never cleared by one.
func (r *Repo) SetSample(ctx context.Context, ref string, has bool) (bool, error) {
	res, err := r.products.UpdateOne(ctx,
		bson.M{"_id": ref},
		bson.M{"$set": bson.M{"has_sample": has}},
	)
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}

// UpsertStock stores one product's stock on one warehouse, under the same
// ordering rule as UpsertProduct (ДатаРасчета).
func (r *Repo) UpsertStock(ctx context.Context, s Stock) (Outcome, error) {
	set := bson.M{
		"product_ref":   s.ProductRef,
		"warehouse_ref": s.WarehouseRef,
		"warehouse":     s.Warehouse,
		"free":          s.Free,
		"three_weeks":   s.ThreeWeeks,
		"calculated_at": s.CalculatedAt,
		"synced_at":     s.SyncedAt,
	}
	res, err := r.stock.UpdateOne(ctx,
		bson.M{"_id": s.ID, "calculated_at": bson.M{"$lte": s.CalculatedAt}},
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

// Query narrows a product list.
type Query struct {
	// Text matches code, article or name, case-insensitively.
	Text string
	// Market keeps products sent to that market only.
	Market string
	// MarketingOnly keeps marketing items only.
	MarketingOnly bool
	// IncludeRetired keeps products 1C has retired.
	IncludeRetired bool
	Limit          int64
}

// ListProducts returns products by name, narrowed by q.
func (r *Repo) ListProducts(ctx context.Context, q Query) ([]Product, error) {
	filter := bson.M{}
	if !q.IncludeRetired {
		filter["retired"] = bson.M{"$ne": true}
	}
	if q.MarketingOnly {
		filter["marketing"] = true
	}
	if q.Market != "" {
		filter["markets"] = q.Market
	}
	if q.Text != "" {
		rx := bson.Regex{Pattern: regexp.QuoteMeta(q.Text), Options: "i"}
		filter["$or"] = []bson.M{
			{"name": rx}, {"code": rx}, {"article": rx},
		}
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 200
	}
	cur, err := r.products.Find(ctx, filter,
		options.Find().SetSort(bson.D{{Key: "name", Value: 1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Product{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// StockFor returns the stock rows of the given products, grouped by product.
func (r *Repo) StockFor(ctx context.Context, refs []string) (map[string][]Stock, error) {
	out := map[string][]Stock{}
	if len(refs) == 0 {
		return out, nil
	}
	cur, err := r.stock.Find(ctx,
		bson.M{"product_ref": bson.M{"$in": refs}},
		options.Find().SetSort(bson.D{{Key: "warehouse", Value: 1}}))
	if err != nil {
		return nil, err
	}
	rows := []Stock{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	for _, s := range rows {
		out[s.ProductRef] = append(out[s.ProductRef], s)
	}
	return out, nil
}

// Warehouse is one place stock is reported for, as the picker offers it.
type Warehouse struct {
	Ref  string `bson:"_id"  json:"ref"`
	Name string `bson:"name" json:"name"`
}

// Warehouses lists the warehouses 1C sends stock for. They are not a
// directory of their own: the stock rows say which places exist, and that is
// exactly the set a parcel can ship from.
func (r *Repo) Warehouses(ctx context.Context) ([]Warehouse, error) {
	cur, err := r.stock.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$group", Value: bson.M{"_id": "$warehouse_ref", "name": bson.M{"$last": "$warehouse"}}}},
		{{Key: "$sort", Value: bson.D{{Key: "name", Value: 1}}}},
	})
	if err != nil {
		return nil, err
	}
	out := []Warehouse{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Stats is what the ingest health report says about this module.
type Stats struct {
	Products        int64     `json:"products"`
	Retired         int64     `json:"retired"`
	LastProductPush time.Time `json:"lastProductPush,omitempty"`
	StockRows       int64     `json:"stockRows"`
	LastStockPush   time.Time `json:"lastStockPush,omitempty"`
	// UnknownProducts are stock rows whose product hasn't arrived yet. Stock
	// is stored anyway; this is how the gap becomes visible.
	UnknownProducts []string `json:"unknownProducts,omitempty"`
	// UnknownAds are ad ids 1C paid against that OpsCore does not hold.
	UnknownAds []string `json:"unknownAds,omitempty"`
	// UnknownPromos are codes 1C sold against that no blogger holds.
	UnknownPromos []string `json:"unknownPromos,omitempty"`
	// AcceptedWithoutDocument are parcels 1C took but never sent a document
	// for — nothing else would ever mention them.
	AcceptedWithoutDocument []string `json:"acceptedWithoutDocument,omitempty"`
}

// Stats reads the counts and freshness the health endpoint reports.
func (r *Repo) Stats(ctx context.Context) (Stats, error) {
	var out Stats
	var err error
	if out.Products, err = r.products.CountDocuments(ctx, bson.M{}); err != nil {
		return Stats{}, err
	}
	if out.Retired, err = r.products.CountDocuments(ctx, bson.M{"retired": true}); err != nil {
		return Stats{}, err
	}
	if out.StockRows, err = r.stock.CountDocuments(ctx, bson.M{}); err != nil {
		return Stats{}, err
	}
	if out.LastProductPush, err = lastSync(ctx, r.products); err != nil {
		return Stats{}, err
	}
	if out.LastStockPush, err = lastSync(ctx, r.stock); err != nil {
		return Stats{}, err
	}
	if out.UnknownProducts, err = r.unknownProducts(ctx); err != nil {
		return Stats{}, err
	}
	if out.UnknownAds, err = r.UnknownAds(ctx); err != nil {
		return Stats{}, err
	}
	if out.UnknownPromos, err = r.UnknownPromos(ctx); err != nil {
		return Stats{}, err
	}
	if out.AcceptedWithoutDocument, err = r.StaleRequests(ctx, 24*time.Hour); err != nil {
		return Stats{}, err
	}
	return out, nil
}

func lastSync(ctx context.Context, c *mongo.Collection) (time.Time, error) {
	var row struct {
		SyncedAt time.Time `bson:"synced_at"`
	}
	err := c.FindOne(ctx, bson.M{},
		options.FindOne().SetSort(bson.D{{Key: "synced_at", Value: -1}}).
			SetProjection(bson.M{"synced_at": 1})).Decode(&row)
	if err == mongo.ErrNoDocuments {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return row.SyncedAt, nil
}

// unknownProducts lists products referenced by stock that OpsCore doesn't
// hold yet, up to unknownProductsCap.
func (r *Repo) unknownProducts(ctx context.Context) ([]string, error) {
	cur, err := r.stock.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$group", Value: bson.M{"_id": "$product_ref"}}},
		{{Key: "$lookup", Value: bson.M{
			"from": "influence_products", "localField": "_id",
			"foreignField": "_id", "as": "product",
		}}},
		{{Key: "$match", Value: bson.M{"product": bson.M{"$size": 0}}}},
		{{Key: "$limit", Value: unknownProductsCap}},
	})
	if err != nil {
		return nil, err
	}
	rows := []struct {
		Ref string `bson:"_id"`
	}{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	var out []string
	for _, row := range rows {
		out = append(out, row.Ref)
	}
	return out, nil
}

// sampleReportID is the single document holding the last sample-sheet run.
const sampleReportID = "samples"

// PutSampleReport stores the last run, so the screen can say when the flag
// was last read and what did not match.
func (r *Repo) PutSampleReport(ctx context.Context, rep SampleReport) error {
	_, err := r.meta.UpdateOne(ctx,
		bson.M{"_id": sampleReportID},
		bson.M{"$set": bson.M{"report": rep}},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}

// SampleReport returns the last run, or a zero report when there was none.
func (r *Repo) SampleReport(ctx context.Context) (SampleReport, error) {
	var row struct {
		Report SampleReport `bson:"report"`
	}
	err := r.meta.FindOne(ctx, bson.M{"_id": sampleReportID}).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return SampleReport{}, nil
	}
	return row.Report, err
}

// ---------- read-back for the 1C reconciliation ----------

// SyncProduct is one product in the narrow shape 1C reconciles against: the
// key it pushed and just enough to recognise the row in a log. Field names
// are 1C's own, so the driver reads the answer with the same names it sent.
type SyncProduct struct {
	Ref     string `bson:"_id"               json:"Ref_Key"`
	Code    string `bson:"code,omitempty"    json:"Code,omitempty"`
	Article string `bson:"article,omitempty" json:"Артикул,omitempty"`
	Name    string `bson:"name,omitempty"    json:"Description,omitempty"`
}

// SyncStock is one stock row in the same shape. Its key is the pair, as in
// the push.
type SyncStock struct {
	ProductRef   string `bson:"product_ref"         json:"Товар_Key"`
	WarehouseRef string `bson:"warehouse_ref"       json:"Склад_Key"`
	Warehouse    string `bson:"warehouse,omitempty" json:"Склад,omitempty"`
}

// ListProductsForSync returns every product OpsCore still holds as live.
// Retired rows are left out on purpose: 1C compares this list with its own
// selection and retires what is missing here, so a retired row coming back
// would be retired a second time on every run.
func (r *Repo) ListProductsForSync(ctx context.Context) ([]SyncProduct, error) {
	cur, err := r.products.Find(ctx,
		bson.M{"retired": bson.M{"$ne": true}},
		options.Find().
			SetProjection(bson.M{"code": 1, "article": 1, "name": 1}).
			SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]SyncProduct, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListStockForSync returns the stock rows of products that are still live.
// A row whose product never arrived is kept — the health report names those,
// and hiding them here would make the gap harder to see, not smaller.
func (r *Repo) ListStockForSync(ctx context.Context) ([]SyncStock, error) {
	cur, err := r.stock.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$lookup", Value: bson.M{
			"from": "influence_products", "localField": "product_ref",
			"foreignField": "_id", "as": "product",
		}}},
		{{Key: "$match", Value: bson.M{"product.retired": bson.M{"$ne": true}}}},
		{{Key: "$project", Value: bson.M{"product_ref": 1, "warehouse_ref": 1, "warehouse": 1}}},
		{{Key: "$sort", Value: bson.D{
			{Key: "product_ref", Value: 1}, {Key: "warehouse_ref", Value: 1},
		}}},
	})
	if err != nil {
		return nil, err
	}
	out := make([]SyncStock, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
