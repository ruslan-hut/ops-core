package sections

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Repo stores the rules (section_access) and their journal (section_access_log).
type Repo struct {
	rules *mongo.Collection
	log   *mongo.Collection
}

// NewRepo wires the two collections.
func NewRepo(db *mongo.Database) *Repo {
	return &Repo{rules: db.Collection("section_access"), log: db.Collection("section_access_log")}
}

// All returns every stored rule.
func (r *Repo) All(ctx context.Context) ([]Rule, error) {
	cur, err := r.rules.Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	out := []Rule{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Put replaces a section's rule.
func (r *Repo) Put(ctx context.Context, rule Rule) error {
	_, err := r.rules.ReplaceOne(ctx, bson.M{"_id": rule.Key}, rule, options.Replace().SetUpsert(true))
	return err
}

// Record appends a journal row.
func (r *Repo) Record(ctx context.Context, c Change) error {
	_, err := r.log.InsertOne(ctx, c)
	return err
}

// Changes returns a section's latest journal rows, newest first.
func (r *Repo) Changes(ctx context.Context, section string, limit int64) ([]Change, error) {
	cur, err := r.log.Find(ctx, bson.M{"section": section},
		options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Change{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ChangesForUser returns every journaled change that named or dropped the
// person, across sections, newest first — the person's side of the journal.
func (r *Repo) ChangesForUser(ctx context.Context, userID string, limit int64) ([]Change, error) {
	cur, err := r.log.Find(ctx, bson.M{"$or": bson.A{
		bson.M{"added_users": userID}, bson.M{"removed_users": userID},
	}}, options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Change{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ErrUnknownSection is a key outside the registry.
var ErrUnknownSection = errors.New("sections: unknown section")

// ErrManagedByModule is a write to a section whose module decides access.
var ErrManagedByModule = errors.New("sections: access is managed by the module")
