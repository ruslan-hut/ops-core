package templates

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("template not found")

type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo { return &Repo{coll: db.Collection("templates")} }

func (r *Repo) List(ctx context.Context) ([]Template, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Template, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].normalize()
	}
	return out, nil
}

func (r *Repo) Insert(ctx context.Context, t Template) error {
	_, err := r.coll.InsertOne(ctx, t)
	return err
}

func (r *Repo) Get(ctx context.Context, id string) (Template, error) {
	var t Template
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Template{}, ErrNotFound
	}
	t.normalize()
	return t, err
}

func (r *Repo) Update(ctx context.Context, id string, set bson.M) (Template, error) {
	res := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id},
		bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	)
	if errors.Is(res.Err(), mongo.ErrNoDocuments) {
		return Template{}, ErrNotFound
	}
	if res.Err() != nil {
		return Template{}, res.Err()
	}
	var t Template
	if err := res.Decode(&t); err != nil {
		return Template{}, err
	}
	t.normalize()
	return t, nil
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
