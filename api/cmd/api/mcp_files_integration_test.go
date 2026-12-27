package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
)

type allowParent struct{ allow bool }

func (a allowParent) CanReadParent(context.Context, *httpx.Claims, string, string) bool {
	return a.allow
}
func (a allowParent) CanAttachToParent(context.Context, *httpx.Claims, string, string) bool {
	return a.allow
}
func (allowParent) ResolveParentTaskID(context.Context, string, string) string { return "" }

// The replay against the real upload handler and repo: a disposable MongoDB,
// set OPSCORE_TEST_MONGO_URI to run. Works in a uniquely named database and
// drops it afterwards.
func TestMCPFileStoreRealHandler(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("mcpfiles_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	repo := files.NewRepo(db)
	s := newMCPFileStore(files.NewHandler(repo, allowParent{allow: true}))
	ctx := context.Background()
	claims := &httpx.Claims{Email: "ops@x"}

	// Markdown with a BOM and a Cyrillic name, the case that started this.
	md := "\xef\xbb\xbf# ТЗ\n\n| a | b |\n"
	f, err := s.Attach(ctx, claims, files.ScopeProject, "pj1", "ТЗ (B2B).md", []byte(md))
	if err != nil {
		t.Fatal(err)
	}
	if f.ID == "" || f.Name != "ТЗ (B2B).md" || f.MimeType != "text/plain" || f.SizeBytes != int64(len(md)) || f.UploadedBy != "ops@x" {
		t.Fatalf("file = %+v", f)
	}

	pdf := []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	if p, err := s.Attach(ctx, claims, files.ScopeProject, "pj1", "a.pdf", pdf); err != nil || p.MimeType != "application/pdf" {
		t.Fatalf("pdf = %+v, err = %v", p, err)
	}

	var we *mcpserver.WriteError
	_, err = s.Attach(ctx, claims, files.ScopeProject, "pj1", "a.zip", []byte("PK\x03\x04\x00\x00\x00\x00"))
	if !errors.As(err, &we) || we.Status != 415 || we.Code != "unsupported_mime" {
		t.Fatalf("zip err = %#v", err)
	}

	// A real workbook passes the same route the plain zip above doesn't, and
	// reads back as cells, under the same rights as the file.
	wbFile := excelize.NewFile()
	defer wbFile.Close()
	_ = wbFile.SetCellValue("Sheet1", "A1", "Назва")
	wbBuf, err := wbFile.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	wb, err := s.Attach(ctx, claims, files.ScopeProject, "pj1", "Звіт.xlsx", wbBuf.Bytes())
	if err != nil || wb.MimeType != files.MimeXLSX {
		t.Fatalf("workbook = %+v, err = %v", wb, err)
	}
	readSheets := func(h *files.Handler, id string) *httptest.ResponseRecorder {
		r := chi.NewRouter()
		r.Get("/files/{id}/sheets", h.Sheets)
		req := httptest.NewRequest(http.MethodGet, "/files/"+id+"/sheets", nil)
		req = req.WithContext(httpx.WithClaims(ctx, claims))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	allowed := files.NewHandler(repo, allowParent{allow: true})
	if rec := readSheets(allowed, wb.ID); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Назва") {
		t.Fatalf("sheets = %d %s", rec.Code, rec.Body.String())
	}
	if rec := readSheets(files.NewHandler(repo, allowParent{}), wb.ID); rec.Code != http.StatusForbidden {
		t.Fatalf("sheets without rights = %d", rec.Code)
	}
	if rec := readSheets(allowed, f.ID); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("sheets of a text file = %d", rec.Code)
	}
	if rec := readSheets(allowed, "nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("sheets of nothing = %d", rec.Code)
	}

	// A Word document passes the same route and reads back as sections.
	doc, err := s.Attach(ctx, claims, files.ScopeProject, "pj1", "Бриф.docx", docxBytes(t))
	if err != nil || doc.MimeType != files.MimeDOCX {
		t.Fatalf("docx = %+v, err = %v", doc, err)
	}
	readDocument := func(h *files.Handler, id string) *httptest.ResponseRecorder {
		r := chi.NewRouter()
		r.Get("/files/{id}/document", h.Document)
		req := httptest.NewRequest(http.MethodGet, "/files/"+id+"/document", nil)
		req = req.WithContext(httpx.WithClaims(ctx, claims))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	previewer := func(data []byte) (any, error) { return documents.PreviewDOCX(data) }
	allowedDoc := files.NewHandler(repo, allowParent{allow: true}).WithDocumentPreview(previewer)
	if rec := readDocument(allowedDoc, doc.ID); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Бриф проєкту") {
		t.Fatalf("document = %d %s", rec.Code, rec.Body.String())
	}
	if rec := readDocument(files.NewHandler(repo, allowParent{}).WithDocumentPreview(previewer), doc.ID); rec.Code != http.StatusForbidden {
		t.Fatalf("document without rights = %d", rec.Code)
	}
	if rec := readDocument(allowedDoc, wb.ID); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("document of a workbook = %d", rec.Code)
	}
	if rec := readSheets(allowed, doc.ID); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("sheets of a document = %d", rec.Code)
	}
	// Every slot was given back: more reads than slots still answer.
	for range 4 {
		if rec := readDocument(allowedDoc, doc.ID); rec.Code != http.StatusOK {
			t.Fatalf("repeated document read = %d", rec.Code)
		}
	}

	listed, err := s.List(ctx, claims, files.ScopeProject, "pj1")
	if err != nil || len(listed) != 4 {
		t.Fatalf("list = %+v, err = %v", listed, err)
	}

	refused := newMCPFileStore(files.NewHandler(repo, allowParent{}))
	_, err = refused.Attach(ctx, claims, files.ScopeProject, "pj1", "a.md", []byte("x"))
	if !errors.As(err, &we) || we.Status != 403 {
		t.Fatalf("no rights err = %#v", err)
	}
}

// docxBytes is the smallest Word document Word itself would open.
func docxBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"[Content_Types].xml": `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
		"word/document.xml": `<?xml version="1.0"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Бриф проєкту</w:t></w:r></w:p>
</w:body></w:document>`,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A payment request draft hears of a file going before it goes, and a draft
// that cannot drop its reading keeps the file too.
func TestDeletingADraftFileTellsTheDraft(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("draftfiles_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	repo := files.NewRepo(db)
	var told []string
	fail := false
	h := files.NewHandler(repo, allowParent{allow: true}).WithDraftFileRemoved(func(_ context.Context, id, _ string) error {
		told = append(told, id)
		if fail {
			return errors.New("down")
		}
		return nil
	})
	ctx := context.Background()
	claims := &httpx.Claims{Email: "ops@x"}
	pdf := []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	s := newMCPFileStore(h)
	del := func(id string) int {
		r := chi.NewRouter()
		r.Delete("/files/{id}", h.Delete)
		req := httptest.NewRequest(http.MethodDelete, "/files/"+id, nil).WithContext(httpx.WithClaims(ctx, claims))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	a, err := s.Attach(ctx, claims, files.ScopePaymentRequestDraft, "d1", "a.pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	fail = true
	if code := del(a.ID); code != http.StatusInternalServerError {
		t.Fatalf("failing draft: %d", code)
	}
	if _, err := repo.Get(ctx, a.ID); err != nil {
		t.Fatalf("the file must stay when the draft could not drop its reading: %v", err)
	}
	fail = false
	if code := del(a.ID); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if len(told) != 2 || told[0] != "d1" || told[1] != "d1" {
		t.Fatalf("told %v", told)
	}

	// Another scope's file is no draft's business.
	p, err := s.Attach(ctx, claims, files.ScopeProject, "pj1", "b.pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	if code := del(p.ID); code != http.StatusNoContent || len(told) != 2 {
		t.Fatalf("project file: %d, told %v", code, told)
	}
}
