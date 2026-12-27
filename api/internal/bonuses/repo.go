package bonuses

import (
	"context"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Repo persists Record rows in `bonus_records`.
type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection("bonus_records")}
}

// InsertMany writes a batch of records in one round-trip. Used at task
// close-time when 1..N records are spawned together; keeping it batch
// avoids N concurrent writes for the same task.
func (r *Repo) InsertMany(ctx context.Context, recs []Record) error {
	if len(recs) == 0 {
		return nil
	}
	docs := make([]any, len(recs))
	for i := range recs {
		docs[i] = recs[i]
	}
	_, err := r.coll.InsertMany(ctx, docs)
	return err
}

// ListByUserPeriod returns one user's records for a given "YYYY-MM"
// period, newest-first. Drives the /me "this month" breakdown.
func (r *Repo) ListByUserPeriod(ctx context.Context, email, period string) ([]Record, error) {
	cur, err := r.coll.Find(ctx,
		bson.M{
			"user_email": strings.ToLower(email),
			"period":     period,
		},
		options.Find().SetSort(bson.D{{Key: "earned_at", Value: -1}}),
	)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListByPeriod returns every record for a given "YYYY-MM" period, newest
// first. Used by the manager's company-wide bonuses view; the per-user
// rollup happens in-process so the response stays a single round-trip.
func (r *Repo) ListByPeriod(ctx context.Context, period string) ([]Record, error) {
	cur, err := r.coll.Find(ctx,
		bson.M{"period": period},
		options.Find().SetSort(bson.D{{Key: "earned_at", Value: -1}}),
	)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SumByUserPeriod returns the total Effective payout for a user in a
// given period without loading the documents. Used by the /me header
// when only the headline number is needed.
func (r *Repo) SumByUserPeriod(ctx context.Context, email, period string) (float64, error) {
	cur, err := r.coll.Aggregate(ctx, bson.A{
		bson.M{"$match": bson.M{
			"user_email": strings.ToLower(email),
			"period":     period,
		}},
		bson.M{"$group": bson.M{
			"_id":   nil,
			"total": bson.M{"$sum": "$effective"},
		}},
	})
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)
	if cur.Next(ctx) {
		var row struct {
			Total float64 `bson:"total"`
		}
		if err := cur.Decode(&row); err != nil {
			return 0, err
		}
		return row.Total, nil
	}
	return 0, cur.Err()
}

// PeriodOf returns the canonical "YYYY-MM" string for the given time.
// Centralised so writers + readers agree on format (and time-zone).
func PeriodOf(t time.Time) string { return t.UTC().Format("2006-01") }

// DeleteByTasks removes the payout records of the given tasks. Run by
// the admin hard delete: a purged test task must not count toward
// anyone's bonus.
func (r *Repo) DeleteByTasks(ctx context.Context, taskIDs []string) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"task_id": bson.M{"$in": taskIDs}})
	return err
}
