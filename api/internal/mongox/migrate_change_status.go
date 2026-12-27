package mongox

import (
	"context"
	"log/slog"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// MigrateChangeStatus gives the rows of a task's deadline and people logs
// written before they carried the task's status that status, read off the
// task's history at the row's time (tasks.StatusAt). The role a change was
// made in can't be recovered and stays empty. Idempotent: only tasks with a
// row lacking a status are read, and every row gets one. Run at boot, before
// the API serves, so the logs are replaced whole without racing an append.
//
// Returns the number of tasks modified.
func MigrateChangeStatus(ctx context.Context, db *mongo.Database) (int64, error) {
	coll := db.Collection("tasks")
	missing := bson.M{"$elemMatch": bson.M{"status": bson.M{"$in": bson.A{nil, ""}}}}
	cur, err := coll.Find(ctx, bson.M{"$or": bson.A{
		bson.M{"deadline_changes": missing},
		bson.M{"people_changes": missing},
	}})
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)

	var total int64
	for cur.Next(ctx) {
		var t tasks.Task
		if err := cur.Decode(&t); err != nil {
			// One legacy document must not stop the backfill for the rest.
			slog.Warn("migrate change status: skipping undecodable task", "err", err)
			continue
		}
		for i := range t.DeadlineChanges {
			if t.DeadlineChanges[i].Status == "" {
				t.DeadlineChanges[i].Status = tasks.StatusAt(t.History, t.Status, t.DeadlineChanges[i].At)
			}
		}
		for i := range t.PeopleChanges {
			if t.PeopleChanges[i].Status == "" {
				t.PeopleChanges[i].Status = tasks.StatusAt(t.History, t.Status, t.PeopleChanges[i].At)
			}
		}
		set := bson.M{}
		if len(t.DeadlineChanges) > 0 {
			set["deadline_changes"] = t.DeadlineChanges
		}
		if len(t.PeopleChanges) > 0 {
			set["people_changes"] = t.PeopleChanges
		}
		res, err := coll.UpdateOne(ctx, bson.M{"_id": t.ID}, bson.M{"$set": set})
		if err != nil {
			return total, err
		}
		total += res.ModifiedCount
	}
	return total, cur.Err()
}
