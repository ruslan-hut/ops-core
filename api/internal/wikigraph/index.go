package wikigraph

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/graph"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// UserRef is one OpsCore account, for employee node names and the whoami
// match. Never the full user record.
type UserRef struct {
	Email    string
	Name     string
	Active   bool
	Position string
}

// Input is everything Build consumes — the closed-data whitelist. Document
// bodies are absent by type (Meta has no sections); DocLinks carries only
// the link sections' url/label.
type Input struct {
	Nodes      []responsibility.Node
	Rows       []responsibility.Row
	Docs       []documents.Meta
	DocLinks   []documents.DocLinks
	Concepts   []graph.Concept
	Directions []graph.Direction
	Defects    []graph.Defect
	Edges      []graph.Edge
	IDs        []graph.IDMap
	Meta       *graph.Meta
	// PositionNames resolves a 1C unit id to its display name; Holders the
	// current holders of a linked position. Both nil-safe.
	PositionNames func(unitID string) string
	Holders       map[string][]responsibility.Holder
	Users         []UserRef
	// BaseURL is the OpsCore origin used for in-app document links
	// (<base>/wiki/doc/<id>). Empty falls back to the external source URL.
	BaseURL string
	BuiltAt time.Time
}

// Counted is one list entry standing behind a number: a node key, its
// display name, the count that put it on the list, and the facts a reader
// needs next to it (per-class breakdown, url and type for documents,
// owner for processes).
type Counted struct {
	Key     string
	GraphID string
	Name    string
	Count   int
	NoDoc   int
	// NoValid counts a task with nothing but wrong links as one without a
	// document (G176); NoDoc does not.
	NoValid  int
	NoCover  int
	ByClass  map[string]int
	URL      string
	Type     string
	Owner    string
	OwnerSet bool
}

// DocLink is one reg edge as seen from either end: the document (or task)
// at the other end plus the class the edge carries. Never filtered.
type DocLink struct {
	EdgeID  string
	Key     string // the other end's key
	GraphID string
	Name    string
	URL     string
	Type    string
	Class   string
	Origin  string
	Src     string
	Why     string
	Local   bool
}

// Ref is a lightweight node reference inside aggregates.
type Ref struct {
	Key     string
	GraphID string
	Name    string
}

// ProcAgg is the per-process aggregate.
type ProcAgg struct {
	ID        string
	GraphID   string
	Name      string
	ParentIDs []string
	OwnerKey  string
	OwnerName string
	OwnerRaw  string
	OwnerSet  bool

	Tasks      int
	NoLink     int // tasks with no reg edge at all
	NoNonWrong int // tasks whose only links are wrong
	NoCover    int // tasks without a covering class
	TaskKeys   []string

	SubIDs      []string
	Positions   []Counted // positions with task counts, desc
	Docs        []Counted // documents with non-wrong task counts, desc, plus ByClass
	SubCoverage []SubCov
	ZeroAny     int
	ZeroCover   int
	Regulation  string // document key regulating the process as a whole (reg_proc)
}

// SubCov is one subprocess row of a process's coverage.
type SubCov struct {
	Key     string
	GraphID string
	Name    string
	Tasks   int
	NoDoc   int
	NoValid int // NoDoc, a task with only wrong links included
	NoCover int
}

// SubAgg is the per-subprocess aggregate (over all its processes).
type SubAgg struct {
	ID        string
	GraphID   string
	Name      string
	ProcIDs   []string
	Tasks     int
	NoDoc     int
	NoCover   int
	Positions []Counted
	TaskKeys  []string
}

// TaskAgg is one matrix task (a row group).
type TaskAgg struct {
	Key     string
	GraphID string
	Name    string
	Row     int
	RowIDs  []string
	// PositionKey / PositionName are the main role; PositionKeys every role
	// of the task, the main one first (G101).
	PositionKey  string
	PositionName string
	PositionKeys []string
	// EmployeeKey / EmployeeName are the first holder of the main role;
	// EmployeeKeys / Responsible everyone holding one of the task's roles in
	// 1C now — derived, never the sheet's named worker (G101).
	EmployeeKey  string
	EmployeeName string
	EmployeeKeys []string
	Responsible  []string
	Procs        []Ref
	Subs         []Ref
	Docs         []DocLink
	HasLink      bool
	HasNonWrong  bool
	Covered      bool
}

// PosAgg is the per-position aggregate.
type PosAgg struct {
	Key     string
	GraphID string
	Name    string
	UnitID  string
	Raw     string
	Linked  bool

	Tasks    int
	WithDoc  int
	NoDoc    int
	NoValid  int // NoDoc, a task with only wrong links included
	NoCover  int
	TaskKeys []string

	ByProc        []Counted
	Docs          []Counted
	ZeroCoverSubs []Counted
	Holders       []responsibility.Holder
}

// EmpAgg is a named employee.
type EmpAgg struct {
	Key          string
	GraphID      string
	Name         string
	Email        string
	PositionKeys []string
	TaskKeys     []string
}

// DocAgg is the per-document aggregate.
type DocAgg struct {
	ID      string
	GraphID string
	Title   string
	// Access is who reads the content (documents.Access*, "" = the company);
	// Restricted marks a card whose content is not open to all — its
	// content goes out only through the documents' content gate.
	Access     string
	Restricted bool
	URL        string
	Link       string
	InOpsCore  bool
	Provider   string
	Status     string
	Type       string // display type: the card's type or "other"
	TypeRaw    string // the card's type as stored, possibly empty
	DocStatus  string
	Sens       string
	Struct     string
	Prov       string
	Lang       string
	Level      string
	Audience   string
	Aliases    []string
	Presence   string
	CatPos     int
	CatSect    string
	CatTitle   string
	SubPages   []documents.SubPage

	Links        int
	ByClass      map[string]int
	TaskLinks    []DocLink
	TasksEff     int
	PositionsEff int
	SubsEff      int
	ProcsEff     int
	TasksAll     int
	PositionsAll int

	Positions []Counted
	Procs     []Counted
	Subs      []Counted
	Defines   []string
	Assumes   []string
	Req       []ReqEdge
	ReqBy     []ReqEdge
	DirKeys   []string
}

// ReqEdge is one "спирається на" edge.
type ReqEdge struct {
	ID       string
	Key      string
	GraphID  string
	Name     string
	URL      string
	Origin   string
	Status   string
	By       string
	On       string
	Evidence string
}

// TaskRef is a task seen from a concept.
type TaskRef struct {
	Key      string
	GraphID  string
	Name     string
	Position string
	Process  string
}

// ConcAgg is the per-concept aggregate.
type ConcAgg struct {
	ID        string
	GraphID   string
	Name      string
	Kind      string
	Layer     string
	Aliases   []string
	DefinedBy []string
	AssumedBy []string
	Orphan    bool
	Tasks     []TaskRef
	Procs     []Counted
	Positions []Counted
}

// DirAgg is the per-direction aggregate.
type DirAgg struct {
	ID        string
	GraphID   string
	Name      string
	Docs      []string
	Attached  int
	BySection map[string]int
}

// Presence of a document across the sources.
const (
	PresenceMatrix  = "matrix"
	PresenceCatalog = "catalog"
	PresenceBoth    = "both"
	PresencePortal  = "portal" // an OpsCore document the graph never saw
)

// GlobalStats are the whole-graph numbers (Contract §4.1).
type GlobalStats struct {
	Tasks, Processes, Subprocesses, Positions, Employees int
	Documents, MatrixDocs, CatalogDocs, CatalogPositions int
	Edges                                                int
	TasksWithDoc, TasksNoDoc, NoDocPct                   int
	TasksNoNonWrong, TasksNoCover                        int
	// MatrixProcesses are the processes that have tasks in the matrix;
	// Processes is the whole catalog. CatalogLinked are the catalog documents
	// some task is linked to, wrong links aside — by the graph's links, not by
	// the matrix cells (Presence).
	MatrixProcesses, CatalogLinked       int
	Concepts, ConceptOrphans, Directions int
	Defects                              int
	DefectsByKey                         map[string]int
	// OpenByKey leaves out the resolved ones.
	OpenByKey    map[string]int
	Links        int
	LinksByClass map[string]int
}

// Index is the published snapshot.
type Index struct {
	BuiltAt    time.Time
	Version    string
	Checksum   string
	BaseURL    string
	Passport   graph.Passport
	Legend     map[string]string
	NextIDs    map[string]int
	ImportedAt time.Time
	Imports    int

	// Macros are the catalog's top level. They are no graph node of their
	// own (Contract v1.3 has none) — only the map groups processes by them.
	Macros    map[string]Ref
	Procs     map[string]*ProcAgg
	Subs      map[string]*SubAgg
	Tasks     map[string]*TaskAgg
	Positions map[string]*PosAgg
	Employees map[string]*EmpAgg
	Docs      map[string]*DocAgg
	Concepts  map[string]*ConcAgg
	Dirs      map[string]*DirAgg
	Defects   map[string]*graph.Defect

	DefectsBy    map[string][]string
	DefectsByKey map[string][]string
	GraphID      map[string]string // portal key → pipeline id
	ByGraphID    map[string]string // pipeline id → portal key
	Edges        map[string]*graph.Edge
	Search       *SearchIndex
	Global       GlobalStats
	Consistency  []graph.Mismatch
	// ByRow maps a sheet row number to its task key (defects quote rows).
	ByRow map[int]string
}

// Resolve turns a pipeline id or a portal key into the portal key.
func (x *Index) Resolve(key string) string {
	key = strings.TrimSpace(key)
	if k, ok := x.ByGraphID[key]; ok {
		return k
	}
	return key
}

// KnownKey reports whether a key names any node of the index.
func (x *Index) KnownKey(key string) bool {
	if _, ok := x.Procs[key]; ok {
		return true
	}
	if _, ok := x.Subs[key]; ok {
		return true
	}
	if _, ok := x.Tasks[key]; ok {
		return true
	}
	if _, ok := x.Positions[key]; ok {
		return true
	}
	if _, ok := x.Employees[key]; ok {
		return true
	}
	if _, ok := x.Docs[key]; ok {
		return true
	}
	if _, ok := x.Concepts[key]; ok {
		return true
	}
	if _, ok := x.Dirs[key]; ok {
		return true
	}
	if _, ok := x.Defects[key]; ok {
		return true
	}
	return false
}

// KindOf reports the node type of a portal key, "" when unknown.
func (x *Index) KindOf(key string) string {
	switch {
	case x.Procs[key] != nil:
		return TypeProcess
	case x.Subs[key] != nil:
		return TypeSubprocess
	case x.Tasks[key] != nil:
		return TypeTask
	case x.Positions[key] != nil:
		return TypePosition
	case x.Employees[key] != nil:
		return TypeEmployee
	case x.Docs[key] != nil:
		return TypeDocument
	case x.Concepts[key] != nil:
		return TypeConcept
	case x.Dirs[key] != nil:
		return TypeDirection
	case x.Defects[key] != nil:
		return TypeDefect
	}
	return ""
}

func norm(s string) string { return responsibility.NormName(s) }

// Build derives the snapshot in one pass over the records. Pure.
func Build(in Input) *Index {
	x := &Index{
		BuiltAt: in.BuiltAt, BaseURL: strings.TrimRight(in.BaseURL, "/"),
		Macros: map[string]Ref{}, Procs: map[string]*ProcAgg{}, Subs: map[string]*SubAgg{}, Tasks: map[string]*TaskAgg{},
		Positions: map[string]*PosAgg{}, Employees: map[string]*EmpAgg{}, Docs: map[string]*DocAgg{},
		Concepts: map[string]*ConcAgg{}, Dirs: map[string]*DirAgg{}, Defects: map[string]*graph.Defect{},
		DefectsBy: map[string][]string{}, DefectsByKey: map[string][]string{},
		GraphID: map[string]string{}, ByGraphID: map[string]string{}, Edges: map[string]*graph.Edge{},
		ByRow: map[int]string{},
	}
	if in.Meta != nil {
		x.Passport = in.Meta.Passport
		x.Legend = in.Meta.Legend
		x.NextIDs = in.Meta.NextIDs
		x.ImportedAt = in.Meta.ImportedAt
		x.Imports = in.Meta.Imports
		x.Consistency = in.Meta.Consistency
	}
	// Pipeline ids. Several ids may map onto one key (SP + SN for a
	// subprocess); the displayed one prefers the stable name id.
	for _, id := range in.IDs {
		x.ByGraphID[id.ID] = id.Key
		cur, has := x.GraphID[id.Key]
		if !has || (strings.HasPrefix(id.ID, "SN") && strings.HasPrefix(cur, "SP")) {
			x.GraphID[id.Key] = id.ID
		}
	}
	userName := map[string]string{}
	for _, u := range in.Users {
		userName[strings.ToLower(u.Email)] = u.Name
	}
	posName := func(unitID, raw string) string {
		if in.PositionNames != nil && unitID != "" {
			if n := in.PositionNames(unitID); n != "" {
				return n
			}
		}
		return raw
	}

	// --- catalog --------------------------------------------------------
	for _, n := range in.Nodes {
		switch n.Kind {
		case responsibility.KindMacro:
			x.Macros[n.ID] = Ref{Key: n.ID, GraphID: x.GraphID[n.ID], Name: n.Name}
		case responsibility.KindProcess:
			p := &ProcAgg{ID: n.ID, GraphID: x.GraphID[n.ID], Name: n.Name, ParentIDs: n.ParentIDs()}
			if n.Owner.Raw != "" || n.Owner.UnitID != "" {
				p.OwnerKey = graph.PositionKey(n.Owner)
				p.OwnerName = posName(n.Owner.UnitID, n.Owner.Raw)
				p.OwnerRaw = n.Owner.Raw
				p.OwnerSet = true
			}
			x.Procs[n.ID] = p
		case responsibility.KindSubprocess:
			x.Subs[n.ID] = &SubAgg{ID: n.ID, GraphID: x.GraphID[n.ID], Name: n.Name, ProcIDs: n.ParentIDs()}
		}
	}
	for _, s := range x.Subs {
		for _, pid := range s.ProcIDs {
			if p := x.Procs[pid]; p != nil {
				p.SubIDs = append(p.SubIDs, s.ID)
			}
		}
	}
	for _, p := range x.Procs {
		sort.Slice(p.SubIDs, func(i, j int) bool { return x.Subs[p.SubIDs[i]].Name < x.Subs[p.SubIDs[j]].Name })
	}

	// --- matrix rows → tasks, positions, employees ---------------------
	pairTasks := map[string]map[string]bool{} // procID|subID → task keys
	posTasks := map[string]map[string]bool{}
	procTasks := map[string]map[string]bool{}
	subTasks := map[string]map[string]bool{}
	empTasks := map[string]map[string]bool{}
	numbered := numberedTasks(in.Rows)
	for _, r := range in.Rows {
		key := r.GraphTaskID
		if key == "" {
			key = graph.TaskKeyFor(norm(r.SubprocessName), norm(r.Task))
			if id := numbered[key]; id != "" {
				key = id
			}
		}
		t := x.Tasks[key]
		if t == nil {
			t = &TaskAgg{Key: key, GraphID: x.GraphID[key], Name: r.Task, Row: r.SourceRow}
			if t.GraphID == "" && r.GraphTaskID != "" {
				t.GraphID = r.GraphTaskID
			}
			x.Tasks[key] = t
			if r.SourceRow > 0 {
				x.ByRow[r.SourceRow] = key
			}
		}
		t.RowIDs = append(t.RowIDs, r.ID)
		// Every role of the row, and who holds it in 1C now: the matrix
		// holds roles only, the people are derived (G101).
		for _, ref := range r.Positions() {
			pk := graph.PositionKey(ref)
			if pk == "" {
				continue
			}
			pos := x.Positions[pk]
			if pos == nil {
				pos = &PosAgg{Key: pk, GraphID: x.GraphID[pk], Name: posName(ref.UnitID, ref.Raw), UnitID: ref.UnitID, Raw: ref.Raw, Linked: ref.UnitID != ""}
				if in.Holders != nil && ref.UnitID != "" {
					pos.Holders = in.Holders[ref.UnitID]
				}
				x.Positions[pk] = pos
			}
			if t.PositionKey == "" {
				t.PositionKey, t.PositionName = pk, pos.Name
			}
			if !contains(t.PositionKeys, pk) {
				t.PositionKeys = append(t.PositionKeys, pk)
			}
			addSet(posTasks, pk, key)
			for _, hd := range pos.Holders {
				ek := graph.EmployeeKey(responsibility.EmployeeRef{Raw: hd.Name, Email: hd.Email})
				if ek == "" {
					continue
				}
				name := hd.Name
				if n := userName[strings.ToLower(hd.Email)]; n != "" {
					name = n
				}
				if t.EmployeeKey == "" {
					t.EmployeeKey, t.EmployeeName = ek, name
				}
				if !contains(t.EmployeeKeys, ek) {
					t.EmployeeKeys = append(t.EmployeeKeys, ek)
					t.Responsible = append(t.Responsible, name)
				}
				emp := x.Employees[ek]
				if emp == nil {
					emp = &EmpAgg{Key: ek, GraphID: x.GraphID[ek], Name: name, Email: strings.ToLower(hd.Email)}
					x.Employees[ek] = emp
				}
				addSet(empTasks, ek, key)
				if !contains(emp.PositionKeys, pk) {
					emp.PositionKeys = append(emp.PositionKeys, pk)
				}
			}
		}
		if r.ProcessID != "" {
			if p := x.Procs[r.ProcessID]; p != nil {
				if !hasRef(t.Procs, p.ID) {
					t.Procs = append(t.Procs, Ref{Key: p.ID, GraphID: p.GraphID, Name: p.Name})
				}
				addSet(procTasks, p.ID, key)
			}
		}
		if r.SubprocessID != "" {
			if s := x.Subs[r.SubprocessID]; s != nil {
				if !hasRef(t.Subs, s.ID) {
					t.Subs = append(t.Subs, Ref{Key: s.ID, GraphID: s.GraphID, Name: s.Name})
				}
				addSet(subTasks, s.ID, key)
				if r.ProcessID != "" {
					addSet(pairTasks, r.ProcessID+"|"+s.ID, key)
				}
			}
		}
	}

	// --- documents ------------------------------------------------------
	docByNorm := map[string]*DocAgg{}
	for _, d := range in.Docs {
		a := &DocAgg{ID: d.ID, GraphID: x.GraphID[d.ID], Title: d.Title, Status: d.Status, ByClass: map[string]int{},
			Access: d.Access, Restricted: !d.OpenToAll()}
		if a.Restricted && d.Section != "" {
			a.Access = "section"
		}
		if d.Source != nil {
			a.URL = d.Source.URL
			a.Provider = d.Source.Provider
			_, key, _ := documents.NormalizeURL(d.Source.URL)
			if key == "" {
				key = d.Source.NormKey
			}
			if key != "" {
				docByNorm[key] = a
			}
		}
		if d.Status != documents.StatusLinkOnly && x.BaseURL != "" {
			a.Link = x.BaseURL + "/wiki/doc/" + d.ID
			a.InOpsCore = true
		} else {
			a.Link = a.URL
		}
		if g := d.Graph; g != nil {
			a.Type, a.DocStatus, a.Sens, a.Struct, a.Prov, a.Lang = g.DocType, g.DocStatus, g.Sensitivity, g.StructRead, g.Provenance, g.Lang
			a.Level, a.Audience = g.Level, g.Audience
			a.Aliases = g.Aliases
			a.SubPages = g.SubPages
			if g.Catalog != nil {
				a.CatPos, a.CatSect, a.CatTitle = g.Catalog.Pos, g.Catalog.Section, g.Catalog.Title
			}
			switch {
			case g.InMatrix && g.Catalog != nil:
				a.Presence = PresenceBoth
			case g.InMatrix:
				a.Presence = PresenceMatrix
			case g.Catalog != nil:
				a.Presence = PresenceCatalog
			default:
				a.Presence = PresencePortal
			}
		} else {
			a.Presence = PresencePortal
			a.Struct = "unknown"
		}
		a.TypeRaw = a.Type
		if a.Type == "" {
			a.Type = "other"
		}
		x.Docs[d.ID] = a
	}
	// Matrix link strings (sheet-owned) also count as matrix presence.
	for _, r := range in.Rows {
		for _, l := range responsibility.RowLinkRefs(r) {
			_, key, _ := documents.NormalizeURL(l.URL)
			if a := docByNorm[key]; a != nil && a.Presence != PresenceBoth && a.Presence != PresenceMatrix {
				if a.Presence == PresenceCatalog {
					a.Presence = PresenceBoth
				} else {
					a.Presence = PresenceMatrix
				}
			}
		}
	}

	// --- concepts, directions ------------------------------------------
	for _, c := range in.Concepts {
		x.Concepts[c.ID] = &ConcAgg{ID: c.ID, GraphID: x.GraphID[c.ID], Name: c.Name, Kind: c.Kind, Layer: c.Layer, Aliases: c.Aliases}
	}
	for _, d := range in.Directions {
		x.Dirs[d.ID] = &DirAgg{ID: d.ID, GraphID: x.GraphID[d.ID], Name: d.Name, BySection: map[string]int{}}
	}

	// --- stored edges ---------------------------------------------------
	stored := 0
	for i := range in.Edges {
		e := &in.Edges[i]
		x.Edges[e.ID] = e
		switch e.R {
		case graph.EdgeReg:
			d, t := x.Docs[e.From.Key], x.Tasks[e.To.Key]
			if d == nil || t == nil {
				continue
			}
			stored++
			d.Links++
			d.ByClass[e.Class]++
			d.TaskLinks = append(d.TaskLinks, DocLink{EdgeID: e.ID, Key: t.Key, GraphID: t.GraphID, Name: t.Name, Class: e.Class, Origin: e.Origin, Src: e.Src, Why: e.Why, Local: e.LocalEdit})
			t.Docs = append(t.Docs, DocLink{EdgeID: e.ID, Key: d.ID, GraphID: d.GraphID, Name: d.Title, URL: d.Link, Type: d.Type, Class: e.Class, Origin: e.Origin, Src: e.Src, Why: e.Why, Local: e.LocalEdit})
			t.HasLink = true
			if e.Class != graph.ClassWrong {
				t.HasNonWrong = true
			}
			if graph.Covering(e.Class) {
				t.Covered = true
			}
		case graph.EdgeRegProc:
			d, p := x.Docs[e.From.Key], x.Procs[e.To.Key]
			if d == nil || p == nil {
				continue
			}
			stored++
			p.Regulation = d.ID
		case graph.EdgeReq:
			a, b := x.Docs[e.From.Key], x.Docs[e.To.Key]
			if a == nil || b == nil {
				continue
			}
			stored++
			origin := e.Src
			if e.Status != "" {
				origin = "confirmed"
			}
			a.Req = append(a.Req, ReqEdge{ID: e.ID, Key: b.ID, GraphID: b.GraphID, Name: b.Title, URL: b.Link, Origin: origin, Status: e.Status, By: e.By, On: e.On, Evidence: e.Evidence})
			b.ReqBy = append(b.ReqBy, ReqEdge{ID: e.ID, Key: a.ID, GraphID: a.GraphID, Name: a.Title, URL: a.Link, Origin: origin, Status: e.Status, By: e.By, On: e.On, Evidence: e.Evidence})
		case graph.EdgeDefines, graph.EdgeAssumes:
			d, c := x.Docs[e.From.Key], x.Concepts[e.To.Key]
			if d == nil || c == nil {
				continue
			}
			stored++
			if e.R == graph.EdgeDefines {
				d.Defines = append(d.Defines, c.ID)
				c.DefinedBy = append(c.DefinedBy, d.ID)
			} else {
				d.Assumes = append(d.Assumes, c.ID)
				c.AssumedBy = append(c.AssumedBy, d.ID)
			}
		case graph.EdgeInDir:
			d, dir := x.Docs[e.From.Key], x.Dirs[e.To.Key]
			if d == nil || dir == nil {
				continue
			}
			stored++
			d.DirKeys = append(d.DirKeys, dir.ID)
			dir.Docs = append(dir.Docs, d.ID)
			if d.CatSect != "" {
				dir.BySection[d.CatSect]++
			}
		}
	}
	for _, t := range x.Tasks {
		sort.SliceStable(t.Docs, func(i, j int) bool {
			ci, cj := classRank(t.Docs[i].Class), classRank(t.Docs[j].Class)
			if ci != cj {
				return ci < cj
			}
			return t.Docs[i].Name < t.Docs[j].Name
		})
	}

	// --- process aggregates --------------------------------------------
	for _, p := range x.Procs {
		keys := sortedKeys(procTasks[p.ID])
		p.TaskKeys = keys
		p.Tasks = len(keys)
		posCount := map[string]int{}
		docCount := map[string]*Counted{}
		for _, k := range keys {
			t := x.Tasks[k]
			if !t.HasLink {
				p.NoLink++
			}
			if !t.HasNonWrong {
				p.NoNonWrong++
			}
			if !t.Covered {
				p.NoCover++
			}
			for _, pk := range t.PositionKeys {
				posCount[pk]++
			}
			seenDoc := map[string]bool{}
			for _, dl := range t.Docs {
				c := docCount[dl.Key]
				if c == nil {
					d := x.Docs[dl.Key]
					c = &Counted{Key: d.ID, GraphID: d.GraphID, Name: d.Title, URL: d.Link, Type: d.Type, ByClass: map[string]int{}}
					docCount[dl.Key] = c
				}
				c.ByClass[dl.Class]++
				if dl.Class != graph.ClassWrong && !seenDoc[dl.Key] {
					c.Count++
					seenDoc[dl.Key] = true
				}
			}
		}
		p.Positions = countedFromPositions(x, posCount)
		p.Docs = countedList(docCount)
		for _, sid := range p.SubIDs {
			s := x.Subs[sid]
			cov := SubCov{Key: s.ID, GraphID: s.GraphID, Name: s.Name}
			for k := range pairTasks[p.ID+"|"+s.ID] {
				t := x.Tasks[k]
				cov.Tasks++
				if !t.HasLink {
					cov.NoDoc++
				}
				if !t.HasNonWrong {
					cov.NoValid++
				}
				if !t.Covered {
					cov.NoCover++
				}
			}
			if cov.NoDoc == cov.Tasks {
				p.ZeroAny++
			}
			if cov.NoCover == cov.Tasks {
				p.ZeroCover++
			}
			p.SubCoverage = append(p.SubCoverage, cov)
		}
		// Zero-covered first, then by how much is uncovered, then by name.
		sort.SliceStable(p.SubCoverage, func(i, j int) bool {
			a, b := p.SubCoverage[i], p.SubCoverage[j]
			za, zb := a.NoCover == a.Tasks, b.NoCover == b.Tasks
			if za != zb {
				return za
			}
			if a.NoCover != b.NoCover {
				return a.NoCover > b.NoCover
			}
			return a.Name < b.Name
		})
	}

	// --- subprocess aggregates -----------------------------------------
	for _, s := range x.Subs {
		keys := sortedKeys(subTasks[s.ID])
		s.TaskKeys = keys
		s.Tasks = len(keys)
		posCount := map[string]int{}
		for _, k := range keys {
			t := x.Tasks[k]
			if !t.HasLink {
				s.NoDoc++
			}
			if !t.Covered {
				s.NoCover++
			}
			for _, pk := range t.PositionKeys {
				posCount[pk]++
			}
		}
		s.Positions = countedFromPositions(x, posCount)
	}

	// --- position aggregates -------------------------------------------
	for _, pos := range x.Positions {
		keys := sortedKeys(posTasks[pos.Key])
		pos.TaskKeys = keys
		pos.Tasks = len(keys)
		procCount := map[string]*Counted{}
		docCount := map[string]*Counted{}
		subSeen := map[string]bool{}
		for _, k := range keys {
			t := x.Tasks[k]
			if t.HasLink {
				pos.WithDoc++
			} else {
				pos.NoDoc++
			}
			if !t.HasNonWrong {
				pos.NoValid++
			}
			if !t.Covered {
				pos.NoCover++
			}
			for _, pr := range t.Procs {
				c := procCount[pr.Key]
				if c == nil {
					p := x.Procs[pr.Key]
					c = &Counted{Key: p.ID, GraphID: p.GraphID, Name: p.Name, Owner: p.OwnerName, OwnerSet: p.OwnerSet}
					procCount[pr.Key] = c
				}
				c.Count++
				if !t.HasLink {
					c.NoDoc++
				}
				if !t.HasNonWrong {
					c.NoValid++
				}
			}
			for _, sr := range t.Subs {
				subSeen[sr.Key] = true
			}
			seenDoc := map[string]bool{}
			for _, dl := range t.Docs {
				c := docCount[dl.Key]
				if c == nil {
					d := x.Docs[dl.Key]
					c = &Counted{Key: d.ID, GraphID: d.GraphID, Name: d.Title, URL: d.Link, Type: d.Type, ByClass: map[string]int{}}
					docCount[dl.Key] = c
				}
				c.ByClass[dl.Class]++
				if dl.Class != graph.ClassWrong && !seenDoc[dl.Key] {
					c.Count++
					seenDoc[dl.Key] = true
				}
			}
		}
		pos.ByProc = countedList(procCount)
		pos.Docs = countedList(docCount)
		for sid := range subSeen {
			s := x.Subs[sid]
			if s.Tasks > 0 && s.NoCover == s.Tasks {
				pos.ZeroCoverSubs = append(pos.ZeroCoverSubs, Counted{Key: s.ID, GraphID: s.GraphID, Name: s.Name, Count: s.Tasks})
			}
		}
		sort.Slice(pos.ZeroCoverSubs, func(i, j int) bool { return pos.ZeroCoverSubs[i].Name < pos.ZeroCoverSubs[j].Name })
	}
	for _, emp := range x.Employees {
		emp.TaskKeys = sortedKeys(empTasks[emp.Key])
	}

	// --- document aggregates -------------------------------------------
	for _, d := range x.Docs {
		posEff, posAll := map[string]int{}, map[string]bool{}
		subEff := map[string]*Counted{}
		procEff := map[string]*Counted{}
		seenTask := map[string]bool{}
		for _, dl := range d.TaskLinks {
			t := x.Tasks[dl.Key]
			for _, pk := range t.PositionKeys {
				posAll[pk] = true
			}
			d.TasksAll++
			if dl.Class == graph.ClassWrong || seenTask[t.Key] {
				continue
			}
			seenTask[t.Key] = true
			d.TasksEff++
			for _, pk := range t.PositionKeys {
				posEff[pk]++
			}
			for _, sr := range t.Subs {
				c := subEff[sr.Key]
				if c == nil {
					c = &Counted{Key: sr.Key, GraphID: sr.GraphID, Name: sr.Name}
					subEff[sr.Key] = c
				}
				c.Count++
			}
			for _, pr := range t.Procs {
				c := procEff[pr.Key]
				if c == nil {
					p := x.Procs[pr.Key]
					c = &Counted{Key: p.ID, GraphID: p.GraphID, Name: p.Name, Owner: p.OwnerName, OwnerSet: p.OwnerSet}
					procEff[pr.Key] = c
				}
				c.Count++
			}
		}
		d.Positions = countedFromPositions(x, posEff)
		d.PositionsEff = len(d.Positions)
		d.PositionsAll = len(posAll)
		d.Subs = countedList(subEff)
		d.SubsEff = len(d.Subs)
		d.Procs = countedList(procEff)
		d.ProcsEff = len(d.Procs)
		sort.Strings(d.Defines)
		sort.Strings(d.Assumes)
	}

	// --- concept aggregates --------------------------------------------
	for _, c := range x.Concepts {
		c.Orphan = len(c.DefinedBy) == 0
		sort.Strings(c.DefinedBy)
		sort.Strings(c.AssumedBy)
		seen := map[string]bool{}
		procCount := map[string]*Counted{}
		posCount := map[string]int{}
		for _, docID := range append(append([]string{}, c.DefinedBy...), c.AssumedBy...) {
			d := x.Docs[docID]
			if d == nil {
				continue
			}
			for _, dl := range d.TaskLinks {
				if dl.Class == graph.ClassWrong || seen[dl.Key] {
					continue
				}
				seen[dl.Key] = true
				t := x.Tasks[dl.Key]
				proc := ""
				if len(t.Procs) > 0 {
					proc = t.Procs[0].Name
				}
				c.Tasks = append(c.Tasks, TaskRef{Key: t.Key, GraphID: t.GraphID, Name: t.Name, Position: t.PositionName, Process: proc})
				for _, pr := range t.Procs {
					cc := procCount[pr.Key]
					if cc == nil {
						p := x.Procs[pr.Key]
						cc = &Counted{Key: p.ID, GraphID: p.GraphID, Name: p.Name, Owner: p.OwnerName, OwnerSet: p.OwnerSet}
						procCount[pr.Key] = cc
					}
					cc.Count++
				}
				for _, pk := range t.PositionKeys {
					posCount[pk]++
				}
			}
		}
		sort.Slice(c.Tasks, func(i, j int) bool { return c.Tasks[i].Name < c.Tasks[j].Name })
		c.Procs = countedList(procCount)
		c.Positions = countedFromPositions(x, posCount)
	}

	// --- direction aggregates ------------------------------------------
	for _, dir := range x.Dirs {
		sort.Slice(dir.Docs, func(i, j int) bool {
			a, b := x.Docs[dir.Docs[i]], x.Docs[dir.Docs[j]]
			if a.CatPos != b.CatPos {
				return a.CatPos < b.CatPos
			}
			return a.Title < b.Title
		})
		for _, id := range dir.Docs {
			if x.Docs[id].TasksEff > 0 {
				dir.Attached++
			}
		}
	}

	// --- defects --------------------------------------------------------
	for i := range in.Defects {
		d := &in.Defects[i]
		x.Defects[d.ID] = d
		x.DefectsByKey[d.Key] = append(x.DefectsByKey[d.Key], d.ID)
		touched := map[string]bool{}
		for _, k := range append(append(append([]string{}, d.Procs...), d.Tasks...), d.Docs...) {
			if k != "" && !touched[k] {
				touched[k] = true
				x.DefectsBy[k] = append(x.DefectsBy[k], d.ID)
			}
		}
	}
	for k := range x.DefectsBy {
		sort.Strings(x.DefectsBy[k])
	}
	for k := range x.DefectsByKey {
		sort.Strings(x.DefectsByKey[k])
	}

	// --- global ---------------------------------------------------------
	g := &x.Global
	g.Tasks = len(x.Tasks)
	g.Processes = len(x.Procs)
	g.Subprocesses = len(x.Subs)
	g.Positions = len(x.Positions)
	g.Employees = len(x.Employees)
	g.Documents = len(x.Docs)
	g.Concepts = len(x.Concepts)
	g.Directions = len(x.Dirs)
	g.Defects = len(x.Defects)
	g.DefectsByKey = map[string]int{}
	g.OpenByKey = map[string]int{}
	for k, ids := range x.DefectsByKey {
		g.DefectsByKey[k] = len(ids)
		g.OpenByKey[k] = 0
		for _, id := range ids {
			if x.Defects[id].Status != graph.DefectResolved {
				g.OpenByKey[k]++
			}
		}
	}
	for _, p := range x.Procs {
		if p.Tasks > 0 {
			g.MatrixProcesses++
		}
	}
	g.LinksByClass = map[string]int{}
	for _, t := range x.Tasks {
		if t.HasLink {
			g.TasksWithDoc++
		} else {
			g.TasksNoDoc++
		}
		if !t.HasNonWrong {
			g.TasksNoNonWrong++
		}
		if !t.Covered {
			g.TasksNoCover++
		}
		for _, dl := range t.Docs {
			g.Links++
			g.LinksByClass[dl.Class]++
		}
	}
	if g.Tasks > 0 {
		g.NoDocPct = g.TasksNoDoc * 100 / g.Tasks
	}
	for _, d := range x.Docs {
		switch d.Presence {
		case PresenceMatrix:
			g.MatrixDocs++
		case PresenceCatalog:
			g.CatalogDocs++
		case PresenceBoth:
			g.MatrixDocs++
			g.CatalogDocs++
		}
		if (d.Presence == PresenceCatalog || d.Presence == PresenceBoth) && d.TasksEff > 0 {
			g.CatalogLinked++
		}
		if d.CatPos > 0 {
			g.CatalogPositions++
		}
	}
	for _, c := range x.Concepts {
		if c.Orphan {
			g.ConceptOrphans++
		}
	}
	// Structural edges: in_proc + in_sub (one per row), exec and does (one
	// per task), owner, sub_of, holds — plus the stored layer.
	structural := 0
	for _, r := range in.Rows {
		if r.ProcessID != "" {
			structural++
		}
		if r.SubprocessID != "" {
			structural++
		}
	}
	for _, t := range x.Tasks {
		structural += len(t.PositionKeys) + len(t.EmployeeKeys)
	}
	for _, p := range x.Procs {
		if p.OwnerSet {
			structural++
		}
	}
	for _, s := range x.Subs {
		structural += len(s.ProcIDs)
	}
	for _, e := range x.Employees {
		structural += len(e.PositionKeys)
	}
	g.Edges = structural + stored

	x.Search = buildSearch(x)
	x.Checksum = checksum(in, x)
	x.Version = fmt.Sprintf("v%d-%s", in.BuiltAt.Unix(), x.Checksum[:8])
	return x
}

func classRank(k string) int {
	switch k {
	case graph.ClassDescribes:
		return 0
	case graph.ClassDescribesMedia:
		return 1
	case graph.ClassTool:
		return 2
	case graph.ClassConcerns:
		return 3
	case graph.ClassUnconfirmed:
		return 4
	case graph.ClassWrong:
		return 5
	}
	return 6
}

// numberedTasks maps the portal key a row without a graph id would get
// (subprocess + task text) to the pipeline's task with the same subprocess
// and text, so such a row — the same task in another process, or another
// role's line of it — joins that task instead of standing beside it as a
// TN: twin. A key two pipeline tasks share stays unmapped: nothing is
// guessed.
func numberedTasks(rows []responsibility.Row) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		if r.GraphTaskID == "" || strings.HasPrefix(r.GraphTaskID, graph.TaskKeyPrefix) {
			continue
		}
		k := graph.TaskKeyFor(norm(r.SubprocessName), norm(r.Task))
		switch prev, ok := out[k]; {
		case !ok:
			out[k] = r.GraphTaskID
		case prev != r.GraphTaskID:
			out[k] = ""
		}
	}
	return out
}

func addSet(m map[string]map[string]bool, k, v string) {
	s := m[k]
	if s == nil {
		s = map[string]bool{}
		m[k] = s
	}
	s[v] = true
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func hasRef(list []Ref, key string) bool {
	for _, r := range list {
		if r.Key == key {
			return true
		}
	}
	return false
}

// countedFromPositions turns a position → count map into a list sorted by
// count desc, then name.
func countedFromPositions(x *Index, m map[string]int) []Counted {
	out := make([]Counted, 0, len(m))
	for k, n := range m {
		pos := x.Positions[k]
		if pos == nil {
			continue
		}
		out = append(out, Counted{Key: k, GraphID: pos.GraphID, Name: pos.Name, Count: n})
	}
	sortCounted(out)
	return out
}

func countedList(m map[string]*Counted) []Counted {
	out := make([]Counted, 0, len(m))
	for _, c := range m {
		out = append(out, *c)
	}
	sortCounted(out)
	return out
}

func sortCounted(list []Counted) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		if list[i].Name != list[j].Name {
			return list[i].Name < list[j].Name
		}
		// Same-named nodes exist (a subprocess name under two processes);
		// the key keeps the order — and the map's "first" — stable.
		return list[i].Key < list[j].Key
	})
}

// checksum fingerprints the snapshot's content: every record's identity
// and update time, so an unchanged portal yields an unchanged version.
func checksum(in Input, x *Index) string {
	h := sha256.New()
	fmt.Fprintf(h, "n%d r%d d%d c%d dir%d df%d e%d ids%d|", len(in.Nodes), len(in.Rows), len(in.Docs), len(in.Concepts), len(in.Directions), len(in.Defects), len(in.Edges), len(in.IDs))
	var latest time.Time
	for _, n := range in.Nodes {
		if n.UpdatedAt.After(latest) {
			latest = n.UpdatedAt
		}
	}
	for _, r := range in.Rows {
		if r.UpdatedAt.After(latest) {
			latest = r.UpdatedAt
		}
	}
	for _, d := range in.Docs {
		if d.UpdatedAt.After(latest) {
			latest = d.UpdatedAt
		}
	}
	for _, e := range in.Edges {
		if e.UpdatedAt.After(latest) {
			latest = e.UpdatedAt
		}
	}
	for _, c := range in.Concepts {
		if c.UpdatedAt.After(latest) {
			latest = c.UpdatedAt
		}
	}
	for _, d := range in.Defects {
		if d.UpdatedAt.After(latest) {
			latest = d.UpdatedAt
		}
	}
	fmt.Fprintf(h, "%d|%d|%d", latest.UnixNano(), x.Global.Links, x.Global.Edges)
	if in.Meta != nil {
		fmt.Fprintf(h, "|%s|%d", in.Meta.Passport.SrcSum, in.Meta.Imports)
	}
	return hex.EncodeToString(h.Sum(nil))
}
