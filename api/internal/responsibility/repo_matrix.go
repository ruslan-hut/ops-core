package responsibility

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrRowNotFound = errors.New("responsibility: matrix row not found")

type MatrixRepo struct{ coll *mongo.Collection }

func NewMatrixRepo(db *mongo.Database) *MatrixRepo {
	return &MatrixRepo{coll: db.Collection("responsibility_rows")}
}

// MatrixFilter narrows List. Zero value = everything.
type MatrixFilter struct {
	ProcessID string
	// Unlinked selects rows with at least one unresolved reference. The
	// $or mirrors Row.Unlinked — keep the two in sync.
	Unlinked bool
}

func (f MatrixFilter) query() bson.M {
	q := bson.M{}
	if f.ProcessID != "" {
		q["process_id"] = f.ProcessID
	}
	if f.Unlinked {
		q["$or"] = []bson.M{
			{"process_name": bson.M{"$gt": ""}, "process_id": bson.M{"$in": []any{"", nil}}},
			{"subprocess_name": bson.M{"$gt": ""}, "subprocess_id": bson.M{"$in": []any{"", nil}}},
			{"position.raw": bson.M{"$gt": ""}, "position.unit_id": bson.M{"$in": []any{"", nil}}},
			{"extra_positions": bson.M{"$elemMatch": bson.M{"raw": bson.M{"$gt": ""}, "unit_id": bson.M{"$in": []any{"", nil}}}}},
		}
	}
	return q
}

func (r *MatrixRepo) List(ctx context.Context, f MatrixFilter) ([]Row, error) {
	opts := options.Find().SetSort(bson.D{{Key: "order", Value: 1}, {Key: "_id", Value: 1}})
	cur, err := r.coll.Find(ctx, f.query(), opts)
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *MatrixRepo) Get(ctx context.Context, id string) (Row, error) {
	var row Row
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return row, ErrRowNotFound
	}
	return row, err
}

func (r *MatrixRepo) Insert(ctx context.Context, row Row) error {
	_, err := r.coll.InsertOne(ctx, row)
	return err
}

func (r *MatrixRepo) Update(ctx context.Context, id string, set bson.M) error {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrRowNotFound
	}
	return nil
}

// UpdateEach applies per-row $set documents in one bulk write — the relink
// fan-out path, where each matched row gets its own field paths (extra
// employee indexes differ per row). Returns the number of rows modified.
func (r *MatrixRepo) UpdateEach(ctx context.Context, sets map[string]bson.M) (int64, error) {
	if len(sets) == 0 {
		return 0, nil
	}
	models := make([]mongo.WriteModel, 0, len(sets))
	for id, set := range sets {
		models = append(models, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": id}).
			SetUpdate(bson.M{"$set": set}))
	}
	res, err := r.coll.BulkWrite(ctx, models)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

func (r *MatrixRepo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// DeleteByIDs removes the listed rows — the graph import dropping sheet
// rows that duplicate a graph task.
func (r *MatrixRepo) DeleteByIDs(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	res, err := r.coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

func (r *MatrixRepo) BulkUpsert(ctx context.Context, rows []Row) error {
	if len(rows) == 0 {
		return nil
	}
	models := make([]mongo.WriteModel, 0, len(rows))
	for _, row := range rows {
		models = append(models, mongo.NewReplaceOneModel().
			SetFilter(bson.M{"_id": row.ID}).
			SetReplacement(row).
			SetUpsert(true))
	}
	_, err := r.coll.BulkWrite(ctx, models)
	return err
}

// DeleteMissing removes rows not in keep — replace/wipe-mode import.
func (r *MatrixRepo) DeleteMissing(ctx context.Context, keep []string) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$nin": keep}})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// CountByNode reports how many rows reference the catalog node as process
// or subprocess — shown in the delete confirmation so the editor knows how
// many rows will unlink.
func (r *MatrixRepo) CountByNode(ctx context.Context, nodeID string) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"$or": []bson.M{
		{"process_id": nodeID},
		{"subprocess_id": nodeID},
	}})
}

// UnlinkNode clears references to a deleted catalog node while keeping the
// denormalized names — the rows go red in the UI instead of disappearing.
func (r *MatrixRepo) UnlinkNode(ctx context.Context, nodeID string) error {
	if _, err := r.coll.UpdateMany(ctx,
		bson.M{"process_id": nodeID},
		bson.M{"$set": bson.M{"process_id": "", "subprocess_id": ""}},
	); err != nil {
		return err
	}
	_, err := r.coll.UpdateMany(ctx,
		bson.M{"subprocess_id": nodeID},
		bson.M{"$set": bson.M{"subprocess_id": ""}},
	)
	return err
}

// UnlinkAllNodes clears every catalog reference on every row, keeping the
// denormalized names — the wipe-mode catalog import calls this instead of
// unlinking node by node, and the RelinkByName pass that follows heals the
// rows against the freshly imported catalog.
func (r *MatrixRepo) UnlinkAllNodes(ctx context.Context) error {
	_, err := r.coll.UpdateMany(ctx, bson.M{},
		bson.M{"$set": bson.M{"process_id": "", "subprocess_id": ""}})
	return err
}

// RenameNode propagates a catalog rename into the denormalized name columns.
func (r *MatrixRepo) RenameNode(ctx context.Context, nodeID, kind, name string) error {
	var filter, set bson.M
	switch kind {
	case KindProcess:
		filter = bson.M{"process_id": nodeID}
		set = bson.M{"process_name": name}
	case KindSubprocess:
		filter = bson.M{"subprocess_id": nodeID}
		set = bson.M{"subprocess_name": name}
	default:
		return nil // macros are not referenced by matrix rows
	}
	_, err := r.coll.UpdateMany(ctx, filter, bson.M{"$set": set})
	return err
}

// RelinkByName links unlinked rows to catalog nodes by normalized name —
// run after every catalog import so a matrix imported before its catalog
// heals itself. processes maps norm(name) → node id; subprocesses maps
// parent process id → norm(name) → node id.
func (r *MatrixRepo) RelinkByName(ctx context.Context, processes map[string]string, subprocesses map[string]map[string]string) (int64, error) {
	rows, err := r.List(ctx, MatrixFilter{Unlinked: true})
	if err != nil {
		return 0, err
	}
	var relinked int64
	for _, row := range rows {
		set := bson.M{}
		pid := row.ProcessID
		if pid == "" && row.ProcessName != "" {
			if id, ok := processes[normName(row.ProcessName)]; ok {
				pid = id
				set["process_id"] = id
			}
		}
		if row.SubprocessID == "" && row.SubprocessName != "" && pid != "" {
			if byName, ok := subprocesses[pid]; ok {
				if id, ok := byName[normName(row.SubprocessName)]; ok {
					set["subprocess_id"] = id
				}
			}
		}
		if len(set) == 0 {
			continue
		}
		if err := r.Update(ctx, row.ID, set); err != nil {
			return relinked, err
		}
		relinked++
	}
	return relinked, nil
}
