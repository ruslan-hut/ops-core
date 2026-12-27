package documents

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

// RubricMigration is what MigrateRubrics did, or would do on a dry run.
type RubricMigration struct {
	// Created are the titles of the sections made from the old shelves;
	// Reused are those a top-level section of that name already stood for.
	Created []string
	Reused  []string
	// Documents counts the documents filed into a section (or just cleared of
	// an empty shelf).
	Documents int
}

// MigrateRubrics turns the free-text shelves (documents.rubric) into wiki
// sections: one top-level section per distinct name — case, spacing and the
// apostrophe's spelling aside, the way the catalog already folded them — owned
// by the admin named, so only admins edit them; every document is filed into
// its section and the old field is unset. A top-level section of the same name
// is reused. Idempotent: a second run finds no shelf left and changes nothing.
func MigrateRubrics(ctx context.Context, db *mongo.Database, owner string, dryRun bool) (RubricMigration, error) {
	var res RubricMigration
	owner = strings.ToLower(strings.TrimSpace(owner))
	if owner == "" {
		return res, errors.New("owner email required")
	}
	n, err := db.Collection("users").CountDocuments(ctx, bson.M{"email": owner, "system_role": auth.SysAdmin})
	if err != nil {
		return res, err
	}
	if n == 0 {
		return res, fmt.Errorf("%s is not a system admin", owner)
	}

	docsColl := db.Collection("documents")
	cur, err := docsColl.Find(ctx, bson.M{"rubric": bson.M{"$exists": true}},
		options.Find().SetProjection(bson.M{"rubric": 1, "rubric_id": 1}))
	if err != nil {
		return res, err
	}
	var docs []Document
	if err := cur.All(ctx, &docs); err != nil {
		return res, err
	}
	if len(docs) == 0 {
		return res, nil
	}

	// The name a group of spellings takes: the one most documents use, the
	// first in order on a tie.
	spellings := map[string]map[string]int{}
	for _, d := range docs {
		name := strings.Join(strings.Fields(d.Rubric), " ")
		if name == "" {
			continue
		}
		key := rubricKey(name)
		if spellings[key] == nil {
			spellings[key] = map[string]int{}
		}
		spellings[key][name]++
	}
	keys := make([]string, 0, len(spellings))
	titles := map[string]string{}
	for key, names := range spellings {
		best, count := "", 0
		for name, c := range names {
			if c > count || (c == count && name < best) {
				best, count = name, c
			}
		}
		titles[key] = shelfTitle(best)
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return titles[keys[i]] < titles[keys[j]] })

	rubrics := NewRubricRepo(db)
	tops, err := rubrics.Siblings(ctx, "")
	if err != nil {
		return res, err
	}
	existing := map[string]string{}
	for _, rb := range tops {
		existing[rubricKey(rb.Title)] = rb.ID
	}
	last, err := rubrics.MaxOrder(ctx, "")
	if err != nil {
		return res, err
	}
	order := math.Floor(last)
	now := time.Now().UTC()
	ids := map[string]string{}
	for _, key := range keys {
		if id, ok := existing[key]; ok {
			ids[key] = id
			res.Reused = append(res.Reused, titles[key])
			continue
		}
		order++
		rb := Rubric{
			ID: "WR" + uuid.NewString(), Title: titles[key], Order: order,
			CreatedBy: owner, CreatedAt: now, UpdatedAt: now, UpdatedBy: owner,
		}
		ids[key] = rb.ID
		res.Created = append(res.Created, rb.Title)
		if dryRun {
			continue
		}
		if err := rubrics.Insert(ctx, rb); err != nil {
			return res, err
		}
	}

	for _, d := range docs {
		upd := bson.M{"$unset": bson.M{"rubric": ""}}
		if name := strings.Join(strings.Fields(d.Rubric), " "); name != "" && d.RubricID == "" {
			upd["$set"] = bson.M{"rubric_id": ids[rubricKey(name)]}
		}
		res.Documents++
		if dryRun {
			continue
		}
		if _, err := docsColl.UpdateOne(ctx, bson.M{"_id": d.ID}, upd); err != nil {
			return res, err
		}
	}
	return res, nil
}

var latinAbbrev = regexp.MustCompile(`^[A-Z0-9&/+-]+$`)

// shelfTitle is a shelf name as the catalog showed it (doc-catalog.ts
// shelfCase + the capital first letter): a name typed in capitals reads in
// sentence case, Latin abbreviations (CRM, B2B) kept.
func shelfTitle(s string) string {
	t := strings.Join(strings.Fields(s), " ")
	if !strings.ContainsFunc(t, unicode.IsLower) {
		words := strings.Split(t, " ")
		for i, w := range words {
			if !latinAbbrev.MatchString(w) {
				words[i] = strings.ToLower(w)
			}
		}
		t = strings.Join(words, " ")
	}
	r, size := utf8.DecodeRuneInString(t)
	if size == 0 {
		return t
	}
	return string(unicode.ToUpper(r)) + t[size:]
}
