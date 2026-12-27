package paymentreq

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// A request 1C pushes with a new ДатаИзменения is marked files_due on its
// mirror row, by the write that stores the push: the answer to 1C waits for
// nothing, and a restart loses nothing. FileScanner then asks 1C for the
// request's files and hands them to the list (ArchiveService.Sync).

const (
	// fileScanDelay lets a burst of edits, and the answer to a draft's PUT,
	// settle before the files are read.
	fileScanDelay = 30 * time.Second
	// fileScanLag is how far behind the document a push may come and still
	// count as new at the first start.
	fileScanLag = 24 * time.Hour
	// maxFileTries is about a day of retryDelays.
	maxFileTries  = 50
	fileScanBatch = 100
)

// StartFileScan turns the marking on. Where it starts is set once, at the
// first start of a release that has it, and kept: requests last changed
// before then are never read, however many times 1C pushes them again.
func (r *Repo) StartFileScan(ctx context.Context, now time.Time) error {
	var doc struct {
		Since time.Time `bson:"since"`
	}
	err := r.scan.FindOneAndUpdate(ctx, bson.M{"_id": "current"},
		bson.M{"$setOnInsert": bson.M{"since": now.Add(-fileScanLag)}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&doc)
	if err != nil {
		return err
	}
	r.scanSince = doc.Since
	return nil
}

type filesMark struct{ due, tries bson.M }

// filesDueMark is the pipeline part marking the row when q changes the
// document, nil when q is not to be marked at all. It reads the row as it was
// before the write.
func (r *Repo) filesDueMark(q Request, now time.Time) *filesMark {
	at := q.ChangedAt
	cond := bson.M{"$ne": bson.A{"$changed_at", lit(q.ChangedAt)}}
	if at.IsZero() {
		at = q.Date
		cond = bson.M{"$or": bson.A{
			bson.M{"$eq": bson.A{bson.M{"$type": "$status"}, "missing"}},
			bson.M{"$eq": bson.A{"$provisional", true}},
			bson.M{"$ne": bson.A{"$status", lit(q.Status)}},
		}}
	}
	if r.scanSince.IsZero() || at.Before(r.scanSince) {
		return nil
	}
	return &filesMark{
		due:   bson.M{"$cond": bson.A{cond, now.Add(fileScanDelay), "$files_due"}},
		tries: bson.M{"$cond": bson.A{cond, 0, "$files_tries"}},
	}
}

// FilesDue is a row whose files are to be read again.
type FilesDue struct {
	Ref    string    `bson:"_id"`
	Due    time.Time `bson:"files_due"`
	Tries  int       `bson:"files_tries"`
	Active bool      `bson:"active"`
}

// FilesDue returns up to limit rows due by now, the longest waiting first.
func (r *Repo) FilesDue(ctx context.Context, now time.Time, limit int64) ([]FilesDue, error) {
	cur, err := r.requests.Find(ctx, bson.M{"files_due": bson.M{"$lte": now}},
		options.Find().SetProjection(bson.M{"files_due": 1, "files_tries": 1, "active": 1}).
			SetSort(bson.D{{Key: "files_due", Value: 1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := []FilesDue{}
	return out, cur.All(ctx, &out)
}

// FilesDone takes the mark off, unless a push has set a newer one meanwhile.
func (r *Repo) FilesDone(ctx context.Context, d FilesDue) error {
	_, err := r.requests.UpdateOne(ctx, bson.M{"_id": d.Ref, "files_due": d.Due},
		bson.M{"$unset": bson.M{"files_due": "", "files_tries": ""}})
	return err
}

// FilesRetry puts the row off until at, unless a push has set a newer mark.
func (r *Repo) FilesRetry(ctx context.Context, d FilesDue, at time.Time) error {
	_, err := r.requests.UpdateOne(ctx, bson.M{"_id": d.Ref, "files_due": d.Due},
		bson.M{"$set": bson.M{"files_due": at, "files_tries": d.Tries + 1}})
	return err
}

type filesDueStore interface {
	FilesDue(ctx context.Context, now time.Time, limit int64) ([]FilesDue, error)
	FilesDone(ctx context.Context, d FilesDue) error
	FilesRetry(ctx context.Context, d FilesDue, at time.Time) error
}

type fileSyncer interface {
	Sync(ctx context.Context, ref string, got []DraftFile, fetched time.Time) error
}

// FileScanner reads the files of the requests marked files_due, one request
// at a time.
type FileScanner struct {
	store filesDueStore
	onec  docFetcher
	list  fileSyncer
	now   func() time.Time
}

// NewFileScanner wires the scanner.
func NewFileScanner(store filesDueStore, onec docFetcher, list fileSyncer) *FileScanner {
	return &FileScanner{store: store, onec: onec, list: list, now: func() time.Time { return time.Now().UTC() }}
}

// Run drains the marked rows at start and every interval until ctx ends.
func (s *FileScanner) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.Drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Drain reads what is due. While 1C does not answer at all it stops at the
// first row: the rest would only wait out the same timeout.
func (s *FileScanner) Drain(ctx context.Context) {
	for ctx.Err() == nil {
		rows, err := s.store.FilesDue(ctx, s.now(), fileScanBatch)
		if err != nil {
			slog.Error("paymentreq.files_due_failed", "err", err)
			return
		}
		for _, d := range rows {
			if ctx.Err() != nil || !s.scan(ctx, d) {
				return
			}
		}
		if len(rows) < fileScanBatch {
			return
		}
	}
}

// scan reads one request's files and records the outcome; false stops the pass.
func (s *FileScanner) scan(ctx context.Context, d FilesDue) bool {
	var err error
	if d.Active {
		fetched := s.now()
		var got []DraftFile
		if got, err = s.onec.Document(ctx, d.Ref); err == nil {
			err = s.list.Sync(ctx, d.Ref, got, fetched)
		}
	}
	if ctx.Err() != nil {
		// Shutting down: the mark stays for the next start.
		return false
	}
	var oe *OneCError
	final := errors.Is(err, ErrOneCTooLarge) || errors.As(err, &oe) && oe.Answered() || d.Tries+1 >= maxFileTries
	if err == nil || final {
		if err != nil {
			slog.Error("paymentreq.files_scan_gave_up", "ref", d.Ref, "tries", d.Tries+1, "err", err)
		}
		if derr := s.store.FilesDone(ctx, d); derr != nil {
			slog.Error("paymentreq.files_due_save_failed", "ref", d.Ref, "err", derr)
			return false
		}
		return true
	}
	slog.Warn("paymentreq.files_scan_retry", "ref", d.Ref, "tries", d.Tries+1, "err", err)
	if rerr := s.store.FilesRetry(ctx, d, s.now().Add(retryDelay(d.Tries+1))); rerr != nil {
		slog.Error("paymentreq.files_due_save_failed", "ref", d.Ref, "err", rerr)
		return false
	}
	var ue *UnavailableError
	return !errors.As(err, &ue) || ue.Reason == ReasonBusy || ue.Reason == ReasonUnreadable
}
