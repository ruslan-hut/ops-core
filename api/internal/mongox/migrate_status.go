package mongox

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// statusRemap maps the pre-2026-05 task statuses to the COO workflow
// model. Statuses not listed (in_progress, blocked, archived) keep
// their value.
var statusRemap = map[string]string{
	"backlog": "draft",
	"ready":   "awaiting_start",
	"review":  "awaiting_review",
	"done":    "closed",
}

// MigrateTaskStatuses remaps legacy task statuses to the new COO
// workflow values on both the top-level `status` field and every
// `history[].from` / `history[].to` entry. Idempotent: the filter only
// matches documents that still carry a legacy value, so once migrated
// a re-run touches nothing. Safe to call unconditionally on every boot.
//
// Returns the number of task documents modified.
func MigrateTaskStatuses(ctx context.Context, db *mongo.Database) (int64, error) {
	old := bson.A{}
	for k := range statusRemap {
		old = append(old, k)
	}

	// $switch branch list, shared by the top-level status and the
	// history remap. Built from statusRemap so the two stay in sync.
	branches := bson.A{}
	for from, to := range statusRemap {
		branches = append(branches, bson.M{
			"case": bson.M{"$eq": bson.A{"$$s", from}},
			"then": to,
		})
	}
	remapExpr := func(input string) bson.M {
		return bson.M{
			"$let": bson.M{
				"vars": bson.M{"s": input},
				"in": bson.M{
					"$switch": bson.M{
						"branches": branches,
						"default":  "$$s",
					},
				},
			},
		}
	}

	filter := bson.M{"$or": bson.A{
		bson.M{"status": bson.M{"$in": old}},
		bson.M{"history.from": bson.M{"$in": old}},
		bson.M{"history.to": bson.M{"$in": old}},
	}}

	pipeline := bson.A{
		bson.M{"$set": bson.M{
			"status": remapExpr("$status"),
			"history": bson.M{
				"$map": bson.M{
					"input": bson.M{"$ifNull": bson.A{"$history", bson.A{}}},
					"as":    "h",
					"in": bson.M{
						"$mergeObjects": bson.A{
							"$$h",
							bson.M{
								"from": remapExpr("$$h.from"),
								"to":   remapExpr("$$h.to"),
							},
						},
					},
				},
			},
		}},
	}

	res, err := db.Collection("tasks").UpdateMany(ctx, filter, pipeline)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}
