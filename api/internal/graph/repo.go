package graph

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrNotFound is returned by the single-record getters.
var ErrNotFound = errors.New("graph: not found")

// ErrDuplicate is returned when an insert collides with the natural key
// (an edge's identity, a concept's or direction's name).
var ErrDuplicate = errors.New("graph: duplicate")

// Repo owns the graph collections.
type Repo struct {
	edges      *mongo.Collection
	concepts   *mongo.Collection
	directions *mongo.Collection
	defects    *mongo.Collection
	ids        *mongo.Collection
	meta       *mongo.Collection
	history    *mongo.Collection
}

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{
		edges:      db.Collection("graph_edges"),
		concepts:   db.Collection("graph_concepts"),
		directions: db.Collection("graph_directions"),
		defects:    db.Collection("graph_defects"),
		ids:        db.Collection("graph_ids"),
		meta:       db.Collection("graph_meta"),
		history:    db.Collection("graph_history"),
	}
}

const metaID = "current"

// ---------------------------------------------------------------------------
// Edges
// ---------------------------------------------------------------------------

func (r *Repo) ListEdges(ctx context.Context) ([]Edge, error) {
	cur, err := r.edges.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "r", Value: 1}, {Key: "from.key", Value: 1}, {Key: "to.key", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Edge, 0)
	return out, cur.All(ctx, &out)
}

// EdgesTouching returns every edge with key at either end.
func (r *Repo) EdgesTouching(ctx context.Context, key string) ([]Edge, error) {
	cur, err := r.edges.Find(ctx, bson.M{"$or": bson.A{bson.M{"from.key": key}, bson.M{"to.key": key}}})
	if err != nil {
		return nil, err
	}
	out := make([]Edge, 0)
	return out, cur.All(ctx, &out)
}

func (r *Repo) GetEdge(ctx context.Context, id string) (Edge, error) {
	var e Edge
	err := r.edges.FindOne(ctx, bson.M{"_id": id}).Decode(&e)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return e, ErrNotFound
	}
	return e, err
}

// FindEdge looks an edge up by its natural identity.
func (r *Repo) FindEdge(ctx context.Context, typ, fromKey, toKey string) (Edge, error) {
	var e Edge
	err := r.edges.FindOne(ctx, bson.M{"r": typ, "from.key": fromKey, "to.key": toKey}).Decode(&e)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return e, ErrNotFound
	}
	return e, err
}

// InsertEdge writes a new edge; the unique identity index turns a repeat
// into ErrDuplicate.
func (r *Repo) InsertEdge(ctx context.Context, e Edge) error {
	if e.ID == "" {
		e.ID = "GE" + uuid.NewString()
	}
	_, err := r.edges.InsertOne(ctx, e)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicate
	}
	return err
}

func (r *Repo) UpdateEdge(ctx context.Context, id string, set bson.M) error {
	res, err := r.edges.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) DeleteEdge(ctx context.Context, id string) error {
	res, err := r.edges.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// BulkUpsertEdges writes edges by identity: an existing (r, from, to) keeps
// its _id, a new one takes the id the caller minted.
func (r *Repo) BulkUpsertEdges(ctx context.Context, edges []Edge) error {
	if len(edges) == 0 {
		return nil
	}
	models := make([]mongo.WriteModel, 0, len(edges))
	for _, e := range edges {
		set := bson.M{
			"r": e.R, "from": e.From, "to": e.To, "k": e.Class, "o": e.Origin, "s": e.Src, "c": e.Conf,
			"why": e.Why, "status": e.Status, "by": e.By, "on": e.On, "e": e.Evidence, "cand": e.Cand, "ctx": e.Ctx,
			"source": e.Source, "local_edit": e.LocalEdit, "imported_at": e.ImportedAt,
			"updated_at": e.UpdatedAt, "updated_by": e.UpdatedBy,
		}
		models = append(models, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"r": e.R, "from.key": e.From.Key, "to.key": e.To.Key}).
			SetUpdate(bson.M{"$set": set, "$setOnInsert": bson.M{"_id": e.ID, "created_at": e.CreatedAt}}).
			SetUpsert(true))
	}
	_, err := r.edges.BulkWrite(ctx, models, options.BulkWrite().SetOrdered(false))
	return err
}

// DeleteEdgesByID removes the given edges.
func (r *Repo) DeleteEdgesByID(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res, err := r.edges.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// RetargetKey rewrites every edge endpoint from oldKey to newKey — used
// when a later import numbers a task group that only had a portal key.
func (r *Repo) RetargetKey(ctx context.Context, oldKey, newKey string) error {
	if _, err := r.edges.UpdateMany(ctx, bson.M{"from.key": oldKey}, bson.M{"$set": bson.M{"from.key": newKey}}); err != nil {
		return err
	}
	_, err := r.edges.UpdateMany(ctx, bson.M{"to.key": oldKey}, bson.M{"$set": bson.M{"to.key": newKey}})
	return err
}

// ---------------------------------------------------------------------------
// Concepts
// ---------------------------------------------------------------------------

func (r *Repo) ListConcepts(ctx context.Context) ([]Concept, error) {
	cur, err := r.concepts.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Concept, 0)
	return out, cur.All(ctx, &out)
}

func (r *Repo) GetConcept(ctx context.Context, id string) (Concept, error) {
	var c Concept
	err := r.concepts.FindOne(ctx, bson.M{"_id": id}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return c, ErrNotFound
	}
	return c, err
}

func (r *Repo) InsertConcept(ctx context.Context, c Concept) error {
	if c.ID == "" {
		c.ID = "GC" + uuid.NewString()
	}
	_, err := r.concepts.InsertOne(ctx, c)
	return err
}

func (r *Repo) UpdateConcept(ctx context.Context, id string, set bson.M) error {
	res, err := r.concepts.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) DeleteConcept(ctx context.Context, id string) error {
	res, err := r.concepts.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) BulkUpsertConcepts(ctx context.Context, cs []Concept) error {
	return bulkReplace(ctx, r.concepts, len(cs), func(i int) (string, any) { return cs[i].ID, cs[i] })
}

// ---------------------------------------------------------------------------
// Directions
// ---------------------------------------------------------------------------

func (r *Repo) ListDirections(ctx context.Context) ([]Direction, error) {
	cur, err := r.directions.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Direction, 0)
	return out, cur.All(ctx, &out)
}

func (r *Repo) GetDirection(ctx context.Context, id string) (Direction, error) {
	var d Direction
	err := r.directions.FindOne(ctx, bson.M{"_id": id}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return d, ErrNotFound
	}
	return d, err
}

func (r *Repo) InsertDirection(ctx context.Context, d Direction) error {
	if d.ID == "" {
		d.ID = "GD" + uuid.NewString()
	}
	_, err := r.directions.InsertOne(ctx, d)
	return err
}

func (r *Repo) UpdateDirection(ctx context.Context, id string, set bson.M) error {
	res, err := r.directions.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) DeleteDirection(ctx context.Context, id string) error {
	res, err := r.directions.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) BulkUpsertDirections(ctx context.Context, ds []Direction) error {
	return bulkReplace(ctx, r.directions, len(ds), func(i int) (string, any) { return ds[i].ID, ds[i] })
}

// ---------------------------------------------------------------------------
// Defects
// ---------------------------------------------------------------------------

func (r *Repo) ListDefects(ctx context.Context) ([]Defect, error) {
	cur, err := r.defects.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "key", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Defect, 0)
	return out, cur.All(ctx, &out)
}

func (r *Repo) GetDefect(ctx context.Context, id string) (Defect, error) {
	var d Defect
	err := r.defects.FindOne(ctx, bson.M{"_id": id}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return d, ErrNotFound
	}
	return d, err
}

func (r *Repo) InsertDefect(ctx context.Context, d Defect) error {
	_, err := r.defects.InsertOne(ctx, d)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicate
	}
	return err
}

func (r *Repo) UpdateDefect(ctx context.Context, id string, set bson.M) error {
	res, err := r.defects.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) BulkUpsertDefects(ctx context.Context, ds []Defect) error {
	return bulkReplace(ctx, r.defects, len(ds), func(i int) (string, any) { return ds[i].ID, ds[i] })
}

func (r *Repo) DeleteDefectsByID(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res, err := r.defects.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// ---------------------------------------------------------------------------
// Pipeline id map, meta, history
// ---------------------------------------------------------------------------

func (r *Repo) ListIDs(ctx context.Context) ([]IDMap, error) {
	cur, err := r.ids.Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	out := make([]IDMap, 0)
	return out, cur.All(ctx, &out)
}

func (r *Repo) BulkUpsertIDs(ctx context.Context, ids []IDMap) error {
	return bulkReplace(ctx, r.ids, len(ids), func(i int) (string, any) { return ids[i].ID, ids[i] })
}

// DeleteIDsByKey drops every mapping onto the given portal keys — used when
// a record is deleted so its pipeline id can be reissued.
func (r *Repo) DeleteIDsByKey(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := r.ids.DeleteMany(ctx, bson.M{"key": bson.M{"$in": keys}})
	return err
}

// GetMeta returns the current meta document, or (nil, nil) before the
// first import.
func (r *Repo) GetMeta(ctx context.Context) (*Meta, error) {
	var m Meta
	err := r.meta.FindOne(ctx, bson.M{"_id": metaID}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repo) SetMeta(ctx context.Context, m Meta) error {
	m.ID = metaID
	_, err := r.meta.ReplaceOne(ctx, bson.M{"_id": metaID}, m, options.Replace().SetUpsert(true))
	return err
}

func (r *Repo) AppendHistory(ctx context.Context, h History) error {
	if h.ID == "" {
		h.ID = "GH" + uuid.NewString()
	}
	if h.At.IsZero() {
		h.At = time.Now().UTC()
	}
	_, err := r.history.InsertOne(ctx, h)
	return err
}

// ListHistory returns the newest rows first, optionally for one key.
func (r *Repo) ListHistory(ctx context.Context, key string, offset, limit int) ([]History, int64, error) {
	filter := bson.M{}
	if key != "" {
		filter["key"] = key
	}
	total, err := r.history.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	cur, err := r.history.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "at", Value: -1}}).
		SetSkip(int64(offset)).SetLimit(int64(limit)))
	if err != nil {
		return nil, 0, err
	}
	out := make([]History, 0)
	return out, total, cur.All(ctx, &out)
}

// bulkReplace upserts n documents by _id (ReplaceOne, unordered).
func bulkReplace(ctx context.Context, coll *mongo.Collection, n int, at func(i int) (string, any)) error {
	if n == 0 {
		return nil
	}
	models := make([]mongo.WriteModel, 0, n)
	for i := 0; i < n; i++ {
		id, doc := at(i)
		models = append(models, mongo.NewReplaceOneModel().
			SetFilter(bson.M{"_id": id}).
			SetReplacement(doc).
			SetUpsert(true))
	}
	_, err := coll.BulkWrite(ctx, models, options.BulkWrite().SetOrdered(false))
	return err
}
