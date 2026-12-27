package legacygraph

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// Tools implements the first MCP schema's graph methods over a Service —
// the pre-knowledge-graph engine, kept verbatim so every field it answers
// with computes exactly as before (mcpserver serves it under the original
// tool names). Transport independent; tests call it against a fixture.
type Tools struct {
	svc *Service
	// gated restricts get_document_content to documents whose graph card
	// says sensitivity "low" (the knowledge-graph rule); off serves every
	// document, the original behaviour.
	gated bool
	// reader is the documents' content gate (G107): the content goes to
	// whoever the read rule admits, as the caller ctx carries, and the read
	// of a closed document is journaled. Without it only documents open to
	// all are served.
	reader ContentReader
}

// ContentReader is the documents' content gate; *documents.Handler
// satisfies it. ErrContentRestricted carries the card back: the caller sees
// the document, not its content.
type ContentReader interface {
	ReadContent(ctx context.Context, id string) (documents.Document, error)
}

func NewTools(svc *Service) *Tools { return &Tools{svc: svc} }

// WithContentReader puts get_document_content behind the documents' content
// gate.
func (t *Tools) WithContentReader(r ContentReader) *Tools {
	t.reader = r
	return t
}

// WithContentGate turns the sensitivity gate on get_document_content on:
// only documents carded sensitivity "low" are served, the rest answer
// E-CLOSED ("closed", never "missing").
func (t *Tools) WithContentGate(on bool) *Tools {
	t.gated = on
	return t
}

// current returns the live snapshot or an E-UNAVAILABLE envelope. When
// rebuilds keep failing it stamps E-INDEX-STALE on the reply but still
// serves the data — the agent sees both the answer and its age.
func (t *Tools) current(key, typ string) (*Index, Envelope, bool) {
	idx := t.svc.Index()
	if idx == nil {
		e := Envelope{Key: key, Type: typ, List: []map[string]any{}, Defects: []string{}}
		e.fail(ErrUnavailable, "no index has been built yet; answers from model memory are forbidden — report the outage instead")
		return nil, e, false
	}
	return idx, idx.envelope(key, typ, ""), true
}

func (t *Tools) finish(idx *Index, e *Envelope) Envelope {
	if e.Error == "" && t.svc.Stale() {
		e.Error = ErrIndexStale
		e.Hint = "index rebuilds are failing; data is as of " + idx.BuiltAt.Format("2006-01-02 15:04") + " UTC"
	}
	return *e
}

var findKinds = map[string][]string{
	"":             nil,
	TypeMacro:      {TypeMacro},
	TypeProcess:    {TypeProcess},
	TypeSubprocess: {TypeSubprocess},
	TypePosition:   {TypePosition},
	TypeWorker:     {TypeWorker},
	TypeDocument:   {TypeDocument},
	TypeTask:       {TypeTask},
}

// Find is М-01 знайти: free text → candidate keys.
func (t *Tools) Find(_ context.Context, query, typ string) Envelope {
	idx, e, ok := t.current(query, "query")
	if !ok {
		return e
	}
	kinds, known := findKinds[typ]
	if !known {
		e.fail(ErrNotFound, "unknown type filter: "+typ)
		return t.finish(idx, &e)
	}
	cands := idx.Search.Find(query, kinds...)
	e.Numbers["candidates"] = len(cands)
	switch {
	case len(cands) == 0:
		e.setList(nil, 0)
		e.fail(ErrNotFound, "nothing in the graph matches this text; try another wording or list_keys")
	case len(cands) > 5:
		byType := map[string]int{}
		for _, c := range cands {
			byType[c.Type]++
		}
		parts := make([]string, 0, len(byType))
		for k, n := range byType {
			parts = append(parts, fmt.Sprintf("%s: %d", k, n))
		}
		sort.Strings(parts)
		e.setList(candidateRows(cands[:5]), len(cands))
		e.fail(ErrAmbiguous, "too many candidates ("+strings.Join(parts, ", ")+"); narrow by type, process or a longer phrase")
	default:
		e.setList(candidateRows(cands), len(cands))
	}
	return t.finish(idx, &e)
}

// WhoAmI is М-00 хто_я: the authenticated caller behind this connection.
// Identity only — name and email from the JWT plus the caller's graph
// nodes: their worker node when the matrix names them, and one position
// node per 1C post. The agent chains the returned keys into search_tasks /
// get_position instead of asking the user who they are.
func (t *Tools) WhoAmI(ctx context.Context) Envelope {
	idx, e, ok := t.current("me", TypeCaller)
	if !ok {
		return e
	}
	claims, ok := httpx.FromContext(ctx)
	if !ok || claims.Email == "" {
		e.setList(nil, 0)
		e.fail(ErrNotFound, "no authenticated caller on this connection")
		return t.finish(idx, &e)
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	e.Name = claims.Name
	e.Meta = map[string]string{"email": email, "name": claims.Name}

	var rows []map[string]any
	if w, ok := idx.Workers[keyWorker+email]; ok {
		rows = append(rows, map[string]any{
			"key": w.Key, "type": TypeWorker, "name": w.Name,
			"info": fmt.Sprintf("%d tasks", w.TaskTotal),
		})
		e.Numbers["personalTasks"] = w.TaskTotal
	} else {
		e.Numbers["personalTasks"] = 0
	}

	var posts []CallerPost
	if t.svc.identity != nil {
		posts = t.svc.identity.PostsForEmail(email)
	}
	e.Numbers["positions"] = len(posts)
	positionTasks := 0
	for _, p := range posts {
		key := keyPosLinked + p.PositionID
		info := p.DepartmentName
		if agg, ok := idx.Positions[key]; ok {
			if info != "" {
				info += "; "
			}
			info += fmt.Sprintf("%d tasks", agg.TaskTotal)
			positionTasks += agg.TaskTotal
		} else {
			if info != "" {
				info += "; "
			}
			info += "not in matrix"
		}
		if p.Secondary {
			info += "; secondary post"
		}
		rows = append(rows, map[string]any{
			"key": key, "type": TypePosition, "name": p.PositionName, "info": info,
		})
	}
	e.Numbers["positionTasks"] = positionTasks

	e.setList(rows, len(rows))
	if len(rows) == 0 {
		// A fact, not an outage: the account exists (it authenticated) but
		// is linked to neither the 1C tree nor the matrix.
		e.Hint = "the caller is not linked to any 1C post and the matrix does not name them; ask which position or worker to look at"
	}
	return t.finish(idx, &e)
}

// GraphOverview is М-02 граф: whole-graph numbers, no list — the
// composition exceeds 50 rows by definition.
func (t *Tools) GraphOverview(_ context.Context) Envelope {
	idx, e, ok := t.current("graph", TypeGraph)
	if !ok {
		return e
	}
	g := idx.Global
	e.Name = "OpsCore responsibility graph"
	for k, v := range map[string]int{
		"tasks": g.Tasks, "macros": g.Macros, "processes": g.Processes,
		"subprocesses": g.Subprocesses, "positions": g.Positions,
		"workers": g.Workers, "documents": g.Documents,
		"registeredDocs": g.RegisteredDocs, "matrixDocs": g.MatrixDocs,
		"edges": g.Edges, "tasksWithDoc": g.TasksWithDoc,
		"tasksNoDoc": g.TasksNoDoc, "tasksNoDocPct": g.NoDocPct,
		"defects": g.DefectsTotal,
	} {
		e.Numbers[k] = v
	}
	for class, n := range g.DefectsByClass {
		e.Numbers["defects_"+class] = n
	}
	e.setList(nil, 0)
	return t.finish(idx, &e)
}

// GetProcess is М-03 процес: one catalog node's slice — numbers, positions
// with task counts, documents with task counts, owner. Coverage detail and
// gap rows live in their own methods (spec 5.1 boundary).
func (t *Tools) GetProcess(_ context.Context, id string) Envelope {
	idx, e, ok := t.current(id, TypeProcess)
	if !ok {
		return e
	}
	node, ok := idx.Processes[id]
	if !ok {
		e.fail(ErrNotFound, "no catalog node with this id; resolve the name via find first")
		return t.finish(idx, &e)
	}
	e.Type = node.Kind
	e.Name = node.Name
	if node.OwnerName != "" {
		e.Meta = map[string]string{"owner": node.OwnerName}
		if node.OwnerKey != "" {
			e.Meta["ownerKey"] = node.OwnerKey
		}
	}
	e.Numbers["tasks"] = node.TaskTotal
	e.Numbers["tasksNoDoc"] = node.TasksNoDoc
	e.Numbers["positions"] = len(node.Positions)
	e.Numbers["documents"] = len(node.Docs)
	if node.Kind == responsibility.KindProcess {
		pairs := idx.Coverage[id]
		zero := 0
		for _, p := range pairs {
			if p.Tasks == 0 {
				zero++
			}
		}
		e.Numbers["subprocesses"] = len(pairs)
		e.Numbers["zeroCoverage"] = zero
	}

	rows := make([]map[string]any, 0, len(node.Positions)+len(node.Docs))
	for _, r := range refRows(node.Positions) {
		r["kind"] = TypePosition
		rows = append(rows, r)
	}
	for _, r := range refRows(node.Docs) {
		r["kind"] = TypeDocument
		rows = append(rows, r)
	}
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// GetPosition is М-04 посада: tasks grouped process → subprocess with
// per-group documentation counts, regulating documents, zero-covered
// subprocesses in the position's zone.
func (t *Tools) GetPosition(_ context.Context, key string) Envelope {
	idx, e, ok := t.current(key, TypePosition)
	if !ok {
		return e
	}
	pos, ok := idx.Positions[key]
	if !ok {
		e.fail(ErrNotFound, "no position with this key; resolve the name via find or list_keys(type=position)")
		return t.finish(idx, &e)
	}
	e.Name = pos.Name
	if pos.UnitID == "" {
		e.Meta = map[string]string{"linked": "no", "raw": pos.Raw}
	}
	e.Numbers["tasks"] = pos.TaskTotal
	e.Numbers["tasksWithDoc"] = pos.TasksWithDoc
	e.Numbers["tasksNoDoc"] = pos.TasksNoDoc
	e.Numbers["groups"] = len(pos.Groups)
	e.Numbers["documents"] = len(pos.Docs)
	e.Numbers["zeroCoverage"] = len(pos.ZeroCoverage)

	rows := make([]map[string]any, 0, len(pos.Groups)+len(pos.Docs)+len(pos.ZeroCoverage))
	for _, g := range pos.Groups {
		rows = append(rows, map[string]any{
			"kind": "group", "process": g.ProcessName, "processKey": g.ProcessID,
			"subprocess": g.SubprocessName, "subprocessKey": g.SubprocessID,
			"tasks": g.Tasks, "noDoc": g.NoDoc,
		})
	}
	for _, r := range refRows(pos.Docs) {
		r["kind"] = TypeDocument
		rows = append(rows, r)
	}
	for _, z := range pos.ZeroCoverage {
		rows = append(rows, map[string]any{"kind": "zero_coverage", "key": z.Key, "name": z.Name})
	}
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// GetDocument is М-05 документ: impact counts, the full "whom to warn"
// position list, processes with owners, presence across sources. No task
// list by design — 17 positions are always useful, 92 tasks never are.
func (t *Tools) GetDocument(_ context.Context, key string) Envelope {
	idx, e, ok := t.current(key, TypeDocument)
	if !ok {
		return e
	}
	doc, ok := idx.Documents[key]
	if !ok {
		e.fail(ErrNotFound, "no document with this key; resolve the title via find first")
		return t.finish(idx, &e)
	}
	e.Name = doc.Title
	e.Meta = map[string]string{"presence": doc.Presence}
	// url is the recommended link: the OpsCore in-app viewer for an
	// imported page, the external source otherwise. inOpsCore tells the
	// agent which, so it can phrase "open in OpsCore" vs "lives in Notion".
	if doc.Link != "" {
		e.Meta["url"] = doc.Link
	}
	if doc.InOpsCore {
		e.Meta["inOpsCore"] = "yes"
		// Keep the external origin available too, for citation.
		if doc.URL != "" {
			e.Meta["sourceUrl"] = doc.URL
		}
	} else {
		e.Meta["inOpsCore"] = "no"
	}
	if doc.Provider != "" {
		e.Meta["provider"] = doc.Provider
	}
	if doc.Status != "" {
		e.Meta["status"] = doc.Status
	}
	e.Numbers["tasks"] = doc.TaskTotal
	e.Numbers["positions"] = doc.PositionTotal
	e.Numbers["subprocesses"] = doc.SubprocessTotal
	e.Numbers["processes"] = doc.ProcessTotal
	e.Numbers["dependenciesOut"] = len(doc.OutLinks)
	e.Numbers["dependenciesIn"] = len(doc.Backlinks)

	rows := make([]map[string]any, 0, doc.PositionTotal+doc.ProcessTotal+doc.SubprocessTotal)
	for _, r := range refRows(doc.Positions) {
		r["kind"] = TypePosition
		rows = append(rows, r)
	}
	for _, p := range doc.Processes {
		rows = append(rows, map[string]any{
			"kind": TypeProcess, "key": p.Key, "name": p.Name,
			"count": p.Count, "owner": p.Owner,
		})
	}
	for _, r := range refRows(doc.Subprocesses) {
		r["kind"] = TypeSubprocess
		rows = append(rows, r)
	}
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// GetCoverage is М-06 покриття: per-subprocess "tasks / of them without a
// document" pairs, gap-severity sorted (zero-covered first).
func (t *Tools) GetCoverage(_ context.Context, processID string) Envelope {
	idx, e, ok := t.current(processID, TypeProcess)
	if !ok {
		return e
	}
	node, ok := idx.Processes[processID]
	if !ok || node.Kind != responsibility.KindProcess {
		e.fail(ErrNotFound, "coverage is computed per process; pass a process id")
		return t.finish(idx, &e)
	}
	e.Name = node.Name
	pairs := idx.Coverage[processID]
	zero := 0
	rows := make([]map[string]any, 0, len(pairs))
	for _, p := range pairs {
		if p.Tasks == 0 {
			zero++
		}
		rows = append(rows, map[string]any{
			"key": p.SubprocessID, "name": p.Name,
			"tasks": p.Tasks, "noDoc": p.NoDoc,
		})
	}
	e.Numbers["subprocesses"] = len(pairs)
	e.Numbers["zeroCoverage"] = zero
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// GetGaps is М-07 діри: tasks without any document under a process or
// subprocess, by name with the source-row proxy. An empty list is the
// valid answer "no gaps" — never an error.
func (t *Tools) GetGaps(_ context.Context, id string) Envelope {
	idx, e, ok := t.current(id, TypeProcess)
	if !ok {
		return e
	}
	node, ok := idx.Processes[id]
	if !ok {
		e.fail(ErrNotFound, "no catalog node with this id")
		return t.finish(idx, &e)
	}
	e.Type = node.Kind
	e.Name = node.Name
	// A macro has no direct matrix rows — expand it to its child processes
	// and their subprocesses, so get_gaps on a macro reports the real gaps
	// underneath instead of a structurally empty (and falsely reassuring)
	// "no gaps".
	match := map[string]bool{id: true}
	if node.Kind == responsibility.KindMacro {
		for _, pid := range node.Children {
			match[pid] = true
			if p, ok := idx.Processes[pid]; ok {
				for _, sid := range p.Children {
					match[sid] = true
				}
			}
		}
	}
	total := 0
	var gaps []*TaskEntry
	for _, task := range idx.Tasks {
		if !match[task.ProcessID] && !match[task.SubprocessID] {
			continue
		}
		total++
		if !task.HasDoc {
			gaps = append(gaps, task)
		}
	}
	sort.SliceStable(gaps, func(i, j int) bool {
		if gaps[i].Order != gaps[j].Order {
			return gaps[i].Order < gaps[j].Order
		}
		return gaps[i].ID < gaps[j].ID
	})
	rows := make([]map[string]any, 0, len(gaps))
	for _, g := range gaps {
		rows = append(rows, taskRow(g))
	}
	e.Numbers["tasks"] = total
	e.Numbers["tasksNoDoc"] = len(gaps)
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// GetDirection is М-08 напрям, built on the wiki's connected pages: a
// direction is a hub document whose related-pages sections enumerate its
// materials. Resolves a name or accepts a document key directly.
func (t *Tools) GetDirection(_ context.Context, name string) Envelope {
	idx, e, ok := t.current(name, TypeDirection)
	if !ok {
		return e
	}
	doc := idx.Documents[name] // direct key
	if doc == nil {
		cands := idx.Search.Find(name, TypeDocument)
		switch {
		case len(cands) == 0:
			e.fail(ErrNotFound, "no document matches this direction name; list_keys(type=document) enumerates them")
			return t.finish(idx, &e)
		case len(cands) > 1:
			e.Numbers["candidates"] = len(cands)
			n := len(cands)
			if n > 5 {
				n = 5
			}
			e.setList(candidateRows(cands[:n]), len(cands))
			e.fail(ErrAmbiguous, "several documents match; pick a key and call get_direction with it")
			return t.finish(idx, &e)
		}
		doc = idx.Documents[cands[0].Key]
	}
	e.Key = doc.Key
	e.Name = doc.Title
	if len(doc.OutLinks) == 0 {
		e.fail(ErrSourceNotFilled, "this document lists no connected pages, so no direction materials are curated yet; its own graph position is available via get_document")
		return t.finish(idx, &e)
	}
	linked := 0
	rows := make([]map[string]any, 0, len(doc.OutLinks))
	for i, m := range doc.OutLinks {
		row := map[string]any{"position": i + 1, "title": m.Title, "origin": m.Origin}
		if m.Key != "" {
			row["key"] = m.Key
		}
		if m.URL != "" {
			row["url"] = m.URL
		}
		if target, ok := idx.Documents[m.Key]; ok && target.TaskTotal > 0 {
			row["linkedTasks"] = target.TaskTotal
			linked++
		}
		rows = append(rows, row)
	}
	e.Numbers["materials"] = len(doc.OutLinks)
	e.Numbers["linkedToTasks"] = linked
	e.Numbers["unlinked"] = len(doc.OutLinks) - linked
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// CheckConnectivity is М-09 звязність: how the matrix links and the
// document portal agree. The list is the actionable set — matrix
// references with no registered document, impact-sorted.
func (t *Tools) CheckConnectivity(_ context.Context) Envelope {
	idx, e, ok := t.current("connectivity", TypeGraph)
	if !ok {
		return e
	}
	e.Name = "matrix ↔ document portal connectivity"
	both, matrixOnly, catalogOnly := 0, 0, 0
	var missing []*DocAgg
	for _, d := range idx.Documents {
		switch d.Presence {
		case PresenceBoth:
			both++
		case PresenceMatrix:
			matrixOnly++
			missing = append(missing, d)
		case PresenceCatalog:
			catalogOnly++
		}
	}
	sort.SliceStable(missing, func(i, j int) bool {
		if missing[i].TaskTotal != missing[j].TaskTotal {
			return missing[i].TaskTotal > missing[j].TaskTotal
		}
		return missing[i].Title < missing[j].Title
	})
	rows := make([]map[string]any, 0, len(missing))
	for _, d := range missing {
		rows = append(rows, map[string]any{
			"key": d.Key, "title": d.Title, "url": d.URL,
			"tasks": d.TaskTotal, "positions": d.PositionTotal,
		})
	}
	e.Numbers["matrixDocs"] = idx.Global.MatrixDocs
	e.Numbers["registeredDocs"] = idx.Global.RegisteredDocs
	e.Numbers["stitched"] = both
	e.Numbers["matrixOnly"] = matrixOnly
	e.Numbers["catalogOnly"] = catalogOnly
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// GetDefects is М-10 дефекти: registry rows touching any node.
func (t *Tools) GetDefects(_ context.Context, key string) Envelope {
	idx, e, ok := t.current(key, "defects")
	if !ok {
		return e
	}
	ids := idx.DefectsBy[key]
	if len(ids) == 0 {
		// Distinguish "clean node" from "unknown key": an unknown key is
		// E-NOT-FOUND, a known one with no defects is the fact "no defects".
		if !idx.knownKey(key) {
			e.fail(ErrNotFound, "no node with this key")
			return t.finish(idx, &e)
		}
	}
	rows := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		d := idx.defectByID[id]
		if d == nil {
			continue
		}
		rows = append(rows, map[string]any{
			"id": d.ID, "class": d.Class,
			"subjectKey": d.SubjectKey, "subject": d.SubjectName,
			"detail": d.Detail,
		})
	}
	e.Numbers["defects"] = len(rows)
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// GetDependencies is М-11 залежності: document↔document edges from the
// portal's related-pages sections (origin page_links); the curated graph
// will arrive as origin confirmed. A document with no edges gets
// source_not_filled — dependencies not described, which is not the same
// answer as "no such document".
func (t *Tools) GetDependencies(_ context.Context, key string) Envelope {
	idx, e, ok := t.current(key, TypeDocument)
	if !ok {
		return e
	}
	doc, ok := idx.Documents[key]
	if !ok {
		e.fail(ErrNotFound, "no document with this key")
		return t.finish(idx, &e)
	}
	e.Name = doc.Title
	e.Numbers["outbound"] = len(doc.OutLinks)
	e.Numbers["inbound"] = len(doc.Backlinks)
	if len(doc.OutLinks) == 0 && len(doc.Backlinks) == 0 {
		e.setList(nil, 0)
		e.fail(ErrSourceNotFilled, "no dependency edges are recorded for this document — connections are not curated yet, which does not mean the document is independent")
		return t.finish(idx, &e)
	}
	rows := edgeRows(doc.OutLinks, "relies_on")
	rows = append(rows, edgeRows(doc.Backlinks, "relied_on_by")...)
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// SearchTasks is М-12 пошук_задачі: free text → matrix rows with
// executor, escalation owner and document-or-absent. An exact position or
// worker node key (PS:/PSR:/WK:/WKR:, e.g. from whoami or find) lists that
// node's task rows instead — the personalized "my tasks" path.
func (t *Tools) SearchTasks(_ context.Context, query string) Envelope {
	idx, e, ok := t.current(query, TypeTask)
	if !ok {
		return e
	}
	if q := strings.TrimSpace(query); isNodeKey(q) {
		ids, name, found := taskIDsForNodeKey(idx, q)
		if !found {
			e.setList(nil, 0)
			e.fail(ErrNotFound, "no position or worker with this key; keys come from whoami, find or list_keys")
			return t.finish(idx, &e)
		}
		e.Name = name
		rows := make([]map[string]any, 0, min(len(ids), MaxListRows))
		for _, id := range ids {
			if len(rows) == MaxListRows {
				break
			}
			if task := idx.Tasks[id]; task != nil {
				rows = append(rows, taskRow(task))
			}
		}
		e.Numbers["matches"] = len(ids)
		e.setList(rows, len(ids))
		return t.finish(idx, &e)
	}
	cands := idx.Search.Find(query, TypeTask)
	if len(cands) == 0 {
		e.setList(nil, 0)
		e.fail(ErrNotFound, "no matrix task matches this text; try other words or name the process")
		return t.finish(idx, &e)
	}
	rows := make([]map[string]any, 0, len(cands))
	for _, c := range cands {
		if task := idx.Tasks[c.Key]; task != nil {
			rows = append(rows, taskRow(task))
		}
	}
	e.Numbers["matches"] = len(rows)
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// isNodeKey reports whether the query is addressed to the position/worker
// key space rather than free text — the four synthetic prefixes never occur
// in real task names, so key mode and name search cannot collide.
func isNodeKey(q string) bool {
	for _, p := range []string{keyPosLinked, keyPosRaw, keyWorker, keyWorkerRaw} {
		if strings.HasPrefix(q, p) {
			return true
		}
	}
	return false
}

// taskIDsForNodeKey resolves an exact position/worker key to its task row
// ids. Every aggregate in the maps holds at least one row (they are built
// from rows), so a found node always yields a non-empty list.
func taskIDsForNodeKey(idx *Index, q string) (ids []string, name string, found bool) {
	if pos, ok := idx.Positions[q]; ok {
		return pos.TaskIDs, pos.Name, true
	}
	if w, ok := idx.Workers[q]; ok {
		return w.TaskIDs, w.Name, true
	}
	return nil, "", false
}

var listableKinds = map[string]bool{
	TypeMacro: true, TypeProcess: true, TypeSubprocess: true,
	TypePosition: true, TypeWorker: true, TypeDocument: true, TypeTask: true,
}

// ListKeys is the OpsCore key-recovery extension: enumerate the value
// space of one node type, optionally narrowed, in stable 50-row pages.
func (t *Tools) ListKeys(_ context.Context, kind, query string, offset int) Envelope {
	idx, e, ok := t.current(kind, kind)
	if !ok {
		return e
	}
	if !listableKinds[kind] {
		e.fail(ErrNotFound, "unknown type; one of: macro, process, subprocess, position, worker, document, task")
		return t.finish(idx, &e)
	}
	page, total := idx.Search.ListKeys(kind, query, offset, MaxListRows)
	e.Numbers["total"] = total
	e.Numbers["offset"] = offset
	e.List = candidateRows(page)
	e.Completeness = Completeness{Shown: len(page), Total: total}
	return t.finish(idx, &e)
}

// GetDocumentContent is the second OpsCore extension: the portal
// document's typed sections rendered as text, read live from the
// documents collection so the index itself stays metadata-only.
func (t *Tools) GetDocumentContent(ctx context.Context, id string, section *int, offset int) Envelope {
	idx, e, ok := t.current(id, TypeDocument)
	if !ok {
		return e
	}
	if offset < 0 {
		// pageOf would clamp anyway; clamp here too so the echoed
		// contentOffset matches what was actually served and the agent's
		// next-page arithmetic stays sound.
		offset = 0
	}
	if agg, ok := idx.Documents[id]; ok && agg.ID == "" {
		e.Name = agg.Title
		hint := "this matrix link has no registered portal document — no in-app content exists"
		if agg.URL != "" {
			hint += "; the source lives at " + agg.URL
		}
		e.fail(ErrSourceNotFilled, hint)
		return t.finish(idx, &e)
	}
	var doc documents.Document
	var err error
	if t.reader != nil {
		// Who reads the content is the documents' rule, asked as the caller —
		// the index only knows the card.
		doc, err = t.reader.ReadContent(documents.DefaultReadVia(ctx, documents.ViaMCP), id)
		if errors.Is(err, documents.ErrContentRestricted) {
			e.Name = doc.Title
			e.fail(ErrClosed, "the content of this document is restricted (access: "+restrictedTo(doc.Access)+"); its card and place in the graph are available via get_document")
			return t.finish(idx, &e)
		}
	} else {
		doc, err = t.svc.docs.Get(ctx, id)
		// A document closed since the index was built is not served: the
		// index can lag a change by a rebuild.
		if err == nil && !doc.OpenToAll() {
			err = documents.ErrNotFound
		}
	}
	if err != nil {
		if errors.Is(err, documents.ErrNotFound) {
			e.fail(ErrNotFound, "no portal document with this id")
		} else {
			e.fail(ErrUnavailable, "document store read failed; retry later")
		}
		return t.finish(idx, &e)
	}
	e.Name = doc.Title
	if t.gated && (doc.Graph == nil || doc.Graph.Sensitivity != "low") {
		e.fail(ErrClosed, "this document's content is closed by its sensitivity; its place in the graph is available via get_document")
		return t.finish(idx, &e)
	}
	e.Meta = map[string]string{"status": doc.Status, "kind": doc.Kind, "lang": doc.Lang}
	// For an imported page the recommended link is the OpsCore viewer; the
	// external origin stays available as sourceUrl. A link-only page keeps
	// its source as the url (handled below via source_not_filled).
	if doc.Status != documents.StatusLinkOnly && idx.BaseURL != "" {
		e.Meta["url"] = idx.BaseURL + "/wiki/doc/" + doc.ID
		e.Meta["inOpsCore"] = "yes"
		if doc.Source != nil && doc.Source.URL != "" {
			e.Meta["sourceUrl"] = doc.Source.URL
		}
	} else if doc.Source != nil && doc.Source.URL != "" {
		e.Meta["url"] = doc.Source.URL
		e.Meta["inOpsCore"] = "no"
	}
	if len(doc.Sections) == 0 {
		hint := "this document has no parsed content"
		if doc.Status == documents.StatusLinkOnly && doc.Source != nil {
			hint = "link-only document — the content lives at " + doc.Source.URL + " (" + doc.Source.Provider + ")"
		}
		e.fail(ErrSourceNotFilled, hint)
		return t.finish(idx, &e)
	}

	if section != nil {
		// Any out-of-range index — negative included — is the same taxonomy:
		// the section does not exist.
		if *section < 0 || *section >= len(doc.Sections) {
			e.fail(ErrNotFound, fmt.Sprintf("section %d does not exist; the document has %d", *section, len(doc.Sections)))
			return t.finish(idx, &e)
		}
		s := doc.Sections[*section]
		page, shown, total := pageOf(renderSection(s), offset)
		e.Content = page
		e.Numbers["sections"] = len(doc.Sections)
		e.Numbers["contentChars"] = total
		e.Numbers["contentShown"] = shown
		e.Numbers["contentOffset"] = offset
		e.setList([]map[string]any{{
			"index": *section, "type": s.Type, "heading": sectionHeading(s), "chars": total,
		}}, 1)
		return t.finish(idx, &e)
	}

	rows := make([]map[string]any, 0, len(doc.Sections))
	for i, s := range doc.Sections {
		rows = append(rows, map[string]any{
			"index": i, "type": s.Type, "heading": sectionHeading(s),
			"chars": len([]rune(renderSection(s))),
		})
	}
	page, shown, total := pageOf(renderDocument(doc), offset)
	e.Content = page
	e.Numbers["sections"] = len(doc.Sections)
	e.Numbers["contentChars"] = total
	e.Numbers["contentShown"] = shown
	e.Numbers["contentOffset"] = offset
	e.setList(rows, len(rows))
	return t.finish(idx, &e)
}

// knownKey reports whether a key names any node of the index.
func (x *Index) knownKey(key string) bool {
	if _, ok := x.Processes[key]; ok {
		return true
	}
	if _, ok := x.Positions[key]; ok {
		return true
	}
	if _, ok := x.Workers[key]; ok {
		return true
	}
	if _, ok := x.Documents[key]; ok {
		return true
	}
	if _, ok := x.Tasks[key]; ok {
		return true
	}
	return false
}

// restrictedTo names who reads a closed document, for the E-CLOSED hint.
func restrictedTo(access string) string {
	switch access {
	case documents.AccessChiefs:
		return "chiefs only"
	case documents.AccessPeople:
		return "named people only"
	case documents.AccessDepartment:
		return "its department only"
	case documents.AccessProject:
		return "its projects only"
	}
	return "restricted"
}
