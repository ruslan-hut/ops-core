package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Protocol smoke test: initialize + tools/list + one tools/call over the
// SDK's in-memory transport.
func TestMCPProtocol(t *testing.T) {
	ctx := context.Background()
	srv := newMCPServer(context.Background(), fixtureTools())
	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, serverT, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The 16 knowledge-graph methods as graph_* tools; М-15 is the shared
	// get_document_content, served with the first-schema engine attached.
	if len(tools.Tools) != 15 {
		t.Fatalf("tools = %d, want 15", len(tools.Tools))
	}
	names := make(map[string]bool, len(tools.Tools))
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"graph_whoami", "graph_find", "graph_stats", "graph_process", "graph_position", "graph_document", "graph_coverage", "graph_gaps", "graph_direction", "graph_connectivity", "graph_defects", "graph_dependencies", "graph_search_tasks", "graph_list_keys", "graph_concept"} {
		if !names[want] {
			t.Errorf("%s not registered", want)
		}
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "graph_process",
		Arguments: map[string]any{"id": "P001"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("tool errored: %+v", res.Content)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var e Envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	if e.Name != "Процес А" || e.Numbers["tasks"] != 3 || e.Meta["graphId"] != "P001" {
		t.Errorf("envelope = %+v", e)
	}
	// Bad arguments are an envelope error, not a protocol error.
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "graph_process", Arguments: map[string]any{"id": 42}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(raw, &e)
	if e.Error != ErrBadInput {
		t.Errorf("bad input → %s", e.Error)
	}
}

// The mounted handler must sit behind the ordinary JWT middleware: no
// token → 401 before any MCP handling; a valid user token → the protocol
// answers.
func TestMCPHandlerBehindJWT(t *testing.T) {
	secret := []byte("test-secret-at-least-16b")
	h := httpx.JWTAuth(secret)(NewMCPHandler(fixtureTools()))

	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: status = %d, want 401", rec.Code)
	}

	claims := &httpx.Claims{
		UserID: "u1", Email: "bot@example.com", Name: "Мозок",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("with token: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"serverInfo"`) {
		t.Errorf("initialize response = %s", rec.Body.String())
	}
}
