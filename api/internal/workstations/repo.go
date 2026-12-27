package workstations

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Collection names.
const (
	CollWorkstations = "workstations"
	CollEvents       = "workstation_events"
	CollCheck        = "workstation_check"
)

// ErrNotFound — no such PC.
var ErrNotFound = errors.New("workstation not found")

// Repo stores the PCs, their events and the daily check's state.
type Repo struct {
	pcs    *mongo.Collection
	events *mongo.Collection
	check  *mongo.Collection
}

// NewRepo binds the collections.
func NewRepo(db *mongo.Database) *Repo {
	return &Repo{pcs: db.Collection(CollWorkstations), events: db.Collection(CollEvents), check: db.Collection(CollCheck)}
}

// runsOf is the filter of a PC's cleanup runs.
func runsOf(computer string) bson.M { return bson.M{"type": EventCleanupRun, "workstation": computer} }

// AddRun stores a run; created is false when the same PC already reported
// that run id — the script resending it from its outbox. The PC is put on
// the list by its first report, active and expected to Clean.
func (r *Repo) AddRun(ctx context.Context, run Run) (created bool, err error) {
	run.Type = EventCleanupRun
	if _, err := r.events.InsertOne(ctx, run); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return false, nil
		}
		return false, err
	}
	_, err = r.pcs.UpdateOne(ctx, bson.M{"_id": run.Computer},
		bson.M{"$setOnInsert": bson.M{"active": true, "expected_mode": ModeClean, "first_seen_at": run.ReceivedAt}},
		options.UpdateOne().SetUpsert(true))
	return true, err
}

// List returns every PC, by name.
func (r *Repo) List(ctx context.Context) ([]Workstation, error) {
	cur, err := r.pcs.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Workstation{}
	return out, cur.All(ctx, &out)
}

// Get returns one PC.
func (r *Repo) Get(ctx context.Context, computer string) (Workstation, error) {
	var ws Workstation
	err := r.pcs.FindOne(ctx, bson.M{"_id": computer}).Decode(&ws)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ws, ErrNotFound
	}
	return ws, err
}

// Update applies an admin's patch and returns the PC as it now is.
func (r *Repo) Update(ctx context.Context, computer string, p Patch, by string) (Workstation, error) {
	set := bson.M{"updated_at": time.Now().UTC(), "updated_by": by}
	if p.Active != nil {
		set["active"] = *p.Active
	}
	if p.ExpectedMode != nil {
		set["expected_mode"] = *p.ExpectedMode
	}
	if p.Note != nil {
		set["note"] = *p.Note
	}
	var ws Workstation
	err := r.pcs.FindOneAndUpdate(ctx, bson.M{"_id": computer}, bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&ws)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ws, ErrNotFound
	}
	return ws, err
}

// RunsSince returns every run started at or after since, by PC.
func (r *Repo) RunsSince(ctx context.Context, since time.Time) (map[string][]Run, error) {
	cur, err := r.events.Find(ctx, bson.M{"type": EventCleanupRun, "at": bson.M{"$gte": since}})
	if err != nil {
		return nil, err
	}
	var runs []Run
	if err := cur.All(ctx, &runs); err != nil {
		return nil, err
	}
	out := map[string][]Run{}
	for _, run := range runs {
		out[run.Computer] = append(out[run.Computer], run)
	}
	return out, nil
}

// LastRun returns the PC's latest run by start, or nil.
func (r *Repo) LastRun(ctx context.Context, computer string) (*Run, error) {
	var run Run
	err := r.events.FindOne(ctx, runsOf(computer),
		options.FindOne().SetSort(bson.D{{Key: "at", Value: -1}})).Decode(&run)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

// History returns the PC's runs, newest first, at most limit.
func (r *Repo) History(ctx context.Context, computer string, limit int64) ([]Run, error) {
	cur, err := r.events.Find(ctx, runsOf(computer),
		options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Run{}
	return out, cur.All(ctx, &out)
}

// CheckState is the daily check's single document (`_id: "current"`).
type CheckState struct {
	ID       string    `bson:"_id"`
	Day      string    `bson:"day"`
	RanAt    time.Time `bson:"ran_at"`
	PrevAt   time.Time `bson:"prev_at,omitempty"`
	Findings int       `bson:"findings"`
}

const checkID = "current"

// State returns the check's state; zero when it never ran.
func (r *Repo) State(ctx context.Context) (CheckState, error) {
	var st CheckState
	err := r.check.FindOne(ctx, bson.M{"_id": checkID}).Decode(&st)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return CheckState{}, nil
	}
	return st, err
}

// claimDay marks day as checked and returns the previous state; ok is
// false when day was already claimed — by an earlier pass of this process
// or one before a restart.
func (r *Repo) claimDay(ctx context.Context, day string, at time.Time) (prev CheckState, ok bool, err error) {
	err = r.check.FindOneAndUpdate(ctx,
		bson.M{"_id": checkID, "day": bson.M{"$ne": day}},
		bson.M{"$set": bson.M{"day": day, "ran_at": at, "findings": 0}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.Before)).Decode(&prev)
	switch {
	case errors.Is(err, mongo.ErrNoDocuments):
		return CheckState{}, true, nil // first check ever: the upsert inserted
	case mongo.IsDuplicateKeyError(err):
		return CheckState{}, false, nil
	case err != nil:
		return CheckState{}, false, err
	}
	return prev, true, nil
}

// finishDay records how many PCs the check named and when the one before
// it ran — the start of what this one reported as new.
func (r *Repo) finishDay(ctx context.Context, prevAt time.Time, findings int) error {
	_, err := r.check.UpdateOne(ctx, bson.M{"_id": checkID},
		bson.M{"$set": bson.M{"prev_at": prevAt, "findings": findings}})
	return err
}

// releaseDay lets the day be checked again after a failed delivery.
func (r *Repo) releaseDay(ctx context.Context, prev CheckState) error {
	if prev.ID == "" {
		_, err := r.check.DeleteOne(ctx, bson.M{"_id": checkID})
		return err
	}
	_, err := r.check.ReplaceOne(ctx, bson.M{"_id": checkID}, prev)
	return err
}
