package paymentreq

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/signedcms"
)

// Where a request's file came from in 1C.
const (
	DocSourceFile  = "file"
	DocSourceBasis = "basis"
)

// A file's role in 1C (its ВидФайла). Requests filed before 1C had it carry
// none.
const (
	DocKindInvoice = "invoice"
	DocKindPayment = "payment"
	DocKindOther   = "other"
)

// docKind is 1C's kind as kept: a value this side does not know reads as other,
// never as an invoice.
func docKind(s string) string {
	switch s = strings.ToLower(strings.TrimSpace(s)); s {
	case "", DocKindInvoice, DocKindPayment:
		return s
	}
	return DocKindOther
}

// invoiceFiles are the files the check reads: invoices, and files with no
// kind, which is every file of a request filed before 1C had one. A file laid
// out of an archive is one of many documents of a purchase, never the one
// invoice the check compares the request with.
func invoiceFiles(got []DraftFile) []DraftFile {
	out := make([]DraftFile, 0, len(got))
	for _, f := range got {
		if f.Origin == OriginAuto {
			continue
		}
		if f.Kind == "" || f.Kind == DocKindInvoice {
			out = append(out, f)
		}
	}
	return out
}

// docUploader stands for 1C as the uploader of the files copied from it.
const docUploader = "1c"

// DocFile is one file of a request's invoice as OpsCore keeps it.
type DocFile struct {
	FileID string `bson:"file_id" json:"-"`
	Name   string `bson:"name"    json:"name"`
	Mime   string `bson:"mime"    json:"mimeType"`
	Size   int64  `bson:"size"    json:"sizeBytes"`
	Source string `bson:"source"  json:"source"`
	Kind   string `bson:"kind,omitempty" json:"kind,omitempty"`
	// Origin is OriginAuto for a file laid out of the request's archive.
	Origin string `bson:"origin,omitempty" json:"origin,omitempty"`
	// SHA256 is of the bytes kept: of the signed document, for an unpacked .p7s.
	SHA256 string `bson:"sha256"  json:"sha256"`
}

// DocManifest is the copy of a request's files taken from 1C, valid while the
// request is at Stamp.
type DocManifest struct {
	Ref   string `bson:"_id"        json:"-"`
	Stamp string `bson:"stamp"      json:"-"`
	// StampAt is the time behind Stamp, so an older read never replaces a newer one.
	StampAt   time.Time `bson:"stamp_at"   json:"-"`
	FetchedAt time.Time `bson:"fetched_at" json:"fetchedAt"`
	Files     []DocFile `bson:"files"      json:"files"`
}

// docStamp is the version of a request its files are copied for: 1C's own
// change date, or the push that brought the row when 1C did not send one. A
// new submission changes the document in 1C, so it changes the stamp too.
func docStampAt(q Request) time.Time {
	if !q.ChangedAt.IsZero() {
		return q.ChangedAt
	}
	return q.SyncedAt
}

func docStamp(q Request) string {
	if !q.ChangedAt.IsZero() {
		return "c" + strconv.FormatInt(q.ChangedAt.UnixMilli(), 10)
	}
	return "s" + strconv.FormatInt(q.SyncedAt.UnixMilli(), 10)
}

type docManifests interface {
	Manifest(ctx context.Context, ref string) (DocManifest, error)
	SaveManifest(ctx context.Context, m DocManifest) error
}

type docBlobs interface {
	PutBlob(ctx context.Context, ref string, f DocFile, data []byte) error
	StreamBlob(ctx context.Context, fileID string, w io.Writer) error
	DeleteBlob(ctx context.Context, fileID string) error
}

type docFetcher interface {
	Document(ctx context.Context, ref string) ([]DraftFile, error)
}

// docArchives is what the cache needs of the requests' archives: the bytes of
// a laid-out file 1C lists without them, and the unpacking of an archive
// attached in 1C.
type docArchives interface {
	AutoBlob(ctx context.Context, ref, sha string) ([]byte, bool, error)
	FromOneC(ctx context.Context, ref string, got []DraftFile)
}

// DocCache serves a request's invoice files: from the copy kept here while the
// request has not changed, otherwise from 1C, keeping the answer.
type DocCache struct {
	manifests docManifests
	blobs     docBlobs
	onec      docFetcher
	archives  docArchives
	now       func() time.Time
	locks     sync.Map
}

// WithArchives fills the files OpsCore laid out of archives, and unpacks an
// archive a request made in 1C carries.
func (c *DocCache) WithArchives(a docArchives) *DocCache {
	c.archives = a
	return c
}

// withAuto gives each laid-out file its bytes from the archive's copy; one
// the copy no longer has (or never had) is left out. A manual archive of a
// request made in 1C starts its unpacking.
func (c *DocCache) withAuto(ctx context.Context, ref string, got []DraftFile) ([]DraftFile, error) {
	if c.archives == nil {
		out := got[:0:0]
		for _, f := range got {
			if f.Origin != OriginAuto {
				out = append(out, f)
			}
		}
		return out, nil
	}
	c.archives.FromOneC(ctx, ref, got)
	out := make([]DraftFile, 0, len(got))
	for _, f := range got {
		if f.Origin == OriginAuto && len(f.Data) == 0 {
			data, ok, err := c.archives.AutoBlob(ctx, ref, f.SHA256)
			if err != nil {
				return nil, err
			}
			if !ok {
				slog.Warn("paymentreq.doc_auto_missing", "ref", ref, "sha256", f.SHA256)
				continue
			}
			f.Data = data
		}
		out = append(out, f)
	}
	return out, nil
}

// NewDocCache wires the cache.
func NewDocCache(m docManifests, b docBlobs, onec docFetcher) *DocCache {
	return &DocCache{manifests: m, blobs: b, onec: onec, now: func() time.Time { return time.Now().UTC() }}
}

func (c *DocCache) lock(ref string) func() {
	m, _ := c.locks.LoadOrStore(ref, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Files returns the request's files, calling 1C only when nothing is kept for
// the request as it stands. A request 1C does not know has no files.
func (c *DocCache) Files(ctx context.Context, q Request) (DocManifest, error) {
	unlock := c.lock(q.Ref)
	defer unlock()
	prev, err := c.manifests.Manifest(ctx, q.Ref)
	switch {
	case err == nil && prev.Stamp == docStamp(q):
		return prev, nil
	case err != nil && !errors.Is(err, ErrNotFound):
		return DocManifest{}, err
	}
	got, err := c.onec.Document(ctx, q.Ref)
	var oe *OneCError
	if errors.As(err, &oe) && oe.Code == "NOT_FOUND" {
		got, err = nil, nil
	}
	if err != nil {
		return DocManifest{}, err
	}
	if got, err = c.withAuto(ctx, q.Ref, got); err != nil {
		return DocManifest{}, err
	}
	return c.store(ctx, q, prev, got)
}

// Put keeps files the automatic check has just read from 1C for the request,
// unless a newer version of the request is kept already: a check runs for
// minutes on the request as it was when it started.
func (c *DocCache) Put(ctx context.Context, q Request, got []DraftFile) error {
	unlock := c.lock(q.Ref)
	defer unlock()
	prev, err := c.manifests.Manifest(ctx, q.Ref)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err == nil && prev.StampAt.After(docStampAt(q)) {
		return nil
	}
	if got, err = c.withAuto(ctx, q.Ref, got); err != nil {
		return err
	}
	_, err = c.store(ctx, q, prev, got)
	return err
}

// Stream writes one kept file's bytes.
func (c *DocCache) Stream(ctx context.Context, f DocFile, w io.Writer) error {
	return c.blobs.StreamBlob(ctx, f.FileID, w)
}

// store replaces the kept copy. A file already kept with the same bytes and
// name keeps its blob. It runs to the end when the viewer who asked leaves:
// the copy is for the next look, and a half-written one would leave blobs
// nothing points at.
func (c *DocCache) store(ctx context.Context, q Request, prev DocManifest, got []DraftFile) (DocManifest, error) {
	ctx = context.WithoutCancel(ctx)
	kept := make(map[string]DocFile, len(prev.Files))
	for _, f := range prev.Files {
		kept[f.SHA256+"|"+f.Name] = f
	}
	m := DocManifest{Ref: q.Ref, Stamp: docStamp(q), StampAt: docStampAt(q), FetchedAt: c.now(), Files: make([]DocFile, 0, len(got))}
	var written []string
	reuse := map[string]bool{}
	for _, g := range got {
		f, data := docFileOf(g)
		if old, ok := kept[f.SHA256+"|"+f.Name]; ok && !reuse[old.FileID] {
			reuse[old.FileID] = true
			old.Kind, old.Origin = f.Kind, f.Origin
			m.Files = append(m.Files, old)
			continue
		}
		f.FileID = uuid.NewString()
		if err := c.blobs.PutBlob(ctx, q.Ref, f, data); err != nil {
			c.drop(ctx, written)
			return DocManifest{}, err
		}
		written = append(written, f.FileID)
		m.Files = append(m.Files, f)
	}
	if err := c.manifests.SaveManifest(ctx, m); err != nil {
		c.drop(ctx, written)
		return DocManifest{}, err
	}
	var stale []string
	for _, f := range prev.Files {
		if !reuse[f.FileID] {
			stale = append(stale, f.FileID)
		}
	}
	c.drop(ctx, stale)
	return m, nil
}

func (c *DocCache) drop(ctx context.Context, ids []string) {
	for _, id := range ids {
		if err := c.blobs.DeleteBlob(ctx, id); err != nil {
			slog.Warn("paymentreq.doc_blob_delete_failed", "file", id, "err", err)
		}
	}
}

// docFileOf decides what a file from 1C is kept as: its type from its bytes,
// and a signature container (.p7s) unpacked to the document it signs, so that
// the browser can show it. Bytes nothing here recognises are kept for download.
func docFileOf(g DraftFile) (DocFile, []byte) {
	name, data := strings.TrimSpace(g.Name), g.Data
	if name == "" {
		name = "document"
	}
	mime := files.DetectStored(data, name)
	if mime == files.MimeSigned {
		if inner, err := signedcms.Unwrap(data); err == nil {
			data = inner
			if strings.EqualFold(path.Ext(name), ".p7s") {
				name = strings.TrimSuffix(name, path.Ext(name))
			}
			mime = files.DetectStored(data, name)
		}
	}
	if mime == "" || mime == files.MimeSigned {
		mime = "application/octet-stream"
	}
	sum := sha256.Sum256(data)
	return DocFile{
		Name: name, Mime: mime, Size: int64(len(data)),
		Source: docSource(g.Source), Kind: g.Kind, Origin: g.Origin, SHA256: hex.EncodeToString(sum[:]),
	}, data
}

func docSource(s string) string {
	s = strings.ToLower(s)
	if strings.Contains(s, "basis") || strings.Contains(s, "основ") {
		return DocSourceBasis
	}
	return DocSourceFile
}

// docViewable is what the page shows in place rather than offers to download.
func docViewable(mime string) bool {
	switch mime {
	case "application/pdf", "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

// DocRepo keeps the manifests (payment_request_files) and the blobs (files,
// scope payment_request).
type DocRepo struct {
	coll  *mongo.Collection
	files *files.Repo
}

// NewDocRepo wires the store.
func NewDocRepo(db *mongo.Database, fr *files.Repo) *DocRepo {
	return &DocRepo{coll: db.Collection("payment_request_files"), files: fr}
}

// Manifest returns the copy kept for ref, ErrNotFound when there is none.
func (r *DocRepo) Manifest(ctx context.Context, ref string) (DocManifest, error) {
	var m DocManifest
	err := r.coll.FindOne(ctx, bson.M{"_id": ref}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return DocManifest{}, ErrNotFound
	}
	return m, err
}

// SaveManifest replaces the copy kept for the request.
func (r *DocRepo) SaveManifest(ctx context.Context, m DocManifest) error {
	_, err := r.coll.ReplaceOne(ctx, bson.M{"_id": m.Ref}, m, options.Replace().SetUpsert(true))
	return err
}

// PutBlob stores one file's bytes under f.FileID.
func (r *DocRepo) PutBlob(ctx context.Context, ref string, f DocFile, data []byte) error {
	row := files.File{
		ID: f.FileID, Name: f.Name, MimeType: f.Mime, SizeBytes: f.Size,
		UploadedBy: docUploader, UploadedAt: time.Now().UTC(),
		Scope: files.ScopePaymentRequest, ScopeRef: ref,
	}
	if int64(len(data)) > files.InlineMaxBytes {
		_, err := r.files.InsertLarge(ctx, row, bytes.NewReader(data))
		return err
	}
	row.Data = data
	return r.files.Insert(ctx, row)
}

// StreamBlob writes a stored file's bytes.
func (r *DocRepo) StreamBlob(ctx context.Context, fileID string, w io.Writer) error {
	f, err := r.files.Get(ctx, fileID)
	if err != nil {
		return err
	}
	return r.files.StreamTo(ctx, f, w)
}

// DeleteBlob removes a stored file.
func (r *DocRepo) DeleteBlob(ctx context.Context, fileID string) error {
	return r.files.Delete(ctx, fileID)
}

// WithDocs serves the requests' invoice files.
func (h *Handler) WithDocs(c *DocCache) *Handler {
	h.docs = c
	return h
}

// docRow is one file in the list the page reads.
type docRow struct {
	N int `json:"n"`
	DocFile
	Viewable bool `json:"viewable"`
}

// docFiles answers the files of the request at hand, or the reason there are none
// to give; false means the answer is written.
func (h *Handler) docFiles(w http.ResponseWriter, r *http.Request) (DocManifest, bool) {
	_, q, ok := h.visible(w, r)
	if !ok {
		return DocManifest{}, false
	}
	if h.docs == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "onec_disabled", "1C is not connected", nil)
		return DocManifest{}, false
	}
	m, err := h.docs.Files(r.Context(), q)
	switch {
	case err == nil:
		return m, true
	case errors.Is(err, ErrOneCDisabled):
		httpx.Error(w, http.StatusServiceUnavailable, "onec_disabled", "1C is not connected", nil)
	case errors.Is(err, ErrOneCTooLarge):
		slog.Warn("paymentreq.doc_too_large", "ref", q.Ref, "err", err)
		httpx.Error(w, http.StatusBadGateway, "onec_too_large", "1C's answer is over the limit", nil)
	case r.Context().Err() != nil:
		// The viewer left; nobody reads the answer.
	case errors.Is(err, ErrOneCUnavailable), errors.As(err, new(*OneCError)):
		slog.Warn("paymentreq.doc_unavailable", "ref", q.Ref, "err", err)
		httpx.Error(w, http.StatusBadGateway, "onec_unavailable", "1C did not answer",
			map[string]string{"reason": onecReason(err)})
	default:
		slog.Error("paymentreq.doc_failed", "ref", q.Ref, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
	}
	return DocManifest{}, false
}

// Files lists the request's invoice files (GET /payment-requests/{ref}/files).
func (h *Handler) Files(w http.ResponseWriter, r *http.Request) {
	m, ok := h.docFiles(w, r)
	if !ok {
		return
	}
	rows := make([]docRow, len(m.Files))
	for i, f := range m.Files {
		rows[i] = docRow{N: i, DocFile: f, Viewable: docViewable(f.Mime)}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"files": rows, "fetchedAt": m.FetchedAt})
}

// File sends one of them (GET /payment-requests/{ref}/files/{n}), inline;
// ?download=1 asks for the save dialog.
func (h *Handler) File(w http.ResponseWriter, r *http.Request) {
	m, ok := h.docFiles(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(httpx.PathParam(r, "n"))
	if err != nil || n < 0 || n >= len(m.Files) {
		httpx.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
		return
	}
	// Read whole before answering: a newer copy may have replaced this blob
	// since the list was read, and a 200 with a short body would read as a
	// broken file. Then the list is read again, once. 1C's answer is capped
	// at a few megabytes, so the file fits in memory.
	var body bytes.Buffer
	err = h.docs.Stream(r.Context(), m.Files[n], &body)
	if errors.Is(err, files.ErrNotFound) {
		if m, ok = h.docFiles(w, r); !ok {
			return
		}
		if n >= len(m.Files) {
			httpx.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
			return
		}
		body.Reset()
		err = h.docs.Stream(r.Context(), m.Files[n], &body)
	}
	if err != nil {
		slog.Warn("paymentreq.doc_stream_failed", "ref", m.Ref, "file", m.Files[n].FileID, "err", err)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "read failed", nil)
		return
	}
	f := m.Files[n]
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" || !docViewable(f.Mime) {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", f.Mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(body.Len()))
	w.Header().Set("Content-Disposition", files.ContentDisposition(disposition, f.Name))
	w.Header().Set("Cache-Control", "private, no-cache")
	_, _ = w.Write(body.Bytes())
}
