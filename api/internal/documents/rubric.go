package documents

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Rubric is a wiki section (wiki_rubrics): a shelf of the portal's catalog
// with its owner. A top-level one has no parent; a subsection sits under a
// top-level one, so the tree is two levels deep. Not to be confused with the
// restricted sections of OpsCore (package sections) — a rubric closes nothing,
// it only files documents.
type Rubric struct {
	ID       string `bson:"_id"                 json:"id"`
	Title    string `bson:"title"               json:"title"`
	ParentID string `bson:"parent_id,omitempty" json:"parentId,omitempty"`
	// Order sorts siblings, ascending. A number between two neighbours moves a
	// rubric between them without renumbering anyone else's.
	Order float64 `bson:"order"                json:"order"`
	// Access, OwnerUnitID and Readers are the default a new document filed
	// here starts with (Access*, never a project); the section closes nothing
	// itself, and a change touches no document already in it.
	Access      string    `bson:"access,omitempty"        json:"access,omitempty"`
	OwnerUnitID string    `bson:"owner_unit_id,omitempty" json:"ownerUnitId,omitempty"`
	Readers     []string  `bson:"readers,omitempty"       json:"readers,omitempty"`
	CreatedBy   string    `bson:"created_by"           json:"createdBy"`
	CreatedAt   time.Time `bson:"created_at"           json:"createdAt"`
	UpdatedAt   time.Time `bson:"updated_at"           json:"updatedAt"`
	UpdatedBy   string    `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// Realtime events of the rubric tree. Every reader of the wiki sees every
// rubric, so they go to everyone.
const (
	EventRubricCreated = "wiki_rubric.created"
	EventRubricUpdated = "wiki_rubric.updated"
	EventRubricDeleted = "wiki_rubric.deleted"
)

// ErrRubricNotFound marks a rubric id that does not exist.
var ErrRubricNotFound = errors.New("documents: rubric not found")

// RubricRepo stores the rubric tree.
type RubricRepo struct {
	coll *mongo.Collection
	docs *mongo.Collection
}

// NewRubricRepo binds the rubric tree to its collection; the documents
// collection answers whether a rubric is empty.
func NewRubricRepo(db *mongo.Database) *RubricRepo {
	return &RubricRepo{coll: db.Collection("wiki_rubrics"), docs: db.Collection("documents")}
}

// List returns every rubric, sorted by order, then title; the client builds
// the tree.
func (r *RubricRepo) List(ctx context.Context) ([]Rubric, error) {
	cur, err := r.coll.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "order", Value: 1}, {Key: "title", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Rubric, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns one rubric.
func (r *RubricRepo) Get(ctx context.Context, id string) (Rubric, error) {
	var rb Rubric
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&rb)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return rb, ErrRubricNotFound
	}
	return rb, err
}

// Insert stores a new rubric.
func (r *RubricRepo) Insert(ctx context.Context, rb Rubric) error {
	_, err := r.coll.InsertOne(ctx, rb)
	return err
}

// Update sets fields of one rubric.
func (r *RubricRepo) Update(ctx context.Context, id string, set bson.M) error {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrRubricNotFound
	}
	return nil
}

// Delete removes one rubric.
func (r *RubricRepo) Delete(ctx context.Context, id string) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrRubricNotFound
	}
	return nil
}

// Contents counts what a rubric holds: its subsections and its documents —
// every document, closed ones included, so nothing is left filed under a
// rubric that is gone.
func (r *RubricRepo) Contents(ctx context.Context, id string) (children, docs int64, err error) {
	if children, err = r.coll.CountDocuments(ctx, bson.M{"parent_id": id}); err != nil {
		return 0, 0, err
	}
	docs, err = r.docs.CountDocuments(ctx, bson.M{"rubric_id": id})
	return children, docs, err
}

// MaxOrder is the largest order among the siblings under parent ("" for the
// top level), 0 when there are none.
func (r *RubricRepo) MaxOrder(ctx context.Context, parent string) (float64, error) {
	var last Rubric
	err := r.coll.FindOne(ctx, siblingsOf(parent), options.FindOne().SetSort(bson.D{{Key: "order", Value: -1}})).Decode(&last)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, nil
	}
	return last.Order, err
}

// Siblings returns the rubrics under parent ("" for the top level).
func (r *RubricRepo) Siblings(ctx context.Context, parent string) ([]Rubric, error) {
	cur, err := r.coll.Find(ctx, siblingsOf(parent))
	if err != nil {
		return nil, err
	}
	var out []Rubric
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func siblingsOf(parent string) bson.M {
	if parent == "" {
		return bson.M{"$or": bson.A{bson.M{"parent_id": bson.M{"$exists": false}}, bson.M{"parent_id": ""}}}
	}
	return bson.M{"parent_id": parent}
}

// rubricKey is how two rubric titles are told to be the same: case, spacing
// and the apostrophe's spelling aside.
func rubricKey(title string) string {
	s := strings.ToLower(strings.Join(strings.Fields(title), " "))
	return strings.NewReplacer("’", "", "ʼ", "", "'", "", "`", "", "ё", "е").Replace(s)
}

// wikiActor is who writes the wiki tree: a system admin, or a holder of the
// wiki_editor grant. Editor comes from the user record, not the token, so a
// grant taken away stops working on the next request.
type wikiActor struct {
	Email  string
	Admin  bool
	Editor bool
}

func (a wikiActor) owns(createdBy string) bool {
	return a.Email != "" && strings.EqualFold(createdBy, a.Email)
}

// canCreateRubric: an admin anywhere; an editor a top-level section, and a
// subsection only under a section of their own.
func (a wikiActor) canCreateRubric(parent *Rubric) bool {
	if a.Admin {
		return true
	}
	return a.Editor && (parent == nil || a.owns(parent.CreatedBy))
}

// canEditRubric covers rename, sorting, moving and deleting: an admin any
// rubric, an editor only one they created. The same bar files a document into
// a rubric — an editor files only into their own.
func (a wikiActor) canEditRubric(rb Rubric) bool {
	return a.Admin || (a.Editor && a.owns(rb.CreatedBy))
}

// WikiUsers is the view of the users repo the wiki needs: the editor grant on
// the record and the admin's switch of it, and the people documents are
// opened to.
type WikiUsers interface {
	FindByID(ctx context.Context, id string) (auth.User, error)
	// FindByEmail checks the people a document is opened to.
	FindByEmail(ctx context.Context, email string) (auth.User, error)
	Update(ctx context.Context, id string, fields bson.M) error
}

// WithWiki supplies the rubric tree and the users behind the editor grant.
// Without it no rubric can be written and no document filed into one.
func (h *Handler) WithWiki(rubrics *RubricRepo, users WikiUsers) *Handler {
	h.rubrics = rubrics
	h.users = users
	return h
}

// actor reads who the caller is to the wiki tree.
func (h *Handler) actor(ctx context.Context, c *httpx.Claims) (wikiActor, error) {
	a := wikiActor{Email: c.Email, Admin: auth.IsSystemAdmin(c)}
	if a.Admin || h.users == nil {
		return a, nil
	}
	u, err := h.users.FindByID(ctx, c.UserID)
	if errors.Is(err, auth.ErrNotFound) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	a.Editor = u.WikiEditor
	return a, nil
}
