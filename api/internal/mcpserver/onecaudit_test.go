package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/onecaudit"
)

// fakeAudit answers the replayed routes with records that carry people's
// e-mails, as the REST answers do.
type fakeAudit struct{ calls []string }

func (f *fakeAudit) Do(_ context.Context, _ *httpx.Claims, method, path string, _ any) ([]byte, error) {
	f.calls = append(f.calls, method+" "+path)
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	switch {
	case method == "GET" && path == "/onec-audit/objects":
		return json.Marshal(map[string]any{
			"objects": []onecaudit.QueueRow{{Object: onecaudit.Object{ID: "AO1", Key: "Document.X", Status: onecaudit.StatusChecking, CreatedBy: "owner@example.com"}, Checks: map[string]int{"approved": 1}}},
			"next":    onecaudit.Step{Kind: onecaudit.StepCheck, ObjectID: "AO1", Object: "Document.X", CheckID: "AC1"},
		})
	case method == "GET":
		return json.Marshal(onecaudit.Card{
			Object:   onecaudit.Object{ID: "AO1", Key: "Document.X", Status: onecaudit.StatusChecking, CreatedBy: "owner@example.com", Acceptance: &onecaudit.Acceptance{State: "returned", By: "owner@example.com", Comment: "уточни"}},
			Reports:  []onecaudit.Report{{ID: "AR1", Stage: 0, Version: 2, Markdown: "# 0", By: "hermes-auditor@example.com", ByRole: "agent", At: at}},
			Versions: []onecaudit.Report{{Stage: 0, Version: 1}, {Stage: 0, Version: 2}},
			Checks: []onecaudit.Check{{ID: "AC1", N: 1, Hypothesis: "h", Status: "approved", DecidedBy: "owner@example.com", ProposedBy: "hermes-auditor@example.com",
				Comments: []onecaudit.Comment{{By: "owner@example.com", ByRole: "owner", At: at, Text: "см. Catalog.Склады:8f1c2d3e-0000-4000-8000-00000000000a"}},
				History:  []onecaudit.Event{{By: "owner@example.com", ByRole: "owner", What: "approved"}}}},
		})
	}
	return []byte(`{}`), nil
}

func auditSession(t *testing.T, allowed bool) (*mcp.ClientSession, *fakeAudit) {
	t.Helper()
	ctx := httpx.WithClaims(context.Background(), &httpx.Claims{Email: "hermes-auditor@example.com", SystemRole: "agent"})
	fa := &fakeAudit{}
	tl := fixtureTools().WithAudit(fa, func(*httpx.Claims) bool { return allowed })
	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := newMCPServer(ctx, tl).Connect(ctx, serverT, nil); err != nil {
		t.Fatal(err)
	}
	s, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(context.Background(), clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, fa
}

func auditToolNames(t *testing.T, s *mcp.ClientSession) []string {
	t.Helper()
	res, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tool := range res.Tools {
		if strings.HasPrefix(tool.Name, "audit_") {
			out = append(out, tool.Name)
		}
	}
	return out
}

func TestAuditToolsOnlyWithTheSection(t *testing.T) {
	s, _ := auditSession(t, true)
	if got := auditToolNames(t, s); len(got) != 7 {
		t.Errorf("allowed: audit tools = %v", got)
	}
	s, _ = auditSession(t, false)
	if got := auditToolNames(t, s); len(got) != 0 {
		t.Errorf("not allowed: audit tools = %v", got)
	}
}

func TestAuditCallRefusedWithoutTheSection(t *testing.T) {
	fa := &fakeAudit{}
	tl := fixtureTools().WithAudit(fa, func(*httpx.Claims) bool { return false })
	ctx := httpx.WithClaims(context.Background(), &httpx.Claims{Email: "x@y"})
	e := tl.Call(ctx, "audit_queue", nil)
	if e.Error != ErrForbidden || len(fa.calls) != 0 {
		t.Errorf("error = %q, calls = %v", e.Error, fa.calls)
	}
	if defs := tl.GraphOnly().Definitions(); len(defs) == 0 {
		t.Fatal("no graph tools")
	} else {
		for _, d := range defs {
			if strings.HasPrefix(d.Name, "audit_") {
				t.Errorf("%s offered to the guide", d.Name)
			}
		}
	}
}

// The agent never gets a person: authors are roles, e-mails stay out.
func TestAuditAnswersCarryNoPeople(t *testing.T) {
	s, fa := auditSession(t, true)
	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"audit_queue", nil},
		{"audit_get_object", map[string]any{"object": "Document.X"}},
	} {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: call.name, Arguments: call.args})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(res.StructuredContent)
		if strings.Contains(string(raw), "@") {
			t.Errorf("%s leaks an address: %s", call.name, raw)
		}
		if call.name == "audit_queue" && !strings.Contains(string(raw), `"nextCheck":"AC1"`) {
			t.Errorf("queue without next step: %s", raw)
		}
		if call.name == "audit_get_object" {
			for _, want := range []string{`"by":"owner"`, `"by":"agent"`, `"versions":2`, `"acceptanceComment":"уточни"`, "Catalog.Склады:8f1c2d3e"} {
				if !strings.Contains(string(raw), want) {
					t.Errorf("get_object lacks %s: %s", want, raw)
				}
			}
		}
	}
	if fa.calls[1] != "GET /onec-audit/objects/Document.X" {
		t.Errorf("calls = %v", fa.calls)
	}
}
