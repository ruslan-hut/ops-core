package tasks

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// The two halves of a paged task list (ListPage.State).
const (
	PageActive = "active"
	PageClosed = "closed"
)

const (
	defaultPageLimit = 25
	maxPageLimit     = 100
)

// ListPage is one page of a task list split into active and closed work — the
// project card's and the person profile's lists. Active work comes nearest
// deadline first (undated last), closed and archived work most recently
// closed first.
type ListPage struct {
	State  string
	Offset int64
	Limit  int64
}

// TaskPage is the answer to a ListPage: the page and how many match in all.
type TaskPage[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

// ErrBadPage is a malformed state, offset or limit.
var ErrBadPage = errors.New("state must be active or closed, offset a non-negative and limit a positive integer")

// ParseListPage reads ?state=active|closed (default active), ?offset and
// ?limit (default 25, capped at 100).
func ParseListPage(r *http.Request) (ListPage, error) {
	v := r.URL.Query()
	p := ListPage{State: PageActive, Limit: defaultPageLimit}
	switch s := v.Get("state"); s {
	case "", PageActive:
	case PageClosed:
		p.State = PageClosed
	default:
		return p, ErrBadPage
	}
	if s := v.Get("offset"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return p, ErrBadPage
		}
		p.Offset = n
	}
	if s := v.Get("limit"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 1 {
			return p, ErrBadPage
		}
		p.Limit = min(n, maxPageLimit)
	}
	return p, nil
}

// Apply narrows q to the page's half of the list, its order and its window.
func (p ListPage) Apply(q Query) Query {
	if p.State == PageClosed {
		q.Statuses = []string{StatusClosed, StatusArchived}
		q.SortByClosed = true
	} else {
		q.Open = true
		q.SortByDeadline = true
	}
	q.Offset, q.Limit = p.Offset, p.Limit
	return q
}

// Page answers a ListPage over q: the page and the total of its half.
func (r *Repo) Page(ctx context.Context, q Query, p ListPage) (TaskPage[Task], error) {
	q = p.Apply(q)
	total, err := r.Count(ctx, q)
	if err != nil {
		return TaskPage[Task]{}, err
	}
	items, err := r.List(ctx, q)
	if err != nil {
		return TaskPage[Task]{}, err
	}
	return TaskPage[Task]{Items: items, Total: total}, nil
}

// Tally is the head count of a set of tasks: how many, closed, archived,
// blocked, overdue for the doer, and the nearest deadline still the doer's.
type Tally struct {
	Total           int
	Closed          int
	Archived        int
	Blocked         int
	Overdue         int
	NearestDeadline *time.Time
}

// ProjectTallies is Tally for every project at once, keyed by project id, in
// one aggregation. A project none of whose tasks match has no entry.
func (r *Repo) ProjectTallies(ctx context.Context, q Query, now time.Time) (map[string]Tally, error) {
	count := func(match bson.M) bson.A {
		return bson.A{
			bson.M{"$match": match},
			bson.M{"$group": bson.M{"_id": "$linked_project_id", "n": bson.M{"$sum": 1}}},
		}
	}
	cur, err := r.coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: q.buildFilter()}},
		{{Key: "$project", Value: bson.M{"status": 1, "deadline": 1, "linked_project_id": 1}}},
		{{Key: "$facet", Value: bson.M{
			"total":    count(bson.M{}),
			"closed":   count(bson.M{"status": StatusClosed}),
			"archived": count(bson.M{"status": StatusArchived}),
			"blocked":  count(bson.M{"status": StatusBlocked}),
			"overdue":  count(DoerOverdueFilter(now)),
			"nearest": bson.A{
				bson.M{"$match": nearestDeadlineFilter()},
				bson.M{"$group": bson.M{"_id": "$linked_project_id", "at": bson.M{"$min": "$deadline"}}},
			},
		}}},
	})
	if err != nil {
		return nil, err
	}
	type n struct {
		ID string `bson:"_id"`
		N  int    `bson:"n"`
	}
	var rows []struct {
		Total    []n `bson:"total"`
		Closed   []n `bson:"closed"`
		Archived []n `bson:"archived"`
		Blocked  []n `bson:"blocked"`
		Overdue  []n `bson:"overdue"`
		Nearest  []struct {
			ID string    `bson:"_id"`
			At time.Time `bson:"at"`
		} `bson:"nearest"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := map[string]Tally{}
	if len(rows) == 0 {
		return out, nil
	}
	put := func(ns []n, set func(*Tally, int)) {
		for _, x := range ns {
			t := out[x.ID]
			set(&t, x.N)
			out[x.ID] = t
		}
	}
	f := rows[0]
	put(f.Total, func(t *Tally, v int) { t.Total = v })
	put(f.Closed, func(t *Tally, v int) { t.Closed = v })
	put(f.Archived, func(t *Tally, v int) { t.Archived = v })
	put(f.Blocked, func(t *Tally, v int) { t.Blocked = v })
	put(f.Overdue, func(t *Tally, v int) { t.Overdue = v })
	for _, x := range f.Nearest {
		t := out[x.ID]
		at := x.At
		t.NearestDeadline = &at
		out[x.ID] = t
	}
	return out, nil
}

// nearestDeadlineFilter keeps the tasks whose deadline is still the doer's.
func nearestDeadlineFilter() bson.M {
	return bson.M{
		"deadline": bson.M{"$ne": nil},
		"status":   bson.M{"$nin": bson.A{StatusClosed, StatusArchived, StatusAwaitingReview}},
	}
}

// Tally counts the tasks q matches (Limit, Offset and sort are ignored) in one
// aggregation, without reading the tasks themselves. The rules are
// Task.OverdueForDoer and Task.DeadlineOnDoer.
func (r *Repo) Tally(ctx context.Context, q Query, now time.Time) (Tally, error) {
	count := func(match bson.M) bson.A {
		return bson.A{bson.M{"$match": match}, bson.M{"$count": "n"}}
	}
	p := mongo.Pipeline{
		{{Key: "$match", Value: q.buildFilter()}},
		{{Key: "$project", Value: bson.M{"status": 1, "deadline": 1}}},
		{{Key: "$facet", Value: bson.M{
			"total":    bson.A{bson.M{"$count": "n"}},
			"closed":   count(bson.M{"status": StatusClosed}),
			"archived": count(bson.M{"status": StatusArchived}),
			"blocked":  count(bson.M{"status": StatusBlocked}),
			"overdue":  count(DoerOverdueFilter(now)),
			"nearest": bson.A{
				bson.M{"$match": nearestDeadlineFilter()},
				bson.M{"$group": bson.M{"_id": nil, "at": bson.M{"$min": "$deadline"}}},
			},
		}}},
	}
	cur, err := r.coll.Aggregate(ctx, p)
	if err != nil {
		return Tally{}, err
	}
	type n struct {
		N int `bson:"n"`
	}
	var rows []struct {
		Total    []n `bson:"total"`
		Closed   []n `bson:"closed"`
		Archived []n `bson:"archived"`
		Blocked  []n `bson:"blocked"`
		Overdue  []n `bson:"overdue"`
		Nearest  []struct {
			At time.Time `bson:"at"`
		} `bson:"nearest"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return Tally{}, err
	}
	var t Tally
	if len(rows) == 0 {
		return t, nil
	}
	first := func(ns []n) int {
		if len(ns) == 0 {
			return 0
		}
		return ns[0].N
	}
	row := rows[0]
	t.Total, t.Closed, t.Archived = first(row.Total), first(row.Closed), first(row.Archived)
	t.Blocked, t.Overdue = first(row.Blocked), first(row.Overdue)
	if len(row.Nearest) > 0 {
		at := row.Nearest[0].At
		t.NearestDeadline = &at
	}
	return t, nil
}
