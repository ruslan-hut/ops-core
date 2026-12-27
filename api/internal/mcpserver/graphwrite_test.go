package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// fakeGraphWriter records the replayed REST calls and answers from a script.
type fakeGraphWriter struct {
	calls  []string
	bodies []map[string]any
	fail   *WriteError
	reply  string
}

func (f *fakeGraphWriter) Do(_ context.Context, _ *httpx.Claims, method, path string, body any) (json.RawMessage, error) {
	f.calls = append(f.calls, method+" "+path)
	var m map[string]any
	if body != nil {
		raw, _ := json.Marshal(body)
		_ = json.Unmarshal(raw, &m)
	}
	f.bodies = append(f.bodies, m)
	if f.fail != nil {
		return nil, f.fail
	}
	if f.reply == "" {
		return json.RawMessage(`{}`), nil
	}
	return json.RawMessage(f.reply), nil
}

func editorCtx() context.Context {
	return httpx.WithClaims(context.Background(), &httpx.Claims{Email: "editor@x", Name: "Editor", GraphEditor: true})
}

func TestGraphWriteToolsOptIn(t *testing.T) {
	if n := len(fixtureTools().Definitions()); n != 15 {
		t.Fatalf("without writer: %d tools, want 15", n)
	}
	tl := fixtureTools().WithGraphWriter(&fakeGraphWriter{})
	if n := len(tl.Definitions()); n != 30 {
		t.Fatalf("with writer: %d tools, want 30", n)
	}
}

func TestLinkDocumentReplaysAndReturnsTheTask(t *testing.T) {
	w := &fakeGraphWriter{}
	tl := fixtureTools().WithGraphWriter(w)
	e := tl.Call(editorCtx(), "link_document", json.RawMessage(`{"document":"R003","task":"T0003","class":"describes","why":"тест"}`))
	if e.Error != "" {
		t.Fatalf("link_document: %+v", e)
	}
	if len(w.calls) != 1 || w.calls[0] != "POST /graph/edges" || w.bodies[0]["class"] != "describes" || w.bodies[0]["r"] != "reg" {
		t.Errorf("replay: %v %v", w.calls, w.bodies)
	}
	if e.Type != "task" || e.Numbers["matches"] != 1 {
		t.Errorf("reply should be the task card: %+v", e)
	}
}

func TestUnlinkAndSetClassFindTheEdge(t *testing.T) {
	w := &fakeGraphWriter{}
	tl := fixtureTools().WithGraphWriter(w)
	ctx := editorCtx()
	e := tl.Call(ctx, "set_link_class", json.RawMessage(`{"document":"R002","task":"T0001","class":"concerns"}`))
	if e.Error != "" || len(w.calls) != 1 || !strings.HasPrefix(w.calls[0], "PATCH /graph/edges/GE") {
		t.Errorf("set_link_class: %+v %v", e, w.calls)
	}
	e = tl.Call(ctx, "unlink_document", json.RawMessage(`{"document":"R002","task":"T0003"}`))
	if e.Error != ErrNotFound {
		t.Errorf("no such link must be E-NOT-FOUND without a replay: %+v %v", e, w.calls)
	}
}

func TestGraphWriteRefusalsMap(t *testing.T) {
	ctx := editorCtx()
	forbidden := fixtureTools().WithGraphWriter(&fakeGraphWriter{fail: &WriteError{Status: http.StatusForbidden, Code: "forbidden", Message: "graph editor grant required"}})
	if e := forbidden.Call(ctx, "add_defect", json.RawMessage(`{"key":"оунер","object":"P002","text":"x","effect":"y"}`)); e.Error != ErrForbidden {
		t.Errorf("403 → %s", e.Error)
	}
	rejected := fixtureTools().WithGraphWriter(&fakeGraphWriter{fail: &WriteError{Status: http.StatusConflict, Code: "duplicate_edge", Message: "exists"}})
	if e := rejected.Call(ctx, "link_concept", json.RawMessage(`{"document":"R001","concept":"C001","relation":"defines"}`)); e.Error != ErrRejected || !strings.Contains(e.Hint, "duplicate_edge") {
		t.Errorf("409 → %+v", e)
	}
	if e := rejected.Call(ctx, "link_concept", json.RawMessage(`{"document":"R001","concept":"C001","relation":"uses"}`)); e.Error != ErrBadInput {
		t.Errorf("bad relation → %s", e.Error)
	}
	anon := fixtureTools().WithGraphWriter(&fakeGraphWriter{})
	if e := anon.Call(context.Background(), "resolve_defect", json.RawMessage(`{"id":"DFaaaaaa","resolution":"done"}`)); e.Error != ErrUnavailable {
		t.Errorf("no claims → %s", e.Error)
	}
}

func TestSetProcessOwnerResolvesThePosition(t *testing.T) {
	w := &fakeGraphWriter{}
	tl := fixtureTools().WithGraphWriter(w)
	e := tl.Call(editorCtx(), "set_process_owner", json.RawMessage(`{"process":"P002","position":"Маркетолог"}`))
	if e.Error != "" {
		t.Fatalf("set_process_owner: %+v", e)
	}
	owner, _ := w.bodies[0]["owner"].(map[string]any)
	if owner["raw"] != "Маркетолог" {
		t.Errorf("owner body: %v", w.bodies[0])
	}
	if !strings.HasPrefix(w.calls[0], "PATCH /graph/node/PC") {
		t.Errorf("path: %v", w.calls)
	}
}
