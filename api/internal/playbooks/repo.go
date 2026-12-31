package playbooks

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("playbook not found")
var ErrRunNotFound = errors.New("run not found")

// Repo persists Playbook documents.
type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo { return &Repo{coll: db.Collection("playbooks")} }

func (r *Repo) List(ctx context.Context, includeArchived bool) ([]Playbook, error) {
	filter := bson.M{}
	if !includeArchived {
		filter["archived"] = false
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Playbook, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, id string) (Playbook, error) {
	var p Playbook
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return p, ErrNotFound
	}
	return p, err
}

func (r *Repo) Insert(ctx context.Context, p Playbook) error {
	_, err := r.coll.InsertOne(ctx, p)
	return err
}

func (r *Repo) Update(ctx context.Context, id string, set bson.M) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	return err
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// RunRepo persists PlaybookRun documents.
type RunRepo struct{ coll *mongo.Collection }

func NewRunRepo(db *mongo.Database) *RunRepo {
	return &RunRepo{coll: db.Collection("playbook_runs")}
}

// RunQuery filters and paginates the runs list. Zero values mean "no filter"
// (PlaybookID, Status) and "default" (Limit). Limit is hard-capped at
// runListMax to bound the response size.
type RunQuery struct {
	PlaybookID string
	Status     string
	Limit      int
	Offset     int
}

const (
	runListDefault = 100
	runListMax     = 500
)

func (r *RunRepo) List(ctx context.Context, q RunQuery) ([]PlaybookRun, error) {
	filter := bson.M{}
	if q.PlaybookID != "" {
		filter["playbook_id"] = q.PlaybookID
	}
	if q.Status != "" {
		filter["status"] = q.Status
	}
	limit := q.Limit
	if limit <= 0 {
		limit = runListDefault
	}
	if limit > runListMax {
		limit = runListMax
	}
	opts := options.Find().
		SetProjection(bson.M{"launch_steps": 0}).
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetLimit(int64(limit)).
		SetSkip(int64(q.Offset))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	out := make([]PlaybookRun, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *RunRepo) Get(ctx context.Context, id string) (PlaybookRun, error) {
	var run PlaybookRun
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&run)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return run, ErrRunNotFound
	}
	return run, err
}

func (r *RunRepo) Insert(ctx context.Context, run PlaybookRun) error {
	_, err := r.coll.InsertOne(ctx, run)
	return err
}

func (r *RunRepo) Update(ctx context.Context, id string, set bson.M) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	return err
}

// Delete removes a run document. Used by Instantiate to roll back a partially
// inserted run when a per-step task insert fails, and by the admin DeleteRun.
func (r *RunRepo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
