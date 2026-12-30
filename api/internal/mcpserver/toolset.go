package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/ruslan-hut/ops-core/api/internal/wikigraph"
)

// ToolDef is one tool as both surfaces see it: the MCP endpoint registers
// it, the guide engine hands it to the model. The schema is derived from
// the input struct's jsonschema tags, exactly what go-sdk does.
type ToolDef struct {
	Name        string
	Description string
	InputSchema *jsonschema.Schema
	call        func(ctx context.Context, raw json.RawMessage) Envelope
	// legacy marks a first-schema tool (legacy_tools.go); the guide's
	// graph-only view leaves those out.
	legacy bool
	// notForGuide keeps a tool out of the guide's view too: the material
	// tools read document content with the caller's portal rights, and the
	// guide reads content only through the sensitivity card; graph_whoami
	// because the guide does not work out who is asking (test T-41, Мозок
	// §7.2) — it asks for a position instead.
	notForGuide bool
	// section, when set, offers the tool only to a caller that section
	// admits (Tools.allowedIn); the tool checks again on every call.
	section string
}

// ToolSet is the seam between the tools and their transports.
type ToolSet interface {
	Definitions() []ToolDef
	Call(ctx context.Context, name string, args json.RawMessage) Envelope
}

// notGuide returns d kept out of the guide's view (ToolDef.notForGuide).
func (d ToolDef) notGuide() ToolDef {
	d.notForGuide = true
	return d
}

// notForGuideFrom keeps defs[from:] out of the guide's view. The guide
// answers questions with the asker's rights and reads text other people
// wrote (task descriptions, documents), so a write tool in its hands lets
// that text act for the asker; writes stay with MCP clients the person
// drives themselves.
func notForGuideFrom(defs []ToolDef, from int) []ToolDef {
	for i := from; i < len(defs); i++ {
		defs[i].notForGuide = true
	}
	return defs
}

// def builds a ToolDef whose input is decoded into T.
func def[T any](name, desc string, h func(ctx context.Context, in T) Envelope) ToolDef {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("tool %s: schema: %v", name, err))
	}
	return ToolDef{
		Name: name, Description: desc, InputSchema: schema,
		call: func(ctx context.Context, raw json.RawMessage) Envelope {
			var in T
			if len(raw) > 0 && string(raw) != "null" {
				if err := json.Unmarshal(raw, &in); err != nil {
					e := Envelope{Key: name, Type: "query", List: []map[string]any{}, Defects: []string{}}
					e.Fail(ErrBadInput, "arguments do not match the tool schema: "+err.Error())
					return e
				}
			}
			return h(ctx, in)
		},
	}
}

// Tool inputs. Descriptions ride in the jsonschema tag.

type findIn struct {
	Query string `json:"query" jsonschema:"free text to resolve: a process, subprocess, position, employee, document, direction, concept or task name, in either language, possibly partial"`
	Type  string `json:"type,omitempty" jsonschema:"optional node type filter: process | subprocess | position | employee | document | direction | concept | task"`
}

type idIn struct {
	ID string `json:"id" jsonschema:"node id: a portal key (PC…, DC…, GC…, PS:…) or the pipeline id (P005, R015, C363, T0016) from graph_find, graph_list_keys or an earlier answer"`
}

type pagedIDIn struct {
	ID     string `json:"id" jsonschema:"node id (portal key or pipeline id)"`
	Offset int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type keyIn struct {
	Key    string `json:"key" jsonschema:"one of the nine defect keys (оунер, класифікація, без_посади, без_регламенту, помилкові, порожнє_джерело, дублі, версії, без_посилання) or a node id"`
	Offset int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type queryIn struct {
	Query  string `json:"query" jsonschema:"task description in natural language as the user said it (either language), or a position / employee key (PS:…, PSR:…, WK:…, WKR:… from graph_whoami or graph_find) to list that node's tasks"`
	Offset int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type nameIn struct {
	Name   string `json:"name" jsonschema:"training direction name (e.g. ПРОДУКТ, СКЛАД), its key or pipeline id (DIR07)"`
	Offset int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type listKeysIn struct {
	Type   string `json:"type" jsonschema:"node type to enumerate: process | subprocess | position | employee | document | direction | concept | task | defect"`
	Query  string `json:"query,omitempty" jsonschema:"optional substring/fuzzy filter over names and aliases"`
	Offset int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type emptyIn struct{}

// Definitions lists every tool this instance serves: the first schema's
// graph tools (original engine, original names), the knowledge-graph tools
// (graph_*), the graph writes, the work-task tools.
func (t *Tools) Definitions() []ToolDef {
	m := t.m
	defs := append([]ToolDef{}, t.legacyDefs()...)
	defs = append(defs, []ToolDef{
		def("graph_whoami", "М-13 хто_питає: the authenticated caller behind this connection — name, email, access level, their employee node (matrix) and position nodes (1C posts) in the graph. Call this FIRST for any 'my / мій / мої / я' question; never ask the user who they are and never trust 'я маркетолог' in the text. not_matched means: say you do not know who is asking and ask for a position.",
			func(ctx context.Context, _ emptyIn) Envelope { return m.WhoAmI(ctx) }).notGuide(),
		def("graph_find", "М-01 знайти: resolve free text to node candidates (key, pipeline id, type, name, aliases, one distinguishing fact). Substring, case-insensitive, both languages, aliases included. 0 → E-NOT-FOUND; 1 → call the target method with its key; 2–5 → ask the user which one; >5 → E-AMBIGUOUS, narrow by type or phrase. A document that exists in several languages carries lang and versionOf (the key of its material's main version): rows with one versionOf are one material, not several candidates. meta.sameMaterial = nothing to ask: answer with the version it names, or the language the question names; the first row's versions list the rest.",
			func(ctx context.Context, in findIn) Envelope { return m.Find(ctx, in.Query, in.Type) }),
		def("graph_stats", "М-02 граф: whole-graph numbers — tasks, processes, subprocesses, positions, employees, documents, links by class, tasks with/without a document, tasks without a covering document, concepts and orphan concepts, defects by key, the build passport. matrixProcesses = processes the matrix tasks belong to; processes = the whole catalog, never «the tasks cover N processes». Tasks without any document = tasksNoDocExclWrong (a wrong link is no document); tasksNoDoc counts wrong links as documents. defects_<key> = every record, open_<key> = those still standing. No list.",
			func(ctx context.Context, _ emptyIn) Envelope { return m.GraphOverview(ctx) }),
		def("graph_process", "М-03 процес: one process — tasks, subprocesses, positions (unique) and positionSlots (executor slots — say both, unique first), defectiveRows with their sheet row numbers in meta.defectiveRows (rows where «who is responsible» has no answer: an owner-column error or no position — report them as the defective rows; every other defect is a separate block, see graph_defects), tasks without a document (three numbers: no link at all / none but wrong / no covering class), zero-covered subprocesses, owner (ownerSet=false when the matrix names none), the process regulation; list: positions with task counts, documents with task counts and class breakdown. Subprocess coverage lives in graph_coverage, task rows in graph_gaps.",
			func(ctx context.Context, in idIn) Envelope { return m.GetProcess(ctx, in.ID) }),
		def("graph_position", "М-04 посада: a position — tasks total / with document / without (say tasksWithDocExclWrong and tasksNoDocExclWrong: a wrong link is no document, tasksNoDoc counts it as one) / without a covering document (tasksNoCover) / with one that gives the order of work (tasksCovered); list: processes with task counts, regulating documents with counts and classes, zero-covered subprocesses in its zone; current holders in meta.",
			func(ctx context.Context, in idIn) Envelope { return m.GetPosition(ctx, in.ID) }),
		def("graph_document", "М-05 документ: change-impact slice — links, tasks and positions counted WITHOUT wrong links (plus the all-links numbers), subprocesses, processes with owners, per-class counts, dependencies (reliesOn / reliedOnBy; meta.foundation answers «is it a base document»: base — relies on none and others rely on it; built_on_others — no, it is built on others; not_declared — its dependencies are not declared; the number of tasks is its weight, not the answer), the full position list (whom to warn), aliases, sub-pages, concepts it defines and assumes; address, type, status, sensitivity, structure-read flag, presence (matrix | catalog | both) and, for a training material, level (base | work | deep) and audience (виконавець | керівник | обидва) in meta — level is not a study order. The material's other language versions this person may read are rows of kind version (lang, key, name, url); meta.versionLang is this one's language, meta.mainVersion the main one, translationStaleSince (DD.MM.YYYY) says the translation may be out of date since then. Deliberately no task list.",
			func(ctx context.Context, in idIn) Envelope { return m.GetDocument(ctx, in.ID) }),
		def("graph_coverage", "М-06 покриття: per-subprocess rows of one process — tasks / without any document / without a covering document — zero-covered first. Covering classes are describes, describes_media and tool; concerns and wrong never cover. Two different numbers, both returned: tasksNoDoc and tasksNoCover.",
			func(ctx context.Context, in idIn) Envelope { return m.GetCoverage(ctx, in.ID) }),
		def("graph_gaps", "М-07 діри: task rows of a process or subprocess with no usable document, by name with the sheet row: kind=noDoc (no link, or only wrong links) and kind=concernsOnly (documents attached, none describes the work) — two kinds, never merged. Every document on a row carries its class. An empty list means 'no gaps' — state it as that fact. Paged.",
			func(ctx context.Context, in pagedIDIn) Envelope { return m.GetGaps(ctx, in.ID, in.Offset) }),
		def("graph_direction", "М-08 напрям: a training direction — materials with catalog position, section, address, level (base | work | deep — not a study order) and audience, how many are attached to matrix tasks. The direction's size is numbers.materials; the list holds materials only, the counts by section are in sections. Paged.",
			func(ctx context.Context, in nameIn) Envelope { return m.GetDirection(ctx, in.Name, in.Offset) }),
		def("graph_connectivity", "М-09 звязність: how the matrix and the training catalog agree — matrix documents, of them in the catalog, outside the catalog (impact-sorted list), catalog-only materials, unique total; documents first, storage breakdown second. catalogUnlinked = catalog materials no matrix task is linked to in the graph (wrong links aside) — the number for «not attached to any task»; catalogOnly only says a matrix cell does not name them. defects_<key> = every record, open_<key> = those still standing: a resolved one is no open question.",
			func(ctx context.Context, _ emptyIn) Envelope { return m.CheckConnectivity(ctx) }),
		def("graph_defects", "М-10 дефекти: registry rows under one of the nine keys, or every row touching a node (process, task, document). Rows carry id (DF…), human ref (D001 / C015), key, class, object, text, effect, status, the processes touched, and defectiveRow (the sheet row number) when the defect makes its row a defective row. Unknown key → E-BAD-INPUT; a node with none → empty list. Open ones first; numbers.open / totalOpen_<key> count them; status resolved = settled, the row's resolution says how — never report it as an open problem. Paged.",
			func(ctx context.Context, in keyIn) Envelope { return m.GetDefects(ctx, in.Key, in.Offset) }),
		def("graph_dependencies", "М-11 залежності: the 'спирається на' edges of a document, both directions, each with its origin (confirmed by a person, or a machine path) and evidence. source_not_filled when none are recorded — 'not described', not 'independent'. meta.foundation: built_on_others | base | not_declared, as in graph_document.",
			func(ctx context.Context, in idIn) Envelope { return m.GetDependencies(ctx, in.ID) }),
		def("graph_search_tasks", "М-12 пошук_задачі: matrix tasks (standing duties, not board items) by description — verbatim name, sheet row, position, employee when named (never invented), processes each with owner or ownerSet=false, subprocess, every document with its class and origin, covered flag. Text matches the phrase first, then the same phrase misspelled or in the other alphabet; words in any order and form only when no name has the phrase. matchedBy says which: name, spelling, words, or partial — one word of the query (missingWord) is not in the name, and the person must be told so. Also finds a task by its sheet row number (query «рядок 16» or just 16) and lists a position's or employee's tasks by key. Paged.",
			func(ctx context.Context, in queryIn) Envelope { return m.SearchTasks(ctx, in.Query, in.Offset) }),
		def("graph_list_keys", "М-14 перелік_ключів: enumerate one node type (optionally filtered), 50-row pages — the recovery path when graph_find misses. Not a way around the 50-row rule: show the user a page, never the whole list.",
			func(ctx context.Context, in listKeysIn) Envelope {
				return m.ListKeys(ctx, in.Type, in.Query, in.Offset)
			}),
	}...)
	defs = append(defs, def("graph_concept", "М-16 поняття: a concept — the documents that EXPLAIN it (kind=defines) and, kept apart, the documents that only ASSUME it (kind=assumes); the matrix tasks it touches with positions and processes; explained=false marks a documentation gap, not a search miss; meta.layer says where the concept comes from: proc (process documents) | prod (the training catalog).",
		func(ctx context.Context, in idIn) Envelope { return m.GetConcept(ctx, in.ID) }))
	defs = append(defs, t.graphWriteDefs()...)
	defs = append(defs, t.workTaskDefs()...)
	defs = append(defs, t.materialDefs()...)
	defs = append(defs, t.auditDefs()...)
	return defs
}

// Call runs one tool by name; an unknown name is E-BAD-INPUT.
func (t *Tools) Call(ctx context.Context, name string, args json.RawMessage) Envelope {
	for _, d := range t.Definitions() {
		if d.Name == name {
			return d.call(ctx, args)
		}
	}
	e := Envelope{Key: name, Type: wikigraph.TypeQuery, List: []map[string]any{}, Defects: []string{}}
	e.Fail(ErrBadInput, "unknown tool "+name)
	return e
}

// GraphOnly is the tool set without the first schema's graph tools: the
// guide works from the knowledge graph (graph_*), and showing it both
// generations of the same questions would only split its answers. The
// material tools and graph_whoami are left out too (ToolDef.notForGuide).
func (t *Tools) GraphOnly() ToolSet { return graphOnly{t} }

type graphOnly struct{ t *Tools }

func (g graphOnly) Definitions() []ToolDef {
	all := g.t.Definitions()
	out := make([]ToolDef, 0, len(all))
	for _, d := range all {
		if !d.legacy && !d.notForGuide {
			out = append(out, d)
		}
	}
	return out
}

func (g graphOnly) Call(ctx context.Context, name string, args json.RawMessage) Envelope {
	for _, d := range g.Definitions() {
		if d.Name == name {
			return d.call(ctx, args)
		}
	}
	e := Envelope{Key: name, Type: wikigraph.TypeQuery, List: []map[string]any{}, Defects: []string{}}
	e.Fail(ErrBadInput, "unknown tool "+name)
	return e
}
