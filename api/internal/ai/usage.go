package ai

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// UsageEntry is one model call, successful or not. Failed calls are logged
// too — a run of auth or rate-limit errors is exactly what the admin needs
// to see on the stats card.
type UsageEntry struct {
	At           time.Time `bson:"at"                json:"at"`
	Actor        string    `bson:"actor"             json:"actor"`
	Feature      string    `bson:"feature"           json:"feature"`
	Ref          string    `bson:"ref,omitempty"     json:"ref,omitempty"`
	Model        string    `bson:"model"             json:"model"`
	InputTokens  int64     `bson:"input_tokens"      json:"inputTokens"`
	OutputTokens int64     `bson:"output_tokens"     json:"outputTokens"`
	CostUSD      float64   `bson:"cost_usd"          json:"costUsd"`
	DurationMs   int64     `bson:"duration_ms"       json:"durationMs"`
	Error        string    `bson:"error,omitempty"   json:"error,omitempty"`
}

// UsageRepo persists UsageEntry rows in `ai_usage`.
type UsageRepo struct{ coll *mongo.Collection }

func NewUsageRepo(db *mongo.Database) *UsageRepo {
	return &UsageRepo{coll: db.Collection("ai_usage")}
}

func (r *UsageRepo) Insert(ctx context.Context, e UsageEntry) error {
	_, err := r.coll.InsertOne(ctx, e)
	return err
}

// ModelStats is one model's totals over a window.
type ModelStats struct {
	Model        string  `bson:"_id"           json:"model"`
	Calls        int64   `bson:"calls"         json:"calls"`
	Errors       int64   `bson:"errors"        json:"errors"`
	InputTokens  int64   `bson:"input_tokens"  json:"inputTokens"`
	OutputTokens int64   `bson:"output_tokens" json:"outputTokens"`
	CostUSD      float64 `bson:"cost_usd"      json:"costUsd"`
}

// Stats is the admin summary: per-model totals for the last 30 days, the
// all-time total, and the most recent calls.
type Stats struct {
	Since   time.Time    `json:"since"`
	ByModel []ModelStats `json:"byModel"`
	Window  ModelStats   `json:"window"`
	AllTime ModelStats   `json:"allTime"`
	Recent  []UsageEntry `json:"recent"`
}

// StatsWindow is how far back the per-model breakdown reaches.
const StatsWindow = 30 * 24 * time.Hour

func (r *UsageRepo) Stats(ctx context.Context, now time.Time) (Stats, error) {
	since := now.Add(-StatsWindow)
	out := Stats{Since: since, ByModel: []ModelStats{}, Recent: []UsageEntry{}}

	byModel, err := r.aggregate(ctx, bson.M{"at": bson.M{"$gte": since}}, "$model")
	if err != nil {
		return out, err
	}
	out.ByModel = byModel
	for _, m := range byModel {
		out.Window = add(out.Window, m)
	}
	all, err := r.aggregate(ctx, bson.M{}, nil)
	if err != nil {
		return out, err
	}
	if len(all) == 1 {
		out.AllTime = all[0]
	}
	out.Window.Model, out.AllTime.Model = "", ""

	cur, err := r.coll.Find(ctx, bson.M{},
		options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(10))
	if err != nil {
		return out, err
	}
	if err := cur.All(ctx, &out.Recent); err != nil {
		return out, err
	}
	return out, nil
}

// aggregate groups matching rows by `key` (nil = one group for everything).
func (r *UsageRepo) aggregate(ctx context.Context, match bson.M, key any) ([]ModelStats, error) {
	pipe := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$group", Value: bson.M{
			"_id":   key,
			"calls": bson.M{"$sum": 1},
			// error is omitempty, so a missing field is a success.
			"errors":        bson.M{"$sum": bson.M{"$cond": bson.A{bson.M{"$ifNull": bson.A{"$error", false}}, 1, 0}}},
			"input_tokens":  bson.M{"$sum": "$input_tokens"},
			"output_tokens": bson.M{"$sum": "$output_tokens"},
			"cost_usd":      bson.M{"$sum": "$cost_usd"},
		}}},
		{{Key: "$sort", Value: bson.M{"cost_usd": -1}}},
	}
	cur, err := r.coll.Aggregate(ctx, pipe)
	if err != nil {
		return nil, err
	}
	out := []ModelStats{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func add(a, b ModelStats) ModelStats {
	a.Calls += b.Calls
	a.Errors += b.Errors
	a.InputTokens += b.InputTokens
	a.OutputTokens += b.OutputTokens
	a.CostUSD += b.CostUSD
	return a
}
