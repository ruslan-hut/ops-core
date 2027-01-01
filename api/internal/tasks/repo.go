package tasks

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("task not found")

type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo { return &Repo{coll: db.Collection("tasks")} }

type Query struct {
	Status     string
	Priority   string
	OwnerEmail string
	CreatedBy  string
	// Search matches the title as literal text; a search that reads as a task
	// reference ("Tc32d41b2") also matches the tasks whose id starts with it.
	Search string
	// SearchWide extends Search past the title to the process, the
	// responsible's name and address, the owner's address and the units in
	// SearchUnitIDs — what the Work screens match in the browser, so the server
	// answers the same question once their window is cut short.
	SearchWide bool
	// SearchUnitIDs are the units whose name contains Search, resolved by the
	// caller from the org tree. Read only with SearchWide.
	SearchUnitIDs []string
	// Priorities narrows to any of several priorities. Priority, when also
	// set, wins.
	Priorities []string
	// Open drops closed and archived tasks.
	Open bool
	// TeamUnits and TeamEmails are the "My team" lens (auth.InMyUnit): work
	// filed under one of the units, or done (owner, responsible) by one of the
	// people. The lens applies when either is non-nil; both empty keeps nothing.
	TeamUnits  []string
	TeamEmails []string
	// DeadlineFrom and DeadlineTo keep the tasks whose span — start date (the
	// deadline when there is none) to deadline — overlaps the window. Either
	// may be nil; a task without a deadline is out as soon as one is set.
	DeadlineFrom *time.Time
	DeadlineTo   *time.Time
	// AnyProject keeps the tasks of any project. With NoProject as well, the
	// two cancel out.
	AnyProject bool
	Tag        string
	// Tags keeps the tasks carrying any of these tags. Ignored when Tag is set.
	Tags []string
	// IDPrefix narrows to the tasks whose id starts with it — a normalised
	// TaskRefPrefix, for GET /tasks/resolve/{ref}.
	IDPrefix string
	// IDs, when not nil, keeps only these tasks (full ids). Exclusive with
	// IDPrefix.
	IDs        []string
	LinkedBpID string
	// LinkedProjectID narrows to the tasks of one project.
	LinkedProjectID string
	// LinkedProjectIDs keeps the tasks of any of these projects — and, with
	// NoProject, the tasks outside any project too. Ignored when
	// LinkedProjectID is set.
	LinkedProjectIDs []string
	// WikiDoc narrows to the tasks that link to a portal document (WikiLinks
	// "doc:<id>", a section of it "doc:<id>#<anchor>" included) — the review
	// screen's tasks of a report.
	WikiDoc string
	// NoProject narrows to the tasks outside any project. Ignored when
	// LinkedProjectID is set.
	NoProject bool
	// Escalated narrows to the tasks with at least one open escalation.
	Escalated bool
	// Responsible narrows to one assignee — the "what is this person sitting
	// on" lens a chief needs over their team.
	Responsible string
	// AttachedTo narrows to the work that is one person's own: they do it
	// (owner, responsible), take part in it, watch it or sign it off
	// (reviewer, in any status). Creating a task doesn't make it yours. This is the
	// "mine" lens, and it is a filter rather than a visibility rule — an
	// employee's own work is a subset of what they may read. Mirrored by the
	// web client's taskIsMine (shared/task-mine.ts).
	AttachedTo string
	// DoneBy narrows to the work one person does: they are responsible for it,
	// or own it. The "doing" lens — Task.IsDoneBy, the web client's taskDoneBy.
	// Exclusive with AttachedTo: a request asks for one lens.
	DoneBy string
	// DoneByAny narrows to the work any of these people does — DoneBy for a
	// list of others. The Work screens' person filter asks it when the
	// newest-first window can't hold everything the caller sees. Combines with
	// either lens under $and.
	DoneByAny []string
	// ExcludeRestricted drops restricted tasks outright — for the company
	// aggregates (reports, analytics, digests) that read the whole
	// collection without a per-caller Visibility.
	ExcludeRestricted bool
	// UnitIDs, when not nil, keeps the tasks of these units only: a company
	// aggregate cut down to what the viewer runs, or GET /tasks?unit=. Combined
	// with Visibility it can only ever shrink the result: a caller asking for a
	// unit they cannot see gets nothing rather than an error. Empty keeps
	// nothing.
	UnitIDs []string
	// Statuses narrows to any of several statuses ($in). Status, when also
	// set, wins — it is the stricter of the two.
	Statuses []string
	// DeadlineBefore keeps tasks whose deadline is strictly earlier — the
	// "overdue" and "due this week" lenses of the MCP task tools.
	DeadlineBefore *time.Time
	// DeadlineNotBefore keeps tasks whose deadline is at or after it; with
	// DeadlineBefore, a deadline inside a window — the profile's tasks due
	// during a vacation.
	DeadlineNotBefore *time.Time
	// OverdueAt keeps tasks overdue for the doer at that time
	// (Task.OverdueForDoer, DoerOverdueFilter) — the "overdue" lens of the
	// MCP task tools: work handed in for review is not.
	OverdueAt *time.Time
	// SortByDeadline orders by deadline ascending (nearest first) instead
	// of newest-created first.
	SortByDeadline bool
	// SortByClosed orders by when the task reached its current status, newest
	// first — for closed and archived work, the last move into it (the
	// analytics closedAt), falling back to the last update.
	SortByClosed bool
	Limit        int64
	Offset       int64

	// Visibility restricts the result to what the caller may read. Nil for
	// callers who see everything.
	Visibility *Visibility
}

// buildFilter is the filter used by both List and Count, so the
// X-Total-Count header can never disagree with the page returned.
//
// The visibility clause is combined under $and rather than merged into the
// same document: the caller's filters and the visibility rule both want a
// top-level key, and a second `$or` would silently overwrite the first.
// emailIs matches an address whatever its case. Permission checks compare
// addresses that way (auth.sameEmail), and stored ones keep the case they arrived
// in, so an exact match would hide from the list a task its person can open.
func emailIs(email string) bson.M {
	return bson.M{"$regex": "^" + regexp.QuoteMeta(email) + "$", "$options": "i"}
}

func (q Query) buildFilter() bson.M {
	base := q.baseFilter()
	if q.Visibility == nil {
		return base
	}
	if len(base) == 0 {
		return q.Visibility.filter()
	}
	return bson.M{"$and": []bson.M{q.Visibility.filter(), base}}
}

// baseFilter renders the caller-supplied filters only.
func (q Query) baseFilter() bson.M {
	filter := bson.M{}
	if q.Status != "" {
		filter["status"] = q.Status
	} else if len(q.Statuses) > 0 {
		filter["status"] = bson.M{"$in": q.Statuses}
	}
	if q.ExcludeRestricted {
		filter["restricted"] = bson.M{"$ne": true}
		filter["project_restricted"] = bson.M{"$ne": true}
	}
	if q.UnitIDs != nil {
		filter["unit_id"] = bson.M{"$in": q.UnitIDs}
	}
	if q.DeadlineBefore != nil || q.DeadlineNotBefore != nil {
		d := bson.M{}
		if q.DeadlineBefore != nil {
			d["$lt"] = *q.DeadlineBefore
		}
		if q.DeadlineNotBefore != nil {
			d["$gte"] = *q.DeadlineNotBefore
		}
		filter["deadline"] = d
	}
	if q.OverdueAt != nil {
		// Under $and: the caller's own status filter stays as it is.
		and, _ := filter["$and"].([]bson.M)
		filter["$and"] = append(and, DoerOverdueFilter(*q.OverdueAt))
	}
	if q.Priority != "" {
		filter["priority"] = q.Priority
	} else if len(q.Priorities) > 0 {
		filter["priority"] = bson.M{"$in": q.Priorities}
	}
	if q.OwnerEmail != "" {
		filter["owner_email"] = emailIs(q.OwnerEmail)
	}
	if q.CreatedBy != "" {
		filter["created_by"] = emailIs(q.CreatedBy)
	}
	if q.Search != "" {
		contains := bson.M{"$regex": regexp.QuoteMeta(q.Search), "$options": "i"}
		or := []bson.M{{"title": contains}}
		if q.SearchWide {
			or = append(or,
				bson.M{"process_name": contains},
				bson.M{"responsible.name": contains},
				bson.M{"responsible.email": contains},
				bson.M{"owner_email": contains},
			)
			if len(q.SearchUnitIDs) > 0 {
				or = append(or, bson.M{"unit_id": bson.M{"$in": q.SearchUnitIDs}})
			}
		}
		if prefix := TaskRefPrefix(q.Search); prefix != "" {
			or = append(or, idPrefixFilter(prefix))
		}
		if fragment := idFragment(q.Search); fragment != "" {
			or = append(or, idFragmentFilter(fragment))
		}
		if len(or) == 1 {
			filter["title"] = contains
		} else {
			// Under $and, not a top-level $or: the mine lens below owns that key.
			and, _ := filter["$and"].([]bson.M)
			filter["$and"] = append(and, bson.M{"$or": or})
		}
	}
	if q.IDPrefix != "" {
		filter["_id"] = idPrefixFilter(q.IDPrefix)["_id"]
	} else if q.IDs != nil {
		filter["_id"] = bson.M{"$in": q.IDs}
	}
	if q.Tag != "" {
		filter["tags"] = q.Tag
	} else if len(q.Tags) > 0 {
		filter["tags"] = bson.M{"$in": q.Tags}
	}
	if q.LinkedBpID != "" {
		filter["linked_bp_id"] = q.LinkedBpID
	}
	if q.LinkedProjectID != "" {
		filter["linked_project_id"] = q.LinkedProjectID
	} else if q.AnyProject && q.NoProject {
		// every task is in a project or in none
	} else if q.AnyProject {
		filter["linked_project_id"] = bson.M{"$nin": bson.A{nil, ""}}
	} else if len(q.LinkedProjectIDs) > 0 || q.NoProject {
		in := bson.A{}
		for _, id := range q.LinkedProjectIDs {
			in = append(in, id)
		}
		if q.NoProject {
			// omitempty: a detached task has no field at all, or "" from old writes.
			in = append(in, nil, "")
		}
		filter["linked_project_id"] = bson.M{"$in": in}
	}
	if q.Escalated {
		filter["escalations"] = bson.M{"$elemMatch": bson.M{"resolved_at": nil}}
	}
	if q.WikiDoc != "" {
		filter["wiki_links"] = bson.M{"$regex": "^doc:" + regexp.QuoteMeta(q.WikiDoc) + "(#|$)"}
	}
	if q.Responsible != "" {
		filter["responsible.email"] = emailIs(q.Responsible)
	}
	if q.AttachedTo != "" {
		// Safe to emit as a top-level $or because buildFilter $and-wraps
		// this whole document with the visibility one — the two never share
		// a key.
		filter["$or"] = []bson.M{
			{"owner_email": emailIs(q.AttachedTo)},
			{"responsible.email": emailIs(q.AttachedTo)},
			{"participants.email": emailIs(q.AttachedTo)},
			{"watchers.email": emailIs(q.AttachedTo)},
			{"reviewer.email": emailIs(q.AttachedTo)},
		}
	} else if q.DoneBy != "" {
		filter["$or"] = []bson.M{
			{"owner_email": emailIs(q.DoneBy)},
			{"responsible.email": emailIs(q.DoneBy)},
		}
	}
	if len(q.DoneByAny) > 0 {
		or := make([]bson.M, 0, 2*len(q.DoneByAny))
		for _, e := range q.DoneByAny {
			or = append(or, bson.M{"owner_email": emailIs(e)}, bson.M{"responsible.email": emailIs(e)})
		}
		// Under $and: the lenses above own the top-level $or, and search may
		// already have started the list.
		and, _ := filter["$and"].([]bson.M)
		filter["$and"] = append(and, bson.M{"$or": or})
	}
	var and []bson.M
	if q.Open {
		and = append(and, bson.M{"status": bson.M{"$nin": bson.A{StatusClosed, StatusArchived}}})
	}
	if q.TeamUnits != nil || q.TeamEmails != nil {
		or := []bson.M{}
		if len(q.TeamUnits) > 0 {
			or = append(or, bson.M{"unit_id": bson.M{"$in": q.TeamUnits}})
		}
		if len(q.TeamEmails) > 0 {
			people := emailsAre(q.TeamEmails)
			or = append(or, bson.M{"owner_email": people}, bson.M{"responsible.email": people})
		}
		if len(or) == 0 {
			// The lens was asked and holds nobody: it keeps nothing.
			or = append(or, bson.M{"_id": bson.M{"$in": bson.A{}}})
		}
		and = append(and, bson.M{"$or": or})
	}
	if q.DeadlineFrom != nil || q.DeadlineTo != nil {
		and = append(and, bson.M{"deadline": bson.M{"$type": "date"}})
		if q.DeadlineFrom != nil {
			and = append(and, bson.M{"deadline": bson.M{"$gte": *q.DeadlineFrom}})
		}
		if q.DeadlineTo != nil {
			and = append(and, bson.M{"$or": []bson.M{
				{"start_date": bson.M{"$lte": *q.DeadlineTo}},
				{"start_date": nil, "deadline": bson.M{"$lte": *q.DeadlineTo}},
			}})
		}
	}
	if len(and) > 0 {
		prev, _ := filter["$and"].([]bson.M)
		filter["$and"] = append(prev, and...)
	}
	return filter
}

// emailsAre matches any of the addresses, whatever their case — emailIs for a list.
func emailsAre(emails []string) bson.M {
	quoted := make([]string, len(emails))
	for i, e := range emails {
		quoted[i] = regexp.QuoteMeta(e)
	}
	return bson.M{"$regex": "^(" + strings.Join(quoted, "|") + ")$", "$options": "i"}
}

// UpdateDeadlineRequest applies a $set whose keys use the `dr` array filter,
// so only the matched deadline request is touched.
//
// Positional rather than rewriting the whole slice: a concurrent request added
// between the read and the write would otherwise be silently dropped.
func (r *Repo) UpdateDeadlineRequest(ctx context.Context, taskID, requestID string, set bson.M) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID},
		bson.M{"$set": set},
		options.UpdateOne().SetArrayFilters([]any{bson.M{"dr.id": requestID}}),
	)
	return err
}

func (r *Repo) List(ctx context.Context, q Query) ([]Task, error) {
	if q.SortByDeadline {
		return r.aggregate(ctx, q.deadlineSortPipeline())
	}
	if q.SortByClosed {
		return r.aggregate(ctx, q.closedSortPipeline())
	}
	order := bson.D{{Key: "created_at", Value: -1}}
	if q.WikiDoc != "" {
		order = append(order, bson.E{Key: "_id", Value: -1})
	}
	opts := options.Find().SetSort(order)
	if q.Limit > 0 {
		opts.SetLimit(q.Limit)
	}
	if q.Offset > 0 {
		opts.SetSkip(q.Offset)
	}

	cur, err := r.coll.Find(ctx, q.buildFilter(), opts)
	if err != nil {
		return nil, err
	}
	// Pre-initialize to an empty slice so an empty collection serializes as []
	// (not null) in JSON — avoids client-side "not iterable" errors.
	out := make([]Task, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// deadlineSortPipeline orders nearest deadline first with undated tasks
// last — a plain ascending sort puts null deadlines ahead of every date.
func (q Query) deadlineSortPipeline() mongo.Pipeline {
	p := mongo.Pipeline{
		{{Key: "$match", Value: q.buildFilter()}},
		{{Key: "$addFields", Value: bson.M{"_undated": bson.M{"$eq": bson.A{bson.M{"$ifNull": bson.A{"$deadline", nil}}, nil}}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_undated", Value: 1}, {Key: "deadline", Value: 1}, {Key: "_id", Value: 1}}}},
	}
	if q.Offset > 0 {
		p = append(p, bson.D{{Key: "$skip", Value: q.Offset}})
	}
	if q.Limit > 0 {
		p = append(p, bson.D{{Key: "$limit", Value: q.Limit}})
	}
	return append(p, bson.D{{Key: "$project", Value: bson.M{"_undated": 0}}})
}

// closedSortPipeline orders by the time of the last move into the task's
// current status, newest first; a task with no such move (imported closed)
// counts from its last update.
func (q Query) closedSortPipeline() mongo.Pipeline {
	reached := bson.M{"$max": bson.M{"$map": bson.M{
		"input": bson.M{"$filter": bson.M{
			"input": bson.M{"$ifNull": bson.A{"$history", bson.A{}}},
			"cond":  bson.M{"$eq": bson.A{"$$this.to", "$status"}},
		}},
		"in": "$$this.at",
	}}}
	p := mongo.Pipeline{
		{{Key: "$match", Value: q.buildFilter()}},
		{{Key: "$addFields", Value: bson.M{"_reached": bson.M{"$ifNull": bson.A{reached, "$updated_at"}}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_reached", Value: -1}, {Key: "_id", Value: 1}}}},
	}
	if q.Offset > 0 {
		p = append(p, bson.D{{Key: "$skip", Value: q.Offset}})
	}
	if q.Limit > 0 {
		p = append(p, bson.D{{Key: "$limit", Value: q.Limit}})
	}
	return append(p, bson.D{{Key: "$project", Value: bson.M{"_reached": 0}}})
}

func (r *Repo) aggregate(ctx context.Context, p mongo.Pipeline) ([]Task, error) {
	cur, err := r.coll.Aggregate(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Count returns how many documents match the filter portion of q (Limit and
// Offset are ignored). Used to emit X-Total-Count for pagination.
func (r *Repo) Count(ctx context.Context, q Query) (int64, error) {
	return r.coll.CountDocuments(ctx, q.buildFilter())
}

// MatchingIDs returns the ids of the tasks q matches, in no order, without
// reading the tasks.
func (r *Repo) MatchingIDs(ctx context.Context, q Query) ([]string, error) {
	cur, err := r.coll.Find(ctx, q.buildFilter(), options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID string `bson:"_id"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.ID
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, id string) (Task, error) {
	var t Task
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return t, ErrNotFound
	}
	return t, err
}

// GetByCommentID finds the task that owns a given inline comment id.
// Used by the files / notifications packages to walk from a comment
// up to its parent task for permission gating. Returns ErrNotFound
// when no task carries that comment.
func (r *Repo) GetByCommentID(ctx context.Context, commentID string) (Task, error) {
	var t Task
	err := r.coll.FindOne(ctx, bson.M{"comments.id": commentID}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return t, ErrNotFound
	}
	return t, err
}

// UpdateComment sets fields on one comment via the positional `$`, so a
// comment posted concurrently is not overwritten. Reports whether the
// comment exists.
func (r *Repo) UpdateComment(ctx context.Context, taskID, commentID string, set bson.M) (bool, error) {
	upd := bson.M{"updated_at": nowUTC()}
	for k, v := range set {
		upd["comments.$."+k] = v
	}
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID, "comments.id": commentID},
		bson.M{"$set": upd})
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}

// DeleteComment removes one comment via `$pull`.
func (r *Repo) DeleteComment(ctx context.Context, taskID, commentID string) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID},
		bson.M{
			"$pull": bson.M{"comments": bson.M{"id": commentID}},
			"$set":  bson.M{"updated_at": nowUTC()},
		})
	return err
}

func (r *Repo) Insert(ctx context.Context, t Task) error {
	_, err := r.coll.InsertOne(ctx, t)
	return err
}

func (r *Repo) Update(ctx context.Context, id string, set bson.M, push bson.M) error {
	upd := bson.M{}
	if len(set) > 0 {
		upd["$set"] = set
	}
	if len(push) > 0 {
		upd["$push"] = push
	}
	if len(upd) == 0 {
		return nil
	}
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, upd)
	return err
}

// UpdateIfStatus is Update for a status move: it applies only while the task
// is still on `from`, and reports whether it did. A move is planned against the
// status it was read at — which statuses it may pass through, who may make
// each step, whether the dependencies are met — so a move that raced another
// must not land on top of it. Reports false when somebody got there first.
func (r *Repo) UpdateIfStatus(ctx context.Context, id, from string, set bson.M, push bson.M) (bool, error) {
	upd := bson.M{}
	if len(set) > 0 {
		upd["$set"] = set
	}
	if len(push) > 0 {
		upd["$push"] = push
	}
	if len(upd) == 0 {
		return true, nil
	}
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "status": from}, upd)
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}

// UpdateWhere applies upd to the task when it also matches cond — the guard a
// decision is taken against. Reports whether the task matched.
func (r *Repo) UpdateWhere(ctx context.Context, id string, cond bson.M, upd bson.M) (bool, error) {
	filter := bson.M{"_id": id}
	for k, v := range cond {
		filter[k] = v
	}
	res, err := r.coll.UpdateOne(ctx, filter, upd)
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}

// Delete hard-removes a task document. The user-facing DELETE
// /tasks/:id endpoint is a soft delete (status → archived); this
// physical delete is reserved for internal rollback paths — e.g.
// playbook instantiate undoing just-inserted tasks on failure.
func (r *Repo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// UpdateStep patches a single step inside a task's steps[] using
// Mongo's positional `$` operator. Each key in `set` is prefixed with
// `steps.$.` so callers can pass raw field names (e.g. "title", "done"
// → become "steps.$.title", "steps.$.done"). updated_at is stamped
// automatically so callers don't have to remember.
func (r *Repo) UpdateStep(ctx context.Context, taskID, stepID string, set bson.M) error {
	if len(set) == 0 {
		return nil
	}
	upd := bson.M{"updated_at": nowUTC()}
	for k, v := range set {
		upd["steps.$."+k] = v
	}
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID, "steps.id": stepID},
		bson.M{"$set": upd})
	return err
}

// SetCheckpointDone stamps (or clears, when doneAt is nil) one checkpoint's
// done_at via the positional `$` operator, so a concurrent unpack edit of the
// other checkpoints is not overwritten. Reports whether the checkpoint exists.
func (r *Repo) SetCheckpointDone(ctx context.Context, taskID, cpID string, doneAt *time.Time, by, byName string) (bool, error) {
	if doneAt == nil {
		by, byName = "", ""
	}
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID, "checkpoints.id": cpID},
		bson.M{"$set": bson.M{
			"checkpoints.$.done_at":      doneAt,
			"checkpoints.$.done_by":      by,
			"checkpoints.$.done_by_name": byName,
			"updated_at":                 nowUTC(),
		}})
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}

// DeleteStep removes a single step from a task's steps[] via `$pull`.
// Idempotent — pulling a missing id is a no-op that still bumps
// updated_at (cheap and signals to clients that the doc was touched).
func (r *Repo) DeleteStep(ctx context.Context, taskID, stepID string) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID},
		bson.M{
			"$pull": bson.M{"steps": bson.M{"id": stepID}},
			"$set":  bson.M{"updated_at": nowUTC()},
		})
	return err
}

// SetSteps replaces the entire steps[] of a task. Used by the reorder
// path where computing an in-place permutation in Mongo is awkward —
// the caller builds the new slice in Go and we write it back wholesale.
func (r *Repo) SetSteps(ctx context.Context, taskID string, steps []Step) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": taskID},
		bson.M{"$set": bson.M{"steps": steps, "updated_at": nowUTC()}})
	return err
}

// BulkPriority sets the priority on each task in changes whose priority
// differs, appending that task's field-log rows in the same write. Returns
// how many tasks changed.
func (r *Repo) BulkPriority(ctx context.Context, changes map[string][]FieldChange, priority string) (int64, error) {
	var n int64
	for id, log := range changes {
		update := bson.M{"$set": bson.M{"priority": priority, "updated_at": nowUTC()}}
		if len(log) > 0 {
			update["$push"] = bson.M{"field_changes": bson.M{"$each": log}}
		}
		res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "priority": bson.M{"$ne": priority}}, update)
		if err != nil {
			return n, err
		}
		n += res.ModifiedCount
	}
	return n, nil
}

// Purge hard-removes every task whose id is in ids and cuts the links
// other tasks hold to them: purged ids leave everyone's depends_on, and
// subtasks of a purged parent become top-level. Returns the number of
// tasks actually deleted. Idempotent — missing ids are skipped.
func (r *Repo) Purge(ctx context.Context, ids []string) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return 0, err
	}
	if _, err := r.coll.UpdateMany(ctx,
		bson.M{"depends_on": bson.M{"$in": ids}},
		bson.M{"$pull": bson.M{"depends_on": bson.M{"$in": ids}}}); err != nil {
		return res.DeletedCount, err
	}
	if _, err := r.coll.UpdateMany(ctx,
		bson.M{"parent_id": bson.M{"$in": ids}},
		bson.M{"$unset": bson.M{"parent_id": ""}}); err != nil {
		return res.DeletedCount, err
	}
	return res.DeletedCount, nil
}

// ShiftDeadlinesByRunID adds deltaDays to the deadline of every non-done,
// non-archived task in the run. Uses a MongoDB 5.0+ aggregation pipeline
// update so the shift is atomic per doc. Day-precision unit matches the way
// deadlines are stored (UTC midnight, day-aligned).
func (r *Repo) ShiftDeadlinesByRunID(ctx context.Context, runID string, deltaDays int) error {
	pipeline := bson.A{bson.M{"$set": bson.M{
		"deadline": bson.M{"$dateAdd": bson.M{
			"startDate": "$deadline",
			"unit":      "day",
			"amount":    deltaDays,
		}},
		"updated_at": time.Now().UTC(),
	}}}
	_, err := r.coll.UpdateMany(ctx,
		bson.M{
			"linked_run_id": runID,
			"status":        bson.M{"$nin": bson.A{StatusClosed, StatusArchived}},
		},
		pipeline,
	)
	return err
}

// ListByRunID returns all tasks for a given playbook run, sorted by created_at asc.
func (r *Repo) ListByRunID(ctx context.Context, runID string) ([]Task, error) {
	cur, err := r.coll.Find(ctx, bson.M{"linked_run_id": runID},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListByProjectID returns every task whose linked_project_id matches,
// sorted oldest-first so the project detail page renders tasks in
// their natural creation order (mirrors ListByRunID).
func (r *Repo) ListByProjectID(ctx context.Context, projectID string) ([]Task, error) {
	cur, err := r.coll.Find(ctx, bson.M{"linked_project_id": projectID},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListByParentID returns the parts of a task — every subtask pointing at it,
// nearest deadline first, unscoped. The caller decides what of it a given
// reader may see; the count is the whole truth either way (see partsResp).
func (r *Repo) ListByParentID(ctx context.Context, parentID string) ([]Task, error) {
	cur, err := r.coll.Find(ctx, bson.M{"parent_id": parentID},
		options.Find().SetSort(bson.D{{Key: "deadline", Value: 1}, {Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CountOpenDependents counts the open tasks that wait on this one through
// depends_on.
func (r *Repo) CountOpenDependents(ctx context.Context, id string) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{
		"depends_on": id,
		"status":     bson.M{"$nin": []string{StatusClosed, StatusArchived}},
	})
}

// SetParentLeads copies who holds a job onto every part of it, so the
// subordination gate runs off the part alone — the same trick, and the same
// upkeep, as SetProjectAccess over a project's tasks.
func (r *Repo) SetParentLeads(ctx context.Context, parentID string, leads []string) error {
	update := bson.M{"$set": bson.M{"parent_leads": leads}}
	if len(leads) == 0 {
		update = bson.M{"$unset": bson.M{"parent_leads": ""}}
	}
	_, err := r.coll.UpdateMany(ctx, bson.M{"parent_id": parentID}, update)
	return err
}

// ParentIDs lists the ids of every task that has parts.
func (r *Repo) ParentIDs(ctx context.Context) ([]string, error) {
	var out []string
	if err := r.coll.Distinct(ctx, "parent_id", bson.M{"parent_id": bson.M{"$gt": ""}}).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// ProjectAccess is what a task copies from its project so the view gate and the
// list filter can run off the task alone.
type ProjectAccess struct {
	Visibility string
	Restricted bool
	People     []string // the circle, lower-cased (auth.ProjectZone.Circle)
	Leads      []string // who leads it, lower-cased (auth.ProjectZone.Leads)
}

// ProjectAccessUpdate is the update that stamps a project's access onto its
// tasks, shared with the importer, which writes past this repo.
func ProjectAccessUpdate(a ProjectAccess) bson.M {
	set, unset := bson.M{}, bson.M{}
	if a.Visibility != "" {
		set["project_visibility"] = a.Visibility
	} else {
		unset["project_visibility"] = ""
	}
	if a.Restricted {
		set["project_restricted"] = true
	} else {
		unset["project_restricted"] = ""
	}
	if len(a.People) > 0 {
		set["project_people"] = a.People
	} else {
		unset["project_people"] = ""
	}
	if len(a.Leads) > 0 {
		set["project_leads"] = a.Leads
	} else {
		unset["project_leads"] = ""
	}
	update := bson.M{}
	if len(set) > 0 {
		update["$set"] = set
	}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	return update
}

// SetProjectAccess copies a project's access onto every task in it.
func (r *Repo) SetProjectAccess(ctx context.Context, projectID string, a ProjectAccess) error {
	_, err := r.coll.UpdateMany(ctx, bson.M{"linked_project_id": projectID}, ProjectAccessUpdate(a))
	return err
}

// ClearProjectID unsets linked_project_id on every task currently in
// the project. Used by the project-delete path so the tasks survive
// the parent's removal without dangling references. keepClosed is for a closed
// project: its tasks were read by its circle alone, and losing the project must
// not publish them to their departments, so each closes on its own instead.
func (r *Repo) ClearProjectID(ctx context.Context, projectID string, keepClosed bool) error {
	set := bson.M{"updated_at": nowUTC()}
	if keepClosed {
		set["restricted"] = true
		set["visibility"] = ""
	}
	_, err := r.coll.UpdateMany(ctx,
		bson.M{"linked_project_id": projectID},
		bson.M{
			"$set": set,
			"$unset": bson.M{
				"linked_project_id": "", "project_visibility": "",
				"project_restricted": "", "project_people": "", "project_leads": "",
			},
		})
	return err
}

// ArchiveByRunID moves all non-done/non-archived tasks in the run to archived
// and appends a history entry attributing the change to userEmail. Uses an
// aggregation pipeline update so the history append captures each task's
// original status before the status field is overwritten.
func (r *Repo) ArchiveByRunID(ctx context.Context, runID, userEmail string) error {
	now := time.Now().UTC()
	pipeline := bson.A{
		bson.M{"$set": bson.M{
			"history": bson.M{"$concatArrays": bson.A{
				bson.M{"$ifNull": bson.A{"$history", bson.A{}}},
				bson.A{bson.M{
					"from":   "$status",
					"to":     StatusArchived,
					"by":     userEmail,
					"at":     now,
					"reason": "run_cancelled",
				}},
			}},
		}},
		bson.M{"$set": bson.M{
			"status":     StatusArchived,
			"updated_at": now,
		}},
	}
	_, err := r.coll.UpdateMany(ctx,
		bson.M{
			"linked_run_id": runID,
			"status":        bson.M{"$nin": bson.A{StatusClosed, StatusArchived}},
		},
		pipeline,
	)
	return err
}
