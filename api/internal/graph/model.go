// Package graph owns the company knowledge graph as a first-class, editable
// model of the portal: the typed edge layer between the records the portal
// already keeps (process catalog, responsibility matrix, documents, 1C
// positions, users) plus the node kinds only the graph knows (concepts,
// training directions, the defects registry).
//
// The graph arrives from the architect's build pipeline as graph.json
// (Contract v1.3) and is imported through a reviewed diff; afterwards the
// portal owns the truth, editors change it in the UI or through the MCP
// write tools, and the portal exports graph.json in the same shape so the
// pipeline's counters check and the test suite keep working.
//
// Structural edges (task in process/subprocess, task → position, task →
// employee, subprocess → process, process → owner, employee → position) are
// NOT stored here: they are the catalog, the matrix rows and the 1C tree
// themselves, derived at index-build time by wikigraph. This package stores
// only what no other record carries: document ↔ task links with their class,
// document ↔ document dependencies, document ↔ concept edges, document →
// direction membership.
package graph

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// Node kinds a Ref may point at.
const (
	KindProcess    = "process"
	KindSubprocess = "subprocess"
	KindTask       = "task"
	KindPosition   = "position"
	KindEmployee   = "employee"
	KindDocument   = "document"
	KindConcept    = "concept"
	KindDirection  = "direction"
	KindDefect     = "defect"
)

// Edge types stored in graph_edges. Names follow the graph.json legend.
const (
	EdgeReg     = "reg"      // document → task, carries Class
	EdgeRegProc = "reg_proc" // document → process (the process regulation)
	EdgeReq     = "req"      // document → document ("спирається на")
	EdgeDefines = "defines"  // document → concept: the document explains it
	EdgeAssumes = "assumes"  // document → concept: used, not explained
	EdgeInDir   = "in_dir"   // document → training direction
)

// Link classes of a reg edge (graph spec 4 §5.3.0, Мозок 2.5). Covering classes
// are the first three; concerns and wrong never count as documentation.
const (
	ClassDescribes      = "describes"
	ClassDescribesMedia = "describes_media"
	ClassTool           = "tool"
	ClassConcerns       = "concerns"
	ClassWrong          = "wrong"
	ClassUnconfirmed    = "unconfirmed"
)

// ValidClass reports whether k is one of the five published classes plus
// the legend's unconfirmed placeholder.
func ValidClass(k string) bool {
	switch k {
	case ClassDescribes, ClassDescribesMedia, ClassTool, ClassConcerns, ClassWrong, ClassUnconfirmed:
		return true
	}
	return false
}

// Covering reports whether a link class means "the person can work by this
// document" — the coverage rule of М-06/М-07.
func Covering(k string) bool {
	return k == ClassDescribes || k == ClassDescribesMedia || k == ClassTool
}

// Edge sources (the legend's `s`): where a link was read from.
const (
	SrcMatrix  = "matrix"
	SrcDerived = "derived"
	SrcLLM     = "llm"
	SrcCatalog = "catalog"
	SrcManual  = "manual" // written in the portal
)

// Record provenance.
const (
	SourceImport = "import"
	SourceManual = "manual"
)

// Defect keys — the exhaustive nine of Contract v1.3 §4.8.
var DefectKeys = []string{
	"оунер", "класифікація", "без_посади", "без_регламенту", "помилкові",
	"порожнє_джерело", "дублі", "версії", "без_посилання",
}

// ValidDefectKey reports whether k is one of the nine.
func ValidDefectKey(k string) bool {
	for _, d := range DefectKeys {
		if d == k {
			return true
		}
	}
	return false
}

// Defect statuses.
const (
	DefectOpen     = "open"
	DefectResolved = "resolved"
)

// Ref addresses a node: its kind and the portal key wikigraph resolves —
// a catalog id (PC…), a task key (the pipeline's T#### or a portal-minted
// TN:…), a document id (DC…), a concept (GC…), a direction (GD…).
type Ref struct {
	Kind string `bson:"kind" json:"kind"`
	Key  string `bson:"key"  json:"key"`
}

// Audit is the provenance block every graph record carries. ImportedAt is
// stamped by the graph.json import; LocalEdit is set by every portal
// mutation after it, which is exactly what the next import's preview reads
// to show a conflict instead of overwriting silently.
type Audit struct {
	Source     string     `bson:"source"                json:"source"` // import | manual
	LocalEdit  bool       `bson:"local_edit,omitempty"  json:"localEdit,omitempty"`
	ImportedAt *time.Time `bson:"imported_at,omitempty" json:"importedAt,omitempty"`
	CreatedAt  time.Time  `bson:"created_at"            json:"createdAt"`
	UpdatedAt  time.Time  `bson:"updated_at"            json:"updatedAt"`
	UpdatedBy  string     `bson:"updated_by,omitempty"  json:"updatedBy,omitempty"`
}

// Edge is one graph_edges document.
type Edge struct {
	ID   string `bson:"_id" json:"id"` // "GE" + uuid
	R    string `bson:"r"   json:"r"`
	From Ref    `bson:"from" json:"from"`
	To   Ref    `bson:"to"   json:"to"`
	// Class of a reg/reg_proc edge; empty for the other types.
	Class string `bson:"k,omitempty" json:"class,omitempty"`
	// Origin of a reg edge in the source matrix: reg · tool · flow ·
	// flow_spread · child (the legend's `o`).
	Origin string  `bson:"o,omitempty" json:"origin,omitempty"`
	Src    string  `bson:"s"           json:"src"`
	Conf   float64 `bson:"c,omitempty" json:"conf,omitempty"`
	// Why explains a class verdict in the builder's words.
	Why string `bson:"why,omitempty" json:"why,omitempty"`
	// Status/By/On/Evidence/Cand carry a req edge's confirmation record;
	// Ctx the context of an in-document link.
	Status   string `bson:"status,omitempty" json:"status,omitempty"`
	By       string `bson:"by,omitempty"     json:"by,omitempty"`
	On       string `bson:"on,omitempty"     json:"on,omitempty"`
	Evidence string `bson:"e,omitempty"      json:"evidence,omitempty"`
	Cand     string `bson:"cand,omitempty"   json:"cand,omitempty"`
	Ctx      string `bson:"ctx,omitempty"    json:"ctx,omitempty"`
	Audit    `bson:",inline"`
}

// Identity is the natural key of an edge: one edge per (type, from, to).
func (e Edge) Identity() string { return e.R + "|" + e.From.Key + "|" + e.To.Key }

// Concept is one graph_concepts document — an object the documents talk
// about: a form, a procedure, a classifier, a system, a criterion.
type Concept struct {
	ID      string   `bson:"_id"               json:"id"` // "GC" + uuid
	Name    string   `bson:"name"              json:"name"`
	Kind    string   `bson:"kind"              json:"kind"` // form · procedure · criterion · role · system · document · term · classifier · metric
	Aliases []string `bson:"aliases,omitempty" json:"aliases,omitempty"`
	// Layer: proc (the process documents) · prod (the training catalog).
	// Only the import writes it.
	Layer string `bson:"layer,omitempty" json:"layer,omitempty"`
	Audit `bson:",inline"`
}

// Direction is one graph_directions document — a thematic group of the
// training catalog.
type Direction struct {
	ID    string `bson:"_id"  json:"id"` // "GD" + uuid
	Name  string `bson:"name" json:"name"`
	Audit `bson:",inline"`
}

// Defect is one graph_defects document — a place where a source
// contradicts itself (Contract v1.3 §4.8). The id is computed from the
// content (key + object) with the pipeline's own scheme, so a defect keeps
// its id between builds and between the portal and the file.
type Defect struct {
	ID     string `bson:"_id"           json:"id"` // "DF" + 6 hex
	Ref    string `bson:"ref,omitempty" json:"ref,omitempty"`
	Key    string `bson:"key"           json:"key"`
	Cls    string `bson:"cls,omitempty" json:"cls,omitempty"`
	Obj    string `bson:"obj"           json:"obj"`
	Text   string `bson:"t"             json:"text"`
	Effect string `bson:"eff"           json:"effect"`
	Src    string `bson:"src,omitempty" json:"src,omitempty"`
	// Procs are the catalog ids of the processes the defect touches; Tasks
	// and Docs the keys parsed out of Obj ("рядок 183", "каталог №7").
	Procs []string `bson:"procs,omitempty" json:"procs,omitempty"`
	Tasks []string `bson:"tasks,omitempty" json:"tasks,omitempty"`
	Docs  []string `bson:"docs,omitempty"  json:"docs,omitempty"`
	// Status: open | resolved. Resolution is the editor's note.
	Status     string `bson:"status"               json:"status"`
	Resolution string `bson:"resolution,omitempty" json:"resolution,omitempty"`
	Audit      `bson:",inline"`
}

// DefectID computes the content-derived id: "DF" + the first six hex
// characters of sha256(key + "|" + obj). Mirrors the pipeline's scheme so
// a defect the portal records and the same defect in a later build agree.
func DefectID(key, obj string) string {
	sum := sha256.Sum256([]byte(key + "|" + obj))
	return "DF" + hex.EncodeToString(sum[:])[:6]
}

// IDMap is one graph_ids document: the pipeline's id (P005, SP001, SN016,
// RL001, EM003, R015, K001, NR-03, C363, DIR07, T0016) → the portal key.
// Both directions are used: tools accept pipeline ids on input, and the
// export writes them back out.
type IDMap struct {
	ID   string `bson:"_id"  json:"id"`
	Kind string `bson:"kind" json:"kind"`
	Key  string `bson:"key"  json:"key"`
}

// Passport is the build passport of a graph.json file (Процедура §3).
type Passport struct {
	V        string `bson:"v"        json:"v"`
	Built    string `bson:"built"    json:"built"`
	SrcSum   string `bson:"src_sum"  json:"srcSum"`
	Contract string `bson:"contract" json:"contract"`
	Builder  string `bson:"builder"  json:"builder"`
	Scope    string `bson:"scope"    json:"scope"`
}

// Mismatch is one line of the Contract §6 self-check: a counter the file
// states against the value its own edges yield.
type Mismatch struct {
	Node    string `bson:"node"    json:"node"`
	Counter string `bson:"counter" json:"counter"`
	Build   int    `bson:"build"   json:"build"`
	Derived int    `bson:"derived" json:"derived"`
}

// Meta is the single graph_meta document (_id "current"): the passport of
// the last import, who ran it, the consistency report, and the id counters
// the export uses to mint pipeline ids for portal-created nodes.
type Meta struct {
	ID          string            `bson:"_id"                   json:"id"`
	Passport    Passport          `bson:"passport"              json:"passport"`
	Legend      map[string]string `bson:"legend,omitempty"      json:"legend,omitempty"`
	ImportedAt  time.Time         `bson:"imported_at"           json:"importedAt"`
	ImportedBy  string            `bson:"imported_by"           json:"importedBy"`
	Consistency []Mismatch        `bson:"consistency,omitempty" json:"consistency,omitempty"`
	// NextIDs: id prefix (P, SP, SN, RL, EM, R, K, C, DIR, T) → next free
	// number, persisted so exported ids stay stable between exports.
	NextIDs map[string]int `bson:"next_ids,omitempty" json:"nextIds,omitempty"`
	// Imports counts commits so far (the export's "portal-<n>" version).
	Imports int `bson:"imports" json:"imports"`
	// Corrections are the editor's manual position / worker matches,
	// offered again by the next import's preview.
	Corrections Corrections `bson:"corrections,omitempty" json:"corrections,omitempty"`
}

// History is one graph_history document: who changed what. Import commits
// write one summary row; portal mutations write one row per record.
type History struct {
	ID     string    `bson:"_id"              json:"id"`
	At     time.Time `bson:"at"               json:"at"`
	By     string    `bson:"by"               json:"by"`
	Action string    `bson:"action"           json:"action"` // import · edge.create · edge.update · edge.delete · concept.* · direction.* · defect.* · node.update
	Kind   string    `bson:"kind,omitempty"   json:"kind,omitempty"`
	Key    string    `bson:"key,omitempty"    json:"key,omitempty"`
	Note   string    `bson:"note,omitempty"   json:"note,omitempty"`
	Before any       `bson:"before,omitempty" json:"before,omitempty"`
	After  any       `bson:"after,omitempty"  json:"after,omitempty"`
}

// EventChanged is broadcast after every graph mutation (import, edge,
// concept, direction, defect, node field). Payload: {"kind": "...", "key":
// "..."} for a single record, {"kind": "import"} after a commit.
const EventChanged = "graph.changed"

// Broadcaster is the realtime seam, satisfied by the hub (or the MCP tee).
type Broadcaster interface {
	Broadcast(typ string, payload any)
}

// TaskKeyPrefix marks a portal-minted task key for a matrix row group that
// no pipeline build has numbered yet.
const TaskKeyPrefix = "TN:"

// TaskKeyFor derives the key of a task node from the names that identify
// its row group: the subprocess and the task text, normalised by the
// caller. Rows the pipeline numbered carry GraphTaskID instead.
func TaskKeyFor(normSub, normTask string) string {
	sum := sha256.Sum256([]byte(normSub + "|" + normTask))
	return TaskKeyPrefix + hex.EncodeToString(sum[:])[:10]
}
