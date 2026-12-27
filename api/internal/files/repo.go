package files

import (
	"context"
	"errors"
	"io"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrNotFound is returned by Get / Delete when the id doesn't exist.
// Mirrors the pattern in tasks/auth packages so httpx.LookupError
// can translate it to a 404 uniformly.
var ErrNotFound = errors.New("file not found")

type Repo struct {
	coll   *mongo.Collection
	bucket *mongo.GridFSBucket
}

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection("files"), bucket: db.GridFSBucket()}
}

// Insert writes the metadata + data inline. Callers must have set
// the ID, scope, scopeRef, uploader, mime, size, name, data before
// passing. Only for blobs at or under InlineMaxBytes — larger ones go
// through InsertLarge.
func (r *Repo) Insert(ctx context.Context, f File) error {
	_, err := r.coll.InsertOne(ctx, f)
	return err
}

// InsertLarge streams a blob that exceeds InlineMaxBytes into the GridFS
// bucket (under the file's ID) and writes the metadata row referencing
// it. Returns the number of blob bytes stored; SizeBytes on the metadata
// row is set from that count, not from anything client-supplied. On any
// failure the partly-written GridFS file is deleted best-effort so no
// orphan chunks accumulate.
func (r *Repo) InsertLarge(ctx context.Context, f File, src io.Reader) (int64, error) {
	us, err := r.bucket.OpenUploadStreamWithID(ctx, f.ID, f.Name)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(us, src)
	if cerr := us.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = r.bucket.Delete(ctx, f.ID)
		return n, err
	}
	f.Data = nil
	f.InGridFS = true
	f.SizeBytes = n
	if _, err := r.coll.InsertOne(ctx, f); err != nil {
		_ = r.bucket.Delete(ctx, f.ID)
		return n, err
	}
	return n, nil
}

// StreamTo writes the blob bytes to w — from GridFS for large files,
// from the inline data field otherwise. The caller passes the metadata
// row it already permission-checked; inline rows fetched without data
// are re-fetched here.
func (r *Repo) StreamTo(ctx context.Context, f File, w io.Writer) error {
	if f.InGridFS {
		_, err := r.bucket.DownloadToStream(ctx, f.ID, w)
		return err
	}
	if f.Data == nil {
		full, err := r.Fetch(ctx, f.ID)
		if err != nil {
			return err
		}
		f = full
	}
	_, err := w.Write(f.Data)
	return err
}

// Get fetches metadata only. To stream the bytes use Download.
func (r *Repo) Get(ctx context.Context, id string) (File, error) {
	var f File
	err := r.coll.FindOne(ctx, bson.M{"_id": id},
		options.FindOne().SetProjection(bson.M{"data": 0})).Decode(&f)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return File{}, ErrNotFound
	}
	return f, err
}

// Fetch returns metadata + data. Used by the download handler.
func (r *Repo) Fetch(ctx context.Context, id string) (File, error) {
	var f File
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&f)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return File{}, ErrNotFound
	}
	return f, err
}

// ListByScope returns metadata for every file attached to a parent.
// Sorted oldest-first so the UI renders in upload order (newest
// pinned to the end matches typical chat / attachment UIs).
func (r *Repo) ListByScope(ctx context.Context, scope, scopeRef string) ([]File, error) {
	cur, err := r.coll.Find(ctx,
		bson.M{"scope": scope, "scope_ref": scopeRef},
		options.Find().
			SetProjection(bson.M{"data": 0}).
			SetSort(bson.D{{Key: "uploaded_at", Value: 1}}),
	)
	if err != nil {
		return nil, err
	}
	out := make([]File, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListByTask returns every file (task-scoped + comment-scoped) for a
// given parent task, in one query. Used by the task panel's
// initial load so we don't fan out one /files request per comment.
// Sorted oldest-first.
func (r *Repo) ListByTask(ctx context.Context, taskID string) ([]File, error) {
	cur, err := r.coll.Find(ctx,
		bson.M{"parent_task_id": taskID},
		options.Find().
			SetProjection(bson.M{"data": 0}).
			SetSort(bson.D{{Key: "uploaded_at", Value: 1}}),
	)
	if err != nil {
		return nil, err
	}
	out := make([]File, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Delete removes the metadata row and whichever blob backs it — the
// inline field goes with the row; a GridFS blob is deleted best-effort
// after the row (a missing id stays a no-op, matching DeleteOne).
func (r *Repo) Delete(ctx context.Context, id string) error {
	var f File
	err := r.coll.FindOneAndDelete(ctx, bson.M{"_id": id},
		options.FindOneAndDelete().SetProjection(bson.M{"in_gridfs": 1})).Decode(&f)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil
	}
	if err != nil {
		return err
	}
	if f.InGridFS {
		_ = r.bucket.Delete(ctx, id)
	}
	return nil
}

// DeleteByScope sweeps every file attached to one parent — document
// delete/refresh cascades its section images through this. GridFS-backed
// rows have their bucket blobs deleted best-effort after the metadata.
func (r *Repo) DeleteByScope(ctx context.Context, scope, scopeRef string) error {
	filter := bson.M{"scope": scope, "scope_ref": scopeRef}
	cur, err := r.coll.Find(ctx, filter,
		options.Find().SetProjection(bson.M{"in_gridfs": 1}))
	if err != nil {
		return err
	}
	var rows []File
	if err := cur.All(ctx, &rows); err != nil {
		return err
	}
	if _, err := r.coll.DeleteMany(ctx, filter); err != nil {
		return err
	}
	for _, f := range rows {
		if f.InGridFS {
			_ = r.bucket.Delete(ctx, f.ID)
		}
	}
	return nil
}

// DeleteByTasks sweeps every file attached to the given tasks or their
// comments — the admin hard delete cascades through this. GridFS blobs
// go best-effort after the metadata, as in DeleteByScope.
func (r *Repo) DeleteByTasks(ctx context.Context, taskIDs []string) error {
	filter := bson.M{"parent_task_id": bson.M{"$in": taskIDs}}
	cur, err := r.coll.Find(ctx, filter,
		options.Find().SetProjection(bson.M{"in_gridfs": 1}))
	if err != nil {
		return err
	}
	var rows []File
	if err := cur.All(ctx, &rows); err != nil {
		return err
	}
	if _, err := r.coll.DeleteMany(ctx, filter); err != nil {
		return err
	}
	for _, f := range rows {
		if f.InGridFS {
			_ = r.bucket.Delete(ctx, f.ID)
		}
	}
	return nil
}
