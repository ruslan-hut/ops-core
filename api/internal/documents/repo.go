package documents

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

var ErrNotFound = errors.New("documents: not found")

type Repo struct{ coll *mongo.Collection }

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection("documents")}
}

// metaProjection excludes the heavy fields from list responses.
var metaProjection = bson.M{"sections": 0, "history": 0}

// ListFilter narrows ListFiltered. The zero value lists every document open
// to everyone — never a closed one.
type ListFilter struct {
	ProjectID string // documents bound to this project
	Category  string
	Search    string // case-insensitive substring of the title
	// Sections are the restricted sections whose documents may be listed too
	// (the caller's); documents of any other section are left out.
	Sections []string

	// The caller's reach outside the sections (Handler.listFilter). All is a
	// system admin: every document outside a section. Units admit department
	// documents owned there. ReadClosed and ReadOpen are the closed and open
	// projects whose materials the caller reads; ClosedProjects are all the
	// closed ones, because a document of a closed project is read through
	// that project alone. Must agree with readView.canRead.
	All            bool
	Units          []string
	ReadClosed     []string
	ReadOpen       []string
	ClosedProjects []string
	// Email admits the caller's own documents outside projects and those
	// opened to them by name; Chief, the documents open to every chief.
	Email string
	Chief bool
	// Cards lists, besides what the caller reads, every document whose card
	// is open to all (cardOpen) — the handler strips the content of those
	// the caller does not read.
	Cards bool
}

// sectionless matches documents outside every restricted section.
var sectionless = bson.M{"$or": bson.A{bson.M{"section": bson.M{"$exists": false}}, bson.M{"section": ""}}}

// companyWide matches documents whose access is the whole company.
var companyWide = bson.M{"access": bson.M{"$in": bson.A{nil, "", AccessCompany}}}

// openToAll matches what Document.OpenToAll accepts.
var openToAll = bson.M{"$and": bson.A{sectionless, companyWide}}

// cardOpen matches what Document.CardOpen accepts.
var cardOpen = bson.M{"$and": bson.A{sectionless, bson.M{"access": bson.M{"$ne": AccessProject}}}}

func (f ListFilter) query() bson.M {
	reach := openToAll
	if f.All {
		reach = sectionless
	} else {
		arms := bson.A{companyWide}
		if len(f.Units) > 0 {
			arms = append(arms, bson.M{"access": AccessDepartment, "owner_unit_id": bson.M{"$in": f.Units}})
		}
		if f.Chief {
			arms = append(arms, bson.M{"access": AccessChiefs})
		}
		if f.Email != "" {
			arms = append(arms,
				bson.M{"access": AccessPeople, "readers": f.Email},
				bson.M{"created_by": f.Email, "access": bson.M{"$ne": AccessProject}})
		}
		if len(f.ReadClosed) > 0 {
			arms = append(arms, bson.M{"access": AccessProject, "project_ids": bson.M{"$in": f.ReadClosed}})
		}
		if len(f.ReadOpen) > 0 {
			ids := bson.M{"$in": f.ReadOpen}
			if len(f.ClosedProjects) > 0 {
				ids["$nin"] = f.ClosedProjects
			}
			arms = append(arms, bson.M{"access": AccessProject, "project_ids": ids})
		}
		if len(arms) > 1 {
			reach = bson.M{"$and": bson.A{sectionless, bson.M{"$or": arms}}}
		}
	}
	visible := bson.A{reach}
	if f.Cards && !f.All {
		visible = append(visible, cardOpen)
	}
	if len(f.Sections) > 0 {
		visible = append(visible, bson.M{"section": bson.M{"$in": f.Sections}})
	}
	q := bson.M{"$or": visible}
	if f.ProjectID != "" {
		q["project_ids"] = f.ProjectID
	}
	if f.Category != "" {
		q["category"] = f.Category
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		q["title"] = bson.M{"$regex": regexp.QuoteMeta(s), "$options": "i"}
	}
	return q
}

// ListMeta returns the metadata of every document open to everyone,
// title-sorted. It feeds the company-wide indexes (knowledge graph, MCP, link
// inventory), so a closed document never reaches them.
func (r *Repo) ListMeta(ctx context.Context) ([]Meta, error) {
	return r.ListFiltered(ctx, ListFilter{})
}

// ListCards returns the card of every document — closed ones included, with
// their content stripped (Meta.Card) — title-sorted. It feeds the knowledge
// graph: the import matches documents among all of them, and the graph
// indexes hold every card. Whoever reads a closed document's content gets it
// only through the content gate.
func (r *Repo) ListCards(ctx context.Context) ([]Meta, error) {
	opts := options.Find().
		SetProjection(metaProjection).
		SetSort(bson.D{{Key: "title", Value: 1}, {Key: "_id", Value: 1}})
	cur, err := r.coll.Find(ctx, bson.M{}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Meta, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	for i, m := range out {
		if !m.OpenToAll() {
			out[i] = m.Card()
		}
	}
	return out, nil
}

// ListOpenCards is ListCards without the documents whose card is hidden
// (a restricted section's, a project's) — the cards everyone sees.
func (r *Repo) ListOpenCards(ctx context.Context) ([]Meta, error) {
	all, err := r.ListCards(ctx)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, m := range all {
		if m.CardOpen() {
			out = append(out, m)
		}
	}
	return out, nil
}

// ListFiltered returns the matching documents' metadata, title-sorted.
func (r *Repo) ListFiltered(ctx context.Context, f ListFilter) ([]Meta, error) {
	opts := options.Find().
		SetProjection(metaProjection).
		SetSort(bson.D{{Key: "title", Value: 1}, {Key: "_id", Value: 1}})
	cur, err := r.coll.Find(ctx, f.query(), opts)
	if err != nil {
		return nil, err
	}
	out := make([]Meta, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// outlineProjection is the metadata plus the two section fields an outline is
// built from — a report's tables, lists and listings stay in the database.
var outlineProjection = bson.M{
	"title": 1, "icon": 1, "summary": 1, "kind": 1, "lang": 1, "status": 1,
	"source": 1, "graph": 1, "project_ids": 1, "category": 1, "section": 1,
	"owner_unit_id": 1, "access": 1, "readers": 1, "rubric_id": 1, "rubric": 1,
	"created_by": 1, "created_at": 1, "updated_at": 1, "updated_by": 1,
	"sections.type": 1, "sections.text": 1,
}

// ListForOutline returns the matching documents with what BuildReviewOutline
// reads of their sections (type and text only), most recently updated first —
// for the review list, which counts findings in each report.
func (r *Repo) ListForOutline(ctx context.Context, f ListFilter) ([]Document, error) {
	opts := options.Find().
		SetProjection(outlineProjection).
		SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "_id", Value: 1}})
	cur, err := r.coll.Find(ctx, f.query(), opts)
	if err != nil {
		return nil, err
	}
	out := make([]Document, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListLinks returns every document that carries link sections, projected
// down to what the inventory needs (id, title, source url, the link
// sections' url/label). Documents without link sections are filtered out
// server-side so the wizard's scan stays cheap.
func (r *Repo) ListLinks(ctx context.Context) ([]DocLinks, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: openToAll}},
		{{Key: "$project", Value: bson.M{
			"title":      1,
			"source_url": "$source.url",
			"links": bson.M{"$filter": bson.M{
				"input": bson.M{"$ifNull": bson.A{"$sections", bson.A{}}},
				"as":    "s",
				"cond":  bson.M{"$eq": bson.A{"$$s.type", SecLink}},
			}},
		}}},
		{{Key: "$match", Value: bson.M{"links.0": bson.M{"$exists": true}}}},
	}
	cur, err := r.coll.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	out := make([]DocLinks, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// contentProjection keeps the text the content index reads.
var contentProjection = bson.M{
	"title": 1, "sections.type": 1, "sections.text": 1, "sections.items": 1,
	"sections.title": 1, "sections.body": 1, "sections.rows": 1, "sections.label": 1,
}

// ListContent returns every document with content, projected down to the
// text the content index reads. Closed documents included: the search filters
// each hit through the caller's read rule.
func (r *Repo) ListContent(ctx context.Context) ([]Document, error) {
	cur, err := r.coll.Find(ctx, bson.M{"sections.0": bson.M{"$exists": true}},
		options.Find().SetProjection(contentProjection))
	if err != nil {
		return nil, err
	}
	out := make([]Document, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Gates returns the access of the given documents as stored now, by id. A
// document that no longer exists is absent.
func (r *Repo) Gates(ctx context.Context, ids []string) (map[string]gate, error) {
	cur, err := r.coll.Find(ctx, bson.M{"_id": bson.M{"$in": ids}}, options.Find().SetProjection(bson.M{
		"section": 1, "access": 1, "owner_unit_id": 1, "project_ids": 1, "readers": 1, "created_by": 1,
	}))
	if err != nil {
		return nil, err
	}
	var docs []Document
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	out := make(map[string]gate, len(docs))
	for _, d := range docs {
		out[d.ID] = d.gate()
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, id string) (Document, error) {
	var d Document
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return d, ErrNotFound
	}
	return d, err
}

// GetByNormKey finds the document registered for a canonical source key.
// Uniqueness of norm_key is app-enforced (create handler under a per-key
// mutex) — the index is non-unique because manual docs have no source.
func (r *Repo) GetByNormKey(ctx context.Context, key string) (Document, error) {
	var d Document
	err := r.coll.FindOne(ctx, bson.M{"source.norm_key": key}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return d, ErrNotFound
	}
	return d, err
}

func (r *Repo) Insert(ctx context.Context, d Document) error {
	_, err := r.coll.InsertOne(ctx, d)
	return err
}

func (r *Repo) Update(ctx context.Context, id string, set bson.M) error {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// AppendHistory pushes an audit entry, keeping the tail bounded.
func (r *Repo) AppendHistory(ctx context.Context, id string, h History) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{
		"$push": bson.M{"history": bson.M{"$each": []History{h}, "$slice": -MaxHistoryItems}},
	})
	return err
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// Exists is the narrow lookup the files package's parent resolver needs to
// gate scope=document reads/uploads.
func (r *Repo) Exists(ctx context.Context, id string) bool {
	n, err := r.coll.CountDocuments(ctx, bson.M{"_id": id}, options.Count().SetLimit(1))
	return err == nil && n > 0
}

// AddProject binds a document to a project; binding twice is a no-op.
func (r *Repo) AddProject(ctx context.Context, id, projectID string, at time.Time, by string) error {
	return r.touch(ctx, id, bson.M{"$addToSet": bson.M{"project_ids": projectID}}, at, by)
}

// RemoveProject unbinds a document from a project.
func (r *Repo) RemoveProject(ctx context.Context, id, projectID string, at time.Time, by string) error {
	return r.touch(ctx, id, bson.M{"$pull": bson.M{"project_ids": projectID}}, at, by)
}

func (r *Repo) touch(ctx context.Context, id string, upd bson.M, at time.Time, by string) error {
	upd["$set"] = bson.M{"updated_at": at, "updated_by": by}
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, upd)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// PullProject drops a deleted project from every document bound to it. The
// documents themselves stay, like tasks do.
func (r *Repo) PullProject(ctx context.Context, projectID string) error {
	_, err := r.coll.UpdateMany(ctx, bson.M{"project_ids": projectID},
		bson.M{"$pull": bson.M{"project_ids": projectID}})
	return err
}
