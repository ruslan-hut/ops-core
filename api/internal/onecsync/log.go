package onecsync

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/google/uuid"
)

// Run is one ingest request, recorded in `onec_sync_log`.
//
// This is the only way to reconstruct "why did the org chart change on
// Tuesday" once pushes are incremental and unattended — there is no
// snapshot to diff against and no human in the loop.
type Run struct {
	ID       string    `bson:"_id"       json:"id"`
	Entity   string    `bson:"entity"    json:"entity"` // units | employees | assignments
	Op       string    `bson:"op"        json:"op"`     // upsert | delete
	At       time.Time `bson:"at"        json:"at"`
	SourceIP string    `bson:"source_ip" json:"sourceIp,omitempty"`
	Rows     int       `bson:"rows"      json:"rows"`
	DryRun   bool      `bson:"dry_run"   json:"dryRun,omitempty"`
	DurMS    int64     `bson:"dur_ms"    json:"durMs"`

	Created int      `bson:"created"           json:"created"`
	Updated int      `bson:"updated"           json:"updated"`
	Retired int      `bson:"retired,omitempty" json:"retired,omitempty"`
	Skipped int      `bson:"skipped,omitempty" json:"skipped,omitempty"`
	Mailed  int      `bson:"mailed,omitempty"  json:"mailed,omitempty"`
	Reasons []string `bson:"reasons,omitempty" json:"reasons,omitempty"`
	Error   string   `bson:"error,omitempty"   json:"error,omitempty"`
}

// LogRepo persists ingest runs.
type LogRepo struct{ coll *mongo.Collection }

func NewLogRepo(db *mongo.Database) *LogRepo {
	return &LogRepo{coll: db.Collection("onec_sync_log")}
}

// Record writes one run. Errors are returned but callers deliberately only
// log them: failing a successful import because the audit write failed
// would make 1C retry a write that already landed.
func (r *LogRepo) Record(ctx context.Context, run Run) error {
	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	if run.At.IsZero() {
		run.At = time.Now().UTC()
	}
	_, err := r.coll.InsertOne(ctx, run)
	return err
}

// Recent returns the newest runs, for the admin screen.
func (r *LogRepo) Recent(ctx context.Context, limit int64) ([]Run, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	cur, err := r.coll.Find(ctx, bson.M{},
		options.Find().
			SetSort(bson.D{{Key: "at", Value: -1}}).
			SetLimit(limit),
	)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]Run, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// LastWrites returns the most recent non-dry-run write time per entity, so
// the health endpoint can surface "assignments haven't been pushed in nine
// days" — the only way drift becomes visible when pushes are incremental.
func (r *LogRepo) LastWrites(ctx context.Context) (map[string]time.Time, error) {
	cur, err := r.coll.Aggregate(ctx, mongo.Pipeline{
		// `error` is omitempty, so a successful run has no such field at
		// all — matching on "" alone would return nothing. null in $in
		// covers both the missing and the empty case.
		bson.D{{Key: "$match", Value: bson.M{
			"dry_run": bson.M{"$ne": true},
			"error":   bson.M{"$in": []any{nil, ""}},
		}}},
		bson.D{{Key: "$group", Value: bson.M{
			"_id":  "$entity",
			"last": bson.M{"$max": "$at"},
		}}},
	})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []struct {
		Entity string    `bson:"_id"`
		Last   time.Time `bson:"last"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]time.Time, len(rows))
	for _, row := range rows {
		out[row.Entity] = row.Last
	}
	return out, nil
}
