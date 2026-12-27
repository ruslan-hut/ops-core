package mongox

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

// nameSlot is one place a person's display name is copied next to their
// email: `{email, name}` in an array of people, an actor stamp on a comment,
// a top-level user_email / user_name pair.
type nameSlot struct {
	// Array holds the pairs, one per element; "" means the document itself.
	Array string
	// Doc is an embedded document holding the pair (a task's reviewer, a
	// playbook step's default_responsible); "" means the element itself.
	Doc   string
	Email string
	Name  string
}

// personNameSlots lists every denormalised name in the database, by
// collection. A new copy of a person's name belongs here, or it will keep
// showing the old form after a rename.
var personNameSlots = map[string][]nameSlot{
	"tasks": {
		{Array: "responsible", Email: "email", Name: "name"},
		{Array: "participants", Email: "email", Name: "name"},
		{Array: "watchers", Email: "email", Name: "name"},
		{Doc: "reviewer", Email: "email", Name: "name"},
		{Array: "checkins", Email: "author", Name: "name"},
		{Array: "time_entries", Email: "author", Name: "name"},
		{Array: "time_timers", Email: "author", Name: "name"},
		{Array: "escalations", Email: "initiator", Name: "initiator_name"},
		{Array: "deadline_requests", Email: "requested_by", Name: "requester_name"},
		{Array: "comments", Email: "author", Name: "name"},
		{Array: "kudos", Email: "author", Name: "name"},
		{Array: "history", Email: "by", Name: "by_name"},
	},
	"projects": {
		{Array: "responsible", Email: "email", Name: "name"},
		{Array: "participants", Email: "email", Name: "name"},
	},
	"recurring":         {{Array: "responsible", Email: "email", Name: "name"}},
	"playbooks":         {{Array: "steps", Doc: "default_responsible", Email: "email", Name: "name"}},
	"vacation_requests": {{Email: "user_email", Name: "user_name"}, {Email: "approver_email", Name: "approver_name"}},
	"sick_records":      {{Email: "user_email", Name: "user_name"}},
	"bonus_records":     {{Email: "user_email", Name: "user_name"}},
	"notifications":     {{Email: "actor_email", Name: "actor_name"}},
}

// MigratePersonNames brings every stored name to the current display form.
//
// Two steps. First, 1C-linked users whose name predates the separate name
// parts get them recovered from the stored "Прізвище Ім'я По батькові"
// (auth.SplitLegacyName — three words only) and their name recomposed as
// "Ім'я Прізвище". Then every copy listed in personNameSlots is rewritten to
// the user's current name, matched by the email beside it — a rename, or the
// switch of order, otherwise stays frozen in every task, comment and history
// entry written before it.
//
// Idempotent: only differing copies are written, so a second run is reads
// only. A copy whose email resolves to nobody ("system", a departed address)
// is left as it is. Safe to run on every boot.
//
// Returns the number of documents modified across all collections.
func MigratePersonNames(ctx context.Context, db *mongo.Database) (int64, error) {
	total, err := backfillNameParts(ctx, db)
	if err != nil {
		return total, err
	}
	names, err := userNamesByEmail(ctx, db)
	if err != nil || len(names) == 0 {
		return total, err
	}
	for coll, slots := range personNameSlots {
		n, err := rewriteNames(ctx, db.Collection(coll), slots, names)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func backfillNameParts(ctx context.Context, db *mongo.Database) (int64, error) {
	users := db.Collection("users")
	cur, err := users.Find(ctx, bson.M{
		"onec_ref":   bson.M{"$gt": ""},
		"first_name": bson.M{"$in": bson.A{nil, ""}},
	}, options.Find().SetProjection(bson.M{"name": 1}))
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)
	var total int64
	for cur.Next(ctx) {
		var u struct {
			ID   string `bson:"_id"`
			Name string `bson:"name"`
		}
		if err := cur.Decode(&u); err != nil {
			return total, err
		}
		last, first, middle, ok := auth.SplitLegacyName(u.Name)
		if !ok {
			continue
		}
		res, err := users.UpdateOne(ctx, bson.M{"_id": u.ID}, bson.M{"$set": bson.M{
			"last_name":   last,
			"first_name":  first,
			"middle_name": middle,
			"name":        auth.DisplayName(first, last),
		}})
		if err != nil {
			return total, err
		}
		total += res.ModifiedCount
	}
	return total, cur.Err()
}

func rewriteNames(ctx context.Context, coll *mongo.Collection, slots []nameSlot, names map[string]string) (int64, error) {
	proj := bson.M{}
	for _, s := range slots {
		switch {
		case s.Array != "":
			proj[s.Array] = 1
		case s.Doc != "":
			proj[s.Doc] = 1
		default:
			proj[s.Email] = 1
			proj[s.Name] = 1
		}
	}
	cur, err := coll.Find(ctx, bson.M{}, options.Find().SetProjection(proj))
	if err != nil {
		return 0, err
	}
	defer cur.Close(ctx)
	var total int64
	for cur.Next(ctx) {
		set, guard := nameSets(cur.Current, slots, names)
		if len(set) == 0 {
			continue
		}
		// The guard pins each written position to the email read there: with
		// the server live (the post-sync run), an element removed in between
		// would otherwise shift the index onto someone else. A doc that moved
		// is skipped and picked up by the next run.
		guard["_id"] = cur.Current.Lookup("_id")
		res, err := coll.UpdateOne(ctx, guard, bson.M{"$set": set})
		if err != nil {
			return total, err
		}
		total += res.ModifiedCount
	}
	return total, cur.Err()
}

// nameSets is the $set that brings one document's name copies up to date —
// empty when they already are — and the filter pinning each written position
// to the email it was read with. Pure, so the walk over arrays and embedded
// documents is testable without a database.
func nameSets(doc bson.Raw, slots []nameSlot, names map[string]string) (set, guard bson.M) {
	set, guard = bson.M{}, bson.M{}
	for _, s := range slots {
		if s.Array == "" {
			stampName(doc, "", s, names, set, guard)
			continue
		}
		arr, ok := doc.Lookup(s.Array).ArrayOK()
		if !ok {
			continue
		}
		vals, err := arr.Values()
		if err != nil {
			continue
		}
		for i, v := range vals {
			if el, ok := v.DocumentOK(); ok {
				stampName(el, s.Array+"."+strconv.Itoa(i)+".", s, names, set, guard)
			}
		}
	}
	return set, guard
}

func stampName(doc bson.Raw, prefix string, s nameSlot, names map[string]string, set, guard bson.M) {
	if s.Doc != "" {
		inner, ok := doc.Lookup(s.Doc).DocumentOK()
		if !ok {
			return
		}
		doc, prefix = inner, prefix+s.Doc+"."
	}
	email, _ := doc.Lookup(s.Email).StringValueOK()
	want := names[strings.ToLower(strings.TrimSpace(email))]
	if want == "" {
		return
	}
	if have, _ := doc.Lookup(s.Name).StringValueOK(); have != want {
		set[prefix+s.Name] = want
		guard[prefix+s.Email] = email
	}
}

// PersonNameRewriter runs MigratePersonNames on demand — after a 1C push
// renamed someone — without ever running two at once.
//
// A full 1C re-push arrives as several batches, each a trigger. A trigger
// that lands mid-run marks the run dirty and one more pass follows it, so the
// names of the last batch are never left behind by a pass that read the users
// before it landed; any number of triggers during a run collapse into that one
// extra pass.
type PersonNameRewriter struct {
	run func(context.Context) (int64, error)

	mu      sync.Mutex
	running bool
	again   bool
}

func NewPersonNameRewriter(db *mongo.Database) *PersonNameRewriter {
	return &PersonNameRewriter{run: func(ctx context.Context) (int64, error) { return MigratePersonNames(ctx, db) }}
}

// Trigger rewrites now, or after the run in progress. Blocks for the length
// of the runs it performs; callers that must not wait call it in a goroutine.
func (r *PersonNameRewriter) Trigger(ctx context.Context) {
	r.mu.Lock()
	if r.running {
		r.again = true
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()
	for {
		if n, err := r.run(ctx); err != nil {
			slog.Error("person names rewrite", "err", err)
		} else if n > 0 {
			slog.Info("person names rewrite applied", "docs_updated", n)
		}
		r.mu.Lock()
		if !r.again {
			r.running = false
			r.mu.Unlock()
			return
		}
		r.again = false
		r.mu.Unlock()
	}
}

func userNamesByEmail(ctx context.Context, db *mongo.Database) (map[string]string, error) {
	cur, err := db.Collection("users").Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := map[string]string{}
	for cur.Next(ctx) {
		var u struct {
			Email string `bson:"email"`
			Name  string `bson:"name"`
		}
		if err := cur.Decode(&u); err != nil {
			return nil, err
		}
		if e, n := strings.ToLower(strings.TrimSpace(u.Email)), strings.TrimSpace(u.Name); e != "" && n != "" {
			out[e] = n
		}
	}
	return out, cur.Err()
}
