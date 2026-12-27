package bp

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("business process not found")

type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo { return &Repo{coll: db.Collection("business_processes")} }

func (r *Repo) List(ctx context.Context) ([]BusinessProcess, error) {
	opts := options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]BusinessProcess, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, id string) (BusinessProcess, error) {
	var b BusinessProcess
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return b, ErrNotFound
	}
	return b, err
}

func (r *Repo) Insert(ctx context.Context, b BusinessProcess) error {
	_, err := r.coll.InsertOne(ctx, b)
	return err
}

func (r *Repo) Update(ctx context.Context, id string, set bson.M) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	return err
}

// NeedingReview returns done BPs whose next_review_at has passed. Soonest
// (most overdue) first. Caller decides whether to cap.
func (r *Repo) NeedingReview(ctx context.Context, now time.Time) ([]BusinessProcess, error) {
	opts := options.Find().SetSort(bson.D{{Key: "next_review_at", Value: 1}})
	cur, err := r.coll.Find(ctx, bson.M{
		"status":         StatusDone,
		"next_review_at": bson.M{"$lte": now, "$exists": true, "$ne": nil},
	}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]BusinessProcess, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
