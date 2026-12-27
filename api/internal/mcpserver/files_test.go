package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type fakeFiles struct {
	scope, ref, name string
	content          []byte
	err              error
}

func (f *fakeFiles) Attach(_ context.Context, _ *httpx.Claims, scope, ref, name string, content []byte) (AttachedFile, error) {
	f.scope, f.ref, f.name, f.content = scope, ref, name, content
	if f.err != nil {
		return AttachedFile{}, f.err
	}
	return AttachedFile{ID: "f1", Name: name, MimeType: "text/plain", SizeBytes: int64(len(content)), UploadedBy: "ops@example.com"}, nil
}

func (f *fakeFiles) List(_ context.Context, _ *httpx.Claims, scope, ref string) ([]AttachedFile, error) {
	f.scope, f.ref = scope, ref
	if f.err != nil {
		return nil, f.err
	}
	return []AttachedFile{{ID: "f1", Name: "a.md", MimeType: "text/plain", SizeBytes: 3, UploadedAt: time.Now()}}, nil
}

func fileTools(f *fakeFiles) *Tools {
	return NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).WithProjects(projectFixture()).WithFiles(f)
}

func TestAttachFileToProject(t *testing.T) {
	f := &fakeFiles{}
	e := fileTools(f).AttachFile(callerCtx("ops@example.com", "Ops"), AttachFileIn{
		Project: "Табель", Name: " docs/ТЗ анализ.md ", Text: "привет",
	})
	if e.Error != "" {
		t.Fatalf("error = %s: %s", e.Error, e.Hint)
	}
	if f.scope != fileScopeProject || f.ref != "pj2" {
		t.Errorf("parent = %s %s, want project pj2", f.scope, f.ref)
	}
	if f.name != "ТЗ анализ.md" || string(f.content) != "привет" {
		t.Errorf("name = %q, content = %q", f.name, f.content)
	}
	if e.Key != "f1" || e.Type != TypeFile || e.Name != "ТЗ анализ.md" || e.Meta["sizeBytes"] != "12" {
		t.Errorf("envelope = %+v", e)
	}
}

func TestAttachFileToTaskDecodesBase64(t *testing.T) {
	f := &fakeFiles{}
	raw := []byte{0x25, 0x50, 0x44, 0x46, 0x00, 0xff}
	e := fileTools(f).AttachFile(callerCtx("ops@example.com", "Ops"), AttachFileIn{
		Task: workFixtureTaskID(t), Name: "a.pdf", ContentBase64: base64.StdEncoding.EncodeToString(raw),
	})
	if e.Error != "" {
		t.Fatalf("error = %s: %s", e.Error, e.Hint)
	}
	if f.scope != fileScopeTask || f.ref != workFixtureTaskID(t) || string(f.content) != string(raw) {
		t.Errorf("scope = %s, ref = %s, content = %v", f.scope, f.ref, f.content)
	}
}

func TestAttachFileBadInput(t *testing.T) {
	task := workFixtureTaskID(t)
	big := strings.Repeat("x", maxAttachBytes+1)
	for name, in := range map[string]AttachFileIn{
		"no parent":    {Name: "a.md", Text: "x"},
		"two parents":  {Task: task, Project: "p", Name: "a.md", Text: "x"},
		"none project": {Project: "none", Name: "a.md", Text: "x"},
		"no name":      {Task: task, Text: "x"},
		"dots name":    {Task: task, Name: "..", Text: "x"},
		"no content":   {Task: task, Name: "a.md"},
		"two contents": {Task: task, Name: "a.md", Text: "x", ContentBase64: "eA=="},
		"bad base64":   {Task: task, Name: "a.md", ContentBase64: "не base64"},
		"big text":     {Task: task, Name: "a.md", Text: big},
		"big base64":   {Task: task, Name: "a.md", ContentBase64: base64.StdEncoding.EncodeToString([]byte(big))},
	} {
		f := &fakeFiles{}
		e := fileTools(f).AttachFile(callerCtx("ops@example.com", "Ops"), in)
		if e.Error != ErrBadInput {
			t.Errorf("%s: error = %q (%s), want %s", name, e.Error, e.Hint, ErrBadInput)
		}
		if f.scope != "" {
			t.Errorf("%s: reached the store", name)
		}
	}
}

// The cap is on the file, not on its encoded form.
func TestAttachFileAtCap(t *testing.T) {
	f := &fakeFiles{}
	exact := []byte(strings.Repeat("x", maxAttachBytes))
	e := fileTools(f).AttachFile(callerCtx("ops@example.com", "Ops"), AttachFileIn{
		Task: workFixtureTaskID(t), Name: "a.md", ContentBase64: base64.StdEncoding.EncodeToString(exact),
	})
	if e.Error != "" || len(f.content) != maxAttachBytes {
		t.Fatalf("error = %s: %s, stored %d", e.Error, e.Hint, len(f.content))
	}
}

func TestAttachFileRefusals(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&WriteError{Status: http.StatusForbidden, Code: "forbidden", Message: "cannot attach to this parent"}, ErrForbidden},
		{&WriteError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_mime", Message: "file type not allowed"}, ErrRejected},
		{&WriteError{Status: http.StatusNotFound, Code: "not_found", Message: "x"}, ErrNotFound},
		{errors.New("boom"), ErrUnavailable},
	} {
		e := fileTools(&fakeFiles{err: tc.err}).AttachFile(callerCtx("ops@example.com", "Ops"), AttachFileIn{
			Task: workFixtureTaskID(t), Name: "a.md", Text: "x",
		})
		if e.Error != tc.want {
			t.Errorf("%v: error = %s, want %s", tc.err, e.Error, tc.want)
		}
	}
}

func TestListFiles(t *testing.T) {
	f := &fakeFiles{}
	e := fileTools(f).ListFiles(callerCtx("ops@example.com", "Ops"), workFixtureTaskID(t), "")
	if e.Error != "" || e.Numbers["total"] != 1 || e.List[0]["name"] != "a.md" {
		t.Fatalf("envelope = %+v", e)
	}
	if e := fileTools(f).ListFiles(callerCtx("ops@example.com", "Ops"), "", ""); e.Error != ErrBadInput {
		t.Errorf("no parent: error = %s", e.Error)
	}
	if e := NewTools(fixtureService(), "https://ops.test").ListFiles(callerCtx("ops@example.com", "Ops"), "T1", ""); e.Error != ErrUnavailable {
		t.Errorf("not wired: error = %s", e.Error)
	}
}

// A file at the cap must pass the whole /mcp stack: nothing between the HTTP
// request and the tool may trim or refuse a large call.
func TestAttachFileOverHTTPAtCap(t *testing.T) {
	f := &fakeFiles{}
	h := NewMCPHandler(fixtureTools().WithTasks(workFixture()).WithTaskWriter(newFakeWriter(), nil).WithProjects(projectFixture()).WithFiles(f))
	args, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "attach_file", "arguments": map[string]any{
			"project": "Табель", "name": "a.md",
			"contentBase64": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", maxAttachBytes))),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewReader(args))
	req = req.WithContext(callerCtx("ops@example.com", "Ops"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %.300s", rec.Code, rec.Body.String())
	}
	if len(f.content) != maxAttachBytes || f.ref != "pj2" {
		t.Fatalf("stored %d bytes on %q, body = %.300s", len(f.content), f.ref, rec.Body.String())
	}
}

// A task the fixture lets the test caller see.
func workFixtureTaskID(t *testing.T) string {
	t.Helper()
	e := NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).ListWorkTasks(callerCtx("ops@example.com", "Ops"), WorkTaskFilter{Lens: "visible", Status: "all"})
	if e.Error != "" || len(e.List) == 0 {
		t.Fatalf("fixture has no visible task: %+v", e)
	}
	return e.List[0]["key"].(string)
}
