package wikigraph

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Methods are the 16 access methods of graph spec 4 v2.2 §5 over a Service
// snapshot. Transport independent: the MCP server and the guide engine
// both call these; tests call them against a fixture index.
type Methods struct {
	svc *Service
}

func NewMethods(svc *Service) *Methods { return &Methods{svc: svc} }

// current returns the live snapshot or an E-UNAVAILABLE envelope.
func (m *Methods) current(ctx context.Context, key, typ string) (*Index, Envelope, bool) {
	idx := m.svc.IndexFor(ctx)
	if idx == nil {
		e := Envelope{Key: key, Type: typ, Numbers: map[string]int{}, Meta: map[string]string{}, List: []map[string]any{}, Defects: []string{}}
		e.Fail(ErrUnavailable, "no index has been built yet; answers from model memory are forbidden — report the outage instead")
		return nil, e, false
	}
	return idx, idx.NewEnvelope(key, typ, ""), true
}

// finish stamps E-INDEX-STALE when rebuilds keep failing: the data is
// still served, the agent sees both the answer and its age.
func (m *Methods) finish(idx *Index, e *Envelope) Envelope {
	if e.Error == "" && m.svc.Stale() {
		e.Error = ErrIndexStale
		e.Hint = "index rebuilds are failing; data is as of " + idx.BuiltAt.Format("2006-01-02 15:04") + " UTC"
	}
	if len(e.Meta) == 0 {
		e.Meta = nil
	}
	return *e
}

var findKinds = map[string][]string{
	"":             nil,
	TypeProcess:    {TypeProcess},
	TypeSubprocess: {TypeSubprocess},
	TypePosition:   {TypePosition},
	TypeEmployee:   {TypeEmployee},
	TypeDocument:   {TypeDocument},
	TypeDirection:  {TypeDirection},
	TypeConcept:    {TypeConcept},
	TypeTask:       {TypeTask},
}

func candidateRows(cands []Candidate) []map[string]any {
	rows := make([]map[string]any, 0, len(cands))
	for _, c := range cands {
		row := map[string]any{"key": c.Key, "type": c.Type, "name": c.Name, "info": c.Info}
		if c.GraphID != "" {
			row["graphId"] = c.GraphID
		}
		if len(c.Aliases) > 0 {
			row["aliases"] = c.Aliases
		}
		rows = append(rows, row)
	}
	return rows
}

// Find is М-01 знайти: free text → candidate keys. 0 → E-NOT-FOUND;
// 1 → the caller proceeds; 2–5 → ask; >5 → E-AMBIGUOUS with the by-type
// breakdown and the first five.
func (m *Methods) Find(ctx context.Context, query, typ string) Envelope {
	idx, e, ok := m.current(ctx, query, TypeQuery)
	if !ok {
		return e
	}
	kinds, known := findKinds[typ]
	if !known {
		e.Fail(ErrBadInput, "unknown type filter; one of: process, subprocess, position, employee, document, direction, concept, task")
		return m.finish(idx, &e)
	}
	cands := idx.Search.Find(query, kinds...)
	e.Numbers["candidates"] = len(cands)
	shown := candidateRows(cands)
	one := m.nameVersions(ctx, idx, &e, cands, shown)
	switch {
	case len(cands) == 0:
		e.SetList(nil, 0)
		e.Fail(ErrNotFound, "nothing in the graph matches this text; try another wording, the other language, or graph_list_keys")
	case len(cands) > 5 && !one:
		byType := map[string]int{}
		for _, c := range cands {
			byType[c.Type]++
		}
		parts := make([]string, 0, len(byType))
		for k, n := range byType {
			parts = append(parts, fmt.Sprintf("%s: %d", k, n))
		}
		sort.Strings(parts)
		e.SetList(shown[:5], len(cands))
		e.Fail(ErrAmbiguous, "too many candidates ("+strings.Join(parts, ", ")+"); narrow by type or a longer phrase")
	default:
		e.SetList(shown, len(cands))
	}
	return m.finish(idx, &e)
}

// GraphOverview is М-02 граф: whole-graph numbers, no list.
func (m *Methods) GraphOverview(ctx context.Context) Envelope {
	idx, e, ok := m.current(ctx, "graph", TypeGraph)
	if !ok {
		return e
	}
	g := idx.Global
	e.Name = "knowledge graph"
	for k, v := range map[string]int{
		"tasks": g.Tasks, "processes": g.Processes, "matrixProcesses": g.MatrixProcesses, "subprocesses": g.Subprocesses,
		"positions": g.Positions, "employees": g.Employees,
		"documents": g.Documents, "matrixDocs": g.MatrixDocs, "catalogDocs": g.CatalogDocs, "catalogPositions": g.CatalogPositions,
		"edges": g.Edges, "links": g.Links,
		"tasksWithDoc": g.TasksWithDoc, "tasksNoDoc": g.TasksNoDoc, "tasksNoDocPct": g.NoDocPct,
		"tasksNoDocExclWrong": g.TasksNoNonWrong, "tasksNoCover": g.TasksNoCover,
		"concepts": g.Concepts, "conceptOrphans": g.ConceptOrphans, "directions": g.Directions,
		"defects": g.Defects,
	} {
		e.Numbers[k] = v
	}
	for k, n := range g.DefectsByKey {
		e.Numbers["defects_"+k] = n
		e.Numbers["open_"+k] = g.OpenByKey[k]
	}
	for k, n := range g.LinksByClass {
		e.Numbers["links_"+k] = n
	}
	if idx.Passport.Built != "" {
		e.Meta["built"] = idx.Passport.Built
		e.Meta["version"] = idx.Passport.V
		e.Meta["contract"] = idx.Passport.Contract
		e.Meta["scope"] = idx.Passport.Scope
	}
	e.Numbers["consistencyMismatches"] = len(idx.Consistency)
	e.SetList(nil, 0)
	return m.finish(idx, &e)
}

func countedRow(kind string, c Counted) map[string]any {
	row := map[string]any{"kind": kind, "key": c.Key, "name": c.Name, "tasks": c.Count}
	if c.GraphID != "" {
		row["graphId"] = c.GraphID
	}
	if c.NoDoc > 0 {
		row["noDoc"] = c.NoDoc
	}
	if c.NoValid > 0 {
		row["noDocExclWrong"] = c.NoValid
	}
	if c.URL != "" {
		row["url"] = c.URL
	}
	if c.Type != "" {
		row["type"] = c.Type
	}
	if len(c.ByClass) > 0 {
		row["byClass"] = c.ByClass
	}
	if kind == TypeProcess {
		row["owner"] = c.Owner
		row["ownerSet"] = c.OwnerSet
	}
	return row
}

func ownerMeta(e *Envelope, p *ProcAgg) {
	e.Meta["ownerSet"] = strconv.FormatBool(p.OwnerSet)
	if p.OwnerSet {
		e.Meta["owner"] = p.OwnerName
		e.Meta["ownerKey"] = p.OwnerKey
		if p.OwnerRaw != "" && p.OwnerRaw != p.OwnerName {
			e.Meta["ownerRaw"] = p.OwnerRaw
		}
	}
}

// GetProcess is М-03 процес: numbers, positions with task counts, documents
// with task counts and class breakdown, owner. Coverage detail and gap rows
// live in their own methods (§5.1).
func (m *Methods) GetProcess(ctx context.Context, id string) Envelope {
	idx, e, ok := m.current(ctx, id, TypeProcess)
	if !ok {
		return e
	}
	key := idx.Resolve(id)
	p := idx.Procs[key]
	if p == nil {
		e.Fail(ErrNotFound, "no process with this id; resolve the name via graph_find first")
		return m.finish(idx, &e)
	}
	e = idx.NewEnvelope(key, TypeProcess, p.Name)
	ownerMeta(&e, p)
	if p.Regulation != "" {
		if d := idx.Docs[p.Regulation]; d != nil {
			e.Meta["regulation"] = d.Title
			e.Meta["regulationKey"] = d.ID
			e.Meta["regulationUrl"] = d.Link
		}
	}
	e.Numbers["tasks"] = p.Tasks
	e.Numbers["subprocesses"] = len(p.SubIDs)
	e.Numbers["positions"] = len(p.Positions)
	e.Numbers["documents"] = len(p.Docs)
	e.Numbers["tasksNoDoc"] = p.NoLink
	if p.Tasks > 0 {
		e.Numbers["tasksNoDocPct"] = p.NoLink * 100 / p.Tasks
	}
	e.Numbers["tasksNoDocExclWrong"] = p.NoNonWrong
	e.Numbers["tasksNoCover"] = p.NoCover
	e.Numbers["zeroAnySubs"] = p.ZeroAny
	e.Numbers["zeroCoverSubs"] = p.ZeroCover
	// Мозок §2.3: a process slice gives the unique positions first, then
	// the executor slots — a task done by two roles is two slots.
	slots := 0
	for _, c := range p.Positions {
		slots += c.Count
	}
	e.Numbers["positionSlots"] = slots
	// The defective rows (G47) are their own block, apart from the
	// process's other defects (Тестсьют v1.12 T-18).
	defRows := idx.DefectiveRows(key)
	e.Numbers["defectiveRows"] = len(defRows)
	if len(defRows) > 0 {
		e.Meta["defectiveRows"] = joinInts(defRows)
	}
	rows := make([]map[string]any, 0, len(p.Positions)+len(p.Docs))
	for _, c := range p.Positions {
		rows = append(rows, countedRow(TypePosition, c))
	}
	for _, c := range p.Docs {
		rows = append(rows, countedRow(TypeDocument, c))
	}
	e.SetList(rows, len(rows))
	return m.finish(idx, &e)
}

// GetPosition is М-04 посада: tasks total / with document / without,
// processes with task counts, documents with counts and classes,
// zero-covered subprocesses in the position's zone.
func (m *Methods) GetPosition(ctx context.Context, id string) Envelope {
	idx, e, ok := m.current(ctx, id, TypePosition)
	if !ok {
		return e
	}
	key := idx.Resolve(id)
	pos := idx.Positions[key]
	if pos == nil {
		e.Fail(ErrNotFound, "no position with this key; resolve the name via graph_find or graph_list_keys(type=position)")
		return m.finish(idx, &e)
	}
	e = idx.NewEnvelope(key, TypePosition, pos.Name)
	e.Meta["linked"] = strconv.FormatBool(pos.Linked)
	if !pos.Linked {
		e.Meta["raw"] = pos.Raw
	}
	if len(pos.Holders) > 0 {
		names := make([]string, 0, len(pos.Holders))
		for _, h := range pos.Holders {
			names = append(names, h.Name)
		}
		e.Meta["holders"] = strings.Join(names, " · ")
	}
	e.Numbers["tasks"] = pos.Tasks
	e.Numbers["tasksWithDoc"] = pos.WithDoc
	e.Numbers["tasksNoDoc"] = pos.NoDoc
	e.Numbers["tasksNoDocExclWrong"] = pos.NoValid
	e.Numbers["tasksWithDocExclWrong"] = pos.Tasks - pos.NoValid
	e.Numbers["tasksNoCover"] = pos.NoCover
	e.Numbers["tasksCovered"] = pos.Tasks - pos.NoCover
	e.Numbers["processes"] = len(pos.ByProc)
	e.Numbers["documents"] = len(pos.Docs)
	e.Numbers["zeroCoverSubs"] = len(pos.ZeroCoverSubs)
	rows := make([]map[string]any, 0, len(pos.ByProc)+len(pos.Docs)+len(pos.ZeroCoverSubs))
	for _, c := range pos.ByProc {
		rows = append(rows, countedRow(TypeProcess, c))
	}
	for _, c := range pos.Docs {
		rows = append(rows, countedRow(TypeDocument, c))
	}
	for _, c := range pos.ZeroCoverSubs {
		rows = append(rows, countedRow("zeroCoverSub", c))
	}
	e.SetList(rows, len(rows))
	return m.finish(idx, &e)
}

func docMeta(e *Envelope, d *DocAgg) {
	e.Meta["url"] = d.Link
	if d.InOpsCore {
		e.Meta["inOpsCore"] = "yes"
		if d.URL != "" {
			e.Meta["sourceUrl"] = d.URL
		}
	} else {
		e.Meta["inOpsCore"] = "no"
	}
	e.Meta["type"] = d.Type
	e.Meta["presence"] = d.Presence
	e.Meta["struct"] = d.Struct
	if d.DocStatus != "" {
		e.Meta["status"] = d.DocStatus
	}
	if d.Sens != "" {
		e.Meta["sensitivity"] = d.Sens
	}
	if d.Prov != "" {
		e.Meta["provenance"] = d.Prov
	}
	if d.Lang != "" {
		e.Meta["lang"] = d.Lang
	}
	if d.Level != "" {
		e.Meta["level"] = d.Level
	}
	if d.Audience != "" {
		e.Meta["audience"] = d.Audience
	}
	if d.CatPos > 0 {
		e.Meta["catalogPos"] = strconv.Itoa(d.CatPos)
		e.Meta["catalogSection"] = d.CatSect
	}
	if d.Restricted {
		// The card is everyone's; the content is not (G107).
		e.Meta["contentRestricted"] = "yes"
		e.Meta["access"] = d.Access
	}
}

// GetDocument is М-05 документ: impact counts without wrong links, the
// full "whom to warn" position list, processes with owners, subprocesses,
// aliases, sub-pages, concepts defined and assumed. No task list by design.
func (m *Methods) GetDocument(ctx context.Context, id string) Envelope {
	idx, e, ok := m.current(ctx, id, TypeDocument)
	if !ok {
		return e
	}
	key := idx.Resolve(id)
	d := idx.Docs[key]
	if d == nil {
		e.Fail(ErrNotFound, "no document with this key; resolve the title via graph_find first")
		return m.finish(idx, &e)
	}
	e = idx.NewEnvelope(key, TypeDocument, d.Title)
	docMeta(&e, d)
	versions := m.versionsOf(ctx, d.ID)[d.ID]
	for _, v := range versions {
		if v.ID != d.ID {
			continue
		}
		e.Meta["versionLang"] = versionMark(v.Lang)
		e.Meta["mainVersion"] = versions[0].ID
		if v.StaleSince != nil {
			e.Meta["translationStaleSince"] = v.StaleSince.Format(versionDate)
		}
	}
	e.Numbers["links"] = d.Links
	e.Numbers["tasks"] = d.TasksEff
	e.Numbers["positions"] = d.PositionsEff
	e.Numbers["subprocesses"] = d.SubsEff
	e.Numbers["processes"] = d.ProcsEff
	e.Numbers["tasksAll"] = d.TasksAll
	e.Numbers["positionsAll"] = d.PositionsAll
	for k, n := range d.ByClass {
		e.Numbers["class_"+k] = n
	}
	e.Numbers["defines"] = len(d.Defines)
	e.Numbers["assumes"] = len(d.Assumes)
	e.Numbers["reliesOn"] = len(d.Req)
	e.Numbers["reliedOnBy"] = len(d.ReqBy)
	e.Meta["foundation"] = foundation(d)
	rows := make([]map[string]any, 0, 16)
	for _, c := range d.Positions {
		rows = append(rows, countedRow(TypePosition, c))
	}
	for _, c := range d.Procs {
		rows = append(rows, countedRow(TypeProcess, c))
	}
	for _, c := range d.Subs {
		rows = append(rows, countedRow(TypeSubprocess, c))
	}
	for _, a := range d.Aliases {
		rows = append(rows, map[string]any{"kind": "alias", "name": a})
	}
	for _, sp := range d.SubPages {
		row := map[string]any{"kind": "subPage", "name": sp.Title}
		if sp.URL != "" {
			row["url"] = sp.URL
		}
		rows = append(rows, row)
	}
	for _, row := range otherVersions(idx, versions, d.ID) {
		row["kind"] = "version"
		rows = append(rows, row)
	}
	for _, cid := range d.Defines {
		if c := idx.Concepts[cid]; c != nil {
			rows = append(rows, map[string]any{"kind": "defines", "key": c.ID, "graphId": c.GraphID, "name": c.Name})
		}
	}
	for _, cid := range d.Assumes {
		if c := idx.Concepts[cid]; c != nil {
			rows = append(rows, map[string]any{"kind": "assumes", "key": c.ID, "graphId": c.GraphID, "name": c.Name})
		}
	}
	e.SetList(rows, len(rows))
	return m.finish(idx, &e)
}

// GetCoverage is М-06 покриття: per-subprocess rows "tasks / without a
// document / without a covering link", zero-covered first. Two numbers,
// both: no document at all, and no document one can work by.
func (m *Methods) GetCoverage(ctx context.Context, id string) Envelope {
	idx, e, ok := m.current(ctx, id, TypeProcess)
	if !ok {
		return e
	}
	key := idx.Resolve(id)
	p := idx.Procs[key]
	if p == nil {
		e.Fail(ErrNotFound, "coverage is computed per process; pass a process id")
		return m.finish(idx, &e)
	}
	e = idx.NewEnvelope(key, TypeProcess, p.Name)
	ownerMeta(&e, p)
	e.Meta["rule"] = "covering classes: describes, describes_media, tool; concerns and wrong do not cover"
	e.Numbers["subprocesses"] = len(p.SubCoverage)
	e.Numbers["zeroAnySubs"] = p.ZeroAny
	e.Numbers["zeroCoverSubs"] = p.ZeroCover
	e.Numbers["tasks"] = p.Tasks
	e.Numbers["tasksNoDoc"] = p.NoLink
	e.Numbers["tasksNoDocExclWrong"] = p.NoNonWrong
	e.Numbers["tasksNoCover"] = p.NoCover
	rows := make([]map[string]any, 0, len(p.SubCoverage))
	for _, c := range p.SubCoverage {
		row := map[string]any{"key": c.Key, "name": c.Name, "tasks": c.Tasks, "noDoc": c.NoDoc, "noDocExclWrong": c.NoValid, "noCover": c.NoCover, "zero": c.NoCover == c.Tasks}
		if c.GraphID != "" {
			row["graphId"] = c.GraphID
		}
		rows = append(rows, row)
	}
	e.SetList(rows, len(rows))
	return m.finish(idx, &e)
}

func (m *Methods) taskRow(idx *Index, t *TaskAgg) map[string]any {
	row := map[string]any{"key": t.Key, "task": t.Name}
	if t.GraphID != "" {
		row["graphId"] = t.GraphID
	}
	if t.Row > 0 {
		row["row"] = t.Row
	}
	if t.PositionKey != "" {
		row["position"] = t.PositionName
		row["positionKey"] = t.PositionKey
	}
	if len(t.PositionKeys) > 1 {
		// Every role of the task, the main one first (G101).
		ps := make([]map[string]any, 0, len(t.PositionKeys))
		for _, pk := range t.PositionKeys {
			if p := idx.Positions[pk]; p != nil {
				ps = append(ps, map[string]any{"key": pk, "name": p.Name})
			}
		}
		row["positions"] = ps
	}
	if t.EmployeeKey != "" {
		row["employee"] = t.EmployeeName
	}
	// Who does it is whoever holds its roles in 1C now; a linked role
	// nobody holds is a vacancy.
	if len(t.Responsible) > 0 {
		row["responsible"] = t.Responsible
	} else if taskLinked(idx, t) {
		row["vacant"] = true
	}
	procs := make([]map[string]any, 0, len(t.Procs))
	for _, pr := range t.Procs {
		p := idx.Procs[pr.Key]
		pm := map[string]any{"key": pr.Key, "name": pr.Name, "ownerSet": p.OwnerSet}
		if p.OwnerSet {
			pm["owner"] = p.OwnerName
		}
		if pr.GraphID != "" {
			pm["graphId"] = pr.GraphID
		}
		procs = append(procs, pm)
	}
	row["processes"] = procs
	if len(t.Subs) > 0 {
		row["subprocess"] = t.Subs[0].Name
		row["subprocessKey"] = t.Subs[0].Key
	}
	docs := make([]map[string]any, 0, len(t.Docs))
	for _, dl := range t.Docs {
		dm := map[string]any{"key": dl.Key, "title": dl.Name, "url": dl.URL, "type": dl.Type, "class": dl.Class, "origin": dl.Origin}
		if dl.GraphID != "" {
			dm["graphId"] = dl.GraphID
		}
		if dl.Why != "" {
			dm["why"] = dl.Why
		}
		docs = append(docs, dm)
	}
	row["documents"] = docs
	row["covered"] = t.Covered
	return row
}

// taskLinked reports whether one of the task's roles is matched to 1C.
func taskLinked(idx *Index, t *TaskAgg) bool {
	for _, pk := range t.PositionKeys {
		if p := idx.Positions[pk]; p != nil && p.Linked {
			return true
		}
	}
	return false
}

// GetGaps is М-07 діри: tasks without any document and, separately, tasks
// whose only links are concerns, under a process or subprocess. Paged.
func (m *Methods) GetGaps(ctx context.Context, id string, offset int) Envelope {
	idx, e, ok := m.current(ctx, id, TypeProcess)
	if !ok {
		return e
	}
	key := idx.Resolve(id)
	var keys []string
	var name, typ string
	var owner *ProcAgg
	if p := idx.Procs[key]; p != nil {
		keys, name, typ, owner = p.TaskKeys, p.Name, TypeProcess, p
	} else if s := idx.Subs[key]; s != nil {
		keys, name, typ = s.TaskKeys, s.Name, TypeSubprocess
		if len(s.ProcIDs) > 0 {
			owner = idx.Procs[s.ProcIDs[0]]
		}
	} else {
		e.Fail(ErrNotFound, "no process or subprocess with this id")
		return m.finish(idx, &e)
	}
	e = idx.NewEnvelope(key, typ, name)
	if owner != nil {
		ownerMeta(&e, owner)
		if typ == TypeSubprocess {
			e.Meta["process"] = owner.Name
			e.Meta["processKey"] = owner.ID
		}
	}
	var noDoc, concernsOnly []map[string]any
	positions := map[string]bool{}
	noLink := 0
	for _, k := range keys {
		t := idx.Tasks[k]
		for _, pk := range t.PositionKeys {
			positions[pk] = true
		}
		// A wrong-only link is "no document" for the person (Мозок 2.5);
		// the numbers still carry the strict "no link at all" count.
		switch {
		case !t.HasNonWrong:
			r := m.taskRow(idx, t)
			r["kind"] = "noDoc"
			noDoc = append(noDoc, r)
		case !t.Covered:
			r := m.taskRow(idx, t)
			r["kind"] = "concernsOnly"
			concernsOnly = append(concernsOnly, r)
		}
		if !t.HasLink {
			noLink++
		}
	}
	byRow := func(rows []map[string]any) {
		sort.SliceStable(rows, func(i, j int) bool {
			ri, _ := rows[i]["row"].(int)
			rj, _ := rows[j]["row"].(int)
			if ri != rj {
				return ri < rj
			}
			return rows[i]["task"].(string) < rows[j]["task"].(string)
		})
	}
	byRow(noDoc)
	byRow(concernsOnly)
	e.Numbers["tasks"] = len(keys)
	e.Numbers["tasksNoDoc"] = noLink
	e.Numbers["tasksNoDocExclWrong"] = len(noDoc)
	e.Numbers["tasksConcernsOnly"] = len(concernsOnly)
	e.Numbers["tasksNoCover"] = len(noDoc) + len(concernsOnly)
	e.Numbers["positions"] = len(positions)
	all := append(noDoc, concernsOnly...)
	pg, total := page(all, offset)
	e.SetPage(pg, offset, total)
	return m.finish(idx, &e)
}

// GetDirection is М-08 напрям: materials of a training direction with
// their catalog positions and sections, and how many are attached to
// matrix tasks. Accepts a name or a direction key / pipeline id.
func (m *Methods) GetDirection(ctx context.Context, name string, offset int) Envelope {
	idx, e, ok := m.current(ctx, name, TypeDirection)
	if !ok {
		return e
	}
	key := idx.Resolve(name)
	dir := idx.Dirs[key]
	if dir == nil {
		cands := idx.Search.Find(name, TypeDirection)
		switch {
		case len(cands) == 0:
			e.Fail(ErrNotFound, "no training direction matches this name; graph_list_keys(type=direction) enumerates them")
			return m.finish(idx, &e)
		case len(cands) > 1:
			e.Numbers["candidates"] = len(cands)
			e.SetList(candidateRows(cands), len(cands))
			e.Fail(ErrAmbiguous, "several directions match; pick a key and call graph_direction with it")
			return m.finish(idx, &e)
		}
		dir = idx.Dirs[cands[0].Key]
	}
	e = idx.NewEnvelope(dir.ID, TypeDirection, dir.Name)
	e.Numbers["materials"] = len(dir.Docs)
	e.Numbers["attached"] = dir.Attached
	e.Numbers["unattached"] = len(dir.Docs) - dir.Attached
	e.Numbers["sections"] = len(dir.BySection)
	rows := make([]map[string]any, 0, len(dir.Docs))
	bySection := make([]map[string]any, 0, len(dir.BySection))
	sections := make([]string, 0, len(dir.BySection))
	for s := range dir.BySection {
		sections = append(sections, s)
	}
	sort.Strings(sections)
	for _, s := range sections {
		bySection = append(bySection, map[string]any{"name": s, "count": dir.BySection[s]})
	}
	for _, id := range dir.Docs {
		d := idx.Docs[id]
		row := map[string]any{"kind": "material", "key": d.ID, "name": d.Title, "url": d.Link, "type": d.Type, "attached": d.TasksEff > 0, "tasks": d.TasksEff}
		if d.GraphID != "" {
			row["graphId"] = d.GraphID
		}
		if d.CatPos > 0 {
			row["catalogPos"] = d.CatPos
			row["section"] = d.CatSect
		}
		if d.Level != "" {
			row["level"] = d.Level
		}
		if d.Audience != "" {
			row["audience"] = d.Audience
		}
		rows = append(rows, row)
	}
	if len(bySection) > 0 {
		e.Sections = map[string][]map[string]any{"sections": bySection}
	}
	pg, total := page(rows, offset)
	e.SetPage(pg, offset, total)
	return m.finish(idx, &e)
}

// CheckConnectivity is М-09 звязність: how the matrix and the training
// catalog agree. Documents first, storage second (Мозок 7.11).
func (m *Methods) CheckConnectivity(ctx context.Context) Envelope {
	idx, e, ok := m.current(ctx, "connectivity", TypeGraph)
	if !ok {
		return e
	}
	e.Name = "matrix ↔ training catalog connectivity"
	var outside, stitched []*DocAgg
	catalogOnly := 0
	byProv := map[string]int{}
	for _, d := range idx.Docs {
		switch d.Presence {
		case PresenceBoth:
			stitched = append(stitched, d)
		case PresenceMatrix:
			outside = append(outside, d)
			prov := d.Prov
			if prov == "" {
				prov = d.Provider
			}
			byProv[prov]++
		case PresenceCatalog:
			catalogOnly++
		}
	}
	sort.SliceStable(outside, func(i, j int) bool {
		if outside[i].TasksEff != outside[j].TasksEff {
			return outside[i].TasksEff > outside[j].TasksEff
		}
		return outside[i].Title < outside[j].Title
	})
	sort.SliceStable(stitched, func(i, j int) bool { return stitched[i].Title < stitched[j].Title })
	e.Numbers["matrixDocs"] = idx.Global.MatrixDocs
	e.Numbers["inCatalog"] = len(stitched)
	e.Numbers["outsideCatalog"] = len(outside)
	e.Numbers["catalogOnly"] = catalogOnly
	e.Numbers["uniqueTotal"] = idx.Global.Documents
	e.Numbers["catalogPositions"] = idx.Global.CatalogPositions
	for prov, n := range byProv {
		e.Numbers["outside_"+prov] = n
	}
	e.Numbers["catalogLinked"] = idx.Global.CatalogLinked
	e.Numbers["catalogUnlinked"] = idx.Global.CatalogDocs - idx.Global.CatalogLinked
	for _, k := range []string{"дублі", "без_посилання", "версії"} {
		e.Numbers["defects_"+k] = idx.Global.DefectsByKey[k]
		e.Numbers["open_"+k] = idx.Global.OpenByKey[k]
	}
	rows := make([]map[string]any, 0, len(outside)+len(stitched))
	for _, d := range outside {
		row := map[string]any{"kind": "outside", "key": d.ID, "name": d.Title, "url": d.Link, "tasks": d.TasksEff, "positions": d.PositionsEff, "provenance": d.Prov}
		if d.GraphID != "" {
			row["graphId"] = d.GraphID
		}
		rows = append(rows, row)
	}
	for _, d := range stitched {
		row := map[string]any{"kind": "stitched", "key": d.ID, "name": d.Title, "catalogPos": d.CatPos, "catalogName": d.CatTitle}
		if d.GraphID != "" {
			row["graphId"] = d.GraphID
		}
		rows = append(rows, row)
	}
	e.SetList(rows, len(rows))
	return m.finish(idx, &e)
}

func defectRow(d *graph.Defect) map[string]any {
	row := map[string]any{
		"id": d.ID, "key": d.Key, "class": d.Cls, "object": d.Obj,
		"text": d.Text, "effect": d.Effect, "status": d.Status,
		"processes": d.Procs,
	}
	if d.Ref != "" {
		row["ref"] = d.Ref
	}
	if d.Src != "" {
		row["source"] = d.Src
	}
	if len(d.Tasks) > 0 {
		row["tasks"] = d.Tasks
	}
	if len(d.Docs) > 0 {
		row["documents"] = d.Docs
	}
	if d.Resolution != "" {
		row["resolution"] = d.Resolution
	}
	return row
}

// GetDefects is М-10 дефекти: the registry rows under one of the nine keys,
// or every row touching a node. An unknown key is E-BAD-INPUT, a node with
// no defects is an empty list. Paged.
func (m *Methods) GetDefects(ctx context.Context, key string, offset int) Envelope {
	idx, e, ok := m.current(ctx, key, TypeDefect)
	if !ok {
		return e
	}
	k := strings.TrimSpace(key)
	var ids []string
	switch {
	case graph.ValidDefectKey(k):
		ids = idx.DefectsByKey[k]
		e.Meta["defectKey"] = k
	default:
		node := idx.Resolve(k)
		if d := idx.Defects[node]; d != nil {
			ids = []string{d.ID}
		} else if idx.KnownKey(node) {
			ids = idx.DefectsBy[node]
			e = idx.NewEnvelope(node, idx.KindOf(node), "")
		} else {
			e.Fail(ErrBadInput, "neither one of the nine defect keys (оунер, класифікація, без_посади, без_регламенту, помилкові, порожнє_джерело, дублі, версії, без_посилання) nor a node id")
			return m.finish(idx, &e)
		}
	}
	// What still stands comes first.
	ids = slices.Clone(ids)
	slices.SortStableFunc(ids, func(a, b string) int { return resolvedRank(idx.Defects[a]) - resolvedRank(idx.Defects[b]) })
	rows := make([]map[string]any, 0, len(ids))
	open := 0
	for _, id := range ids {
		d := idx.Defects[id]
		if d == nil {
			continue
		}
		if d.Status != graph.DefectResolved {
			open++
		}
		row := defectRow(d)
		if n, ok := idx.DefectiveRow(d); ok {
			row["defectiveRow"] = n
		}
		rows = append(rows, row)
	}
	e.Numbers["defects"] = len(rows)
	e.Numbers["open"] = open
	for key, n := range idx.Global.DefectsByKey {
		e.Numbers["total_"+key] = n
		e.Numbers["totalOpen_"+key] = idx.Global.OpenByKey[key]
	}
	pg, total := page(rows, offset)
	e.SetPage(pg, offset, total)
	return m.finish(idx, &e)
}

func resolvedRank(d *graph.Defect) int {
	if d != nil && d.Status == graph.DefectResolved {
		return 1
	}
	return 0
}

// foundation says whether a document is a base one or built on others, by its
// «спирається на» edges alone (G184): how many tasks it has is its weight, not
// its place.
func foundation(d *DocAgg) string {
	switch {
	case len(d.Req) > 0:
		return "built_on_others"
	case len(d.ReqBy) > 0:
		return "base"
	}
	return "not_declared"
}

// GetDependencies is М-11 залежності: the "спирається на" edges of a
// document, both directions, each with its origin (confirmed by a person,
// or one of the machine paths). No edges → source_not_filled.
func (m *Methods) GetDependencies(ctx context.Context, id string) Envelope {
	idx, e, ok := m.current(ctx, id, TypeDocument)
	if !ok {
		return e
	}
	key := idx.Resolve(id)
	d := idx.Docs[key]
	if d == nil {
		e.Fail(ErrNotFound, "no document with this key")
		return m.finish(idx, &e)
	}
	e = idx.NewEnvelope(key, TypeDocument, d.Title)
	e.Numbers["reliesOn"] = len(d.Req)
	e.Numbers["reliedOnBy"] = len(d.ReqBy)
	e.Meta["foundation"] = foundation(d)
	if len(d.Req) == 0 && len(d.ReqBy) == 0 {
		e.SetList(nil, 0)
		e.Fail(ErrSourceNotFilled, "no dependency edges are recorded for this document — they are not described yet, which is not the same as independent")
		return m.finish(idx, &e)
	}
	rows := make([]map[string]any, 0, len(d.Req)+len(d.ReqBy))
	add := func(dir string, r ReqEdge) {
		row := map[string]any{"direction": dir, "key": r.Key, "name": r.Name, "url": r.URL, "origin": r.Origin}
		if r.GraphID != "" {
			row["graphId"] = r.GraphID
		}
		if r.Status != "" {
			row["status"] = r.Status
			row["confirmedBy"] = r.By
			row["on"] = r.On
		}
		if r.Evidence != "" {
			row["evidence"] = r.Evidence
		}
		rows = append(rows, row)
	}
	for _, r := range d.Req {
		add("relies_on", r)
	}
	for _, r := range d.ReqBy {
		add("relied_on_by", r)
	}
	e.SetList(rows, len(rows))
	return m.finish(idx, &e)
}

// SearchTasks is М-12 пошук_задачі: free text → tasks with executor,
// process owner (or the fact it is not set) and every document with its
// class. An exact position / employee key lists that node's tasks. Paged.
func (m *Methods) SearchTasks(ctx context.Context, query string, offset int) Envelope {
	idx, e, ok := m.current(ctx, query, TypeTask)
	if !ok {
		return e
	}
	q := idx.Resolve(strings.TrimSpace(query))
	row, bare, isRow := sheetRow(query)
	var keys []string
	var hits []TaskHit // by text only
	switch {
	case isRow && idx.ByRow[row] != "":
		keys = []string{idx.ByRow[row]}
	case isRow && !bare:
		e.SetList(nil, 0)
		e.Fail(ErrNotFound, "no matrix task stands on this sheet row")
		return m.finish(idx, &e)
	case idx.Positions[q] != nil:
		keys = idx.Positions[q].TaskKeys
		e.Name = idx.Positions[q].Name
	case idx.Employees[q] != nil:
		keys = idx.Employees[q].TaskKeys
		e.Name = idx.Employees[q].Name
	case idx.Tasks[q] != nil:
		keys = []string{q}
	case strings.HasPrefix(q, "PS:") || strings.HasPrefix(q, "PSR:") || strings.HasPrefix(q, "WK:") || strings.HasPrefix(q, "WKR:"):
		e.SetList(nil, 0)
		e.Fail(ErrNotFound, "no position or employee with this key; keys come from graph_whoami, graph_find or graph_list_keys")
		return m.finish(idx, &e)
	default:
		hits = idx.Search.FindTasks(query)
		for _, h := range hits {
			keys = append(keys, h.Key)
		}
		if len(keys) == 0 {
			e.SetList(nil, 0)
			e.Fail(ErrNotFound, "no matrix task matches this text; try other words, the other language, or name the process")
			return m.finish(idx, &e)
		}
	}
	rows := make([]map[string]any, 0, len(keys))
	for i, k := range keys {
		t := idx.Tasks[k]
		if t == nil {
			continue
		}
		r := m.taskRow(idx, t)
		if hits != nil {
			r["matchedBy"] = hits[i].Match
			if hits[i].Missing != "" {
				r["missingWord"] = hits[i].Missing
			}
		}
		rows = append(rows, r)
	}
	e.Numbers["matches"] = len(rows)
	if len(hits) > 0 && hits[0].Match == MatchPartial {
		e.Meta["match"] = "partial: no task name has every word of the query; each row names the word it lacks — tell the person the match is partial"
	}
	pg, total := page(rows, offset)
	e.SetPage(pg, offset, total)
	return m.finish(idx, &e)
}

var sheetRowRe = regexp.MustCompile(`(?i)^(?:(?:задача|задачу|задачі|задачи|завдання|task)\s+)?((?:рядок|рядка|рядку|строка|строки|строку|строке|row)\s*[№#]?|[№#])?\s*(\d{1,6})$`)

// sheetRow reads a query that names a task by its matrix sheet row: «рядок 16»,
// «row 16», «№16» or a bare «16». A bare number may also be part of a task's
// text, so the caller falls back to the text search when no such row exists.
func sheetRow(query string) (row int, bare, ok bool) {
	g := sheetRowRe.FindStringSubmatch(strings.TrimSpace(query))
	if g == nil {
		return 0, false, false
	}
	n, err := strconv.Atoi(g[2])
	if err != nil {
		return 0, false, false
	}
	return n, g[1] == "", true
}

// CallerPost is one org post of the authenticated caller, resolved from
// the 1C tree.
type CallerPost struct {
	PositionID     string
	PositionName   string
	DepartmentID   string
	DepartmentName string
	Secondary      bool
}

// OrgIdentity resolves an OpsCore account to its 1C posts — the seam whoami
// uses to map the JWT's email onto position nodes. Nil-safe.
type OrgIdentity interface {
	PostsForEmail(email string) []CallerPost
}

// WhoAmI is М-13 хто_питає: the caller behind the connection, from the
// token only — their employee node (matrix) and position nodes (1C posts)
// in the graph. Nothing matched → not_matched: the Мозок says it does not
// know who is asking instead of guessing a position.
func (m *Methods) WhoAmI(ctx context.Context) Envelope {
	idx, e, ok := m.current(ctx, "me", TypeCaller)
	if !ok {
		return e
	}
	claims, ok := httpx.FromContext(ctx)
	if !ok || claims.Email == "" {
		e.SetList(nil, 0)
		e.Fail(ErrNotFound, "no authenticated caller on this connection")
		return m.finish(idx, &e)
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	e.Name = claims.Name
	e.Meta["email"] = email
	e.Meta["name"] = claims.Name
	access := "employee"
	if claims.IsSystemAdmin() {
		access = "admin"
	}
	if claims.CanEditGraph() {
		e.Meta["graphEditor"] = "true"
	}
	e.Meta["access"] = access

	var rows []map[string]any
	if emp := idx.Employees["WK:"+email]; emp != nil {
		rows = append(rows, map[string]any{"kind": TypeEmployee, "key": emp.Key, "graphId": emp.GraphID, "name": emp.Name, "tasks": len(emp.TaskKeys)})
		e.Numbers["personalTasks"] = len(emp.TaskKeys)
	}
	var posts []CallerPost
	if m.svc.identity != nil {
		posts = m.svc.identity.PostsForEmail(email)
	}
	e.Numbers["positions"] = len(posts)
	positionTasks := 0
	for _, p := range posts {
		key := "PS:" + p.PositionID
		row := map[string]any{"kind": TypePosition, "key": key, "name": p.PositionName, "department": p.DepartmentName, "secondary": p.Secondary}
		if pos := idx.Positions[key]; pos != nil {
			row["tasks"] = pos.Tasks
			row["inGraph"] = true
			if pos.GraphID != "" {
				row["graphId"] = pos.GraphID
			}
			positionTasks += pos.Tasks
		} else {
			row["tasks"] = 0
			row["inGraph"] = false
		}
		rows = append(rows, row)
	}
	e.Numbers["positionTasks"] = positionTasks
	e.SetList(rows, len(rows))
	matched := false
	for _, r := range rows {
		if in, _ := r["inGraph"].(bool); in || r["kind"] == TypeEmployee {
			matched = true
		}
	}
	e.Meta["matched"] = strconv.FormatBool(matched)
	if !matched {
		e.Fail(ErrNotMatched, "the caller has no node in the graph: say you do not know who they are and ask for a position, never guess one")
	}
	return m.finish(idx, &e)
}

var listableKinds = map[string]bool{
	TypeProcess: true, TypeSubprocess: true, TypePosition: true, TypeEmployee: true,
	TypeDocument: true, TypeDirection: true, TypeConcept: true, TypeTask: true, TypeDefect: true,
}

// ListKeys is М-14 перелік_ключів: the value space of one node type,
// optionally narrowed, in stable 50-row pages.
func (m *Methods) ListKeys(ctx context.Context, kind, query string, offset int) Envelope {
	idx, e, ok := m.current(ctx, kind, kind)
	if !ok {
		return e
	}
	if !listableKinds[kind] {
		e.Fail(ErrBadInput, "unknown type; one of: process, subprocess, position, employee, document, direction, concept, task, defect")
		return m.finish(idx, &e)
	}
	if kind == TypeDefect {
		ids := make([]string, 0, len(idx.Defects))
		for id := range idx.Defects {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		rows := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			d := idx.Defects[id]
			rows = append(rows, map[string]any{"key": d.ID, "name": d.Text, "defectKey": d.Key, "ref": d.Ref})
		}
		pg, total := page(rows, offset)
		e.Numbers["total"] = total
		e.SetPage(pg, offset, total)
		return m.finish(idx, &e)
	}
	pg, total := idx.Search.ListKeys(kind, query, offset, MaxListRows)
	e.Numbers["total"] = total
	e.SetPage(candidateRows(pg), offset, total)
	return m.finish(idx, &e)
}

// GetConcept is М-16 поняття: the documents that define it and, kept
// apart, the documents that only assume it; the matrix tasks it touches
// with their positions and processes; the orphan flag.
func (m *Methods) GetConcept(ctx context.Context, id string) Envelope {
	idx, e, ok := m.current(ctx, id, TypeConcept)
	if !ok {
		return e
	}
	key := idx.Resolve(id)
	c := idx.Concepts[key]
	if c == nil {
		e.Fail(ErrNotFound, "no concept with this id; resolve the name via graph_find(type=concept)")
		return m.finish(idx, &e)
	}
	e = idx.NewEnvelope(key, TypeConcept, c.Name)
	e.Meta["kind"] = c.Kind
	if c.Layer != "" {
		e.Meta["layer"] = c.Layer
	}
	e.Meta["explained"] = strconv.FormatBool(!c.Orphan)
	if len(c.Aliases) > 0 {
		e.Meta["aliases"] = strings.Join(c.Aliases, " · ")
	}
	if c.Orphan {
		e.Hint = "no document explains this concept: a gap in the documentation, not in the search"
	}
	e.Numbers["definedBy"] = len(c.DefinedBy)
	e.Numbers["assumedBy"] = len(c.AssumedBy)
	e.Numbers["tasks"] = len(c.Tasks)
	e.Numbers["processes"] = len(c.Procs)
	e.Numbers["positions"] = len(c.Positions)
	e.Numbers["orphan"] = boolInt(c.Orphan)
	rows := make([]map[string]any, 0, len(c.DefinedBy)+len(c.AssumedBy)+len(c.Procs)+len(c.Positions)+len(c.Tasks))
	docRow := func(kind, id string) {
		d := idx.Docs[id]
		if d == nil {
			return
		}
		row := map[string]any{"kind": kind, "key": d.ID, "name": d.Title, "url": d.Link, "type": d.Type, "tasks": d.TasksEff}
		if d.GraphID != "" {
			row["graphId"] = d.GraphID
		}
		rows = append(rows, row)
	}
	for _, id := range c.DefinedBy {
		docRow("defines", id)
	}
	for _, id := range c.AssumedBy {
		docRow("assumes", id)
	}
	for _, p := range c.Procs {
		rows = append(rows, countedRow(TypeProcess, p))
	}
	for _, p := range c.Positions {
		rows = append(rows, countedRow(TypePosition, p))
	}
	for _, t := range c.Tasks {
		row := map[string]any{"kind": TypeTask, "key": t.Key, "task": t.Name, "position": t.Position, "process": t.Process}
		if t.GraphID != "" {
			row["graphId"] = t.GraphID
		}
		rows = append(rows, row)
	}
	e.SetList(rows, len(rows))
	return m.finish(idx, &e)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
