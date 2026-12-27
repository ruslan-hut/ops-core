package tasks

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// summaryDropped are the fields a list row leaves behind: the logs and long
// texts that only the task card reads. Everything else a board, a table or a
// client-side filter or permission check looks at stays on the row.
var summaryDropped = []string{
	"description", "how_to", "resources", "report_to",
	"comments", "history", "checkins", "time_entries", "escalations", "kudos",
	"field_changes", "people_changes", "snooze_log",
}

// Summary is a task as a list shows it (GET /tasks?view=summary): the task
// without summaryDropped, plus what the lists used to work out from them.
// Read only — never written back, since its dropped fields would erase the
// stored ones.
type Summary struct {
	Task `bson:",inline"`
	// CommentCount is how many comments the task has.
	CommentCount int `bson:"comment_count" json:"commentCount"`
	// OpenEscalations is how many of its escalations are still open.
	OpenEscalations int `bson:"open_escalations" json:"openEscalations"`
	// LastCheckinAt is the newest check-in; nil when there is none.
	LastCheckinAt *time.Time `bson:"last_checkin_at,omitempty" json:"lastCheckinAt,omitempty"`
	// StatusSince is the last move into the status the task is in now; nil
	// when no such move is recorded (an imported row).
	StatusSince *time.Time `bson:"status_since,omitempty" json:"statusSince,omitempty"`

	// The dropped logs Task writes even when empty: shadowed, always nil, so
	// a row leaves them out instead of answering null.
	Checkins    []Checkin     `bson:"-" json:"checkins,omitempty"`
	Escalations []Escalation  `bson:"-" json:"escalations,omitempty"`
	Comments    []Comment     `bson:"-" json:"comments,omitempty"`
	History     []HistoryItem `bson:"-" json:"history,omitempty"`
}

// summaryStages work out Summary's own fields and drop the rest.
func summaryStages() mongo.Pipeline {
	arr := func(f string) bson.M { return bson.M{"$ifNull": bson.A{"$" + f, bson.A{}}} }
	drop := bson.M{}
	for _, f := range summaryDropped {
		drop[f] = 0
	}
	return mongo.Pipeline{
		{{Key: "$addFields", Value: bson.M{
			"comment_count": bson.M{"$size": arr("comments")},
			"open_escalations": bson.M{"$size": bson.M{"$filter": bson.M{
				"input": arr("escalations"),
				"cond":  bson.M{"$eq": bson.A{bson.M{"$ifNull": bson.A{"$$this.resolved_at", nil}}, nil}},
			}}},
			"last_checkin_at": bson.M{"$max": "$checkins.at"},
			"status_since": bson.M{"$max": bson.M{"$map": bson.M{
				"input": bson.M{"$filter": bson.M{
					"input": arr("history"),
					"cond": bson.M{"$and": bson.A{
						bson.M{"$eq": bson.A{"$$this.to", "$status"}},
						bson.M{"$ne": bson.A{"$$this.from", "$status"}},
					}},
				}},
				"in": "$$this.at",
			}}},
		}}},
		{{Key: "$project", Value: drop}},
	}
}

// ListSummaries is List as rows: the same filter, order and page.
func (r *Repo) ListSummaries(ctx context.Context, q Query) ([]Summary, error) {
	var p mongo.Pipeline
	switch {
	case q.SortByDeadline:
		p = q.deadlineSortPipeline()
	case q.SortByClosed:
		p = q.closedSortPipeline()
	default:
		p = mongo.Pipeline{
			{{Key: "$match", Value: q.buildFilter()}},
			{{Key: "$sort", Value: bson.D{{Key: "created_at", Value: -1}}}},
		}
		if q.Offset > 0 {
			p = append(p, bson.D{{Key: "$skip", Value: q.Offset}})
		}
		if q.Limit > 0 {
			p = append(p, bson.D{{Key: "$limit", Value: q.Limit}})
		}
	}
	cur, err := r.coll.Aggregate(ctx, append(p, summaryStages()...))
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}
