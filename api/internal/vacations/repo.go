package vacations

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("vacation request not found")

// Repo persists Request rows in the `vacation_requests` collection.
type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection("vacation_requests")}
}

// Insert writes a fresh request. ID + status + timestamps must be set by
// the caller (handler) before calling Insert.
func (r *Repo) Insert(ctx context.Context, req Request) error {
	_, err := r.coll.InsertOne(ctx, req)
	return err
}

func (r *Repo) Get(ctx context.Context, id string) (Request, error) {
	var req Request
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&req)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return req, ErrNotFound
	}
	return req, err
}

// Update writes the supplied $set fields and bumps `updated_at` to now.
func (r *Repo) Update(ctx context.Context, id string, set bson.M) error {
	if set == nil {
		set = bson.M{}
	}
	set["updated_at"] = time.Now().UTC()
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	return err
}

// ListQuery is the filter shape for List. Empty fields are treated as
// "any". Sort is always created_at desc — the manager's queue + the
// employee's history both want newest first.
type ListQuery struct {
	UserEmail     string   // exact-match on UserEmail (lowercased)
	ApproverEmail string   // exact-match on ApproverEmail
	Status        string   // exact-match
	Statuses      []string // OR over status; alternative to Status
	Limit         int64
}

func (r *Repo) List(ctx context.Context, q ListQuery) ([]Request, error) {
	filter := bson.M{}
	if q.UserEmail != "" {
		filter["user_email"] = strings.ToLower(q.UserEmail)
	}
	if q.ApproverEmail != "" {
		filter["approver_email"] = strings.ToLower(q.ApproverEmail)
	}
	if q.Status != "" {
		filter["status"] = q.Status
	} else if len(q.Statuses) > 0 {
		filter["status"] = bson.M{"$in": q.Statuses}
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	if q.Limit > 0 {
		opts.SetLimit(q.Limit)
	}
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CountUsedThisYear sums the calendar days of all requests for the given
// user that fall in the [yearStart, yearEnd) interval AND count against
// the balance (pending or approved AND paid). Used by ComputeBalance to
// turn `accrued` into `available`.
//
// A request "falls in" the interval if it starts on or after yearStart
// and starts before yearEnd — i.e. we attribute the whole request to the
// year of its start date. This is a simplification (a request that
// straddles the anniversary doesn't get split), and it matches the
// human-reading of "how much have I used this year" since employees
// rarely cross the boundary and writing the split logic upfront is
// premature.
func (r *Repo) CountUsedThisYear(ctx context.Context, userEmail string, yearStart, yearEnd time.Time) (int, error) {
	cur, err := r.coll.Find(ctx, bson.M{
		"user_email":     strings.ToLower(userEmail),
		"at_own_expense": false,
		"status":         bson.M{"$in": []string{StatusPending, StatusApproved}},
		"start_date":     bson.M{"$gte": yearStart, "$lt": yearEnd},
	})
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)
	total := 0
	for cur.Next(ctx) {
		var req struct {
			Days int `bson:"days"`
		}
		if err := cur.Decode(&req); err != nil {
			return 0, err
		}
		total += req.Days
	}
	return total, cur.Err()
}

// FindOverlappingForUsers returns vacation requests for any of the given
// user emails whose [start_date, end_date] interval intersects the
// [windowStart, windowEnd] window. Includes both approved and pending
// requests — calendar consumers want "what's planned" plus "what's
// happening". Used by the /calendar handler to render leave bars.
func (r *Repo) FindOverlappingForUsers(ctx context.Context, emails []string, windowStart, windowEnd time.Time) ([]Request, error) {
	if len(emails) == 0 {
		return nil, nil
	}
	lowered := make([]string, len(emails))
	for i, e := range emails {
		lowered[i] = strings.ToLower(e)
	}
	cur, err := r.coll.Find(ctx, bson.M{
		"user_email": bson.M{"$in": lowered},
		"status":     bson.M{"$in": []string{StatusPending, StatusApproved}},
		// Two intervals overlap when start_a ≤ end_b AND start_b ≤ end_a.
		"start_date": bson.M{"$lte": windowEnd},
		"end_date":   bson.M{"$gte": windowStart},
	})
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// FindOverlappingByApprover returns paid-leave requests handled by the
// same approver (i.e. siblings in the org chart) whose dates overlap
// the given window. Used at approve-time to surface
// "one-person-per-department-at-a-time" conflicts. excludeID is the
// request being approved — we don't want it matching itself.
func (r *Repo) FindOverlappingByApprover(ctx context.Context, approverEmail, excludeID string, start, end time.Time) ([]Request, error) {
	if approverEmail == "" {
		return nil, nil
	}
	cur, err := r.coll.Find(ctx, bson.M{
		"_id":            bson.M{"$ne": excludeID},
		"approver_email": strings.ToLower(approverEmail),
		"at_own_expense": false,
		"status":         bson.M{"$in": []string{StatusPending, StatusApproved}},
		// Two intervals overlap when start_a ≤ end_b AND start_b ≤ end_a.
		"start_date": bson.M{"$lte": end},
		"end_date":   bson.M{"$gte": start},
	})
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
