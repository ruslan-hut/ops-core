package bp

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ReviewRepo is the audit log of BP liveness reviews. The current
// next_review_at lives on the BP itself (so cron + dashboard can find it
// with a single query); this collection is the history.
type ReviewRepo struct{ coll *mongo.Collection }

func NewReviewRepo(db *mongo.Database) *ReviewRepo {
	return &ReviewRepo{coll: db.Collection("bp_reviews")}
}

func (r *ReviewRepo) Insert(ctx context.Context, rv Review) error {
	_, err := r.coll.InsertOne(ctx, rv)
	return err
}

// ListForBP returns reviews newest-first. Used to build the per-BP review
// trail in the UI; not currently exposed via API but cheap to add later.
func (r *ReviewRepo) ListForBP(ctx context.Context, bpID string) ([]Review, error) {
	opts := options.Find().SetSort(bson.D{{Key: "reviewed_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{"bp_id": bpID}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Review, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
