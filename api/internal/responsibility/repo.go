package responsibility

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

var ErrNotSeeded = errors.New("responsibility: process_map not seeded")

type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection("process_map")}
}

func (r *Repo) Get(ctx context.Context) (*Map, error) {
	var m Map
	err := r.coll.FindOne(ctx, bson.M{"_id": "current"}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotSeeded
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// OwnerOf returns the owner role code of the named macro, or "" if the
// macro is unknown or the map is unreachable. Errors are silent because
// the only caller (tasks handler) must not fail a write when the
// responsibility map is briefly unavailable.
func (r *Repo) OwnerOf(ctx context.Context, macro string) string {
	if macro == "" {
		return ""
	}
	m, err := r.Get(ctx)
	if err != nil || m == nil {
		return ""
	}
	if mc, ok := m.Macros[macro]; ok {
		return mc.Owner
	}
	return ""
}
