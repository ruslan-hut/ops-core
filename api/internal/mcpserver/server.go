package mcpserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Instructions the server advertises to MCP clients — the few rules that
// bind the tool set together; the answer forms live in the Мозок text.
const instructions = "Every connection is personally authenticated: call graph_whoami instead of asking the user who they are. Keys: every graph_* method accepts the portal key (PC…, DC…, GC…, PS:…) or the pipeline id (P005, R015, C363, T0016) — meta.graphId carries the latter. Every document↔task row carries its link class (describes, describes_media, tool, concerns, wrong) — the server never filters by class; the Мозок decides what to show. Numbers come from the index; lists are capped at 50 rows with completeness {shown, total}. An empty list is a fact, not an error. E-UNAVAILABLE means answer nothing from memory."

// graphInstructions introduce the knowledge-graph tools next to the first
// schema's ones.
const graphInstructions = "Knowledge graph (link classes, coverage, concepts, the defects registry, pipeline ids like P005 / R015): use the graph_* tools — graph_whoami, graph_find, graph_stats, graph_process, graph_position, graph_document, graph_coverage, graph_gaps, graph_direction, graph_connectivity, graph_defects, graph_dependencies, graph_search_tasks, graph_list_keys, graph_concept. Every document↔task row there carries its link class; the server never filters by class."

// materialInstructions is appended when the material tools are wired.
const materialInstructions = " Project materials (briefs, specs, plans, review reports) are portal documents: list_materials finds them, get_material reads one as Markdown — read a project's materials before working on its tasks."

const workInstructions = " Two different 'tasks': work tasks are the live to-do items on the OpsCore board (list_work_tasks, get_work_task) — use them for 'my tasks', what is overdue, what to do next. Matrix tasks are standing duties of a position in the responsibility matrix (search_tasks)."

// NewMCPHandler wires the tool set into an MCP server and returns a
// stateless streamable-HTTP handler ready to mount behind the JWT
// middleware. Errors travel inside the Envelope (the agent must see
// them), never as protocol errors.
func NewMCPHandler(t *Tools) http.Handler {
	return mcp.NewStreamableHTTPHandler(
		func(r *http.Request) *mcp.Server { return newMCPServer(r.Context(), t) },
		&mcp.StreamableHTTPOptions{
			Stateless:    true,
			JSONResponse: true,
			// Apache fronts the API with ProxyPreserveHost On, so every
			// production request arrives on 127.0.0.1 carrying the public
			// Host header — exactly what the SDK's DNS-rebinding guard
			// rejects. The route sits behind JWT auth and Apache is the
			// only ingress, so the guard adds nothing here.
			DisableLocalhostProtection: true,
		},
	)
}

// newMCPServer registers every tool of the set the caller in ctx may have —
// a section's tools only for whom the section admits. Split out so the
// protocol tests can drive it over the SDK's in-memory transport.
func newMCPServer(ctx context.Context, t *Tools) *mcp.Server {
	instr := instructions
	if t.workTasksOn() {
		instr += workInstructions
	}
	if t.legacy != nil {
		// The first schema's instructions stay word for word; the
		// knowledge graph is announced after them.
		instr = legacyInstructions
		if t.workTasksOn() {
			instr = legacyInstructionsWithTasks
		}
		instr += " " + graphInstructions
	}
	if t.materialsOn() {
		instr += materialInstructions
	}
	if t.audit != nil && t.allowedIn(ctx, AuditSection) {
		instr += auditInstructions
	}
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "opscore",
		Title:   "OpsCore knowledge graph",
		Version: "2.0.0",
	}, &mcp.ServerOptions{Instructions: instr})
	for _, d := range t.Definitions() {
		d := d
		if d.section != "" && !t.allowedIn(ctx, d.section) {
			continue
		}
		srv.AddTool(&mcp.Tool{Name: d.Name, Description: d.Description, InputSchema: d.InputSchema},
			func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				e := logged(ctx, d.Name, d.call(ctx, req.Params.Arguments))
				raw, err := json.Marshal(e)
				if err != nil {
					return nil, err
				}
				return &mcp.CallToolResult{
					Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
					StructuredContent: e,
				}, nil
			})
	}
	return srv
}

// logged records every tool call with the caller identity from the JWT.
func logged(ctx context.Context, tool string, e Envelope) Envelope {
	email := ""
	if claims, ok := httpx.FromContext(ctx); ok {
		email = claims.Email
	}
	slog.Info("mcp.call", "tool", tool, "key", e.Key, "error", e.Error, "caller", email)
	return e
}
