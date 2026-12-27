package mongox

import (
	"context"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// MigrateTaskReviewer gives tasks written before Task.Reviewer existed the
// reviewer a task got when the field arrived: the author, except on
// ops tasks and where the author is also doing the work, which get null — no
// review. Until then every finished task went to its author for sign-off, so
// this keeps that behaviour for everything that had it. A task already in
// awaiting_review that comes out with null still closes the old way: with no
// reviewer, CanFinalCloseTask falls back to the author / chief / admin.
//
// Idempotent: only tasks with no `reviewer` key at all match, and every task
// leaves with one (null included — that is why the model never omits it), so
// a reviewer cleared later is not re-filled on the next boot.
//
// Returns the number of tasks modified.
// overseesAll is the backfill's oversees: the rule before team-based defaults.
func overseesAll(string) bool { return true }

func MigrateTaskReviewer(ctx context.Context, db *mongo.Database) (int64, error) {
	coll := db.Collection("tasks")
	cur, err := coll.Find(ctx, bson.M{"reviewer": bson.M{"$exists": false}})
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)

	var names map[string]string
	var total int64
	for cur.Next(ctx) {
		var doc struct {
			ID          string         `bson:"_id"`
			CreatedBy   string         `bson:"created_by"`
			Tags        []string       `bson:"tags"`
			Responsible []tasks.Person `bson:"responsible"`
		}
		if err := cur.Decode(&doc); err != nil {
			return total, err
		}
		if names == nil {
			if names, err = userNamesByEmail(ctx, db); err != nil {
				return total, err
			}
		}
		author := strings.TrimSpace(doc.CreatedBy)
		// The rule as it stood when the field arrived — the author signed off
		// everyone's work — so old tasks keep the sign-off they always had.
		reviewer := tasks.DefaultReviewer(author, names[strings.ToLower(author)], doc.Tags, doc.Responsible, tasks.ReviewerOrg{Oversees: overseesAll})
		res, err := coll.UpdateOne(ctx,
			bson.M{"_id": doc.ID, "reviewer": bson.M{"$exists": false}},
			bson.M{"$set": bson.M{"reviewer": reviewer}})
		if err != nil {
			return total, err
		}
		total += res.ModifiedCount
	}
	return total, cur.Err()
}
