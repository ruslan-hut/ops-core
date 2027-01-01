package mongox

import (
	"context"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// emailPath is one place a person's address is stored on its own — no name
// beside it, so personNameSlots does not cover it. Array names the array it
// sits in ("" for the document itself), Field the address.
type emailPath struct {
	Array string
	Field string
}

// personEmailPaths lists every stored address that is not half of a
// {email, name} pair, by collection. Together with personNameSlots this is
// what a person is called by in the database: access is email-keyed
// throughout, so an address left behind here is a door that no longer opens
// for anyone. A new field holding someone's address belongs in one of the
// two tables.
//
// History is moved with the rest: the address is the person's identity, not
// a record of what was typed, and the one being left behind belongs to
// nobody.
var personEmailPaths = map[string][]emailPath{
	"tasks": {
		{Field: "owner_email"},
		{Field: "created_by"},
		{Array: "steps", Field: "done_by"},
		{Array: "deadline_requests", Field: "decided_by"},
	},
	"projects":                   {{Field: "created_by"}},
	"project_relations":          {{Field: "created_by"}},
	"project_decisions":          {{Field: "created_by"}, {Field: "reviewed_by"}, {Array: "readers", Field: "email"}},
	"recurring":                  {{Field: "owner_email"}, {Field: "created_by"}},
	"templates":                  {{Field: "created_by"}},
	"playbooks":                  {{Field: "created_by"}},
	"playbook_runs":              {{Field: "created_by"}},
	"documents":                  {{Field: "created_by"}, {Array: "history", Field: "by"}},
	"files":                      {{Field: "uploaded_by"}},
	"bp_candidates":              {{Field: "created_by"}},
	"bp_reviews":                 {{Field: "reviewed_by"}},
	"notifications":              {{Field: "recipient_email"}},
	"payment_request_access":     {{Field: "user_email"}},
	"payment_request_access_log": {{Field: "user_email"}, {Field: "actor"}},
	"responsibility_rows":        {{Field: "employee.email"}, {Array: "extra_employees", Field: "email"}},
	"tg_link_codes":              {{Field: "email"}},
	"users":                      {{Field: "manager_email"}},
}

// caseInsensitive matches an address however it was capitalised when it was
// stored — the same leniency auth.Repo.FindByEmail gives a login.
var caseInsensitive = options.UpdateMany().
	SetCollation(&options.Collation{Locale: "en", Strength: 2})

// MoveEmail rewrites every reference to oldEmail as newEmail: the people
// lists, the actor stamps, and the addresses standing on their own.
//
// A user's own row is not touched — the caller has already moved it, and it
// is what tells everything else who this is. Names are left to
// MigratePersonNames, which can resolve them again once the addresses match
// a user. Nothing to move (same address, or either side empty) is a no-op.
//
// Returns the number of documents changed.
func MoveEmail(ctx context.Context, db *mongo.Database, oldEmail, newEmail string) (int64, error) {
	from, to := strings.TrimSpace(oldEmail), strings.TrimSpace(newEmail)
	if from == "" || to == "" || strings.EqualFold(from, to) {
		return 0, nil
	}
	var total int64
	for coll, slots := range personNameSlots {
		for _, s := range slots {
			n, err := moveOne(ctx, db.Collection(coll), emailPath{Array: s.Array, Field: field(s.Doc, s.Email)}, from, to)
			total += n
			if err != nil {
				return total, err
			}
		}
	}
	for coll, paths := range personEmailPaths {
		for _, p := range paths {
			n, err := moveOne(ctx, db.Collection(coll), p, from, to)
			total += n
			if err != nil {
				return total, err
			}
		}
	}
	return total, nil
}

// field joins an embedded document with the address inside it.
func field(doc, email string) string {
	if doc == "" {
		return email
	}
	return doc + "." + email
}

// moveOne rewrites one path in one collection. An address inside an array is
// written through an array filter, so every element holding it moves and the
// others are left alone.
func moveOne(ctx context.Context, coll *mongo.Collection, p emailPath, from, to string) (int64, error) {
	if p.Array == "" {
		res, err := coll.UpdateMany(ctx, bson.M{p.Field: from}, bson.M{"$set": bson.M{p.Field: to}}, caseInsensitive)
		if err != nil {
			return 0, err
		}
		return res.ModifiedCount, nil
	}
	opts := options.UpdateMany().
		SetCollation(&options.Collation{Locale: "en", Strength: 2}).
		SetArrayFilters([]any{bson.M{"el." + p.Field: from}})
	res, err := coll.UpdateMany(ctx,
		bson.M{p.Array + "." + p.Field: from},
		bson.M{"$set": bson.M{p.Array + ".$[el]." + p.Field: to}},
		opts)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}
