package mongox

import (
	"context"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// MigrateReviewRequestedAt gives a task in review from before the hand-in time
// was recorded the time of its last move into awaiting_review, read off its
// history (tasks.LastHandIn). A task whose history has no such move keeps
// none, and its review counts from its deadline (Task.ReviewDueAt).
//
// A review already late when it is read is stamped review_missed_at = now
// without an escalation: the reviewers of work that waited before the rule
// existed are not escalated for it all at once (the owner's decision, T58aa18c7)
// — the mark on Today and in the bot still shows. Every move into review sets
// review_requested_at since, so only those older tasks are ever read: a review
// that becomes late later is the sweeper's. Idempotent: only tasks in review
// without the field are read, and a stamp already set is kept. Run at boot,
// before the sweeper starts.
//
// Returns the number of tasks modified.
func MigrateReviewRequestedAt(ctx context.Context, db *mongo.Database) (int64, error) {
	coll := db.Collection("tasks")
	cur, err := coll.Find(ctx,
		bson.M{"status": tasks.StatusAwaitingReview, "review_requested_at": nil},
		options.Find().SetProjection(bson.M{"history": 1, "status": 1, "deadline": 1, "review_missed_at": 1}))
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)

	now := time.Now().UTC()
	var total int64
	for cur.Next(ctx) {
		var t tasks.Task
		if err := cur.Decode(&t); err != nil {
			slog.Warn("migrate review requested at: skipping undecodable task", "err", err)
			continue
		}
		set := bson.M{}
		if at := tasks.LastHandIn(t.History); at != nil {
			set["review_requested_at"] = *at
			t.ReviewRequestedAt = at
		}
		if t.ReviewMissedAt == nil && t.ReviewOverdue(now) {
			set["review_missed_at"] = now
		}
		if len(set) == 0 {
			continue
		}
		res, err := coll.UpdateOne(ctx,
			bson.M{"_id": t.ID, "status": tasks.StatusAwaitingReview, "review_requested_at": nil},
			bson.M{"$set": set})
		if err != nil {
			return total, err
		}
		total += res.ModifiedCount
	}
	return total, cur.Err()
}
