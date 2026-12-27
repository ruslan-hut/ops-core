package recurring

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("recurring not found")

type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo { return &Repo{coll: db.Collection("recurring")} }

func (r *Repo) List(ctx context.Context) ([]Recurring, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Recurring, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Due returns recurring records that are active and whose last_created is not today.
func (r *Repo) Due(ctx context.Context, todayStr string) ([]Recurring, error) {
	filter := bson.M{
		"active":       true,
		"last_created": bson.M{"$ne": todayStr},
	}
	cur, err := r.coll.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]Recurring, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, id string) (Recurring, error) {
	var rec Recurring
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&rec)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return rec, ErrNotFound
	}
	return rec, err
}

func (r *Repo) Insert(ctx context.Context, rec Recurring) error {
	_, err := r.coll.InsertOne(ctx, rec)
	return err
}

func (r *Repo) Update(ctx context.Context, id string, set bson.M) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	return err
}

// ClaimForToday atomically advances last_created from `prev` to `today`.
// Returns true if this process won the race and must now create the task.
func (r *Repo) ClaimForToday(ctx context.Context, id, prev, today string) (bool, error) {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "last_created": prev},
		bson.M{"$set": bson.M{"last_created": today}},
	)
	if err != nil {
		return false, err
	}
	return res.ModifiedCount == 1, nil
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
