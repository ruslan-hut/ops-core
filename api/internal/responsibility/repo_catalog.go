package responsibility

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNodeNotFound = errors.New("responsibility: catalog node not found")

type CatalogRepo struct{ coll *mongo.Collection }

func NewCatalogRepo(db *mongo.Database) *CatalogRepo {
	return &CatalogRepo{coll: db.Collection("process_catalog")}
}

// List returns every node in sheet order (order asc, then name for
// stability when orders collide after manual inserts).
func (r *CatalogRepo) List(ctx context.Context) ([]Node, error) {
	opts := options.Find().SetSort(bson.D{{Key: "order", Value: 1}, {Key: "name", Value: 1}})
	cur, err := r.coll.Find(ctx, bson.M{}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Node, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CatalogRepo) Get(ctx context.Context, id string) (Node, error) {
	var n Node
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&n)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return n, ErrNodeNotFound
	}
	return n, err
}

func (r *CatalogRepo) Insert(ctx context.Context, n Node) error {
	_, err := r.coll.InsertOne(ctx, n)
	return err
}

func (r *CatalogRepo) Update(ctx context.Context, id string, set bson.M) error {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNodeNotFound
	}
	return nil
}

func (r *CatalogRepo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// CountChildren backs the delete guard — a node with children must be
// removed bottom-up so the editor never orphans a subtree silently. Shared
// processes count for every macro they belong to, primary or extra.
func (r *CatalogRepo) CountChildren(ctx context.Context, id string) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"$or": []bson.M{
		{"parent_id": id},
		{"extra_parent_ids": id},
	}})
}

// BulkUpsert replaces each node by _id (insert when absent). Used by the
// import commit, which pre-resolves IDs via the merge key so existing nodes
// keep their identity.
func (r *CatalogRepo) BulkUpsert(ctx context.Context, nodes []Node) error {
	if len(nodes) == 0 {
		return nil
	}
	models := make([]mongo.WriteModel, 0, len(nodes))
	for _, n := range nodes {
		models = append(models, mongo.NewReplaceOneModel().
			SetFilter(bson.M{"_id": n.ID}).
			SetReplacement(n).
			SetUpsert(true))
	}
	_, err := r.coll.BulkWrite(ctx, models)
	return err
}

// DeleteMissing removes every node whose _id is not in keep — the second
// half of a replace-mode import. Returns the ids it deleted so the caller
// can unlink matrix rows that pointed at them.
func (r *CatalogRepo) DeleteMissing(ctx context.Context, keep []string) ([]string, error) {
	filter := bson.M{"_id": bson.M{"$nin": keep}}
	cur, err := r.coll.Find(ctx, filter, options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID string `bson:"_id"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if _, err := r.coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}}); err != nil {
		return nil, err
	}
	return ids, nil
}
