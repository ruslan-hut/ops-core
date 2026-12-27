package mcpserver

import (
	"context"

	"github.com/ruslan-hut/ops-core/api/internal/legacygraph"
)

// The first MCP schema's graph tools, served by the original engine
// (legacygraph) under their original names, inputs and descriptions, so
// every field computes exactly as it did before the knowledge graph. The
// knowledge graph has its own tools (graph_*). Don't change these: agents
// outside this repo depend on them. GENERATED from the first schema's
// server.go — edit legacygraph for behaviour, not this table.

// legacyInstructions are the first schema's server instructions; the
// second variant is what it said with the work-task tools on.
const (
	legacyInstructions          = "Every connection is personally authenticated (OAuth): the server already knows who the caller is. Call whoami instead of asking the user their name or position. For 'my tasks / мої задачі': whoami, then search_tasks with each returned WK:/PS: key. whoami keys also work with get_position and find."
	legacyInstructionsWithTasks = "Every connection is personally authenticated (OAuth): the server already knows who the caller is. Call whoami instead of asking the user their name or position. Two different 'tasks': work tasks are the live to-do items on the OpsCore board (list_work_tasks, get_work_task) — use them for 'my tasks / мої задачі', what is overdue, what to do next. Matrix tasks are standing duties of a position in the responsibility map (search_tasks) — use them for 'what is my position responsible for': whoami, then search_tasks with each returned WK:/PS: key. whoami keys also work with get_position and find."
)

type lgFindIn struct {
	Query string `json:"query" jsonschema:"free text to resolve: a process, task, position, worker or document name, possibly misspelled"`
	Type  string `json:"type,omitempty" jsonschema:"optional node type filter: macro | process | subprocess | position | worker | document | task"`
}

type lgIdIn struct {
	ID string `json:"id" jsonschema:"node id/key obtained from find, list_keys or an earlier answer"`
}

type lgKeyIn struct {
	Key string `json:"key" jsonschema:"node key obtained from find, list_keys or an earlier answer"`
}

type lgQueryIn struct {
	Query string `json:"query" jsonschema:"task description in natural language as the user said it, or an exact PS:/PSR:/WK:/WKR: node key to list that position's or worker's task rows"`
}

type lgNameIn struct {
	Name string `json:"name" jsonschema:"direction (hub document) name, or a document key"`
}

type lgListKeysIn struct {
	Type   string `json:"type" jsonschema:"node type to enumerate: macro | process | subprocess | position | worker | document | task"`
	Query  string `json:"query,omitempty" jsonschema:"optional substring/fuzzy filter over names"`
	Offset int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type lgContentIn struct {
	ID      string `json:"id" jsonschema:"portal document id (DC…)"`
	Section *int   `json:"section,omitempty" jsonschema:"optional section index from the section list; omit for the section list plus the first content page"`
	Offset  int    `json:"offset,omitempty" jsonschema:"character offset for paging long content"`
}

// WithLegacy serves the first schema's graph tools from l.
func (t *Tools) WithLegacy(l *legacygraph.Tools) *Tools {
	t.legacy = l
	return t
}

// legacyDef marks a definition as a first-schema tool, so the guide's
// graph-only view can leave it out.
func legacyDef(d ToolDef) ToolDef {
	d.legacy = true
	return d
}

// legacyDefs are the 14 original graph tools plus get_document_content
// (the original reader, always on, gated by the sensitivity card).
func (t *Tools) legacyDefs() []ToolDef {
	l := t.legacy
	if l == nil {
		return nil
	}
	return []ToolDef{
		legacyDef(def("whoami", "М-00 хто_я: the authenticated caller behind this connection — name, email, their 1C posts and matrix node keys (worker WK:…, positions PS:…). Call this FIRST for any 'my/мій/мої' question; never ask the user who they are — the connection is personally authenticated.",
			func(ctx context.Context, _ emptyIn) Envelope { return fromLegacy(l.WhoAmI(ctx)) })),
		legacyDef(def("find", "М-01 знайти: resolve free text to node candidates (id, type, name, one distinguishing fact). 0 hits → E-NOT-FOUND; 1 → call the target method with its key; 2–5 → ask the user which one; >5 → E-AMBIGUOUS, narrow the query.",
			func(ctx context.Context, in lgFindIn) Envelope { return fromLegacy(l.Find(ctx, in.Query, in.Type)) })),
		legacyDef(def("graph_overview", "М-02 граф: whole-graph counts — tasks, processes, subprocesses, positions, workers, documents, edges, tasks with/without a document, defects by class. No list: the composition exceeds 50 rows by definition.",
			func(ctx context.Context, _ emptyIn) Envelope { return fromLegacy(l.GraphOverview(ctx)) })),
		legacyDef(def("get_process", "М-03 процес: one catalog node's slice — task counts, positions with task counts (desc), documents with task counts, owner. Subprocess coverage lives in get_coverage, undocumented tasks in get_gaps.",
			func(ctx context.Context, in lgIdIn) Envelope { return fromLegacy(l.GetProcess(ctx, in.ID)) })),
		legacyDef(def("get_position", "М-04 посада: a position's tasks grouped process → subprocess with per-group with/without-document counts, regulating documents, zero-covered subprocesses in its zone. Position keys look like PS:<unit> (linked to 1C) or PSR:<name> (sheet text only).",
			func(ctx context.Context, in lgKeyIn) Envelope { return fromLegacy(l.GetPosition(ctx, in.Key)) })),
		legacyDef(def("get_document", "М-05 документ: change-impact slice — tasks/positions/subprocesses/processes counts, the full position list (whom to warn), processes with owners, presence across matrix and portal (matrix | catalog | both). Deliberately no task list.",
			func(ctx context.Context, in lgKeyIn) Envelope { return fromLegacy(l.GetDocument(ctx, in.Key)) })),
		legacyDef(def("get_coverage", "М-06 покриття: per-subprocess pairs 'tasks / of them without a document' for one process, gap-severity sorted — zero-covered subprocesses first.",
			func(ctx context.Context, in lgIdIn) Envelope { return fromLegacy(l.GetCoverage(ctx, in.ID)) })),
		legacyDef(def("get_gaps", "М-07 діри: tasks with no document under a process, subprocess, or macro (a macro expands to all its processes), by name with source row. An empty list means 'no gaps' — state it as that fact, never as missing data.",
			func(ctx context.Context, in lgIdIn) Envelope { return fromLegacy(l.GetGaps(ctx, in.ID)) })),
		legacyDef(def("get_direction", "М-08 напрям (OpsCore mapping): a training direction is a hub document whose connected pages are its materials. Returns the material list with catalog positions and how many are attached to matrix tasks. source_not_filled when the hub has no connected pages.",
			func(ctx context.Context, in lgNameIn) Envelope { return fromLegacy(l.GetDirection(ctx, in.Name)) })),
		legacyDef(def("check_connectivity", "М-09 звязність: how matrix links and the document portal agree — stitched documents, matrix references with no registered document (impact-sorted list), portal documents unreferenced by the matrix.",
			func(ctx context.Context, _ emptyIn) Envelope { return fromLegacy(l.CheckConnectivity(ctx)) })),
		legacyDef(def("get_defects", "М-10 дефекти: registry rows touching any node — unlinked references, tasks without documents, zero-covered subprocesses, unregistered links, duplicates. Ids are stable C-<hash> codes.",
			func(ctx context.Context, in lgKeyIn) Envelope { return fromLegacy(l.GetDefects(ctx, in.Key)) })),
		legacyDef(def("get_dependencies", "М-11 залежності: document↔document edges (relies_on / relied_on_by) from explicitly authored connected-pages links, origin page_links. source_not_filled when no edges are recorded — that means 'not described', not 'independent'.",
			func(ctx context.Context, in lgKeyIn) Envelope { return fromLegacy(l.GetDependencies(ctx, in.Key)) })),
		legacyDef(def("search_tasks", "М-12 пошук_задачі: find responsibility-matrix tasks (standing duties of positions, not board work items) by description — verbatim name, process/subprocess, responsible position, worker when the sheet names one (never invented), process owner as the escalation point, document or its absence. Also accepts an exact node key (PS:/PSR:/WK:/WKR: from whoami or find) to list that position's or worker's task rows.",
			func(ctx context.Context, in lgQueryIn) Envelope { return fromLegacy(l.SearchTasks(ctx, in.Query)) })),
		legacyDef(def("list_keys", "OpsCore extension: enumerate every value of one node type (optionally filtered), 50-row pages. The key-recovery path when find's candidates miss — list, pick the right key yourself, then call the target method.",
			func(ctx context.Context, in lgListKeysIn) Envelope {
				return fromLegacy(l.ListKeys(ctx, in.Type, in.Query, in.Offset))
			})),
		// Shared: the guide reads documents through it too.
		def("get_document_content", "OpsCore extension: read a portal document's content as text — the section list plus the first page, or one section by index, paged by offset. Link-only documents return their source URL with source_not_filled instead of content. Documents whose graph card is not sensitivity low answer E-CLOSED (closed, not missing).",
			func(ctx context.Context, in lgContentIn) Envelope {
				return fromLegacy(l.GetDocumentContent(ctx, in.ID, in.Section, in.Offset))
			}),
	}
}

// fromLegacy carries an original-engine answer in the shared envelope type.
// The JSON is the first schema's: source.buildDate, no builtAt.
func fromLegacy(le legacygraph.Envelope) Envelope {
	built := le.Source.BuildDate
	return Envelope{
		Key: le.Key, Type: le.Type, Name: le.Name,
		Numbers: le.Numbers, Meta: le.Meta, List: le.List,
		Completeness: Completeness{Shown: le.Completeness.Shown, Total: le.Completeness.Total},
		Defects:      le.Defects,
		Source:       SourceInfo{IndexVersion: le.Source.IndexVersion, BuildDate: &built, Checksum: le.Source.Checksum},
		Content:      le.Content,
		Error:        le.Error,
		Hint:         le.Hint,
	}
}
