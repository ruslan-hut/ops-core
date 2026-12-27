package mongox

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// MigrateTargetMetrics lifts the pre-multi-KPI `target_metric` object
// into the `target_metrics` array on both `tasks` and `projects`. A row
// with a populated `target_metric` becomes a one-element array, the
// scalar field is dropped, and the schema converges with the COO
// "несколько KPI" spec.
//
// Idempotent: the filter matches only documents that still carry the
// legacy field, so once migrated a re-run touches nothing. Safe to call
// unconditionally on every boot.
//
// Returns the total number of documents modified across both
// collections (mostly for log visibility).
func MigrateTargetMetrics(ctx context.Context, db *mongo.Database) (int64, error) {
	var total int64
	for _, coll := range []string{"tasks", "projects"} {
		n, err := migrateTargetMetricsOn(ctx, db.Collection(coll))
		if err != nil {
			return total, fmt.Errorf("%s: %w", coll, err)
		}
		total += n
	}
	return total, nil
}

func migrateTargetMetricsOn(ctx context.Context, coll *mongo.Collection) (int64, error) {
	// We only touch documents that still have the legacy field —
	// including residual `target_metric: null` left by the old "clear
	// the metric" PATCH path. The $cond below already maps null to an
	// empty array (via $ifNull on the name), so widening the filter to
	// bare $exists lets the $unset stage sweep those dead fields too.
	// Still idempotent: after one pass the field is gone entirely.
	filter := bson.M{"target_metric": bson.M{"$exists": true}}

	// Pipeline: stash the existing target_metric as a one-element array
	// (when its name is non-empty), then $unset the legacy field. The
	// $ifNull/$cond keeps the array empty if the legacy doc carried a
	// metric with a blank name — same hygiene as cleanTargetMetrics.
	pipeline := bson.A{
		bson.M{"$set": bson.M{
			"target_metrics": bson.M{
				"$cond": bson.A{
					// trim-equivalent: a name with only whitespace
					// still passes here; the create/patch path
					// rejects blank-name metrics upstream so
					// post-migration any one-element row carries a
					// real metric. Using regex would over-engineer
					// the migration.
					bson.M{"$gt": bson.A{
						bson.M{"$strLenCP": bson.M{"$ifNull": bson.A{"$target_metric.name", ""}}},
						0,
					}},
					bson.A{"$target_metric"},
					bson.A{},
				},
			},
		}},
		bson.M{"$unset": "target_metric"},
	}

	res, err := coll.UpdateMany(ctx, filter, pipeline)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}
