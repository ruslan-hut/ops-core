package orgstructure

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrUnitNotFound is returned by GetUnit when the ref is unknown.
var ErrUnitNotFound = errors.New("org unit not found")

// Repo is the Mongo layer for the two 1C-owned collections.
//
// Every write touches a single document by _id and derives nothing, so
// concurrent pushes can't corrupt each other and no write lock is needed.
// The only shared mutable state is Resolver's cached Tree.
type Repo struct {
	units       *mongo.Collection
	assignments *mongo.Collection
}

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{
		units:       db.Collection("org_units"),
		assignments: db.Collection("onec_assignments"),
	}
}

// ---------- units ----------

// UpsertUnit writes a unit keyed on its 1C Ref_Key and reports whether the
// row was newly created (for the sync report).
//
// The upsert sets active:true, so re-pushing a previously deleted unit
// revives it — that is the documented way to undo a deletion, and it means
// 1C never has to know whether we already had the row.
func (r *Repo) UpsertUnit(ctx context.Context, u Unit) (created bool, err error) {
	res, err := r.units.UpdateOne(ctx,
		bson.M{"_id": u.ID},
		bson.M{"$set": bson.M{
			"parent_id":         u.ParentID,
			"name":              u.Name,
			"kind":              u.Kind,
			"is_chief_position": u.IsChiefPosition,
			// Always written, false included: a post that stops being a team
			// lead's must lose the flag on the next push.
			"is_team_lead_position": u.IsTeamLeadPosition,
			"active":                true,
			"synced_at":             u.SyncedAt,
		}},
		options.UpdateOne().SetUpsert(true),
	)
	if err != nil {
		return false, err
	}
	return res.UpsertedCount > 0, nil
}

func (r *Repo) GetUnit(ctx context.Context, id string) (Unit, error) {
	var u Unit
	err := r.units.FindOne(ctx, bson.M{"_id": id}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return u, ErrUnitNotFound
	}
	return u, err
}

// ListUnits returns every unit, active or not. Soft-deleted rows stay in
// the tree so historical references still resolve to a name and so
// deactivating a mid-tree node doesn't orphan its children.
func (r *Repo) ListUnits(ctx context.Context) ([]Unit, error) {
	cur, err := r.units.Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]Unit, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ActiveChildren returns the ids of active units directly under parentID.
// Used by the delete guard: removing a unit that still has live children
// would strand them.
func (r *Repo) ActiveChildren(ctx context.Context, parentID string) ([]string, error) {
	cur, err := r.units.Find(ctx,
		bson.M{"parent_id": parentID, "active": true},
		options.Find().SetProjection(bson.M{"_id": 1}),
	)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []struct {
		ID string `bson:"_id"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out, nil
}

// DeactivateUnits soft-deletes the given units. Never a hard delete: a
// retired department still owns the closed work that references it.
func (r *Repo) DeactivateUnits(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res, err := r.units.UpdateMany(ctx,
		bson.M{"_id": bson.M{"$in": ids}},
		bson.M{"$set": bson.M{"active": false, "synced_at": time.Now().UTC()}},
	)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// ---------- assignments ----------

// UpsertAssignment writes an employee↔position binding keyed on the
// composite (employee, position) pair, since 1C sends no Ref_Key for this
// entity. Re-pushing the same pair is an update, never a duplicate.
func (r *Repo) UpsertAssignment(ctx context.Context, a Assignment) (created bool, err error) {
	res, err := r.assignments.UpdateOne(ctx,
		bson.M{"_id": AssignmentID(a.EmployeeRef, a.PositionRef)},
		bson.M{"$set": bson.M{
			"employee_ref": a.EmployeeRef,
			"position_ref": a.PositionRef,
			"actual":       a.Actual,
			"part_time":    a.PartTime,
			"period":       a.Period,
			"synced_at":    a.SyncedAt,
		}},
		options.UpdateOne().SetUpsert(true),
	)
	if err != nil {
		return false, err
	}
	return res.UpsertedCount > 0, nil
}

func (r *Repo) ListAssignments(ctx context.Context) ([]Assignment, error) {
	cur, err := r.assignments.Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]Assignment, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// RetireAssignment marks a binding as no longer current by clearing
// `actual`, which is 1C's own Актуальность semantics. Deletion and
// deactivation are therefore the same operation, and the row survives as
// evidence that the person once held the position.
//
// Reports whether a row actually matched, so the handler can 404 an
// unknown pair rather than silently succeeding.
func (r *Repo) RetireAssignment(ctx context.Context, employeeRef, positionRef string) (bool, error) {
	res, err := r.assignments.UpdateOne(ctx,
		bson.M{"_id": AssignmentID(employeeRef, positionRef)},
		bson.M{"$set": bson.M{"actual": false, "synced_at": time.Now().UTC()}},
	)
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}

// RetireAssignmentsForEmployee clears every current binding for one
// employee. Used when 1C deletes the employee outright.
func (r *Repo) RetireAssignmentsForEmployee(ctx context.Context, employeeRef string) (int64, error) {
	res, err := r.assignments.UpdateMany(ctx,
		bson.M{"employee_ref": employeeRef, "actual": true},
		bson.M{"$set": bson.M{"actual": false, "synced_at": time.Now().UTC()}},
	)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// Load fetches both collections in the shape Build wants. Employee refs
// come from the caller (they live in `users`, which this package doesn't
// own) and are used only for problem reporting.
func (r *Repo) Load(ctx context.Context, employeeRefs []string) (Input, error) {
	units, err := r.ListUnits(ctx)
	if err != nil {
		return Input{}, err
	}
	assignments, err := r.ListAssignments(ctx)
	if err != nil {
		return Input{}, err
	}
	return Input{Units: units, Assignments: assignments, EmployeeRefs: employeeRefs}, nil
}
