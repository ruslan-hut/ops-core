package onecaudit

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
	CollObjects = "onec_audit_objects"
	CollReports = "onec_audit_reports"
	CollChecks  = "onec_audit_checks"
	CollRuns    = "onec_audit_runs"
)

// Repo stores the section's records.
type Repo struct {
	objects *mongo.Collection
	reports *mongo.Collection
	checks  *mongo.Collection
	runs    *mongo.Collection
}

// NewRepo binds the repo to its collections.
func NewRepo(db *mongo.Database) *Repo {
	return &Repo{
		objects: db.Collection(CollObjects),
		reports: db.Collection(CollReports),
		checks:  db.Collection(CollChecks),
		runs:    db.Collection(CollRuns),
	}
}

// InsertObject stores a new object; ErrDuplicate when its key is taken.
func (r *Repo) InsertObject(ctx context.Context, o Object) error {
	if o.StagesDone == nil {
		o.StagesDone = []int{}
	}
	if o.TaskIDs == nil {
		o.TaskIDs = []string{}
	}
	_, err := r.objects.InsertOne(ctx, o)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicate
	}
	return err
}

// Object reads one object by id.
func (r *Repo) Object(ctx context.Context, id string) (Object, error) {
	return r.findObject(ctx, bson.M{"_id": id})
}

// ObjectByKey reads one object by its Type.Name key.
func (r *Repo) ObjectByKey(ctx context.Context, key string) (Object, error) {
	return r.findObject(ctx, bson.M{"key": key})
}

func (r *Repo) findObject(ctx context.Context, filter bson.M) (Object, error) {
	var o Object
	err := r.objects.FindOne(ctx, filter).Decode(&o)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Object{}, ErrNotFound
	}
	return o, err
}

// Objects lists every object.
func (r *Repo) Objects(ctx context.Context) ([]Object, error) {
	cur, err := r.objects.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "priority", Value: 1}, {Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Object{}
	return out, cur.All(ctx, &out)
}

// UpdateObject applies set to the object while its status is one of from
// (any status when from is empty); ErrConflict when it isn't.
func (r *Repo) UpdateObject(ctx context.Context, id string, from []string, set bson.M) error {
	filter := bson.M{"_id": id}
	if len(from) > 0 {
		filter["status"] = bson.M{"$in": from}
	}
	set["updated_at"] = time.Now().UTC()
	res, err := r.objects.UpdateOne(ctx, filter, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		if _, err := r.Object(ctx, id); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

// InsertReport stores the next version of a stage's report and marks the
// stage done on the object. The version is one past the highest stored; two
// writers racing for it meet the unique index and the loser tries again.
func (r *Repo) InsertReport(ctx context.Context, rep Report) (Report, error) {
	for range 5 {
		var last Report
		err := r.reports.FindOne(ctx, bson.M{"object_id": rep.ObjectID, "stage": rep.Stage},
			options.FindOne().SetSort(bson.D{{Key: "version", Value: -1}}).SetProjection(bson.M{"version": 1})).Decode(&last)
		if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
			return Report{}, err
		}
		rep.Version = last.Version + 1
		_, err = r.reports.InsertOne(ctx, rep)
		if mongo.IsDuplicateKeyError(err) {
			continue
		}
		if err != nil {
			return Report{}, err
		}
		_, err = r.objects.UpdateOne(ctx, bson.M{"_id": rep.ObjectID},
			bson.M{"$addToSet": bson.M{"stages_done": rep.Stage}, "$set": bson.M{"updated_at": time.Now().UTC()}})
		return rep, err
	}
	return Report{}, ErrConflict
}

// Reports lists an object's reports, oldest first; stage < 0 means every
// stage. withText false leaves the Markdown out.
func (r *Repo) Reports(ctx context.Context, objectID string, stage int, withText bool) ([]Report, error) {
	filter := bson.M{"object_id": objectID}
	if stage >= 0 {
		filter["stage"] = stage
	}
	opt := options.Find().SetSort(bson.D{{Key: "stage", Value: 1}, {Key: "version", Value: 1}})
	if !withText {
		opt.SetProjection(bson.M{"markdown": 0})
	}
	cur, err := r.reports.Find(ctx, filter, opt)
	if err != nil {
		return nil, err
	}
	out := []Report{}
	return out, cur.All(ctx, &out)
}

// Report reads one report version.
func (r *Repo) Report(ctx context.Context, id string) (Report, error) {
	var rep Report
	err := r.reports.FindOne(ctx, bson.M{"_id": id}).Decode(&rep)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Report{}, ErrNotFound
	}
	return rep, err
}

// InsertChecks stores new checks of one object, numbering them after the
// highest number stored. The caller serialises writers of one object.
func (r *Repo) InsertChecks(ctx context.Context, objectID string, checks []Check) ([]Check, error) {
	var last Check
	err := r.checks.FindOne(ctx, bson.M{"object_id": objectID},
		options.FindOne().SetSort(bson.D{{Key: "n", Value: -1}}).SetProjection(bson.M{"n": 1})).Decode(&last)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, err
	}
	docs := make([]any, len(checks))
	for i := range checks {
		checks[i].ObjectID = objectID
		checks[i].N = last.N + i + 1
		if checks[i].Comments == nil {
			checks[i].Comments = []Comment{}
		}
		if checks[i].History == nil {
			checks[i].History = []Event{}
		}
		docs[i] = checks[i]
	}
	if _, err := r.checks.InsertMany(ctx, docs); err != nil {
		// An ordered insert stops at the first failure with the earlier
		// checks written: the plan goes in whole or not at all.
		ids := make([]string, len(checks))
		for i, c := range checks {
			ids[i] = c.ID
		}
		if derr := r.DeleteChecks(context.WithoutCancel(ctx), ids); derr != nil {
			err = errors.Join(err, derr)
		}
		if mongo.IsDuplicateKeyError(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	return checks, nil
}

// DeleteChecks removes checks by id; it takes back a plan whose write failed.
func (r *Repo) DeleteChecks(ctx context.Context, ids []string) error {
	_, err := r.checks.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}})
	return err
}

// Check reads one check.
func (r *Repo) Check(ctx context.Context, id string) (Check, error) {
	var c Check
	err := r.checks.FindOne(ctx, bson.M{"_id": id}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Check{}, ErrNotFound
	}
	return c, err
}

// Checks lists an object's checks in plan order.
func (r *Repo) Checks(ctx context.Context, objectID string) ([]Check, error) {
	return r.findChecks(ctx, bson.M{"object_id": objectID})
}

// ChecksIn lists the checks of the given objects in one of the statuses.
func (r *Repo) ChecksIn(ctx context.Context, objectIDs []string, statuses ...string) ([]Check, error) {
	return r.findChecks(ctx, bson.M{"object_id": bson.M{"$in": objectIDs}, "status": bson.M{"$in": statuses}})
}

func (r *Repo) findChecks(ctx context.Context, filter bson.M) ([]Check, error) {
	cur, err := r.checks.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "object_id", Value: 1}, {Key: "n", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := []Check{}
	return out, cur.All(ctx, &out)
}

// UpdateCheck applies set (and appends evs to the history, comment to the
// comments when given) while the check's status is one of from; ErrConflict
// when it isn't.
func (r *Repo) UpdateCheck(ctx context.Context, id string, from []string, set bson.M, evs []Event, comment *Comment) error {
	filter := bson.M{"_id": id}
	if len(from) > 0 {
		filter["status"] = bson.M{"$in": from}
	}
	upd := bson.M{}
	if len(set) > 0 {
		upd["$set"] = set
	}
	push := bson.M{}
	if len(evs) > 0 {
		push["history"] = bson.M{"$each": evs}
	}
	if comment != nil {
		push["comments"] = comment
	}
	if len(push) > 0 {
		upd["$push"] = push
	}
	res, err := r.checks.UpdateOne(ctx, filter, upd)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		if _, err := r.Check(ctx, id); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

// CountChecks counts an object's checks in one of the statuses.
func (r *Repo) CountChecks(ctx context.Context, objectID string, statuses ...string) (int64, error) {
	return r.checks.CountDocuments(ctx, bson.M{"object_id": objectID, "status": bson.M{"$in": statuses}})
}

// InsertRun stores a run record.
func (r *Repo) InsertRun(ctx context.Context, run Run) error {
	if run.Created == nil {
		run.Created = []string{}
	}
	_, err := r.runs.InsertOne(ctx, run)
	return err
}

// Runs lists runs newest first, of one object when objectID is set.
func (r *Repo) Runs(ctx context.Context, objectID string, limit int64) ([]Run, error) {
	filter := bson.M{}
	if objectID != "" {
		filter["object_id"] = objectID
	}
	cur, err := r.runs.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []Run{}
	return out, cur.All(ctx, &out)
}
