package graph

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// Item states of a plan. `linked` is an existing portal record the file
// matched for the first time (by name or URL): nothing to change, but the
// record gains its pipeline id and the import stamp.
const (
	StateNew       = "new"
	StateLinked    = "linked"
	StateUnchanged = "unchanged"
	StateChanged   = "changed"
	StateConflict  = "conflict" // changed in the file AND edited in the portal since the last import
	StateMissing   = "missing"  // in the portal with a pipeline id, absent from the file
)

// Snapshot is the portal state the planner compares a file against. The
// handler loads it fresh for every preview and commit.
type Snapshot struct {
	Nodes      []responsibility.Node
	Rows       []responsibility.Row
	Docs       []documents.Meta
	Concepts   []Concept
	Directions []Direction
	Defects    []Defect
	Edges      []Edge
	IDs        []IDMap
	Meta       *Meta
}

// Corrections are the wizard's manual picks for cells the matcher could
// not resolve: role name → 1C unit id, employee name → email, document
// pipeline id → portal document id.
type Corrections struct {
	Positions map[string]string `json:"positions,omitempty"`
	Employees map[string]string `json:"employees,omitempty"`
	Documents map[string]string `json:"documents,omitempty"`
}

// FieldDiff is one differing attribute of a changed item.
type FieldDiff struct {
	Name   string `json:"name"`
	Portal string `json:"portal"`
	File   string `json:"file"`
}

// Item is one record of the plan as the wizard shows it.
type Item struct {
	GraphID string      `json:"graphId,omitempty"`
	Key     string      `json:"key"`
	Name    string      `json:"name"`
	State   string      `json:"state"`
	Fields  []FieldDiff `json:"fields,omitempty"`
	// Local is set on conflicts: the portal copy was edited after the
	// last import. The wizard asks keep/overwrite only for these.
	Local bool `json:"local,omitempty"`
}

// KindPlan is the plan of one node kind.
type KindPlan struct {
	New       int    `json:"new"`
	Linked    int    `json:"linked"`
	Unchanged int    `json:"unchanged"`
	Changed   int    `json:"changed"`
	Conflicts int    `json:"conflicts"`
	Missing   int    `json:"missing"`
	Items     []Item `json:"items"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Unmatched is a role, employee or document the matcher could not resolve
// — the wizard offers a correction dropdown for each.
type Unmatched struct {
	Kind       string                     `json:"kind"` // position | employee | document
	GraphID    string                     `json:"graphId"`
	Raw        string                     `json:"raw"`
	Result     responsibility.MatchResult `json:"result"`
	Candidates []Candidate                `json:"candidates,omitempty"`
}

// Candidate is one correction option.
type Candidate struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Plan is the preview the wizard renders.
type Plan struct {
	SessionID   string              `json:"sessionId"`
	Passport    Passport            `json:"passport"`
	Kinds       map[string]KindPlan `json:"kinds"`
	Consistency []Mismatch          `json:"consistency"`
	Unmatched   []Unmatched         `json:"unmatched"`
	// Skipped edges whose endpoints did not resolve, by reason.
	SkippedEdges map[string]int `json:"skippedEdges,omitempty"`
	// Previous passport, when the portal already holds an import.
	Previous *Passport `json:"previous,omitempty"`
	// Remembered: cells resolved from an earlier pick or the portal's own
	// links instead of being listed as unmatched.
	Remembered []Remembered `json:"remembered"`
	// SheetDuplicates: sheet rows repeating a graph task under another
	// subprocess — the editor may drop them on commit.
	SheetDuplicates []SheetDuplicate `json:"sheetDuplicates"`
	// EmptySubprocesses: subprocesses under the file's processes with no
	// task — they inflate the coverage counters.
	EmptySubprocesses []EmptySubprocess `json:"emptySubprocesses"`
}

// maxPlanItems limits the preview per kind, except for actionable conflicts.
const maxPlanItems = 5000

// Resolution is the plan's write side: everything apply needs, resolved
// against the snapshot, keyed by pipeline id. Not serialised.
type Resolution struct {
	Passport Passport
	Legend   map[string]string
	Nodes    []NodeRes
	Rows     []RowRes
	Docs     []DocRes
	Concepts []ConceptRes
	Dirs     []DirRes
	Defects  []DefectRes
	Edges    []EdgeRes
	IDs      []IDMap
	Roles    map[string]string // RL### → PS:<unit> | PSR:<raw>
	Emps     map[string]string // EM### → WK:<email> | WKR:<raw>
	NextIDs  map[string]int
	// Retargets are task row groups that carried a portal-minted key and
	// now receive their pipeline id — edges on the old key move over.
	Retargets map[string]string
	Mismatch  []Mismatch
	// Corrections is what the commit stores for the next import.
	Corrections Corrections
	SheetDups   []SheetDuplicate
	EmptySubs   []EmptySubprocess
}

// NodeRes is a catalog node to write (full record) with its plan state.
type NodeRes struct {
	Node     responsibility.Node
	State    string
	GraphIDs []string
	// Kept is the portal's own version (stamped), written instead of Node
	// when a conflict is resolved as "keep".
	Kept *responsibility.Node
}

// RowRes is a matrix row to write, or to detach (State missing).
type RowRes struct {
	Row   responsibility.Row
	State string
	Kept  *responsibility.Row
}

// DocRes is a document to create (New != nil) or update (Set on ID).
type DocRes struct {
	ID      string
	GraphID string
	State   string
	New     *documents.Document
	Title   string
	Graph   *documents.GraphCard
	// KeptGraph is the portal's card (stamped) for a conflict kept as is.
	KeptGraph *documents.GraphCard
}

type ConceptRes struct {
	Concept Concept
	State   string
	GraphID string
	Kept    *Concept
}

type DirRes struct {
	Dir     Direction
	State   string
	GraphID string
	Kept    *Direction
}

type DefectRes struct {
	Defect Defect
	State  string
	Kept   *Defect
}

// A conflict has a separate portal copy only when the file contains the defect.
func (d DefectRes) dropConflict(overwrite bool) bool {
	return d.State == StateConflict && overwrite && d.Kept == nil
}

type EdgeRes struct {
	Edge  Edge
	State string
	Kept  *Edge
}

var (
	reRow     = regexp.MustCompile(`рядок\s+(\d+)`)
	reCatalog = regexp.MustCompile(`№\s*(\d+)`)
	reQuoted  = regexp.MustCompile(`«([^»]+)»`)
)

// Planner holds the per-run lookup tables.
type planner struct {
	file          *File
	snap          Snapshot
	m             *responsibility.Matcher
	corr          Corrections
	now           time.Time
	actor         string
	res           *Resolution
	plan          *Plan
	idByGraph     map[string]IDMap // pipeline id → mapping
	unmatched     []Unmatched
	unmatchedSeen map[string]bool

	procKey  map[string]string // P### → PC id
	subKey   map[string]string // SP### → PC id
	docKey   map[string]string // R###/K###/NR-## → DC id
	concKey  map[string]string // C### → GC id
	dirKey   map[string]string // DIR## → GD id
	taskKey  map[string]bool   // T#### present
	roleName map[string]string // RL### → name
	edgeKeys map[string]bool   // every key an existing edge touches

	saved          Corrections       // picks stored by the last commit
	learnedPos     map[string]string // norm(raw) → unit id the portal links unanimously
	learnedEmp     map[string]string // norm(raw) → email
	remembered     []Remembered
	rememberedSeen map[string]bool
}

// EnsureLists replaces nil slices with empty ones before the plan is sent:
// "no mismatches" and "nothing unmatched" are facts the client renders,
// and a JSON null in their place crashed the review screen.
func (p *Plan) EnsureLists() {
	if p.Consistency == nil {
		p.Consistency = []Mismatch{}
	}
	if p.Unmatched == nil {
		p.Unmatched = []Unmatched{}
	}
	if p.Kinds == nil {
		p.Kinds = map[string]KindPlan{}
	}
	for k, kp := range p.Kinds {
		if kp.Items == nil {
			kp.Items = []Item{}
			p.Kinds[k] = kp
		}
	}
	if p.Remembered == nil {
		p.Remembered = []Remembered{}
	}
	if p.SheetDuplicates == nil {
		p.SheetDuplicates = []SheetDuplicate{}
	}
	if p.EmptySubprocesses == nil {
		p.EmptySubprocesses = []EmptySubprocess{}
	}
}

// BuildPlan compares the file with the snapshot and returns the wizard
// view plus the write-side resolution. Pure: no I/O, deterministic for the
// same inputs, so the commit re-runs it on a fresh snapshot.
func BuildPlan(file *File, snap Snapshot, m *responsibility.Matcher, corr Corrections, now time.Time, actor string) (*Plan, *Resolution) {
	p := &planner{
		file: file, snap: snap, m: m, corr: corr, now: now, actor: actor,
		res: &Resolution{
			Passport: file.Passport, Legend: file.Legend,
			Roles: map[string]string{}, Emps: map[string]string{},
			Retargets: map[string]string{}, NextIDs: map[string]int{},
		},
		plan: &Plan{
			Passport: file.Passport, Kinds: map[string]KindPlan{},
			Consistency: []Mismatch{}, Unmatched: []Unmatched{}, SkippedEdges: map[string]int{},
		},
		idByGraph: map[string]IDMap{}, unmatchedSeen: map[string]bool{},
		procKey: map[string]string{}, subKey: map[string]string{}, docKey: map[string]string{},
		concKey: map[string]string{}, dirKey: map[string]string{}, taskKey: map[string]bool{},
		roleName: map[string]string{}, edgeKeys: map[string]bool{},
		rememberedSeen: map[string]bool{},
	}
	for _, id := range snap.IDs {
		p.idByGraph[id.ID] = id
	}
	if snap.Meta != nil {
		prev := snap.Meta.Passport
		p.plan.Previous = &prev
	}
	for _, e := range snap.Edges {
		p.edgeKeys[e.From.Key] = true
		p.edgeKeys[e.To.Key] = true
	}
	for _, r := range file.Role {
		p.roleName[r.ID] = r.N
	}

	p.learn()
	p.roles()
	p.employees()
	p.processes()
	p.subprocesses()
	p.tasks()
	p.documents()
	p.concepts()
	p.directions()
	p.defects()
	p.edges()
	p.nextIDs()
	p.consistency()
	p.emptySubprocesses()
	p.res.Corrections = p.mergeCorrections()

	p.plan.Unmatched = p.unmatched
	p.plan.Consistency = p.res.Mismatch
	p.plan.Remembered = p.remembered
	p.plan.SheetDuplicates = p.res.SheetDups
	p.plan.EmptySubprocesses = p.res.EmptySubs
	return p.plan, p.res
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func norm(s string) string { return responsibility.NormName(s) }

func (p *planner) add(kind string, it Item) {
	kp := p.plan.Kinds[kind]
	switch it.State {
	case StateNew:
		kp.New++
	case StateLinked:
		kp.Linked++
	case StateUnchanged:
		kp.Unchanged++
	case StateChanged:
		kp.Changed++
	case StateConflict:
		kp.Conflicts++
	case StateMissing:
		kp.Missing++
	}
	if len(kp.Items) < maxPlanItems || it.State == StateConflict {
		kp.Items = append(kp.Items, it)
	} else {
		kp.Truncated = true
	}
	p.plan.Kinds[kind] = kp
}

func (p *planner) mapID(id, kind, key string) {
	p.res.IDs = append(p.res.IDs, IDMap{ID: id, Kind: kind, Key: key})
}

// state picks the plan state of an existing record from its field diffs
// and its local-edit flag; firstTime marks a record the graph never
// stamped before.
func state(fields []FieldDiff, local, firstTime bool) string {
	switch {
	case len(fields) == 0 && firstTime:
		return StateLinked
	case len(fields) == 0:
		return StateUnchanged
	case local:
		return StateConflict
	default:
		return StateChanged
	}
}

// importOnly adds the differences in fields the portal has no editor for.
// The file is their only source, so they never make a local edit a
// conflict: a record that agrees otherwise is just a change.
func importOnly(st string, fields []FieldDiff, diffs ...FieldDiff) (string, []FieldDiff) {
	for _, d := range diffs {
		if d.Portal == d.File {
			continue
		}
		fields = append(fields, d)
		if st == StateUnchanged || st == StateLinked {
			st = StateChanged
		}
	}
	return st, fields
}

// locallyEdited reports whether a record changed in the portal after its
// last import stamp. A record the graph never stamped is never "local":
// the first import links it and takes the file's values.
func locallyEdited(importedAt *time.Time, updatedAt time.Time) bool {
	if importedAt == nil {
		return false
	}
	return updatedAt.After(importedAt.Add(time.Second))
}

func (p *planner) noteUnmatched(kind, graphID, raw string, res responsibility.MatchResult) {
	k := kind + "|" + norm(raw)
	if p.unmatchedSeen[k] {
		return
	}
	p.unmatchedSeen[k] = true
	p.unmatched = append(p.unmatched, Unmatched{Kind: kind, GraphID: graphID, Raw: raw, Result: res})
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]bool, len(a))
	for _, x := range a {
		seen[norm(x)] = true
	}
	for _, y := range b {
		if !seen[norm(y)] {
			return false
		}
	}
	return true
}

func joinSet(a []string) string { return strings.Join(a, " · ") }

// ---------------------------------------------------------------------------
// positions and employees
// ---------------------------------------------------------------------------

func (p *planner) positionRef(raw string, graphID string) responsibility.PositionRef {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return responsibility.PositionRef{}
	}
	var match func(string) responsibility.MatchResult
	if p.m != nil {
		match = p.m.Position
	}
	id, ok, res := p.pick(KindPosition, raw, p.corr.Positions, p.saved.Positions, p.learnedPos, match)
	if !ok && match != nil {
		p.noteUnmatched(KindPosition, graphID, raw, res)
	}
	return responsibility.PositionRef{Raw: raw, UnitID: id}
}

func (p *planner) employeeRef(raw string, graphID string) responsibility.EmployeeRef {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return responsibility.EmployeeRef{}
	}
	var match func(string) responsibility.MatchResult
	if p.m != nil {
		match = p.m.Employee
	}
	id, ok, res := p.pick(KindEmployee, raw, p.corr.Employees, p.saved.Employees, p.learnedEmp, match)
	if !ok && match != nil {
		p.noteUnmatched(KindEmployee, graphID, raw, res)
	}
	return responsibility.EmployeeRef{Raw: raw, Email: id}
}

// PositionKey is the graph key of a position cell: PS:<unit> when linked
// to 1C, PSR:<raw> otherwise.
func PositionKey(ref responsibility.PositionRef) string {
	if ref.UnitID != "" {
		return "PS:" + ref.UnitID
	}
	if ref.Raw == "" {
		return ""
	}
	return "PSR:" + norm(ref.Raw)
}

// EmployeeKey is the graph key of a worker cell: WK:<email> or WKR:<raw>.
func EmployeeKey(ref responsibility.EmployeeRef) string {
	if ref.Email != "" {
		return "WK:" + strings.ToLower(ref.Email)
	}
	if ref.Raw == "" {
		return ""
	}
	return "WKR:" + norm(ref.Raw)
}

func (p *planner) roles() {
	for _, r := range p.file.Role {
		ref := p.positionRef(r.N, r.ID)
		key := PositionKey(ref)
		p.res.Roles[r.ID] = key
		p.mapID(r.ID, KindPosition, key)
		st := StateLinked
		if ref.UnitID == "" {
			st = StateNew // stays a raw-text position until matched
		}
		if prev, ok := p.idByGraph[r.ID]; ok && prev.Key == key {
			st = StateUnchanged
		}
		p.add(KindPosition, Item{GraphID: r.ID, Key: key, Name: r.N, State: st})
	}
}

func (p *planner) employees() {
	for _, e := range p.file.Emp {
		ref := p.employeeRef(e.N, e.ID)
		key := EmployeeKey(ref)
		p.res.Emps[e.ID] = key
		p.mapID(e.ID, KindEmployee, key)
		st := StateLinked
		if ref.Email == "" {
			st = StateNew
		}
		if prev, ok := p.idByGraph[e.ID]; ok && prev.Key == key {
			st = StateUnchanged
		}
		p.add(KindEmployee, Item{GraphID: e.ID, Key: key, Name: e.N, State: st})
	}
}

// ---------------------------------------------------------------------------
// catalog: processes and subprocesses
// ---------------------------------------------------------------------------

func (p *planner) processes() {
	byID := map[string]responsibility.Node{}
	byNorm := map[string]responsibility.Node{}
	var macros []responsibility.Node
	for _, n := range p.snap.Nodes {
		byID[n.ID] = n
		if n.Kind == responsibility.KindProcess {
			if _, ok := byNorm[norm(n.Name)]; !ok {
				byNorm[norm(n.Name)] = n
			}
		}
		if n.Kind == responsibility.KindMacro {
			macros = append(macros, n)
		}
	}
	// Owner edges: P → RL.
	owner := map[string]string{}
	for _, e := range p.file.Edges {
		if e.R == "owner" {
			owner[e.A] = p.roleName[e.B]
		}
	}
	// Default macro for processes the file introduces: the parent of the
	// first process the portal already has; otherwise one macro minted for
	// the import, so the catalog tree never dangles.
	defaultParent := ""
	for _, fp := range p.file.Proc {
		if n, ok := p.existingNode(fp.ID, byID, byNorm, norm(fp.N)); ok && n.ParentID != "" {
			defaultParent = n.ParentID
			break
		}
	}
	if defaultParent == "" && len(macros) > 0 {
		defaultParent = macros[0].ID
	}
	var newMacro *responsibility.Node
	if defaultParent == "" {
		mac := responsibility.Node{
			ID: "PC" + uuid.NewString(), Kind: responsibility.KindMacro, Name: "Імпорт графа",
			Source: responsibility.SourceImport, GraphImportedAt: &p.now,
			CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor,
		}
		newMacro = &mac
		defaultParent = mac.ID
	}

	for i, fp := range p.file.Proc {
		ownerRaw := owner[fp.ID]
		n, exists := p.existingNode(fp.ID, byID, byNorm, norm(fp.N))
		if !exists {
			node := responsibility.Node{
				ID: "PC" + uuid.NewString(), Kind: responsibility.KindProcess, ParentID: defaultParent,
				Name: fp.N, Order: i, Source: responsibility.SourceImport, GraphImportedAt: &p.now,
				CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor,
			}
			if ownerRaw != "" {
				node.Owner = p.positionRef(ownerRaw, fp.ID)
			}
			p.procKey[fp.ID] = node.ID
			p.mapID(fp.ID, KindProcess, node.ID)
			p.res.Nodes = append(p.res.Nodes, NodeRes{Node: node, State: StateNew, GraphIDs: []string{fp.ID}})
			p.add(KindProcess, Item{GraphID: fp.ID, Key: node.ID, Name: fp.N, State: StateNew})
			continue
		}
		var fields []FieldDiff
		if norm(n.Name) != norm(fp.N) {
			fields = append(fields, FieldDiff{Name: "name", Portal: n.Name, File: fp.N})
		}
		if ownerRaw != "" && norm(n.Owner.Raw) != norm(ownerRaw) {
			fields = append(fields, FieldDiff{Name: "owner", Portal: n.Owner.Raw, File: ownerRaw})
		}
		local := locallyEdited(n.GraphImportedAt, n.UpdatedAt)
		st := state(fields, local, n.GraphImportedAt == nil)
		write := n
		write.Name = fp.N
		if ownerRaw != "" {
			write.Owner = p.keepOrResolve(n.Owner, ownerRaw, n.GraphImportedAt != nil && !local, fp.ID)
		}
		p.stampNode(&write)
		p.procKey[fp.ID] = n.ID
		p.mapID(fp.ID, KindProcess, n.ID)
		nr := NodeRes{Node: write, State: st, GraphIDs: []string{fp.ID}}
		if st == StateConflict {
			kept := n
			p.stampNode(&kept)
			nr.Kept = &kept
		}
		p.res.Nodes = append(p.res.Nodes, nr)
		p.add(KindProcess, Item{GraphID: fp.ID, Key: n.ID, Name: fp.N, State: st, Fields: fields, Local: local})
	}
	if newMacro != nil {
		p.res.Nodes = append([]NodeRes{{Node: *newMacro, State: StateNew}}, p.res.Nodes...)
	}
}

// existingNode resolves a file node onto the catalog: by its pipeline id
// first, then by normalised name.
func (p *planner) existingNode(graphID string, byID, byNorm map[string]responsibility.Node, key string) (responsibility.Node, bool) {
	if m, ok := p.idByGraph[graphID]; ok {
		if n, ok := byID[m.Key]; ok {
			return n, true
		}
	}
	n, ok := byNorm[key]
	return n, ok
}

func (p *planner) subprocesses() {
	byID := map[string]responsibility.Node{}
	byNorm := map[string]responsibility.Node{}
	for _, n := range p.snap.Nodes {
		byID[n.ID] = n
		if n.Kind == responsibility.KindSubprocess {
			if _, ok := byNorm[norm(n.Name)]; !ok {
				byNorm[norm(n.Name)] = n
			}
		}
	}
	// One node per unique name: several SP ids fold into it, each attaching
	// its process as a parent. Indices, not pointers: p.res.Nodes grows
	// while we walk, and a pointer into a reallocated slice goes stale.
	byNodeID := map[string]int{}
	order := len(p.file.Proc)
	for _, fs := range p.file.Sub {
		name := fs.Canon
		if name == "" {
			name = fs.N
		}
		parent := p.procKey[fs.Proc]
		n, exists := p.existingNode(fs.ID, byID, byNorm, norm(name))
		if !exists {
			n, exists = p.existingNode(fs.Sid, byID, byNorm, norm(name))
		}
		var idx int
		var ok bool
		if exists {
			if idx, ok = byNodeID[n.ID]; !ok {
				var fields []FieldDiff
				if norm(n.Name) != norm(name) {
					fields = append(fields, FieldDiff{Name: "name", Portal: n.Name, File: name})
				}
				local := locallyEdited(n.GraphImportedAt, n.UpdatedAt)
				st := state(fields, local, n.GraphImportedAt == nil)
				write := n
				write.Name = name
				p.stampNode(&write)
				sub := NodeRes{Node: write, State: st}
				if st == StateConflict {
					kept := n
					p.stampNode(&kept)
					sub.Kept = &kept
				}
				p.res.Nodes = append(p.res.Nodes, sub)
				idx = len(p.res.Nodes) - 1
				byNodeID[n.ID] = idx
				p.add(KindSubprocess, Item{GraphID: fs.Sid, Key: n.ID, Name: name, State: st, Fields: fields, Local: local})
			}
		} else {
			// A name the file repeats under several processes resolves to the
			// node minted for its first occurrence.
			if idx, ok = byNodeID["new:"+norm(name)]; !ok {
				order++
				node := responsibility.Node{
					ID: "PC" + uuid.NewString(), Kind: responsibility.KindSubprocess, ParentID: parent,
					Name: name, Order: order, Source: responsibility.SourceImport, GraphImportedAt: &p.now,
					CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor,
				}
				p.res.Nodes = append(p.res.Nodes, NodeRes{Node: node, State: StateNew})
				idx = len(p.res.Nodes) - 1
				byNodeID["new:"+norm(name)] = idx
				p.add(KindSubprocess, Item{GraphID: fs.Sid, Key: node.ID, Name: name, State: StateNew})
			}
		}
		nr := &p.res.Nodes[idx]
		if parent != "" && !nr.Node.HasParent(parent) {
			// An extra parent is additive data — applied to the file version
			// and to the kept version alike, never a conflict.
			nr.Node.AddParent(parent)
			if nr.Kept != nil {
				nr.Kept.AddParent(parent)
			}
			if prior := nr.State; prior == StateUnchanged || prior == StateLinked {
				nr.State = StateChanged
				kp := p.plan.Kinds[KindSubprocess]
				for i := range kp.Items {
					if kp.Items[i].Key == nr.Node.ID {
						kp.Items[i].State = StateChanged
						kp.Items[i].Fields = append(kp.Items[i].Fields, FieldDiff{Name: "parent", Portal: "", File: p.procName(fs.Proc)})
					}
				}
				if prior == StateUnchanged {
					kp.Unchanged--
				} else {
					kp.Linked--
				}
				kp.Changed++
				p.plan.Kinds[KindSubprocess] = kp
			}
		}
		nr.GraphIDs = append(nr.GraphIDs, fs.ID)
		p.subKey[fs.ID] = nr.Node.ID
		p.mapID(fs.ID, KindSubprocess, nr.Node.ID)
		p.mapID(fs.Sid, KindSubprocess, nr.Node.ID)
	}
}

// stampNode marks a catalog node as written by this import.
func (p *planner) stampNode(n *responsibility.Node) {
	n.GraphImportedAt = &p.now
	n.UpdatedAt = p.now
	n.UpdatedBy = p.actor
}

// stamp marks a graph record as written by this import.
func (p *planner) stamp(a Audit) Audit {
	a.ImportedAt = &p.now
	a.UpdatedAt = p.now
	a.UpdatedBy = p.actor
	return a
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (p *planner) procName(id string) string {
	for _, fp := range p.file.Proc {
		if fp.ID == id {
			return fp.N
		}
	}
	return id
}

// ---------------------------------------------------------------------------
// matrix rows
// ---------------------------------------------------------------------------

func (p *planner) tasks() {
	// Resolved process / subprocess nodes by normalised name, for new rows.
	procByNorm := map[string]responsibility.Node{}
	subByNorm := map[string]responsibility.Node{}
	for _, nr := range p.res.Nodes {
		switch nr.Node.Kind {
		case responsibility.KindProcess:
			procByNorm[norm(nr.Node.Name)] = nr.Node
		case responsibility.KindSubprocess:
			subByNorm[norm(nr.Node.Name)] = nr.Node
		}
	}
	byTask := map[string]map[string]responsibility.Row{} // graph task id → norm(process) → row
	// byMerge lists every row per process|subprocess|task: the sheet can hold
	// two tasks with the same text (different positions), and each file
	// task must claim its own row.
	byMerge := map[string][]responsibility.Row{}
	for _, r := range p.snap.Rows {
		if r.GraphTaskID != "" {
			m := byTask[r.GraphTaskID]
			if m == nil {
				m = map[string]responsibility.Row{}
				byTask[r.GraphTaskID] = m
			}
			if _, ok := m[norm(r.ProcessName)]; !ok {
				m[norm(r.ProcessName)] = r
			}
		}
		k := norm(r.ProcessName) + "|" + norm(r.SubprocessName) + "|" + norm(r.Task)
		byMerge[k] = append(byMerge[k], r)
	}
	seenRows := map[string]bool{}
	for _, ft := range p.file.Task {
		p.taskKey[ft.ID] = true
		p.mapID(ft.ID, KindTask, ft.ID)
		procs := ft.Procs
		if len(procs) == 0 {
			procs = []string{""}
		}
		var fields []FieldDiff
		local := false
		existingAny := false
		states := map[string]int{}
		for i, procName := range procs {
			var row responsibility.Row
			found := false
			if m := byTask[ft.ID]; m != nil {
				row, found = m[norm(procName)]
			}
			if !found {
				row, found = claimByName(byMerge[norm(procName)+"|"+norm(ft.Sub)+"|"+norm(ft.T)], ft, seenRows)
			}
			if found {
				existingAny = true
				seenRows[row.ID] = true
				var f []FieldDiff
				if norm(row.Task) != norm(ft.T) {
					f = append(f, FieldDiff{Name: "task", Portal: row.Task, File: ft.T})
				}
				if norm(row.Position.Raw) != norm(ft.Pos) {
					f = append(f, FieldDiff{Name: "position", Portal: row.Position.Raw, File: ft.Pos})
				}
				rowLocal := locallyEdited(row.GraphImportedAt, row.UpdatedAt)
				rst := state(f, rowLocal, row.GraphImportedAt == nil)
				write := row
				write.Task = ft.T
				write.Position = p.keepOrResolve(row.Position, ft.Pos, row.GraphImportedAt != nil && !rowLocal, ft.ID)
				// A task's worker is not written onto the row: the matrix
				// holds roles only and who does it is the role's holders in
				// 1C (G101). The file's employee stays a graph node.
				// Link unlinked references the graph resolved.
				if write.ProcessID == "" {
					if n, ok := procByNorm[norm(procName)]; ok {
						write.ProcessID, write.ProcessName = n.ID, n.Name
					}
				}
				if write.SubprocessID == "" {
					if n, ok := subByNorm[norm(ft.Sub)]; ok {
						write.SubprocessID, write.SubprocessName = n.ID, n.Name
					}
				}
				if row.GraphTaskID == "" {
					old := TaskKeyFor(norm(row.SubprocessName), norm(row.Task))
					if p.edgeKeys[old] {
						p.res.Retargets[old] = ft.ID
					}
				}
				write.GraphTaskID = ft.ID
				write.SourceRow = ft.Row
				write.GraphImportedAt = &p.now
				write.UpdatedAt = p.now
				write.UpdatedBy = p.actor
				rr := RowRes{Row: write, State: rst}
				if rst == StateConflict {
					// Keep: the portal's text and cells, but the link fields
					// and the stamp move exactly like the file version.
					kept := write
					kept.Task, kept.Position = row.Task, row.Position
					rr.Kept = &kept
				}
				p.res.Rows = append(p.res.Rows, rr)
				fields = append(fields, f...)
				local = local || rowLocal
				states[rst]++
				continue
			}
			row = responsibility.Row{
				ID: "RR" + uuid.NewString(), ProcessName: procName, SubprocessName: ft.Sub, Task: ft.T,
				Position: p.positionRef(ft.Pos, ft.ID), Order: ft.Row*10 + i, Source: responsibility.SourceImport,
				GraphTaskID: ft.ID, SourceRow: ft.Row, GraphImportedAt: &p.now,
				CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor,
			}
			if n, ok := procByNorm[norm(procName)]; ok {
				row.ProcessID, row.ProcessName = n.ID, n.Name
			}
			if n, ok := subByNorm[norm(ft.Sub)]; ok {
				row.SubprocessID, row.SubprocessName = n.ID, n.Name
			}
			p.res.Rows = append(p.res.Rows, RowRes{Row: row, State: StateNew})
			states[StateNew]++
			if existingAny {
				fields = append(fields, FieldDiff{Name: "process", Portal: "", File: procName})
			}
		}
		// The task's state is the strongest of its rows: a conflict anywhere
		// is a conflict; a change or a new row next to existing ones is a
		// change; linked and unchanged follow; all-new rows are a new task.
		st := StateUnchanged
		switch {
		case states[StateConflict] > 0:
			st = StateConflict
		case !existingAny:
			st = StateNew
		case states[StateChanged] > 0 || states[StateNew] > 0:
			st = StateChanged
		case states[StateLinked] > 0:
			st = StateLinked
		}
		p.add(KindTask, Item{GraphID: ft.ID, Key: ft.ID, Name: ft.T, State: st, Fields: fields, Local: local})
	}
	p.sheetDuplicates(seenRows)
	// Rows the graph numbered that the file no longer lists: detach.
	for _, r := range p.snap.Rows {
		if r.GraphTaskID == "" || seenRows[r.ID] || p.taskKey[r.GraphTaskID] {
			continue
		}
		p.res.Rows = append(p.res.Rows, RowRes{Row: r, State: StateMissing})
		p.add(KindTask, Item{GraphID: r.GraphTaskID, Key: r.GraphTaskID, Name: r.Task, State: StateMissing})
	}
}

// ---------------------------------------------------------------------------
// documents
// ---------------------------------------------------------------------------

type fileDoc struct {
	id, title, addr, prov, typ, status, sens, lang, src, addrSrc, sect, catT string
	level, aud                                                               string
	alias, dirs, subPages                                                    []string
	structRead                                                               string
	inCatalog, inMatrix                                                      bool
	catPos                                                                   int
}

func (p *planner) fileDocs() []fileDoc {
	out := make([]fileDoc, 0, len(p.file.Res)+len(p.file.NewRes))
	for _, r := range p.file.Res {
		d := fileDoc{
			id: r.ID, title: r.T, addr: r.Addr, prov: r.Prov, typ: r.Type, status: r.DocStatus, sens: r.Sens,
			lang: r.Lang, src: r.Src, addrSrc: r.AddrSrc, sect: r.Sect, catT: r.CatT, alias: r.Alias,
			dirs: r.Dirs, subPages: r.SubPages, catPos: r.CatPos, level: r.Level, aud: r.Aud,
		}
		if d.status == "" {
			d.status = r.St
		}
		d.structRead = "unknown"
		if r.Struct != nil && *r.Struct != "" {
			d.structRead = *r.Struct
		}
		d.inCatalog = r.InCatalog != nil && *r.InCatalog
		d.inMatrix = r.Src == "matrix" || (r.InMatrix != nil && *r.InMatrix)
		out = append(out, d)
	}
	for _, n := range p.file.NewRes {
		out = append(out, fileDoc{
			id: n.ID, title: n.T, addr: n.Addr, prov: n.Prov, typ: n.Type, status: n.St, src: n.Src,
			structRead: "unknown", inMatrix: n.InMatrix,
		})
	}
	return out
}

func (p *planner) documents() {
	byID := map[string]documents.Meta{}
	byNorm := map[string]documents.Meta{}
	byTitle := map[string]documents.Meta{}
	for _, d := range p.snap.Docs {
		byID[d.ID] = d
		if d.Source != nil && d.Source.URL != "" {
			_, key, _ := documents.NormalizeURL(d.Source.URL)
			if key == "" {
				key = d.Source.NormKey
			}
			if _, ok := byNorm[key]; !ok && key != "" {
				byNorm[key] = d
			}
		}
		if _, ok := byTitle[norm(d.Title)]; !ok {
			byTitle[norm(d.Title)] = d
		}
		if d.Graph != nil {
			for _, a := range d.Graph.Aliases {
				if _, ok := byTitle[norm(a)]; !ok {
					byTitle[norm(a)] = d
				}
			}
		}
	}
	claimed := map[string]bool{}
	for _, fd := range p.fileDocs() {
		provider, key, _ := "", "", false
		if fd.addr != "" {
			provider, key, _ = documents.NormalizeURL(fd.addr)
		}
		card := &documents.GraphCard{
			DocType: fd.typ, DocStatus: fd.status, Sensitivity: fd.sens, StructRead: fd.structRead,
			Provenance: fd.prov, Lang: fd.lang, InMatrix: fd.inMatrix, ImportedAt: &p.now,
			Level: fd.level, Audience: fd.aud,
		}
		card.Aliases = append([]string(nil), fd.alias...)
		if fd.catT != "" && norm(fd.catT) != norm(fd.title) {
			dup := false
			for _, a := range card.Aliases {
				if norm(a) == norm(fd.catT) {
					dup = true
					break
				}
			}
			if !dup {
				card.Aliases = append(card.Aliases, fd.catT)
			}
		}
		if fd.inCatalog {
			card.Catalog = &documents.CatalogRef{Pos: fd.catPos, Section: fd.sect, Title: fd.catT}
		}
		for _, sp := range fd.subPages {
			card.SubPages = append(card.SubPages, documents.SubPage{Title: sp})
		}

		var doc documents.Meta
		found := false
		if id, ok := p.corr.Documents[fd.id]; ok && id != "" {
			doc, found = byID[id]
		}
		if !found {
			if m, ok := p.idByGraph[fd.id]; ok {
				doc, found = byID[m.Key]
			}
		}
		if !found && key != "" {
			doc, found = byNorm[key]
		}
		if !found {
			if d, ok := byTitle[norm(fd.title)]; ok {
				doc, found = d, true
			}
		}
		if found && claimed[doc.ID] {
			// Two file entries resolve to one portal document (a catalog
			// duplicate the pipeline kept apart): the second maps onto the
			// same record without a second write.
			p.docKey[fd.id] = doc.ID
			p.mapID(fd.id, KindDocument, doc.ID)
			p.add(KindDocument, Item{GraphID: fd.id, Key: doc.ID, Name: fd.title, State: StateUnchanged,
				Fields: []FieldDiff{{Name: "merged", Portal: doc.Title, File: fd.title}}})
			continue
		}
		if !found {
			nd := documents.Document{
				ID: "DC" + uuid.NewString(), Title: fd.title, Kind: documents.KindDocument, Lang: "uk",
				Status: documents.StatusLinkOnly, Graph: card,
				CreatedBy: p.actor, CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor,
				History: []documents.History{{At: p.now, By: p.actor, Action: "created"}},
			}
			if fd.addr != "" {
				nd.Source = &documents.Source{URL: fd.addr, Provider: provider, NormKey: key}
			}
			p.docKey[fd.id] = nd.ID
			p.mapID(fd.id, KindDocument, nd.ID)
			p.res.Docs = append(p.res.Docs, DocRes{ID: nd.ID, GraphID: fd.id, State: StateNew, New: &nd})
			p.add(KindDocument, Item{GraphID: fd.id, Key: nd.ID, Name: fd.title, State: StateNew})
			continue
		}
		claimed[doc.ID] = true
		var fields []FieldDiff
		if norm(doc.Title) != norm(fd.title) {
			fields = append(fields, FieldDiff{Name: "title", Portal: doc.Title, File: fd.title})
		}
		firstTime := doc.Graph == nil
		if doc.Graph != nil {
			g := doc.Graph
			cmp := func(name, a, b string) {
				if a != b {
					fields = append(fields, FieldDiff{Name: name, Portal: a, File: b})
				}
			}
			cmp("docType", g.DocType, card.DocType)
			cmp("docStatus", g.DocStatus, card.DocStatus)
			cmp("sensitivity", g.Sensitivity, card.Sensitivity)
			cmp("structRead", g.StructRead, card.StructRead)
			if !sameSet(g.Aliases, card.Aliases) {
				fields = append(fields, FieldDiff{Name: "aliases", Portal: joinSet(g.Aliases), File: joinSet(card.Aliases)})
			}
			if (g.Catalog == nil) != (card.Catalog == nil) || (g.Catalog != nil && g.Catalog.Pos != card.Catalog.Pos) {
				fields = append(fields, FieldDiff{Name: "catalog", Portal: catalogStr(g.Catalog), File: catalogStr(card.Catalog)})
			}
			if g.InMatrix != card.InMatrix {
				fields = append(fields, FieldDiff{Name: "inMatrix", Portal: strconv.FormatBool(g.InMatrix), File: strconv.FormatBool(card.InMatrix)})
			}
		}
		local := false
		if doc.Graph != nil {
			local = doc.Graph.LocalEdit || locallyEdited(doc.Graph.ImportedAt, doc.UpdatedAt)
		}
		st := state(fields, local, firstTime)
		if doc.Graph != nil {
			st, fields = importOnly(st, fields,
				FieldDiff{Name: "level", Portal: doc.Graph.Level, File: card.Level},
				FieldDiff{Name: "audience", Portal: doc.Graph.Audience, File: card.Audience})
		}
		dr := DocRes{ID: doc.ID, GraphID: fd.id, State: st, Graph: card, Title: fd.title}
		if st == StateConflict {
			// Keep: the portal's card, but for the stamp and the fields only
			// the import writes.
			kept := *doc.Graph
			kept.Level, kept.Audience = card.Level, card.Audience
			kept.ImportedAt = &p.now
			dr.KeptGraph = &kept
		}
		p.docKey[fd.id] = doc.ID
		p.mapID(fd.id, KindDocument, doc.ID)
		p.res.Docs = append(p.res.Docs, dr)
		p.add(KindDocument, Item{GraphID: fd.id, Key: doc.ID, Name: fd.title, State: st, Fields: fields, Local: local})
	}
}

func catalogStr(c *documents.CatalogRef) string {
	if c == nil {
		return ""
	}
	return fmt.Sprintf("№%d · %s", c.Pos, c.Section)
}

// ---------------------------------------------------------------------------
// concepts, directions, defects
// ---------------------------------------------------------------------------

func (p *planner) concepts() {
	byID := map[string]Concept{}
	byNorm := map[string]Concept{}
	for _, c := range p.snap.Concepts {
		byID[c.ID] = c
		for _, n := range append([]string{c.Name}, c.Aliases...) {
			if _, ok := byNorm[norm(n)]; !ok {
				byNorm[norm(n)] = c
			}
		}
	}
	for _, fc := range p.file.Conc {
		var c Concept
		found := false
		if m, ok := p.idByGraph[fc.ID]; ok {
			c, found = byID[m.Key]
		}
		if !found {
			c, found = byNorm[norm(fc.N)]
		}
		if !found {
			nc := Concept{ID: "GC" + uuid.NewString(), Name: fc.N, Kind: fc.Kind, Aliases: fc.Alias, Layer: fc.Layer,
				Audit: Audit{Source: SourceImport, ImportedAt: &p.now, CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor}}
			p.concKey[fc.ID] = nc.ID
			p.mapID(fc.ID, KindConcept, nc.ID)
			p.res.Concepts = append(p.res.Concepts, ConceptRes{Concept: nc, State: StateNew, GraphID: fc.ID})
			p.add(KindConcept, Item{GraphID: fc.ID, Key: nc.ID, Name: fc.N, State: StateNew})
			continue
		}
		var fields []FieldDiff
		if norm(c.Name) != norm(fc.N) {
			fields = append(fields, FieldDiff{Name: "name", Portal: c.Name, File: fc.N})
		}
		if c.Kind != fc.Kind {
			fields = append(fields, FieldDiff{Name: "kind", Portal: c.Kind, File: fc.Kind})
		}
		if !sameSet(c.Aliases, fc.Alias) {
			fields = append(fields, FieldDiff{Name: "aliases", Portal: joinSet(c.Aliases), File: joinSet(fc.Alias)})
		}
		local := c.LocalEdit || locallyEdited(c.ImportedAt, c.UpdatedAt)
		st := state(fields, local, c.ImportedAt == nil)
		st, fields = importOnly(st, fields, FieldDiff{Name: "layer", Portal: c.Layer, File: fc.Layer})
		write := c
		write.Name, write.Kind, write.Aliases, write.Layer = fc.N, fc.Kind, fc.Alias, fc.Layer
		write.LocalEdit = false
		write.Audit = p.stamp(write.Audit)
		p.concKey[fc.ID] = c.ID
		p.mapID(fc.ID, KindConcept, c.ID)
		cr := ConceptRes{Concept: write, State: st, GraphID: fc.ID}
		if st == StateConflict {
			kept := c
			kept.Layer = fc.Layer
			kept.Audit = p.stamp(kept.Audit)
			cr.Kept = &kept
		}
		p.res.Concepts = append(p.res.Concepts, cr)
		p.add(KindConcept, Item{GraphID: fc.ID, Key: c.ID, Name: fc.N, State: st, Fields: fields, Local: local})
	}
}

func (p *planner) directions() {
	byID := map[string]Direction{}
	byNorm := map[string]Direction{}
	for _, d := range p.snap.Directions {
		byID[d.ID] = d
		if _, ok := byNorm[norm(d.Name)]; !ok {
			byNorm[norm(d.Name)] = d
		}
	}
	for _, fd := range p.file.Dir {
		var d Direction
		found := false
		if m, ok := p.idByGraph[fd.ID]; ok {
			d, found = byID[m.Key]
		}
		if !found {
			d, found = byNorm[norm(fd.N)]
		}
		if !found {
			nd := Direction{ID: "GD" + uuid.NewString(), Name: fd.N,
				Audit: Audit{Source: SourceImport, ImportedAt: &p.now, CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor}}
			p.dirKey[fd.ID] = nd.ID
			p.mapID(fd.ID, KindDirection, nd.ID)
			p.res.Dirs = append(p.res.Dirs, DirRes{Dir: nd, State: StateNew, GraphID: fd.ID})
			p.add(KindDirection, Item{GraphID: fd.ID, Key: nd.ID, Name: fd.N, State: StateNew})
			continue
		}
		var fields []FieldDiff
		if norm(d.Name) != norm(fd.N) {
			fields = append(fields, FieldDiff{Name: "name", Portal: d.Name, File: fd.N})
		}
		local := d.LocalEdit || locallyEdited(d.ImportedAt, d.UpdatedAt)
		st := state(fields, local, d.ImportedAt == nil)
		write := d
		write.Name = fd.N
		write.LocalEdit = false
		write.Audit = p.stamp(write.Audit)
		p.dirKey[fd.ID] = d.ID
		p.mapID(fd.ID, KindDirection, d.ID)
		dres := DirRes{Dir: write, State: st, GraphID: fd.ID}
		if st == StateConflict {
			kept := d
			kept.Audit = p.stamp(kept.Audit)
			dres.Kept = &kept
		}
		p.res.Dirs = append(p.res.Dirs, dres)
		p.add(KindDirection, Item{GraphID: fd.ID, Key: d.ID, Name: fd.N, State: st, Fields: fields, Local: local})
	}
}

func (p *planner) defects() {
	byID := map[string]Defect{}
	for _, d := range p.snap.Defects {
		byID[d.ID] = d
	}
	// Row → task key and catalog position → document key, for obj parsing.
	rowTask := map[int]string{}
	for _, ft := range p.file.Task {
		rowTask[ft.Row] = ft.ID
	}
	catDoc := map[int]string{}
	for _, r := range p.file.Res {
		if r.InCatalog != nil && *r.InCatalog && r.CatPos > 0 {
			catDoc[r.CatPos] = p.docKey[r.ID]
		}
	}
	titleDoc := map[string]string{}
	for _, fd := range p.fileDocs() {
		for _, n := range append([]string{fd.title, fd.catT}, fd.alias...) {
			if n != "" {
				titleDoc[norm(n)] = p.docKey[fd.id]
			}
		}
	}
	seen := map[string]bool{}
	for _, fd := range p.file.Defects {
		id := fd.ID
		if id == "" {
			id = DefectID(fd.Key, fd.Obj)
		}
		seen[id] = true
		d := Defect{
			ID: id, Ref: fd.Ref, Key: fd.Key, Cls: fd.Cls, Obj: fd.Obj, Text: fd.T, Effect: fd.Eff, Src: fd.Src,
			Status: DefectOpen,
			Audit:  Audit{Source: SourceImport, ImportedAt: &p.now, CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor},
		}
		for _, pid := range fd.Proc {
			if k := p.procKey[pid]; k != "" {
				d.Procs = append(d.Procs, k)
			}
		}
		if k := p.procKey[fd.Obj]; k != "" && !contains(d.Procs, k) {
			d.Procs = append(d.Procs, k)
		}
		for _, m := range reRow.FindAllStringSubmatch(fd.Obj, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				if t := rowTask[n]; t != "" {
					d.Tasks = append(d.Tasks, t)
				}
			}
		}
		if strings.Contains(fd.Obj, "каталог") {
			for _, m := range reCatalog.FindAllStringSubmatch(fd.Obj, -1) {
				if n, err := strconv.Atoi(m[1]); err == nil {
					if k := catDoc[n]; k != "" {
						d.Docs = append(d.Docs, k)
					}
				}
			}
		}
		for _, m := range reQuoted.FindAllStringSubmatch(fd.T, -1) {
			if k := titleDoc[norm(m[1])]; k != "" && !contains(d.Docs, k) {
				d.Docs = append(d.Docs, k)
			}
		}
		if k := p.docKey[fd.Obj]; k != "" && !contains(d.Docs, k) {
			d.Docs = append(d.Docs, k)
		}
		prev, exists := byID[id]
		if !exists {
			p.res.Defects = append(p.res.Defects, DefectRes{Defect: d, State: StateNew})
			p.add(KindDefect, Item{GraphID: id, Key: id, Name: fd.T, State: StateNew})
			continue
		}
		var fields []FieldDiff
		if prev.Text != d.Text {
			fields = append(fields, FieldDiff{Name: "text", Portal: prev.Text, File: d.Text})
		}
		if prev.Effect != d.Effect {
			fields = append(fields, FieldDiff{Name: "effect", Portal: prev.Effect, File: d.Effect})
		}
		if prev.Ref != d.Ref {
			fields = append(fields, FieldDiff{Name: "ref", Portal: prev.Ref, File: d.Ref})
		}
		if !sameSet(prev.Procs, d.Procs) {
			fields = append(fields, FieldDiff{Name: "processes", Portal: strconv.Itoa(len(prev.Procs)), File: strconv.Itoa(len(d.Procs))})
		}
		if prev.Status == DefectResolved {
			fields = append(fields, FieldDiff{Name: "status", Portal: DefectResolved, File: DefectOpen})
		}
		local := prev.LocalEdit || prev.Status == DefectResolved || locallyEdited(prev.ImportedAt, prev.UpdatedAt)
		st := state(fields, local, prev.ImportedAt == nil)
		write := d
		write.CreatedAt = prev.CreatedAt
		dfr := DefectRes{Defect: write, State: st}
		if st == StateConflict {
			kept := prev
			kept.Audit = p.stamp(kept.Audit)
			dfr.Kept = &kept
		}
		p.res.Defects = append(p.res.Defects, dfr)
		p.add(KindDefect, Item{GraphID: id, Key: id, Name: fd.T, State: st, Fields: fields, Local: local})
	}
	for _, d := range p.snap.Defects {
		if seen[d.ID] || d.Source != SourceImport {
			continue
		}
		st := StateMissing
		local := d.LocalEdit || d.Status == DefectResolved
		if local {
			st = StateConflict
		}
		p.res.Defects = append(p.res.Defects, DefectRes{Defect: d, State: st})
		p.add(KindDefect, Item{GraphID: d.ID, Key: d.ID, Name: d.Text, State: st, Local: local,
			Fields: []FieldDiff{{Name: "presence", Portal: "present", File: "absent"}}})
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// edges
// ---------------------------------------------------------------------------

func (p *planner) endpoint(id string) (Ref, bool) {
	switch {
	case strings.HasPrefix(id, "T"):
		if p.taskKey[id] {
			return Ref{Kind: KindTask, Key: id}, true
		}
	case strings.HasPrefix(id, "P"):
		if k := p.procKey[id]; k != "" {
			return Ref{Kind: KindProcess, Key: k}, true
		}
	case strings.HasPrefix(id, "SP"):
		if k := p.subKey[id]; k != "" {
			return Ref{Kind: KindSubprocess, Key: k}, true
		}
	case strings.HasPrefix(id, "C"):
		if k := p.concKey[id]; k != "" {
			return Ref{Kind: KindConcept, Key: k}, true
		}
	case strings.HasPrefix(id, "DIR"):
		if k := p.dirKey[id]; k != "" {
			return Ref{Kind: KindDirection, Key: k}, true
		}
	}
	if k := p.docKey[id]; k != "" {
		return Ref{Kind: KindDocument, Key: k}, true
	}
	return Ref{}, false
}

func (p *planner) edges() {
	byIdentity := map[string]Edge{}
	for _, e := range p.snap.Edges {
		byIdentity[e.Identity()] = e
	}
	seen := map[string]bool{}
	for _, fe := range p.file.Edges {
		switch fe.R {
		case EdgeReg, EdgeRegProc, EdgeReq, EdgeDefines, EdgeAssumes, EdgeInDir:
		default:
			continue // structural edges are derived from the records themselves
		}
		var from, to Ref
		var ok bool
		if fe.R == EdgeReg {
			// The file writes reg as task → document; the portal stores it
			// document → task so every edge reads "document → something".
			to, ok = p.endpoint(fe.A)
			if ok {
				from, ok = p.endpoint(fe.B)
			}
		} else {
			from, ok = p.endpoint(fe.A)
			if ok {
				to, ok = p.endpoint(fe.B)
			}
		}
		if !ok {
			p.plan.SkippedEdges[fe.R]++
			continue
		}
		e := Edge{
			ID: "GE" + uuid.NewString(), R: fe.R, From: from, To: to,
			Class: fe.K, Origin: fe.O, Src: fe.S, Conf: fe.C, Why: fe.Why,
			Status: fe.Status, By: fe.By, On: fe.On, Evidence: fe.E, Cand: fe.Cand, Ctx: fe.Ctx,
			Audit: Audit{Source: SourceImport, ImportedAt: &p.now, CreatedAt: p.now, UpdatedAt: p.now, UpdatedBy: p.actor},
		}
		if fe.R == EdgeReg && e.Class == "" {
			e.Class = ClassUnconfirmed
		}
		identity := e.Identity()
		if seen[identity] {
			continue
		}
		seen[identity] = true
		prev, exists := byIdentity[identity]
		if !exists {
			p.res.Edges = append(p.res.Edges, EdgeRes{Edge: e, State: StateNew})
			p.add("edge", Item{Key: identity, Name: edgeName(e), State: StateNew})
			continue
		}
		e.ID = prev.ID
		e.CreatedAt = prev.CreatedAt
		var fields []FieldDiff
		cmp := func(name, a, b string) {
			if a != b {
				fields = append(fields, FieldDiff{Name: name, Portal: a, File: b})
			}
		}
		cmp("class", prev.Class, e.Class)
		cmp("origin", prev.Origin, e.Origin)
		cmp("src", prev.Src, e.Src)
		cmp("why", prev.Why, e.Why)
		cmp("status", prev.Status, e.Status)
		local := prev.LocalEdit || locallyEdited(prev.ImportedAt, prev.UpdatedAt)
		st := state(fields, local, prev.ImportedAt == nil)
		er := EdgeRes{Edge: e, State: st}
		if st == StateConflict {
			kept := prev
			kept.Audit = p.stamp(kept.Audit)
			er.Kept = &kept
		}
		p.res.Edges = append(p.res.Edges, er)
		p.add("edge", Item{Key: identity, Name: edgeName(e), State: st, Fields: fields, Local: local})
	}
	for _, e := range p.snap.Edges {
		if seen[e.Identity()] || e.Source != SourceImport {
			continue
		}
		st := StateMissing
		if e.LocalEdit {
			st = StateConflict
		}
		p.res.Edges = append(p.res.Edges, EdgeRes{Edge: e, State: st})
		p.add("edge", Item{Key: e.Identity(), Name: edgeName(e), State: st, Local: e.LocalEdit,
			Fields: []FieldDiff{{Name: "presence", Portal: "present", File: "absent"}}})
	}
}

func edgeName(e Edge) string {
	s := e.R + " " + e.From.Key + " → " + e.To.Key
	if e.Class != "" {
		s += " [" + e.Class + "]"
	}
	return s
}

// ---------------------------------------------------------------------------
// id counters and the Contract §6 self-check
// ---------------------------------------------------------------------------

var idPrefix = regexp.MustCompile(`^([A-Z]+-?)(\d+)$`)

func (p *planner) nextIDs() {
	next := map[string]int{}
	if p.snap.Meta != nil {
		for k, v := range p.snap.Meta.NextIDs {
			next[k] = v
		}
	}
	bump := func(id string) {
		m := idPrefix.FindStringSubmatch(id)
		if m == nil {
			return
		}
		n, _ := strconv.Atoi(m[2])
		if n+1 > next[m[1]] {
			next[m[1]] = n + 1
		}
	}
	for _, id := range p.res.IDs {
		bump(id.ID)
	}
	for _, id := range p.snap.IDs {
		bump(id.ID)
	}
	p.res.NextIDs = next
}

func (p *planner) consistency() {
	f := p.file
	var out []Mismatch
	check := func(node, counter string, build, derived int) {
		if build != derived {
			out = append(out, Mismatch{Node: node, Counter: counter, Build: build, Derived: derived})
		}
	}
	inProc := map[string][]string{}
	subOf := map[string]int{}
	execRole := map[string]string{}
	regCount := map[string]int{}
	regByDoc := map[string]int{}
	inDir := map[string]int{}
	roleTasks := map[string]int{}
	for _, e := range f.Edges {
		switch e.R {
		case "in_proc":
			inProc[e.B] = append(inProc[e.B], e.A)
		case "sub_of":
			subOf[e.B]++
		case "exec":
			execRole[e.A] = e.B
			roleTasks[e.B]++
		case EdgeReg:
			regCount[e.A]++
			regByDoc[e.B]++
		case EdgeInDir:
			inDir[e.B]++
		}
	}
	for _, pr := range f.Proc {
		tasks := inProc[pr.ID]
		roles := map[string]bool{}
		nodoc := 0
		for _, t := range tasks {
			if r := execRole[t]; r != "" {
				roles[r] = true
			}
			if regCount[t] == 0 {
				nodoc++
			}
		}
		check(pr.ID, "idx_tasks", pr.IdxTasks, len(tasks))
		check(pr.ID, "idx_sub", pr.IdxSub, subOf[pr.ID])
		check(pr.ID, "idx_pos", pr.IdxPos, len(roles))
		check(pr.ID, "idx_nodoc", pr.IdxNoDoc, nodoc)
	}
	for _, r := range f.Role {
		check(r.ID, "idx_tasks", r.IdxTasks, roleTasks[r.ID])
	}
	for _, r := range f.Res {
		if r.Src == "matrix" {
			check(r.ID, "idx_tasks", r.IdxTasks, regByDoc[r.ID])
		}
	}
	for _, d := range f.Dir {
		check(d.ID, "mat", d.Mat, inDir[d.ID])
	}
	nodoc := 0
	for _, t := range f.Task {
		if regCount[t.ID] == 0 {
			nodoc++
		}
	}
	stat := func(key string, derived int) {
		if v, ok := f.Stats.Int(key); ok {
			check("stats", key, v, derived)
		}
	}
	stat("tasks", len(f.Task))
	stat("processes", len(f.Proc))
	stat("subprocesses", len(f.Sub))
	stat("positions", len(f.Role))
	stat("employees", len(f.Emp))
	stat("concepts", len(f.Conc))
	stat("edges", len(f.Edges))
	stat("defects", len(f.Defects))
	stat("tasks_no_doc", nodoc)
	stat("tasks_with_doc", len(f.Task)-nodoc)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Node != out[j].Node {
			return out[i].Node < out[j].Node
		}
		return out[i].Counter < out[j].Counter
	})
	p.res.Mismatch = out
}

// keepOrResolve decides a position cell on a record the file matches. The
// portal's link stands when the text is the same and the link is the
// portal's own (set by the Sheets import or by hand). A link the previous
// graph import made, untouched since (graphOwned), is resolved again — so a
// matcher fix repairs what an earlier import got wrong — and so is a cell
// whose text changed or that was never linked.
func (p *planner) keepOrResolve(cur responsibility.PositionRef, raw string, graphOwned bool, graphID string) responsibility.PositionRef {
	if strings.TrimSpace(raw) == "" {
		return cur
	}
	if norm(cur.Raw) == norm(raw) && cur.UnitID != "" && !graphOwned {
		return cur
	}
	return p.positionRef(raw, graphID)
}

// claimByName picks the portal row a file task takes by its text: never a
// row another file task already holds (claimed in this plan, or numbered
// with another graph task id by an earlier import), and among the free ones
// the row whose position text matches. Without this, two same-named tasks
// fought over one row and every import flipped its position.
func claimByName(rows []responsibility.Row, ft FTask, claimed map[string]bool) (responsibility.Row, bool) {
	var first *responsibility.Row
	for i := range rows {
		r := &rows[i]
		if claimed[r.ID] || (r.GraphTaskID != "" && r.GraphTaskID != ft.ID) {
			continue
		}
		if norm(r.Position.Raw) == norm(ft.Pos) {
			return *r, true
		}
		if first == nil {
			first = r
		}
	}
	if first == nil {
		return responsibility.Row{}, false
	}
	return *first, true
}
