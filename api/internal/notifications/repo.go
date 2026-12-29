package notifications

import (
	"context"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// listLimit caps the number of rows returned from List per call.
// Inbox is meant for "recent + unread context", not full history —
// older rows are best left to a future search/archive flow.
const listLimit = 200

type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection("notifications")}
}

// InsertMany is the fan-out path — one source event produces N
// notifications (e.g. a comment with 4 mentions). Normalises
// RecipientEmail and stamps CreatedAt when callers leave it zero —
// in place, so the rows the caller then broadcasts carry the stored time.
func (r *Repo) InsertMany(ctx context.Context, rows []Notification) error {
	if len(rows) == 0 {
		return nil
	}
	now := time.Now().UTC()
	docs := make([]any, 0, len(rows))
	for i := range rows {
		if rows[i].CreatedAt.IsZero() {
			rows[i].CreatedAt = now
		}
		rows[i].RecipientEmail = strings.ToLower(strings.TrimSpace(rows[i].RecipientEmail))
		docs = append(docs, rows[i])
	}
	_, err := r.coll.InsertMany(ctx, docs)
	return err
}

// ListForUser returns the recipient's recent rows, newest first.
// `unreadOnly` filters to read_at == nil.
func (r *Repo) ListForUser(ctx context.Context, email string, unreadOnly bool, limit int) ([]Notification, error) {
	if limit <= 0 || limit > listLimit {
		limit = listLimit
	}
	filter := bson.M{"recipient_email": strings.ToLower(strings.TrimSpace(email))}
	if unreadOnly {
		// Match both missing-field and explicit-null shapes — Mongo
		// distinguishes them and our omitempty serialisation can pick
		// either depending on driver version.
		filter["$or"] = []bson.M{
			{"read_at": nil},
			{"read_at": bson.M{"$exists": false}},
		}
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Notification, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CountUnread returns how many rows are unread for the recipient.
// Used by the bell badge — kept as a separate call so the dropdown
// fetch can run on its own cadence vs. the list fetch.
func (r *Repo) CountUnread(ctx context.Context, email string) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{
		"recipient_email": strings.ToLower(strings.TrimSpace(email)),
		"$or": []bson.M{
			{"read_at": nil},
			{"read_at": bson.M{"$exists": false}},
		},
	})
}

// MarkRead sets read_at on a single row. The id+recipient pair is
// required so the call can't be used to mark someone else's row read.
func (r *Repo) MarkRead(ctx context.Context, id, email string) error {
	now := time.Now().UTC()
	_, err := r.coll.UpdateOne(ctx, bson.M{
		"_id":             id,
		"recipient_email": strings.ToLower(strings.TrimSpace(email)),
	}, bson.M{"$set": bson.M{"read_at": now}})
	return err
}

// MarkAllRead bulk-marks the recipient's unread rows. ids narrows it to
// those rows; nil means every one, an empty list none.
func (r *Repo) MarkAllRead(ctx context.Context, email string, ids []string) (int64, error) {
	now := time.Now().UTC()
	filter := bson.M{
		"recipient_email": strings.ToLower(strings.TrimSpace(email)),
		"$or": []bson.M{
			{"read_at": nil},
			{"read_at": bson.M{"$exists": false}},
		},
	}
	if ids != nil {
		filter["_id"] = bson.M{"$in": ids}
	}
	res, err := r.coll.UpdateMany(ctx, filter, bson.M{"$set": bson.M{"read_at": now}})
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// DeleteByTasks removes every inbox row about the given tasks, from
// everyone's inbox. Run by both deletes (the soft archive and the admin
// hard delete) so a deleted task leaves no rows behind. The task id sits
// in the payload; source_id carries it too on the rows that set it.
func (r *Repo) DeleteByTasks(ctx context.Context, taskIDs []string) error {
	_, err := r.coll.DeleteMany(ctx, byTasks(taskIDs))
	return err
}

func byTasks(taskIDs []string) bson.M {
	in := bson.M{"$in": taskIDs}
	return bson.M{"$or": []bson.M{
		{"payload.task_id": in},
		{"source_type": "task", "source_id": in},
	}}
}

// DeleteOrphaned removes the rows whose task is gone or soft-deleted —
// the ones left behind before deletes cleaned up the inbox. Run once at
// boot; idempotent, so every later boot finds nothing. Returns the
// number of rows removed.
func (r *Repo) DeleteOrphaned(ctx context.Context) (int64, error) {
	var ids []string
	if err := r.coll.Distinct(ctx, "payload.task_id",
		bson.M{"payload.task_id": bson.M{"$nin": bson.A{nil, ""}}}).Decode(&ids); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	// A task counts as live only if it exists and carries no deleted_at.
	cur, err := r.coll.Database().Collection("tasks").Find(ctx,
		bson.M{"_id": bson.M{"$in": ids}, "deleted_at": bson.M{"$exists": false}},
		options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return 0, err
	}
	var live []struct {
		ID string `bson:"_id"`
	}
	if err := cur.All(ctx, &live); err != nil {
		return 0, err
	}
	alive := make(map[string]bool, len(live))
	for _, t := range live {
		alive[t.ID] = true
	}
	dead := make([]string, 0)
	for _, id := range ids {
		if !alive[id] {
			dead = append(dead, id)
		}
	}
	if len(dead) == 0 {
		return 0, nil
	}
	res, err := r.coll.DeleteMany(ctx, byTasks(dead))
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
