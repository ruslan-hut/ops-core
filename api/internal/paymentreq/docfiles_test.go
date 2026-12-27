package paymentreq

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

var (
	docPDF = []byte("%PDF-1.4 invoice\n")
	docPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
)

type memDocs struct {
	mu        sync.Mutex
	manifests map[string]DocManifest
	blobs     map[string][]byte
	putErr    error
}

func newMemDocs() *memDocs {
	return &memDocs{manifests: map[string]DocManifest{}, blobs: map[string][]byte{}}
}

func (m *memDocs) Manifest(_ context.Context, ref string) (DocManifest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	got, ok := m.manifests[ref]
	if !ok {
		return DocManifest{}, ErrNotFound
	}
	return got, nil
}

func (m *memDocs) SaveManifest(_ context.Context, d DocManifest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.manifests[d.Ref] = d
	return nil
}

func (m *memDocs) PutBlob(_ context.Context, _ string, f DocFile, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.putErr != nil {
		return m.putErr
	}
	m.blobs[f.FileID] = append([]byte(nil), data...)
	return nil
}

func (m *memDocs) StreamBlob(_ context.Context, id string, w io.Writer) error {
	m.mu.Lock()
	b, ok := m.blobs[id]
	m.mu.Unlock()
	if !ok {
		return files.ErrNotFound
	}
	_, err := w.Write(b)
	return err
}

func (m *memDocs) DeleteBlob(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.blobs, id)
	return nil
}

type fakeDocument struct {
	files []DraftFile
	err   error
	calls int
}

func (f *fakeDocument) Document(context.Context, string) ([]DraftFile, error) {
	f.calls++
	return f.files, f.err
}

func docRouter(v Viewer, store *fakeStore, cache *DocCache) http.Handler {
	h := NewHandler(store, fixedViewer{v: v}, fakePeople{}, fakeUnits{})
	if cache != nil {
		h.WithDocs(cache)
	}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			c := &httpx.Claims{UserID: "u", Email: "viewer@x"}
			next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(), c)))
		})
	})
	r.Get("/payment-requests/{ref}/files", h.Files)
	r.Get("/payment-requests/{ref}/files/{n}", h.File)
	return r
}

func TestDocFilesFollowTheRequestsAccess(t *testing.T) {
	src := &fakeDocument{files: []DraftFile{{Name: "a.pdf", Data: docPDF}}}
	cache := NewDocCache(newMemDocs(), newMemDocs(), src)
	tests := []struct {
		name string
		v    Viewer
		path string
		want int
	}{
		{"author's own", Viewer{EmployeeRef: "author", Granted: true}, "/payment-requests/r1/files", http.StatusOK},
		{"someone else's", Viewer{EmployeeRef: "author", Granted: true}, "/payment-requests/r2/files", http.StatusNotFound},
		{"someone else's bytes", Viewer{EmployeeRef: "author", Granted: true}, "/payment-requests/r2/files/0", http.StatusNotFound},
		{"unknown ref", Viewer{ViewAll: true}, "/payment-requests/nope/files", http.StatusNotFound},
		{"finance", Viewer{ViewAll: true}, "/payment-requests/r2/files", http.StatusOK},
		{"chief of the unit", Viewer{EmployeeRef: "boss", Scope: []string{"u2"}}, "/payment-requests/r2/files/0", http.StatusOK},
		{"chief elsewhere", Viewer{EmployeeRef: "boss", Scope: []string{"u9"}}, "/payment-requests/r2/files/0", http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := src.calls
			rec, _ := call(t, docRouter(tc.v, sectionStore(), cache), http.MethodGet, tc.path, "")
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
			if tc.want == http.StatusNotFound && src.calls != before {
				t.Error("1C asked for a request the caller may not see")
			}
		})
	}
}

func TestDocFilesListAndBytes(t *testing.T) {
	src := &fakeDocument{files: []DraftFile{
		{Name: "invoice.pdf", Data: docPDF, Source: "files", Kind: DocKindInvoice},
		{Name: "photo.png", Data: docPNG, Source: "basis", Kind: DocKindPayment},
		{Name: "notes.bin", Data: []byte{0, 1, 2, 3}},
	}}
	router := docRouter(Viewer{ViewAll: true}, sectionStore(), NewDocCache(newMemDocs(), newMemDocs(), src))

	rec, out := call(t, router, http.MethodGet, "/payment-requests/r1/files", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rows := out["files"].([]any)
	want := []struct {
		mime, source, kind string
		viewable           bool
	}{
		{"application/pdf", DocSourceFile, DocKindInvoice, true},
		{"image/png", DocSourceBasis, DocKindPayment, true},
		{"application/octet-stream", DocSourceFile, "", false},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows %v", rows)
	}
	for i, w := range want {
		row := rows[i].(map[string]any)
		kind, _ := row["kind"].(string)
		if row["n"] != float64(i) || row["mimeType"] != w.mime || row["source"] != w.source || kind != w.kind || row["viewable"] != w.viewable {
			t.Errorf("row %d: %v", i, row)
		}
		if row["sha256"] != sha256Hex(src.files[i].Data) {
			t.Errorf("row %d sha256 %v", i, row["sha256"])
		}
		if _, leaked := row["file_id"]; leaked {
			t.Errorf("row %d exposes the store id", i)
		}
	}

	rec, _ = call(t, router, http.MethodGet, "/payment-requests/r1/files/0", "")
	if rec.Code != http.StatusOK || rec.Body.String() != string(docPDF) {
		t.Fatalf("%d %q", rec.Code, rec.Body)
	}
	if ct, cd := rec.Header().Get("Content-Type"), rec.Header().Get("Content-Disposition"); ct != "application/pdf" || !strings.HasPrefix(cd, "inline") {
		t.Errorf("headers %q %q", ct, cd)
	}
	rec, _ = call(t, router, http.MethodGet, "/payment-requests/r1/files/0?download=1", "")
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("download: %q", rec.Header().Get("Content-Disposition"))
	}
	rec, _ = call(t, router, http.MethodGet, "/payment-requests/r1/files/2", "")
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("unknown type is not sent inline: %q", rec.Header().Get("Content-Disposition"))
	}
	for _, n := range []string{"3", "-1", "x"} {
		if rec, _ := call(t, router, http.MethodGet, "/payment-requests/r1/files/"+n, ""); rec.Code != http.StatusNotFound {
			t.Errorf("file %s: %d", n, rec.Code)
		}
	}
	if src.calls != 1 {
		t.Errorf("1C asked %d times for one unchanged request", src.calls)
	}
}

func TestDocCacheRefreshesOnANewVersion(t *testing.T) {
	ctx := context.Background()
	store := newMemDocs()
	src := &fakeDocument{files: []DraftFile{{Name: "a.pdf", Data: docPDF}, {Name: "b.png", Data: docPNG}}}
	c := NewDocCache(store, store, src)
	q := Request{Ref: "r1", ChangedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}

	first, err := c.Files(ctx, q)
	if err != nil || len(first.Files) != 2 {
		t.Fatalf("%v %v", first, err)
	}
	if _, err := c.Files(ctx, q); err != nil || src.calls != 1 {
		t.Fatalf("second look asked 1C: calls %d, err %v", src.calls, err)
	}
	// A push that changes nothing in 1C keeps the copy.
	q.SyncedAt = time.Now()
	if _, err := c.Files(ctx, q); err != nil || src.calls != 1 {
		t.Fatalf("resync without change asked 1C: calls %d", src.calls)
	}

	// The request changed in 1C: the PDF was replaced, the picture stayed.
	q.ChangedAt = q.ChangedAt.Add(time.Hour)
	src.files = []DraftFile{{Name: "a.pdf", Data: []byte("%PDF-1.4 corrected\n")}, {Name: "b.png", Data: docPNG}}
	second, err := c.Files(ctx, q)
	if err != nil || src.calls != 2 {
		t.Fatalf("new version not fetched: calls %d, err %v", src.calls, err)
	}
	if second.Files[0].FileID == first.Files[0].FileID {
		t.Error("a changed file kept its old blob")
	}
	if second.Files[1].FileID != first.Files[1].FileID {
		t.Error("an unchanged file was written again")
	}
	if _, ok := store.blobs[first.Files[0].FileID]; ok {
		t.Error("the replaced file's blob is left behind")
	}
	if len(store.blobs) != 2 {
		t.Errorf("blobs %d", len(store.blobs))
	}
}

func TestDocCacheWithoutChangeDateUsesThePush(t *testing.T) {
	ctx := context.Background()
	store := newMemDocs()
	src := &fakeDocument{files: []DraftFile{{Name: "a.pdf", Data: docPDF}}}
	c := NewDocCache(store, store, src)
	q := Request{Ref: "r1", SyncedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	_, _ = c.Files(ctx, q)
	_, _ = c.Files(ctx, q)
	q.SyncedAt = q.SyncedAt.Add(time.Minute)
	_, _ = c.Files(ctx, q)
	if src.calls != 2 {
		t.Errorf("calls %d", src.calls)
	}
}

func TestDocCacheTakesWhatTheCheckRead(t *testing.T) {
	ctx := context.Background()
	store := newMemDocs()
	src := &fakeDocument{}
	c := NewDocCache(store, store, src)
	q := Request{Ref: "r1", ChangedAt: time.Now()}
	if err := c.Put(ctx, q, []DraftFile{{Name: "a.pdf", Data: docPDF}}); err != nil {
		t.Fatal(err)
	}
	m, err := c.Files(ctx, q)
	if err != nil || len(m.Files) != 1 || src.calls != 0 {
		t.Fatalf("%v %v calls %d", m, err, src.calls)
	}
}

func TestDocFilesWhen1CIsOut(t *testing.T) {
	src := &fakeDocument{err: unavailable(ReasonTimeout, errors.New("deadline"))}
	store := newMemDocs()
	router := docRouter(Viewer{ViewAll: true}, sectionStore(), NewDocCache(store, store, src))

	rec, out := call(t, router, http.MethodGet, "/payment-requests/r1/files", "")
	if rec.Code != http.StatusBadGateway || out["code"] != "onec_unavailable" {
		t.Fatalf("%d %v", rec.Code, out)
	}
	if d, _ := out["details"].(map[string]any); d["reason"] != ReasonTimeout {
		t.Errorf("details %v", out["details"])
	}
	if len(store.manifests) != 0 {
		t.Error("a failed read was kept")
	}

	// Back up: the next look reads it.
	src.err, src.files = nil, []DraftFile{{Name: "a.pdf", Data: docPDF}}
	if rec, _ := call(t, router, http.MethodGet, "/payment-requests/r1/files", ""); rec.Code != http.StatusOK {
		t.Fatalf("after recovery %d", rec.Code)
	}

	// 1C does not know the request: it has no files, which is an answer.
	src2 := &fakeDocument{err: &OneCError{Status: http.StatusNotFound, Code: "NOT_FOUND"}}
	router = docRouter(Viewer{ViewAll: true}, sectionStore(), NewDocCache(newMemDocs(), newMemDocs(), src2))
	rec, out = call(t, router, http.MethodGet, "/payment-requests/r1/files", "")
	if rec.Code != http.StatusOK || len(out["files"].([]any)) != 0 {
		t.Fatalf("%d %v", rec.Code, out)
	}

	// No 1C configured at all.
	router = docRouter(Viewer{ViewAll: true}, sectionStore(), nil)
	if rec, out := call(t, router, http.MethodGet, "/payment-requests/r1/files", ""); rec.Code != http.StatusServiceUnavailable || out["code"] != "onec_disabled" {
		t.Fatalf("%d %v", rec.Code, out)
	}
}

func TestDocCacheFailedWriteLeavesNothing(t *testing.T) {
	store := newMemDocs()
	store.putErr = errors.New("disk")
	c := NewDocCache(store, store, &fakeDocument{files: []DraftFile{{Name: "a.pdf", Data: docPDF}}})
	if _, err := c.Files(context.Background(), Request{Ref: "r1", ChangedAt: time.Now()}); err == nil {
		t.Fatal("no error")
	}
	if len(store.manifests) != 0 || len(store.blobs) != 0 {
		t.Error("partial copy kept")
	}
}

func TestDocFileOfUnwrapsASignature(t *testing.T) {
	data, err := os.ReadFile("../signedcms/testdata/doc.p7s")
	if err != nil {
		t.Fatal(err)
	}
	f, inner := docFileOf(DraftFile{Name: "Рахунок 17.pdf.p7s", Data: data})
	if f.Mime != "application/pdf" || f.Name != "Рахунок 17.pdf" || !strings.HasPrefix(string(inner), "%PDF") || f.Size != int64(len(inner)) {
		t.Fatalf("%+v %q", f, inner)
	}
}

func TestDocRepoRoundTrip(t *testing.T) {
	_, db := testRepo(t)
	ctx := context.Background()
	r := NewDocRepo(db, files.NewRepo(db))
	c := NewDocCache(r, r, &fakeDocument{files: []DraftFile{{Name: "a.pdf", Data: docPDF}}})
	q := Request{Ref: "r1", ChangedAt: time.Now()}
	m, err := c.Files(ctx, q)
	if err != nil || len(m.Files) != 1 {
		t.Fatalf("%v %v", m, err)
	}
	var b strings.Builder
	if err := c.Stream(ctx, m.Files[0], &b); err != nil || b.String() != string(docPDF) {
		t.Fatalf("%q %v", b.String(), err)
	}
	row, err := files.NewRepo(db).Get(ctx, m.Files[0].FileID)
	if err != nil || row.Scope != files.ScopePaymentRequest || row.ScopeRef != "r1" {
		t.Fatalf("%+v %v", row, err)
	}
	again, err := r.Manifest(ctx, "r1")
	if err != nil || again.Stamp != m.Stamp || len(again.Files) != 1 {
		t.Fatalf("%+v %v", again, err)
	}
	q.ChangedAt = q.ChangedAt.Add(time.Hour)
	c = NewDocCache(r, r, &fakeDocument{})
	if _, err := c.Files(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := files.NewRepo(db).Get(ctx, m.Files[0].FileID); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("old blob: %v", err)
	}
}

func TestPipelineKeepsTheFilesItRead(t *testing.T) {
	r := newRig()
	store := newMemDocs()
	r.p.WithDocs(NewDocCache(store, store, &fakeDocument{err: errors.New("must not be called")}))
	r.accept("Утверждено")
	r.run(t, 1)
	m, ok := store.manifests["r1"]
	if !ok || len(m.Files) != 1 || m.Files[0].Name != "invoice.pdf" || m.Stamp != docStamp(r.mirror.q) {
		t.Fatalf("kept %+v", m)
	}
}

func TestDocCacheOlderCheckKeepsTheNewerCopy(t *testing.T) {
	ctx := context.Background()
	store := newMemDocs()
	c := NewDocCache(store, store, &fakeDocument{files: []DraftFile{{Name: "new.pdf", Data: docPDF}}})
	older := Request{Ref: "r1", ChangedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	newer := older
	newer.ChangedAt = newer.ChangedAt.Add(time.Hour)
	if _, err := c.Files(ctx, newer); err != nil {
		t.Fatal(err)
	}
	if err := c.Put(ctx, older, []DraftFile{{Name: "old.pdf", Data: docPDF}}); err != nil {
		t.Fatal(err)
	}
	if m := store.manifests["r1"]; m.Stamp != docStamp(newer) || m.Files[0].Name != "new.pdf" {
		t.Fatalf("kept %+v", m)
	}
}

func TestDocFileReadsTheListAgainWhenItsBlobIsGone(t *testing.T) {
	store := newMemDocs()
	src := &fakeDocument{files: []DraftFile{{Name: "a.pdf", Data: docPDF}}}
	cache := NewDocCache(store, store, src)
	router := docRouter(Viewer{ViewAll: true}, sectionStore(), cache)
	if rec, _ := call(t, router, http.MethodGet, "/payment-requests/r1/files", ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	// A newer copy replaced the blob between the list and this read.
	m := store.manifests["r1"]
	delete(store.blobs, m.Files[0].FileID)
	m.Files[0].FileID = "fresh"
	store.manifests["r1"] = m
	store.blobs["fresh"] = docPDF

	stale := NewDocCache(&staleOnce{memDocs: store, first: DocManifest{Ref: "r1", Stamp: m.Stamp, Files: []DocFile{{FileID: "gone", Name: "a.pdf", Mime: "application/pdf"}}}}, store, src)
	router = docRouter(Viewer{ViewAll: true}, sectionStore(), stale)
	rec, _ := call(t, router, http.MethodGet, "/payment-requests/r1/files/0", "")
	if rec.Code != http.StatusOK || rec.Body.String() != string(docPDF) || rec.Header().Get("Content-Length") != strconv.Itoa(len(docPDF)) {
		t.Fatalf("%d %q %q", rec.Code, rec.Body, rec.Header().Get("Content-Length"))
	}
}

// staleOnce answers an outdated manifest the first time.
type staleOnce struct {
	*memDocs
	first DocManifest
	used  bool
}

func (s *staleOnce) Manifest(ctx context.Context, ref string) (DocManifest, error) {
	if !s.used {
		s.used = true
		return s.first, nil
	}
	return s.memDocs.Manifest(ctx, ref)
}

func TestDocFilesAnswerTooLarge(t *testing.T) {
	src := &fakeDocument{err: fmt.Errorf("%w: more", ErrOneCTooLarge)}
	store := newMemDocs()
	router := docRouter(Viewer{ViewAll: true}, sectionStore(), NewDocCache(store, store, src))
	rec, out := call(t, router, http.MethodGet, "/payment-requests/r1/files", "")
	if rec.Code != http.StatusBadGateway || out["code"] != "onec_too_large" || len(store.manifests) != 0 {
		t.Fatalf("%d %v", rec.Code, out)
	}
}

func TestDocKind(t *testing.T) {
	for in, want := range map[string]string{
		"": "", " ": "", "invoice": DocKindInvoice, "Payment": DocKindPayment,
		"other": DocKindOther, "receipt": DocKindOther,
	} {
		if got := docKind(in); got != want {
			t.Errorf("docKind(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDocCacheTakesANewKindForTheSameFile(t *testing.T) {
	store := newMemDocs()
	src := &fakeDocument{files: []DraftFile{{Name: "a.pdf", Data: docPDF}}}
	cache := NewDocCache(store, store, src)
	q := Request{Ref: "r1", ChangedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	first, err := cache.Files(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	src.files[0].Kind = DocKindPayment
	q.ChangedAt = q.ChangedAt.Add(time.Hour)
	second, err := cache.Files(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if second.Files[0].FileID != first.Files[0].FileID || second.Files[0].Kind != DocKindPayment {
		t.Fatalf("first %+v second %+v", first.Files[0], second.Files[0])
	}
}

func TestDraftFilesRefuseATypeTheRequestDoesNotTake(t *testing.T) {
	_, db := testRepo(t)
	ctx := context.Background()
	repo := files.NewRepo(db)
	put := func(id, draft, mime string, data []byte) {
		t.Helper()
		f := files.File{ID: id, Name: id, MimeType: mime, SizeBytes: int64(len(data)), Data: data,
			Scope: files.ScopePaymentRequestDraft, ScopeRef: draft, UploadedAt: time.Now()}
		if err := repo.Insert(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	put("f1", "d1", "application/pdf", docPDF)
	put("f2", "d1", "image/png", docPNG)
	put("f3", "d2", "application/pdf", docPDF)
	put("f4", "d2", "image/heic", []byte("heic"))

	src := NewFilesSource(repo)
	if got, err := src.DraftFiles(ctx, "d1"); err != nil || len(got) != 2 {
		t.Fatalf("d1: %d files, %v", len(got), err)
	}
	var le *FilesLimitError
	if _, err := src.DraftFiles(ctx, "d2"); !errors.As(err, &le) || le.Code != "bad_type" {
		t.Fatalf("d2: %v", err)
	}
}
