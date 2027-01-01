package guide

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

// Session is one dialog per surface key ("tg:<chatId>" today). Turns are
// the text the person and the Мозок exchanged — tool calls are not kept,
// the model re-reads the graph every time (graph spec 6 §5: the registry is
// never a source of facts, and a stale tool answer would be exactly that).
type Session struct {
	Key       string    `bson:"_id" json:"key"`
	UserID    string    `bson:"user_id" json:"userId"`
	Email     string    `bson:"email" json:"email"`
	Active    bool      `bson:"active" json:"active"`
	StartedAt time.Time `bson:"started_at" json:"startedAt"`
	LastAt    time.Time `bson:"last_at" json:"lastAt"`
	Turns     []Turn    `bson:"turns" json:"turns"`
}

// Turn roles.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

type Turn struct {
	Role string    `bson:"role" json:"role"`
	Text string    `bson:"text" json:"text"`
	At   time.Time `bson:"at" json:"at"`
}

// Request is one registry row (guide_requests): the question, the answer,
// how it was produced. Admin-only reads; graph spec 6 §5 limits its use to
// offline reporting and example mining.
type Request struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	SessionKey   string        `bson:"session" json:"session"`
	UserID       string        `bson:"user_id" json:"userId"`
	Email        string        `bson:"email" json:"email"`
	At           time.Time     `bson:"at" json:"at"`
	Question     string        `bson:"q" json:"question"`
	Answer       string        `bson:"a" json:"answer"`
	Kind         string        `bson:"kind" json:"kind"`
	Model        string        `bson:"model,omitempty" json:"model,omitempty"`
	ModelCalls   int           `bson:"model_calls" json:"modelCalls"`
	ToolCalls    int           `bson:"tool_calls" json:"toolCalls"`
	Tools        []ToolCall    `bson:"tools,omitempty" json:"tools,omitempty"`
	InputTokens  int64         `bson:"in_tokens,omitempty" json:"inputTokens,omitempty"`
	OutputTokens int64         `bson:"out_tokens,omitempty" json:"outputTokens,omitempty"`
	DurationMS   int64         `bson:"ms" json:"durationMs"`
	Error        string        `bson:"error,omitempty" json:"error,omitempty"`
}

type ToolCall struct {
	Name string `bson:"name" json:"name"`
	Args string `bson:"args,omitempty" json:"args,omitempty"`
	Code string `bson:"code,omitempty" json:"code,omitempty"`
}

// ErrNoSession — Get on a key that never started a dialog.
var ErrNoSession = errors.New("guide: no session")

// Repo stores sessions, the request registry and the test-suite verdicts.
type Repo struct {
	suiteMu  sync.RWMutex
	sessions *mongo.Collection
	requests *mongo.Collection
	results  *mongo.Collection
	tests    *mongo.Collection
	suite    *mongo.Collection
}

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{
		sessions: db.Collection("guide_sessions"),
		requests: db.Collection("guide_requests"),
		results:  db.Collection("guide_test_results"),
		tests:    db.Collection("guide_tests"),
		suite:    db.Collection("guide_test_suite"),
	}
}

// ListTests returns the suite ordered by key (T-2 before T-10).
func (r *Repo) ListTests(ctx context.Context) ([]SuiteTest, error) {
	cur, err := r.tests.Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []SuiteTest{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	SortTests(out)
	return out, nil
}

// SuiteMeta returns the last import's passport; zero value before any.
func (r *Repo) SuiteMeta(ctx context.Context) (SuiteMeta, error) {
	var m SuiteMeta
	err := r.suite.FindOne(ctx, bson.M{"_id": "current"}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return SuiteMeta{}, nil
	}
	return m, err
}

// UpsertTests writes each test by id (nothing is deleted) and records the
// import's passport.
func (r *Repo) UpsertTests(ctx context.Context, tests []SuiteTest, meta SuiteMeta) error {
	r.suiteMu.Lock()
	defer r.suiteMu.Unlock()
	for _, t := range tests {
		if _, err := r.tests.ReplaceOne(ctx, bson.M{"_id": t.ID}, t, options.Replace().SetUpsert(true)); err != nil {
			return err
		}
	}
	meta.ID = "current"
	_, err := r.suite.ReplaceOne(ctx, bson.M{"_id": "current"}, meta, options.Replace().SetUpsert(true))
	return err
}

// ListResults returns every test's latest verdict, ordered by test id.
func (r *Repo) ListResults(ctx context.Context) ([]TestResult, error) {
	cur, err := r.results.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []TestResult{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

var errResultChanged = errors.New("test or result changed")

// SaveResult replaces a verdict only for the reviewed question and revision.
func (r *Repo) SaveResult(ctx context.Context, res TestResult, base *time.Time) error {
	r.suiteMu.RLock()
	defer r.suiteMu.RUnlock()
	var test SuiteTest
	err := r.tests.FindOne(ctx, bson.M{"_id": res.TestID}).Decode(&test)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return err
	}
	if err == nil && (test.Retired || test.Question != res.Question) {
		return errResultChanged
	}
	filter := bson.M{"_id": res.TestID}
	if base != nil {
		if base.IsZero() {
			_, err = r.results.InsertOne(ctx, res)
			if mongo.IsDuplicateKeyError(err) {
				return errResultChanged
			}
			return err
		}
		filter["at"] = *base
	}
	result, err := r.results.ReplaceOne(ctx, filter, res, options.Replace().SetUpsert(base == nil))
	if err == nil && base != nil && result.MatchedCount == 0 {
		return errResultChanged
	}
	return err
}

func (r *Repo) Get(ctx context.Context, key string) (Session, error) {
	var s Session
	err := r.sessions.FindOne(ctx, bson.M{"_id": key}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Session{}, ErrNoSession
	}
	return s, err
}

// Start opens the dialog; an existing session keeps its turns.
func (r *Repo) Start(ctx context.Context, key string, u auth.User, now time.Time) error {
	_, err := r.sessions.UpdateOne(ctx, bson.M{"_id": key}, bson.M{
		"$set":         bson.M{"user_id": u.ID, "email": u.Email, "active": true, "last_at": now},
		"$setOnInsert": bson.M{"started_at": now, "turns": []Turn{}},
	}, options.UpdateOne().SetUpsert(true))
	return err
}

func (r *Repo) Stop(ctx context.Context, key string, now time.Time) error {
	_, err := r.sessions.UpdateOne(ctx, bson.M{"_id": key}, bson.M{"$set": bson.M{"active": false, "last_at": now}})
	return err
}

func (r *Repo) Reset(ctx context.Context, key string, now time.Time) error {
	_, err := r.sessions.UpdateOne(ctx, bson.M{"_id": key}, bson.M{"$set": bson.M{"turns": []Turn{}, "last_at": now}})
	return err
}

// AppendTurns records a question/answer pair and trims the history to the
// last maxPairs pairs.
func (r *Repo) AppendTurns(ctx context.Context, key string, now time.Time, q, a string, maxPairs int) error {
	keep := maxPairs * 2
	if keep <= 0 {
		keep = 24
	}
	_, err := r.sessions.UpdateOne(ctx, bson.M{"_id": key}, bson.M{
		"$set": bson.M{"last_at": now},
		"$push": bson.M{"turns": bson.M{
			"$each":  []Turn{{Role: RoleUser, Text: q, At: now}, {Role: RoleAssistant, Text: a, At: now}},
			"$slice": -keep,
		}},
	})
	return err
}

func (r *Repo) LogRequest(ctx context.Context, req Request) error {
	_, err := r.requests.InsertOne(ctx, req)
	return err
}

// ListRequests pages the registry newest first, optionally for one email.
func (r *Repo) ListRequests(ctx context.Context, email string, offset, limit int) ([]Request, int64, error) {
	filter := bson.M{}
	if email != "" {
		filter["email"] = email
	}
	total, err := r.requests.CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	cur, err := r.requests.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "at", Value: -1}}).SetSkip(int64(offset)).SetLimit(int64(limit)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := []Request{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// KindCount is one row of the stats aggregate.
type KindCount struct {
	Kind  string `bson:"_id" json:"kind"`
	Count int64  `bson:"n" json:"count"`
}

// Stats counts requests by kind since a moment, plus distinct askers.
func (r *Repo) Stats(ctx context.Context, since time.Time) (kinds []KindCount, askers int64, err error) {
	filter := bson.M{"at": bson.M{"$gte": since}}
	cur, err := r.requests.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: filter}},
		{{Key: "$group", Value: bson.M{"_id": "$kind", "n": bson.M{"$sum": 1}}}},
		{{Key: "$sort", Value: bson.D{{Key: "n", Value: -1}}}},
	})
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	kinds = []KindCount{}
	if err := cur.All(ctx, &kinds); err != nil {
		return nil, 0, err
	}
	var emails []string
	if err := r.requests.Distinct(ctx, "email", filter).Decode(&emails); err != nil {
		return nil, 0, err
	}
	return kinds, int64(len(emails)), nil
}
