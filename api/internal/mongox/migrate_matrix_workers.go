package mongox

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// matrixWorkersFilter selects matrix rows still carrying the sheet's named
// worker — the fields the role-only matrix (G101) no longer reads.
var matrixWorkersFilter = bson.M{"$or": []bson.M{
	{"employee": bson.M{"$exists": true}},
	{"extra_employees": bson.M{"$exists": true}},
}}

// MigrateMatrixWorkers clears responsibility_rows.employee / extra_employees:
// who does a matrix task is the live holders of its positions in 1C, and a
// stored name only goes stale. Nothing writes those fields any more, so the
// filter matches nothing after one pass — safe to call on every boot. With
// dryRun it only counts the rows it would touch.
func MigrateMatrixWorkers(ctx context.Context, db *mongo.Database, dryRun bool) (int64, error) {
	coll := db.Collection("responsibility_rows")
	if dryRun {
		return coll.CountDocuments(ctx, matrixWorkersFilter)
	}
	res, err := coll.UpdateMany(ctx, matrixWorkersFilter, bson.M{"$unset": bson.M{"employee": "", "extra_employees": ""}})
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}
