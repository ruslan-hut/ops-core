package notices

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Repo stores who receives each notice type (`notice_recipients`, `_id` =
// type) and the dedup trace of delivered events (`notice_events`, `_id` =
// dedup key).
type Repo struct {
	recipients *mongo.Collection
	events     *mongo.Collection
}

// NewRepo binds the two collections.
func NewRepo(db *mongo.Database) *Repo {
	return &Repo{
		recipients: db.Collection("notice_recipients"),
		events:     db.Collection("notice_events"),
	}
}

type recipientsDoc struct {
	Type      string    `bson:"_id"`
	UserIDs   []string  `bson:"user_ids"`
	UpdatedAt time.Time `bson:"updated_at"`
	UpdatedBy string    `bson:"updated_by,omitempty"`
}

// Recipients returns the user ids set for every type that has any.
func (r *Repo) Recipients(ctx context.Context) (map[string][]string, error) {
	cur, err := r.recipients.Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	var docs []recipientsDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(docs))
	for _, d := range docs {
		out[d.Type] = d.UserIDs
	}
	return out, nil
}

// SetRecipients replaces the user ids of one type.
func (r *Repo) SetRecipients(ctx context.Context, typ string, userIDs []string, by string) error {
	if userIDs == nil {
		userIDs = []string{}
	}
	_, err := r.recipients.UpdateOne(ctx, bson.M{"_id": typ},
		bson.M{"$set": bson.M{"user_ids": userIDs, "updated_at": time.Now().UTC(), "updated_by": by}},
		options.UpdateOne().SetUpsert(true))
	return err
}

// claim marks e delivered at now unless its key was delivered within
// window. fresh is false for a repeat — the repeat is counted on the trace.
// prev is the key's previous delivery time (nil if it had none), for
// release. One conditional upsert decides it, so two concurrent sends of one
// key deliver once: the loser's insert hits the unique _id.
func (r *Repo) claim(ctx context.Context, e Event, now time.Time, window time.Duration) (fresh bool, prev *time.Time, err error) {
	var before Record
	err = r.events.FindOneAndUpdate(ctx,
		bson.M{"_id": e.DedupKey, "last_at": bson.M{"$lte": now.Add(-window)}},
		bson.M{
			"$set": bson.M{
				"type": e.Type, "subject": e.Subject, "text": e.Text,
				"object_key": e.ObjectKey, "url": e.URL, "stock": e.Stock,
				"last_at": now, "seen_at": now,
			},
			"$setOnInsert": bson.M{"first_at": now},
			"$inc":         bson.M{"delivered": 1},
		},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.Before),
	).Decode(&before)
	switch {
	case err == nil:
		return true, &before.LastAt, nil
	case errors.Is(err, mongo.ErrNoDocuments):
		return true, nil, nil
	case mongo.IsDuplicateKeyError(err):
		_, err = r.events.UpdateOne(ctx, bson.M{"_id": e.DedupKey},
			bson.M{"$inc": bson.M{"repeats": 1}, "$set": bson.M{"repeat_at": now, "seen_at": now}})
		return false, nil, err
	default:
		return false, nil, err
	}
}

// release undoes a claim whose delivery failed, so the sender's retry is
// delivered rather than swallowed as a repeat.
func (r *Repo) release(ctx context.Context, key string, prev *time.Time) error {
	if prev == nil {
		_, err := r.events.DeleteOne(ctx, bson.M{"_id": key})
		return err
	}
	_, err := r.events.UpdateOne(ctx, bson.M{"_id": key},
		bson.M{"$set": bson.M{"last_at": *prev}, "$inc": bson.M{"delivered": -1}})
	return err
}

// setDelivered records who the claimed event reached.
func (r *Repo) setDelivered(ctx context.Context, key string, emails []string) error {
	_, err := r.events.UpdateOne(ctx, bson.M{"_id": key}, bson.M{"$set": bson.M{"recipients": emails}})
	return err
}

// Recent returns the traces last touched, newest first.
func (r *Repo) Recent(ctx context.Context, limit int64) ([]Record, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	cur, err := r.events.Find(ctx, bson.M{},
		options.Find().SetSort(bson.D{{Key: "seen_at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
