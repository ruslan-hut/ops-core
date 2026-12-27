package paymentreq

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/files"
)

// A request's ZIP archives (T2bab2d7b). An employee brings a pile of receipts
// and waybills as one archive; OpsCore lays its files out as files of the
// request (origin auto, 1C's limits for them apart from the manual ones),
// reads each with the model and adds up what was bought. The list is for
// control: it goes to 1C's «Товари/послуги» and sets the amount of a draft
// only in the form, never of a request made in 1C.
//
// The files a person attached themselves (origin manual) are read into the same
// list (T7ce2e7ed, archive_sync.go). They stay the person's: never sent to 1C
// from here, never counted against the limits of the laid-out ones.
//
// One Archive per request, with or without a ZIP: a draft's (its id) or, for a
// request made in 1C, the request's ("r:" + its 1C ref). The laid-out files'
// bytes are kept in files under scope payment_request_auto, since 1C answers
// its document without them.

// States of an archive of the request.
const (
	ZipUnpacking = "unpacking"
	ZipDone      = "done"
	ZipRefused   = "refused"
)

// States of the delivery of the archive's files to 1C.
const (
	DeliveryPending = "pending"
	DeliveryDone    = "done"
	DeliveryRefused = "refused"
)

// ArchiveZip is one archive attached to the request.
type ArchiveZip struct {
	SHA256 string `bson:"sha256"            json:"sha256"`
	Name   string `bson:"name"              json:"name"`
	// FileID is the draft's file the archive is; empty for one in 1C.
	FileID string `bson:"file_id,omitempty" json:"fileId,omitempty"`
	State  string `bson:"state"             json:"state"`
	// Error is why the whole archive was refused (Archive*).
	Error string `bson:"error,omitempty"   json:"error,omitempty"`
	// Laid is how many of its files were laid out.
	Laid int `bson:"laid"              json:"laid"`
}

// AutoFile is one file of the request and its reading: laid out of an archive,
// or attached by a person (Origin manual).
type AutoFile struct {
	SHA256 string `bson:"sha256"  json:"sha256"`
	Name   string `bson:"name"    json:"name"`
	Mime   string `bson:"mime"    json:"mimeType"`
	Size   int64  `bson:"size"    json:"sizeBytes"`
	// FileID is where the bytes are: a laid-out file's own, a draft's
	// attachment, or a Copy.
	FileID string `bson:"file_id" json:"-"`
	// Origin is OriginManual for a file a person attached; empty for a
	// laid-out one.
	Origin string `bson:"origin,omitempty" json:"origin,omitempty"`
	// Same are other attachments of the draft with the same bytes.
	Same []string `bson:"same,omitempty" json:"-"`
	// Copy marks a manual file of a request in 1C: FileID is a copy kept only
	// until the file is read.
	Copy bool `bson:"copy,omitempty" json:"-"`
	// Payment marks a laid-out file 1C has as a payment instruction: it is
	// proof of the payment, not of a purchase, and stays out of the list.
	Payment bool `bson:"payment,omitempty" json:"payment,omitempty"`
	// Zip is the SHA-256 of the archive the file came from.
	Zip      string      `bson:"zip"                json:"-"`
	State    string      `bson:"state"              json:"state"`
	Attempts int         `bson:"attempts,omitempty" json:"-"`
	NextAt   *time.Time  `bson:"next_at,omitempty"  json:"-"`
	Error    string      `bson:"error,omitempty"    json:"error,omitempty"`
	Doc      *ReceiptDoc `bson:"doc,omitempty"      json:"doc,omitempty"`
}

// manual reports a file a person attached.
func (f AutoFile) manual() bool { return f.Origin == OriginManual }

// ownsBlob reports whether FileID is this package's own copy rather than the
// draft's attachment.
func (f AutoFile) ownsBlob() bool { return f.FileID != "" && (!f.manual() || f.Copy) }

// counted reports a file whose document is in the list.
func (f AutoFile) counted() bool {
	return f.State == AutoDone && !f.Payment && f.Doc != nil && f.Doc.IsDocument && f.Doc.Type != DocTypePayment
}

// GoneFile is the reading of a file the request no longer has: the same bytes
// coming back are not read again.
type GoneFile struct {
	SHA256 string      `bson:"sha256"`
	Doc    *ReceiptDoc `bson:"doc"`
}

// maxGone bounds the readings kept of files taken away.
const maxGone = 200

// Delivery is how the files, or the list, went to 1C after the request was
// made there.
type Delivery struct {
	State string `bson:"state" json:"state"`
	// Hash is the list 1C has (listHash); "" when it was never sent one.
	Hash string `bson:"hash,omitempty" json:"-"`
	// Sent are the files 1C has taken (by SHA-256).
	Sent     []string     `bson:"sent,omitempty"     json:"-"`
	Attempts int          `bson:"attempts,omitempty" json:"-"`
	Since    time.Time    `bson:"since"              json:"-"`
	NextAt   *time.Time   `bson:"next_at,omitempty"  json:"-"`
	Error    string       `bson:"error,omitempty"    json:"error,omitempty"`
	Fields   []FieldError `bson:"fields,omitempty"   json:"fields,omitempty"`
	DoneAt   *time.Time   `bson:"done_at,omitempty"  json:"doneAt,omitempty"`
}

// Archive is everything read of a request: its files, attached and laid out.
type Archive struct {
	ID      string `bson:"_id"`
	DraftID string `bson:"draft_id,omitempty"`
	OneCRef string `bson:"onec_ref,omitempty"`
	// Actor is who the model's calls are logged and limited for.
	Actor string `bson:"actor"`
	// FromOneC: the files were attached in 1C, so the request is 1C's own and
	// its amount is never touched.
	FromOneC bool           `bson:"from_onec,omitempty"`
	Zips     []ArchiveZip   `bson:"zips"`
	Files    []AutoFile     `bson:"files"`
	Gone     []GoneFile     `bson:"gone,omitempty"`
	Skipped  []SkippedEntry `bson:"skipped,omitempty"`
	// Delivery is the laid-out files' way to 1C, List the list's: 1C takes
	// files only in Подготовка and the list in any status, so one never waits
	// on the other's refusal.
	Delivery *Delivery `bson:"delivery,omitempty"`
	List     *Delivery `bson:"list,omitempty"`
	// FilesSentAt is when 1C's file table was last changed from here: what 1C
	// answered before it is out of date.
	FilesSentAt *time.Time `bson:"files_sent_at,omitempty"`
	CreatedAt   time.Time  `bson:"created_at"`
	UpdatedAt   time.Time  `bson:"updated_at"`
}

// HoldsSend reports a ZIP still being laid out or read: a draft waits for it
// before Send. Files a person attached are never waited for — their list goes
// to 1C on its own when they are read.
func (a Archive) HoldsSend() bool { return len(a.Zips) > 0 && a.Busy() }

// laidOut counts the files laid out of archives and their size, which 1C
// limits apart from the manual ones.
func (a Archive) laidOut() (n int, bytes int64) {
	for _, f := range a.Files {
		if !f.manual() {
			n++
			bytes += f.Size
		}
	}
	return n, bytes
}

// forget keeps the reading of a file that leaves the request.
func (a *Archive) forget(f AutoFile) {
	if f.State != AutoDone || f.Doc == nil {
		return
	}
	a.Gone = append(a.Gone, GoneFile{SHA256: f.SHA256, Doc: f.Doc})
	if len(a.Gone) > maxGone {
		a.Gone = a.Gone[len(a.Gone)-maxGone:]
	}
}

// listUnknown stands for a list 1C got before its hash was kept.
const listUnknown = "unknown"

// markList asks for the list to be compared with what 1C has and sent when it
// differs. Call it before a new Delivery is set.
func (a *Archive) markList(now time.Time) {
	if a.List == nil {
		a.List = &Delivery{}
		if a.Delivery != nil && (a.Delivery.DoneAt != nil || !a.FromOneC) {
			a.List.Hash = listUnknown
		}
	}
	a.List = &Delivery{State: DeliveryPending, Hash: a.List.Hash, Since: now}
}

// markFiles asks for the laid-out files to be delivered, keeping what 1C has.
func (a *Archive) markFiles(now time.Time) {
	var sent []string
	if a.Delivery != nil {
		if a.Delivery.State == DeliveryPending {
			return
		}
		sent = a.Delivery.Sent
	}
	a.Delivery = &Delivery{State: DeliveryPending, Sent: sent, Since: now}
}

// Busy reports work still running: an archive being unpacked or a file
// being read.
func (a Archive) Busy() bool {
	if a.laidBusy() {
		return true
	}
	for _, f := range a.Files {
		if f.State == AutoPending {
			return true
		}
	}
	return false
}

// laidBusy is Busy for the archives' own files: their delivery does not wait
// for a manual file to be read.
func (a Archive) laidBusy() bool {
	for _, z := range a.Zips {
		if z.State == ZipUnpacking {
			return true
		}
	}
	for _, f := range a.Files {
		if !f.manual() && f.State == AutoPending {
			return true
		}
	}
	return false
}

func (a Archive) ref() string {
	if a.DraftID != "" {
		return a.DraftID
	}
	return a.OneCRef
}

func oneCArchiveID(ref string) string { return "r:" + strings.ToLower(ref) }

// ErrArchiveNotFound means the request has no archive.
var ErrArchiveNotFound = errors.New("payment request archive not found")

// ArchiveRepo keeps the archives (payment_request_archives).
type ArchiveRepo struct {
	coll *mongo.Collection
}

// NewArchiveRepo binds the repo.
func NewArchiveRepo(db *mongo.Database) *ArchiveRepo {
	return &ArchiveRepo{coll: db.Collection("payment_request_archives")}
}

// EnsureIndexes creates the lookup by 1C ref and the worker's index.
func (r *ArchiveRepo) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "onec_ref", Value: 1}}},
		{Keys: bson.D{{Key: "files.state", Value: 1}}},
		{Keys: bson.D{{Key: "delivery.state", Value: 1}}},
		{Keys: bson.D{{Key: "list.state", Value: 1}}},
		{Keys: bson.D{{Key: "files.sha256", Value: 1}}},
		{Keys: bson.D{{Key: "gone.sha256", Value: 1}}},
	})
	return err
}

// Reading returns what a file with these bytes was read as before, in any
// request; nil when it never was.
func (r *ArchiveRepo) Reading(ctx context.Context, sha string) (*ReceiptDoc, error) {
	for _, field := range []string{"files", "gone"} {
		var hit struct {
			Files []GoneFile `bson:"files"`
			Gone  []GoneFile `bson:"gone"`
		}
		err := r.coll.FindOne(ctx,
			bson.M{field: bson.M{"$elemMatch": bson.M{"sha256": sha, "doc": bson.M{"$exists": true}}}},
			options.FindOne().SetProjection(bson.M{field + ".$": 1})).Decode(&hit)
		if errors.Is(err, mongo.ErrNoDocuments) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, f := range append(hit.Files, hit.Gone...) {
			if f.SHA256 == sha && f.Doc != nil {
				return f.Doc, nil
			}
		}
	}
	return nil, nil
}

// Get returns one archive.
func (r *ArchiveRepo) Get(ctx context.Context, id string) (Archive, error) {
	var a Archive
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Archive{}, ErrArchiveNotFound
	}
	return a, err
}

// ByRef returns the archive of the request with this 1C ref.
func (r *ArchiveRepo) ByRef(ctx context.Context, ref string) (Archive, error) {
	var a Archive
	err := r.coll.FindOne(ctx, bson.M{"onec_ref": strings.ToLower(ref)},
		options.FindOne().SetSort(bson.D{{Key: "created_at", Value: 1}})).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Archive{}, ErrArchiveNotFound
	}
	return a, err
}

// Save replaces the archive.
func (r *ArchiveRepo) Save(ctx context.Context, a Archive) error {
	_, err := r.coll.ReplaceOne(ctx, bson.M{"_id": a.ID}, a, options.Replace().SetUpsert(true))
	return err
}

// Delete removes the archive.
func (r *ArchiveRepo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// Due lists archives with a file to read, or files or a list to deliver.
func (r *ArchiveRepo) Due(ctx context.Context) ([]string, error) {
	cur, err := r.coll.Find(ctx, bson.M{"$or": bson.A{
		bson.M{"files.state": AutoPending},
		bson.M{"delivery.state": DeliveryPending},
		bson.M{"list.state": DeliveryPending},
	}}, options.Find().SetProjection(bson.M{"_id": 1}).SetLimit(200))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID string `bson:"_id"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out, nil
}

type archiveStore interface {
	Get(ctx context.Context, id string) (Archive, error)
	ByRef(ctx context.Context, ref string) (Archive, error)
	Save(ctx context.Context, a Archive) error
	Delete(ctx context.Context, id string) error
	Due(ctx context.Context) ([]string, error)
	Reading(ctx context.Context, sha string) (*ReceiptDoc, error)
}

// archiveFiles is the slice of files.Repo the archives use: the draft's own
// files, and the laid-out files' bytes.
type archiveFiles interface {
	Get(ctx context.Context, id string) (files.File, error)
	ListByScope(ctx context.Context, scope, scopeRef string) ([]files.File, error)
	StreamTo(ctx context.Context, f files.File, w io.Writer) error
	Insert(ctx context.Context, f files.File) error
	InsertLarge(ctx context.Context, f files.File, src io.Reader) (int64, error)
	Delete(ctx context.Context, id string) error
	DeleteByScope(ctx context.Context, scope, scopeRef string) error
}

type receiptReader interface {
	Read(ctx context.Context, data []byte, actor, ref string) (ReceiptDoc, error)
}

// archiveOneC is 1C's call that takes the laid-out files.
type archiveOneC interface {
	Attachments(ctx context.Context, ref string, body AttachmentsBody) (AttachmentsResult, error)
}

// Pace of the reading and of the delivery.
const (
	// maxParallelReads is how many files are read at once (owner: up to 4).
	maxParallelReads = 4
	// maxReadAttempts: a file the model failed on for a passing reason is
	// tried this many times, then waits for a person's "retry".
	maxReadAttempts = 3
	// attachBatchBytes keeps one call to 1C at about 5 MB of base64.
	attachBatchBytes = 3_700_000
	// archiveActor stands for OpsCore reading an archive attached in 1C.
	archiveActor = "opscore-archive"
)

var readRetryDelays = []time.Duration{30 * time.Second, 2 * time.Minute}

// ArchiveService unpacks, reads and delivers the archives.
type ArchiveService struct {
	store   archiveStore
	files   archiveFiles
	reader  receiptReader
	allow   func(actor string) bool
	onec    archiveOneC
	slots   chan struct{}
	locks   sync.Map
	running sync.Map
	// again marks an archive kicked while its work was running.
	again sync.Map
	// seenZips are the draft ZIPs whose unpacking this process has started.
	seenZips sync.Map
	base     context.Context
	now      func() time.Time
}

// NewArchiveService wires the service. base is the process's context: the
// work started from a request outlives it. allow spends a person's AI
// allowance once per archive round (ai.Service.Allow).
func NewArchiveService(base context.Context, store archiveStore, fs archiveFiles, reader receiptReader,
	allow func(actor string) bool, onec archiveOneC) *ArchiveService {
	if allow == nil {
		allow = func(string) bool { return true }
	}
	return &ArchiveService{store: store, files: fs, reader: reader, allow: allow, onec: onec,
		slots: make(chan struct{}, maxParallelReads), base: base, now: func() time.Time { return time.Now().UTC() }}
}

func (s *ArchiveService) lock(id string) func() {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// tryLock is lock for a caller that would rather go without than wait.
func (s *ArchiveService) tryLock(id string) (func(), bool) {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	return mu.Unlock, mu.TryLock()
}

// load returns the archive, or a new one not saved yet. The caller holds its lock.
func (s *ArchiveService) load(ctx context.Context, id string) (a Archive, fresh bool, err error) {
	a, err = s.store.Get(ctx, id)
	if errors.Is(err, ErrArchiveNotFound) {
		return Archive{ID: id, CreatedAt: s.now(), Zips: []ArchiveZip{}, Files: []AutoFile{}}, true, nil
	}
	return a, false, err
}

// save writes the archive. The caller holds its lock.
func (s *ArchiveService) save(ctx context.Context, a *Archive) error {
	a.UpdatedAt = s.now()
	return s.store.Save(ctx, *a)
}

// update loads the archive, lets fn change it and saves it, under the
// archive's lock. One deleted meanwhile is ErrArchiveNotFound, never made
// again.
func (s *ArchiveService) update(ctx context.Context, id string, fn func(a *Archive) bool) (Archive, error) {
	defer s.lock(id)()
	a, err := s.store.Get(ctx, id)
	if err != nil {
		return Archive{}, err
	}
	if !fn(&a) {
		return a, nil
	}
	return a, s.save(ctx, &a)
}

// addZip lays an archive's files out into the request's archive and starts
// reading them. An archive the request has already is left alone, unless its
// unpacking was cut by a restart: the lock is held to the end, so one seen
// unpacking under it is exactly that. known are the files, by SHA-256, the
// request has aside.
func (s *ArchiveService) addZip(ctx context.Context, id string, init func(a *Archive), name, fileID string,
	data []byte, known map[string]bool) error {
	zipSHA := sha256Hex(data)
	defer s.lock(id)()
	a, _, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	init(&a)
	at := slices.IndexFunc(a.Zips, func(z ArchiveZip) bool { return z.SHA256 == zipSHA })
	switch {
	case at < 0:
		a.Zips = append(a.Zips, ArchiveZip{SHA256: zipSHA, Name: name, FileID: fileID, State: ZipUnpacking})
		at = len(a.Zips) - 1
	case a.Zips[at].State != ZipUnpacking:
		return nil
	}
	if err := s.save(ctx, &a); err != nil {
		return err
	}
	n, size := a.laidOut()
	lim := unpackLimits{files: MaxAutoFiles - n, bytes: MaxAutoBytes - size, known: map[string]bool{}, names: map[string]bool{}}
	for sha := range known {
		lim.known[sha] = true
	}
	for _, f := range a.Files {
		lim.known[f.SHA256] = true
		if !f.manual() {
			lim.names[strings.ToLower(f.Name)] = true
		}
	}
	laid, skipped, uerr := unpackArchive(name, zipSHA, data, lim)
	var stored []AutoFile
	for _, u := range laid {
		var f AutoFile
		if f, err = s.storeBlob(ctx, id, u); err != nil {
			break
		}
		f.Zip = zipSHA
		stored = append(stored, f)
		if stored[len(stored)-1], err = s.withReading(ctx, a, f); err != nil {
			break
		}
	}
	// The outcome is recorded even when the time given is up.
	ctx = context.WithoutCancel(ctx)
	z := &a.Zips[at]
	var ae *ArchiveError
	switch {
	case err != nil:
		s.dropBlobs(ctx, fileIDs(stored))
		z.State, z.Error = ZipRefused, "store_failed"
	case errors.As(uerr, &ae):
		z.State, z.Error = ZipRefused, ae.Code
	default:
		z.State, z.Laid = ZipDone, len(stored)
		a.Files = append(a.Files, stored...)
		a.Skipped = append(a.Skipped, skipped...)
		if a.OneCRef != "" && len(stored) > 0 {
			a.markList(s.now())
			a.markFiles(s.now())
		}
	}
	if serr := s.save(ctx, &a); serr != nil {
		return serr
	}
	if err != nil {
		return err
	}
	s.kick(id)
	return nil
}

// withReading gives a file new to the request what its bytes were read as
// before — here, or in any other request — and queues it for the model only
// when they never were.
func (s *ArchiveService) withReading(ctx context.Context, a Archive, f AutoFile) (AutoFile, error) {
	doc := a.reading(f.SHA256)
	if doc == nil {
		var err error
		if doc, err = s.store.Reading(ctx, f.SHA256); err != nil {
			return f, err
		}
	}
	f.State, f.Doc = AutoPending, nil
	if doc != nil {
		f.State, f.Doc = AutoDone, doc
	}
	return f, nil
}

func fileIDs(fs []AutoFile) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.FileID)
	}
	return out
}

func (s *ArchiveService) dropBlobs(ctx context.Context, ids []string) {
	for _, id := range ids {
		if err := s.files.Delete(ctx, id); err != nil && !errors.Is(err, files.ErrNotFound) {
			slog.Warn("paymentreq.archive_blob_delete_failed", "file", id, "err", err)
		}
	}
}

func (s *ArchiveService) storeBlob(ctx context.Context, id string, u UnpackedFile) (AutoFile, error) {
	f := files.File{
		ID: "f" + uuid.NewString(), Name: u.Name, MimeType: u.Mime, SizeBytes: int64(len(u.Data)),
		UploadedBy: docUploader, UploadedAt: s.now(), Scope: files.ScopePaymentRequestAuto, ScopeRef: id,
	}
	var err error
	if f.SizeBytes > files.InlineMaxBytes {
		_, err = s.files.InsertLarge(ctx, f, bytes.NewReader(u.Data))
	} else {
		f.Data = u.Data
		err = s.files.Insert(ctx, f)
	}
	return AutoFile{SHA256: u.SHA256, Name: u.Name, Mime: u.Mime, Size: f.SizeBytes, FileID: f.ID}, err
}

func (s *ArchiveService) readFile(ctx context.Context, f files.File) ([]byte, error) {
	buf := bytes.NewBuffer(make([]byte, 0, f.SizeBytes))
	if err := s.files.StreamTo(ctx, f, buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// DeleteDraft drops a deleted draft's archive and its files.
func (s *ArchiveService) DeleteDraft(ctx context.Context, draftID string) error {
	return s.drop(ctx, draftID)
}

func (s *ArchiveService) drop(ctx context.Context, id string) error {
	defer s.lock(id)()
	if err := s.files.DeleteByScope(ctx, files.ScopePaymentRequestAuto, id); err != nil {
		return err
	}
	return s.store.Delete(ctx, id)
}

// Draft returns a draft's archive; ErrArchiveNotFound when it has none.
func (s *ArchiveService) Draft(ctx context.Context, draftID string) (Archive, error) {
	return s.store.Get(ctx, draftID)
}

// ByRef returns the archive of a request in 1C.
func (s *ArchiveService) ByRef(ctx context.Context, ref string) (Archive, error) {
	return s.store.ByRef(ctx, ref)
}

// Retry reads again the files whose reading failed.
func (s *ArchiveService) Retry(ctx context.Context, id string) (Archive, error) {
	a, err := s.update(ctx, id, func(a *Archive) bool {
		changed := false
		for i := range a.Files {
			if a.Files[i].State == AutoFailed {
				a.Files[i].State, a.Files[i].Attempts, a.Files[i].NextAt, a.Files[i].Error = AutoPending, 0, nil, ""
				changed = true
			}
		}
		return changed
	})
	if err == nil {
		s.kick(id)
	}
	return a, err
}

// Blob writes one file's bytes; files.ErrNotFound for a manual file of a
// request in 1C once it is read — its bytes are among the request's files.
func (s *ArchiveService) Blob(ctx context.Context, f AutoFile, w io.Writer) error {
	if f.FileID == "" {
		return files.ErrNotFound
	}
	meta, err := s.files.Get(ctx, f.FileID)
	if err != nil {
		return err
	}
	return s.files.StreamTo(ctx, meta, w)
}

// AutoBlob returns the bytes of a file OpsCore laid out for the request with
// this 1C ref; false when no archive of it has the file.
func (s *ArchiveService) AutoBlob(ctx context.Context, ref, sha string) ([]byte, bool, error) {
	a, err := s.store.ByRef(ctx, ref)
	if errors.Is(err, ErrArchiveNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	for _, f := range a.Files {
		if f.SHA256 == strings.ToLower(sha) {
			var buf bytes.Buffer
			if err := s.Blob(ctx, f, &buf); err != nil {
				if errors.Is(err, files.ErrNotFound) {
					return nil, false, nil
				}
				return nil, false, err
			}
			return buf.Bytes(), true, nil
		}
	}
	return nil, false, nil
}

// Sent ties a draft's archive to the request 1C made of the draft and starts
// sending the laid-out files and the list there. listTaken: 1C made the
// request of the body the draft's list went in.
func (s *ArchiveService) Sent(ctx context.Context, draftID, ref string, listTaken bool) error {
	ref = strings.ToLower(ref)
	defer s.lock(refLock(ref))()
	_, err := s.update(ctx, draftID, func(a *Archive) bool {
		now := s.now()
		a.OneCRef = ref
		a.List = &Delivery{State: DeliveryPending, Since: now}
		if len(a.Zips) > 0 {
			// Only a draft with a ZIP carries its list in the PUT.
			a.List.Hash = listUnknown
			if items := Summarize(a.Files).OneCItems(); listTaken && !a.Busy() {
				a.List.Hash = ""
				if len(items) > 0 {
					a.List.Hash = listHash(items)
				}
			}
		}
		if n, _ := a.laidOut(); n > 0 || len(zipsToRemove(*a)) > 0 {
			a.markFiles(now)
		}
		return true
	})
	if errors.Is(err, ErrArchiveNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// 1C's push of the request may have been read before its answer to the PUT
	// came back, into an archive of the request's own.
	if err := s.drop(ctx, oneCArchiveID(ref)); err != nil {
		slog.Warn("paymentreq.archive_twin_delete_failed", "ref", ref, "err", err)
	}
	s.kick(draftID)
	return nil
}

// FromOneC unpacks the archives of a request made in 1C, as its files come
// from 1C for the page or the check: the request's own copy, read once. A
// request whose archive is known already (a draft's, or one unpacked before)
// is left alone; Sync is what follows the request's changes.
func (s *ArchiveService) FromOneC(ctx context.Context, ref string, got []DraftFile) {
	snap := snapshotOf(got)
	if len(snap.zips) == 0 {
		return
	}
	a, err := s.store.ByRef(ctx, ref)
	switch {
	case err == nil && !a.FromOneC:
		// A draft's archive: OpsCore laid it out before the request was made.
		return
	case err != nil && !errors.Is(err, ErrArchiveNotFound):
		slog.Warn("paymentreq.archive_lookup_failed", "ref", ref, "err", err)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.base, 5*time.Minute)
		defer cancel()
		defer s.lock(refLock(ref))()
		if a, err := s.store.ByRef(ctx, ref); err == nil && !a.FromOneC {
			return
		}
		for _, z := range snap.zips {
			if err := s.addZip(ctx, oneCArchiveID(ref), fromOneC(ref), z.Name, "", z.Data, snap.listed); err != nil {
				slog.Error("paymentreq.archive_unpack_failed", "ref", ref, "err", err)
			}
		}
	}()
}

// Run picks up what is due — reads to retry, deliveries waiting for 1C —
// until ctx ends. Work started by a request runs at once; this is for the
// retries and for what a restart left.
func (s *ArchiveService) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ids, err := s.store.Due(ctx)
			if err != nil {
				slog.Error("paymentreq.archive_due_failed", "err", err)
				continue
			}
			for _, id := range ids {
				s.kick(id)
			}
		}
	}
}

// kick starts the archive's work; when it runs already, it goes round once
// more. One archive is never worked on twice at once.
func (s *ArchiveService) kick(id string) {
	s.again.Store(id, true)
	if _, busy := s.running.LoadOrStore(id, true); busy {
		return
	}
	go func() {
		for {
			if _, ok := s.again.LoadAndDelete(id); ok {
				ctx, cancel := context.WithTimeout(s.base, 30*time.Minute)
				s.process(ctx, id)
				cancel()
				continue
			}
			s.running.Delete(id)
			// A kick that came between the two lines above saw it running.
			if _, ok := s.again.Load(id); !ok {
				return
			}
			if _, busy := s.running.LoadOrStore(id, true); busy {
				return
			}
		}
	}()
}

// process reads what is due and then, once nothing is left to read,
// delivers to 1C.
func (s *ArchiveService) process(ctx context.Context, id string) {
	allowed := false
	for ctx.Err() == nil {
		a, err := s.store.Get(ctx, id)
		if err != nil {
			if !errors.Is(err, ErrArchiveNotFound) {
				slog.Error("paymentreq.archive_read_failed", "archive", id, "err", err)
			}
			return
		}
		now := s.now()
		var due []AutoFile
		for _, f := range a.Files {
			if f.State == AutoPending && (f.NextAt == nil || !f.NextAt.After(now)) {
				due = append(due, f)
			}
		}
		if len(due) == 0 {
			break
		}
		if !allowed {
			if !s.allow(a.Actor) {
				s.postpone(ctx, id, due, "ai_rate_limited", 10*time.Minute)
				break
			}
			allowed = true
		}
		var wg sync.WaitGroup
		var unsaved atomic.Bool
		for _, f := range due {
			wg.Add(1)
			go func(f AutoFile) {
				defer wg.Done()
				if err := s.read(ctx, a, f); err != nil {
					slog.Error("paymentreq.archive_save_failed", "archive", id, "err", err)
					unsaved.Store(true)
				}
			}(f)
		}
		wg.Wait()
		if unsaved.Load() {
			// The next round would pay the model for the same files again.
			return
		}
	}
	if ctx.Err() == nil {
		s.deliverFiles(ctx, id)
		s.deliverList(ctx, id)
	}
}

func (s *ArchiveService) postpone(ctx context.Context, id string, due []AutoFile, code string, after time.Duration) {
	at := s.now().Add(after)
	want := map[string]bool{}
	for _, f := range due {
		want[f.SHA256] = true
	}
	if _, err := s.update(ctx, id, func(a *Archive) bool {
		for i := range a.Files {
			if f := &a.Files[i]; want[f.SHA256] && f.State == AutoPending {
				f.NextAt, f.Error = &at, code
			}
		}
		return true
	}); err != nil && !errors.Is(err, ErrArchiveNotFound) {
		slog.Error("paymentreq.archive_save_failed", "archive", id, "err", err)
	}
}

// read reads one file and records the outcome; an error means the outcome is
// not recorded. The bytes' own lock keeps two requests with one file from
// reading it both.
func (s *ArchiveService) read(ctx context.Context, a Archive, f AutoFile) error {
	defer s.lock("sha:" + f.SHA256)()
	doc, err := s.store.Reading(ctx, f.SHA256)
	if err != nil {
		return err
	}
	if doc == nil {
		var got ReceiptDoc
		if got, err = s.readBytes(ctx, a, f); err == nil {
			doc = &got
		}
	}
	dropped := ""
	_, uerr := s.update(ctx, a.ID, func(a *Archive) bool {
		i := slices.IndexFunc(a.Files, func(x AutoFile) bool { return x.SHA256 == f.SHA256 })
		if i < 0 {
			// Taken off the request while it was being read.
			if doc != nil {
				a.forget(AutoFile{SHA256: f.SHA256, State: AutoDone, Doc: doc})
			}
			return doc != nil
		}
		x := &a.Files[i]
		if x.State != AutoPending {
			return false
		}
		x.Attempts++
		code := ""
		if err != nil {
			code = skipCode(err)
		}
		switch {
		case err == nil:
			x.State, x.Doc, x.Error, x.NextAt = AutoDone, doc, "", nil
		case transientSkip(code) && x.Attempts < maxReadAttempts:
			at := s.now().Add(readRetryDelays[min(x.Attempts, len(readRetryDelays))-1])
			x.Error, x.NextAt = code, &at
		default:
			x.State, x.Error, x.NextAt = AutoFailed, code, nil
		}
		if x.Copy && (x.State == AutoDone || x.State == AutoFailed && !readableLater(code)) {
			dropped, x.FileID, x.Copy = x.FileID, "", false
		}
		return true
	})
	if errors.Is(uerr, ErrArchiveNotFound) {
		return nil
	}
	if uerr != nil {
		return uerr
	}
	if dropped != "" {
		s.dropBlobs(ctx, []string{dropped})
	}
	return nil
}

func (s *ArchiveService) readBytes(ctx context.Context, a Archive, f AutoFile) (ReceiptDoc, error) {
	s.slots <- struct{}{}
	defer func() { <-s.slots }()
	var buf bytes.Buffer
	if err := s.Blob(ctx, f, &buf); err != nil {
		slog.Error("paymentreq.archive_blob_read_failed", "archive", a.ID, "file", f.FileID, "err", err)
		return ReceiptDoc{}, &errModelSkipped{code: "ai_unreadable"}
	}
	return s.reader.Read(ctx, buf.Bytes(), a.Actor, a.ref())
}

// AttachmentsBody is the body of POST /requests/{ref}/attachments. A nil
// Items leaves 1C's list alone, an empty one clears it.
type AttachmentsBody struct {
	Files        []payloadFile `json:"files,omitempty"`
	Items        []Item        `json:"items,omitzero"`
	RemoveSHA256 []string      `json:"remove_sha256,omitempty"`
}

// AttachmentsResult is 1C's answer to it.
type AttachmentsResult struct {
	Ref        string `json:"ref"`
	ItemsCount int    `json:"items_count"`
	Files      []struct {
		SHA256 string `json:"sha256"`
		Origin string `json:"origin"`
		Row    int    `json:"row"`
	} `json:"files"`
}

// due reports a delivery to make now.
func (d *Delivery) due(now time.Time) bool {
	return d != nil && d.State == DeliveryPending && (d.NextAt == nil || !d.NextAt.After(now))
}

// done closes a delivery 1C has taken.
func (d *Delivery) done(now time.Time) {
	d.State, d.DoneAt, d.Error, d.Fields, d.NextAt = DeliveryDone, &now, "", nil, nil
}

// deliverList sends the request's goods and services alone: with nothing else
// in the call 1C takes them in any status, and doesn't change the document's
// ДатаИзменения, so the write brings no scan of the request back.
func (s *ArchiveService) deliverList(ctx context.Context, id string) {
	a, err := s.store.Get(ctx, id)
	if err != nil || a.OneCRef == "" || !a.List.due(s.now()) || a.Busy() || s.onec == nil {
		return
	}
	items := Summarize(a.Files).OneCItems()
	hash := listHash(items)
	if a.List.Hash == "" && len(items) == 0 {
		// 1C has no list of ours, and there is none to give.
		hash = ""
	}
	if hash != a.List.Hash {
		if _, err := s.onec.Attachments(ctx, a.OneCRef, AttachmentsBody{Items: items}); err != nil {
			s.deliveryFailed(ctx, id, "list", func(a *Archive) *Delivery {
				if a.List != nil && errors.Is(err, ErrOneCUnavailable) {
					// The answer may be what was lost: 1C can hold either list.
					a.List.Hash = listUnknown
				}
				return a.List
			}, err)
			return
		}
	}
	if _, err := s.update(ctx, id, func(a *Archive) bool {
		if a.List == nil {
			return false
		}
		a.List.Hash = hash
		now := Summarize(a.Files).OneCItems()
		if !a.Busy() && (listHash(now) == hash || hash == "" && len(now) == 0) {
			a.List.done(s.now())
		}
		return true
	}); err != nil {
		slog.Error("paymentreq.archive_save_failed", "archive", id, "err", err)
		return
	}
	slog.Info("paymentreq.items_delivered", "archive", id, "ref", a.OneCRef, "items", len(items), "sent", hash != a.List.Hash)
}

// deliverFiles sends the laid-out files to the request in 1C in parts, then
// asks it to drop the archives fully read. 1C skips a file it has by SHA-256,
// so a repeat after a lost answer adds nothing.
func (s *ArchiveService) deliverFiles(ctx context.Context, id string) {
	a, err := s.store.Get(ctx, id)
	if err != nil || a.OneCRef == "" || !a.Delivery.due(s.now()) || a.laidBusy() || s.onec == nil {
		return
	}
	failed := func(err error) {
		s.deliveryFailed(ctx, id, "files", func(a *Archive) *Delivery { return a.Delivery }, err)
	}
	sent := map[string]bool{}
	for _, h := range a.Delivery.Sent {
		sent[h] = true
	}
	var batch []payloadFile
	var shas []string
	size := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if _, err := s.onec.Attachments(ctx, a.OneCRef, AttachmentsBody{Files: batch}); err != nil {
			return err
		}
		done := shas
		_, err := s.update(ctx, id, func(a *Archive) bool {
			if a.Delivery != nil {
				a.Delivery.Sent = append(a.Delivery.Sent, done...)
			}
			now := s.now()
			a.FilesSentAt = &now
			return true
		})
		batch, shas, size = nil, nil, 0
		return err
	}
	for _, f := range a.Files {
		if f.manual() || sent[f.SHA256] {
			continue
		}
		var buf bytes.Buffer
		if err := s.Blob(ctx, f, &buf); err != nil {
			failed(err)
			return
		}
		if size > 0 && size+buf.Len() > attachBatchBytes {
			if err := flush(); err != nil {
				failed(err)
				return
			}
		}
		desc := ""
		if f.Doc != nil && f.Doc.IsDocument {
			desc = docLabel(*f.Doc, "")
		}
		if r := []rune(desc); len(r) > 50 {
			desc = string(r[:50])
		}
		batch = append(batch, payloadFile{Name: f.Name, Data: base64.StdEncoding.EncodeToString(buf.Bytes()),
			Kind: DocKindInvoice, Origin: OriginAuto, Description: desc})
		shas = append(shas, f.SHA256)
		size += buf.Len()
	}
	if err := flush(); err != nil {
		failed(err)
		return
	}
	remove := zipsToRemove(a)
	if len(remove) > 0 {
		if _, err := s.onec.Attachments(ctx, a.OneCRef, AttachmentsBody{RemoveSHA256: remove}); err != nil {
			failed(err)
			return
		}
	}
	n, _ := a.laidOut()
	if _, err := s.update(ctx, id, func(a *Archive) bool {
		now := s.now()
		if a.List == nil && a.FromOneC {
			// Unpacked before the list had a delivery of its own.
			a.markList(now)
		}
		if len(remove) > 0 {
			a.FilesSentAt = &now
		}
		if laid, _ := a.laidOut(); a.Delivery != nil && laid <= n && !a.laidBusy() {
			a.Delivery.done(now)
		}
		return true
	}); err != nil {
		slog.Error("paymentreq.archive_save_failed", "archive", id, "err", err)
		return
	}
	slog.Info("paymentreq.archive_delivered", "archive", id, "ref", a.OneCRef, "files", n)
}

// deliveryFailed records why 1C did not take the files or the list (which):
// its refusal is final, anything else — the request open in 1C, 1C not
// answering — is tried again later, for a day.
func (s *ArchiveService) deliveryFailed(ctx context.Context, id, which string, pick func(a *Archive) *Delivery, cause error) {
	var oe *OneCError
	var ue *UnavailableError
	if _, err := s.update(ctx, id, func(a *Archive) bool {
		d := pick(a)
		if d == nil {
			return false
		}
		d.Attempts++
		switch {
		case errors.As(cause, &oe):
			d.State, d.Error, d.Fields, d.NextAt = DeliveryRefused, oe.Code, oe.Fields, nil
			if oe.Code == codeGateway || oe.Code == "" {
				d.Error = "gateway"
			}
		case s.now().Sub(d.Since) > giveUpAfter:
			d.State, d.Error, d.NextAt = DeliveryRefused, ReasonGaveUp, nil
		default:
			d.Error = ReasonUnreachable
			if errors.As(cause, &ue) {
				d.Error = ue.Reason
			} else if errors.Is(cause, ErrOneCDisabled) {
				d.Error = ReasonDisabled
			}
			at := s.now().Add(retryDelay(d.Attempts))
			d.NextAt = &at
		}
		return true
	}); err != nil {
		slog.Error("paymentreq.archive_save_failed", "archive", id, "err", err)
	}
	slog.Warn("paymentreq.archive_delivery_failed", "archive", id, "what", which, "err", cause)
}
