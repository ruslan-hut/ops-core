package tasks

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ConflictTasks reads only the fields needed by project conflicts.
// Decisions can name completed tasks and tasks without a deadline.
func (r *Repo) ConflictTasks(ctx context.Context, q Query) ([]Task, error) {
	cur, err := r.coll.Find(ctx, q.buildFilter(), options.Find().SetProjection(bson.M{
		"status": 1, "deadline": 1, "linked_project_id": 1, "restricted": 1, "project_restricted": 1, "responsible.email": 1, "owner_email": 1,
	}))
	if err != nil {
		return nil, err
	}
	var out []Task
	err = cur.All(ctx, &out)
	return out, err
}
