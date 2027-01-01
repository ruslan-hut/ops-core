package projects

import (
	"context"
	"errors"
	"sync"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("project not found")

type Repo struct {
	coll      *mongo.Collection
	relations *mongo.Collection
	decisions *mongo.Collection
	// planMu serialises the writes that check other rows first: a relation or a
	// decision against cycles and the projects it names, a milestone's tasks
	// against the ones its editor can't see, and the delete of a project those
	// point at. On the repo and not the handler, since MCP has a handler of its
	// own.
	planMu sync.Mutex
}

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{
		coll:      db.Collection("projects"),
		relations: db.Collection("project_relations"),
		decisions: db.Collection("project_decisions"),
	}
}

// List returns every non-archived project newest-updated first. The
// archived split happens in the handler (one query returns the whole
// set; clients filter for active / completed). Stage-1 has too few
// projects to warrant server-side pagination.
func (r *Repo) List(ctx context.Context) ([]Project, error) {
	cur, err := r.coll.Find(ctx, bson.M{},
		options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Project, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repo) Get(ctx context.Context, id string) (Project, error) {
	var p Project
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return p, ErrNotFound
	}
	return p, err
}

func (r *Repo) Insert(ctx context.Context, p Project) error {
	_, err := r.coll.InsertOne(ctx, p)
	return err
}

func (r *Repo) Update(ctx context.Context, id string, set bson.M) error {
	if len(set) == 0 {
		return nil
	}
	// Not while the project is being deleted (DeleteWithPlan): closing it
	// half-way would leave its decisions open.
	r.planMu.Lock()
	defer r.planMu.Unlock()
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	return err
}

// GetBySlug finds a project by slug, case-insensitively.
func (r *Repo) GetBySlug(ctx context.Context, slug string) (Project, error) {
	var p Project
	err := r.coll.FindOne(ctx, bson.M{"slug_key": slugKey(slug)}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return p, ErrNotFound
	}
	return p, err
}

// Children lists the initiatives inside a product.
func (r *Repo) Children(ctx context.Context, productID string) ([]Project, error) {
	cur, err := r.coll.Find(ctx, bson.M{"parent_id": productID},
		options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Project, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CountChildren counts the initiatives inside a product.
func (r *Repo) CountChildren(ctx context.Context, productID string) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"parent_id": productID})
}

// ClearParent detaches every initiative from a product being deleted.
func (r *Repo) ClearParent(ctx context.Context, productID string) error {
	_, err := r.coll.UpdateMany(ctx, bson.M{"parent_id": productID}, bson.M{"$unset": bson.M{"parent_id": ""}})
	return err
}

// MigrateKind marks projects written before the product/initiative split
// as initiatives — what every project was until then. Idempotent: only
// documents without a kind match. Returns the number updated.
func (r *Repo) MigrateKind(ctx context.Context) (int64, error) {
	res, err := r.coll.UpdateMany(ctx, bson.M{"kind": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"kind": KindInitiative}})
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// MigrateDepartmentUnits gives projects with a free-text Department and no
// unit the department whose name matches (unitByName, case-insensitive on
// the caller's side). Idempotent: only projects without owner_unit_id are
// touched. Returns how many were updated and the names nothing matched.
func (r *Repo) MigrateDepartmentUnits(ctx context.Context, unitByName func(string) string) (int, []string, error) {
	cur, err := r.coll.Find(ctx, bson.M{
		"department":    bson.M{"$nin": bson.A{nil, ""}},
		"owner_unit_id": bson.M{"$in": bson.A{nil, ""}},
	})
	if err != nil {
		return 0, nil, err
	}
	var ps []Project
	if err := cur.All(ctx, &ps); err != nil {
		return 0, nil, err
	}
	updated := 0
	seen := map[string]bool{}
	var unmatched []string
	for _, p := range ps {
		unit := unitByName(p.Department)
		if unit == "" {
			if !seen[p.Department] {
				seen[p.Department] = true
				unmatched = append(unmatched, p.Department)
			}
			continue
		}
		if err := r.Update(ctx, p.ID, bson.M{"owner_unit_id": unit}); err != nil {
			return updated, unmatched, err
		}
		updated++
	}
	return updated, unmatched, nil
}
