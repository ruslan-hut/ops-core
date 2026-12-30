// Package wikigraph is the read model of the company knowledge graph: an
// immutable in-memory Index built from the portal's records (process
// catalog, responsibility matrix, documents, the graph edge layer,
// concepts, directions, defects, 1C positions and users) and the 16 access
// methods of graph spec 4 v2.2 §5 served over it.
//
// The index is rebuilt on change and published through an atomic pointer,
// exactly like orgstructure.Tree. Every method answers from the snapshot in
// O(result): adjacency and aggregates are computed once at build time. The
// methods return numbers and lists only — how an answer is worded lives in
// the Мозок instruction, never here.
//
// Closed data is absent by construction: Build sees document metadata and
// graph cards, never document bodies; task bodies from the tasks
// collection never enter the index at all.
package wikigraph

import (
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/graph"
)

// Error codes of the access contract (graph spec 4 §5.4). An empty list is NOT an
// error — "no gaps" must read as the fact it is, never as missing data.
const (
	ErrNotFound         = "E-NOT-FOUND"         // the key does not exist in the graph
	ErrAmbiguous        = "E-AMBIGUOUS"         // find: more than 5 candidates
	ErrSourceNotFilled  = "source_not_filled"   // the slice exists, its data is not curated yet
	ErrNotMatched       = "not_matched"         // whoami: the caller has no node in the graph
	ErrClosed           = "E-CLOSED"            // get_document_content: sensitivity above low
	ErrIndexStale       = "E-INDEX-STALE"       // rebuilds are failing; data may be old
	ErrUnavailable      = "E-UNAVAILABLE"       // no index has ever been built
	ErrBadInput         = "E-BAD-INPUT"         // an argument outside the documented values
	ErrForbidden        = "E-FORBIDDEN"         // write: the caller may not do this
	ErrRejected         = "E-REJECTED"          // write: the server refused it; hint = "<api code>: <message>"
	ErrContractMismatch = "E-CONTRACT-MISMATCH" // reserved: the last import named another contract edition
)

// MaxListRows caps every envelope list (graph spec 4 §5.1: a method returns one
// number and one list of at most 50 rows).
const MaxListRows = 50

// maxDefectRefs caps the per-envelope defects array. The full registry
// stays reachable through get_defects; numbers carry the true count.
const maxDefectRefs = 50

// Node types used in envelopes, search entries and list_keys.
const (
	TypeProcess    = "process"
	TypeSubprocess = "subprocess"
	TypeTask       = "task"
	TypePosition   = "position"
	TypeEmployee   = "employee"
	TypeDocument   = "document"
	TypeDirection  = "direction"
	TypeConcept    = "concept"
	TypeDefect     = "defect"
	TypeGraph      = "graph"
	TypeCaller     = "caller"
	TypeQuery      = "query"
)

// Completeness is the "shown of total" mark. Total is the size of the
// derived slice; shown is what fits the 50-row page. The model reads
// "показано N із M" from here, never from its own count.
type Completeness struct {
	Shown int `json:"shown"`
	Total int `json:"total"`
}

// SourceInfo stamps every answer with the snapshot it came from: the
// index version (content checksum), when it was built, and the passport
// of the last graph.json import the portal holds.
type SourceInfo struct {
	IndexVersion string `json:"indexVersion"`
	// BuiltAt stamps the knowledge-graph tools; BuildDate is the same
	// moment under the first schema's name, stamped by the original tools
	// and the work-task tools. An answer carries one of the two.
	BuiltAt    *time.Time      `json:"builtAt,omitempty"`
	BuildDate  *time.Time      `json:"buildDate,omitempty"`
	Checksum   string          `json:"checksum"`
	Passport   *graph.Passport `json:"passport,omitempty"`
	ImportedAt *time.Time      `json:"importedAt,omitempty"`
}

// Envelope is the uniform response shape of every tool (graph spec 4 §5.2): same
// form, different content — the agent learns one format, not sixteen.
type Envelope struct {
	Key     string         `json:"key"`
	Type    string         `json:"type"`
	Name    string         `json:"name,omitempty"`
	Numbers map[string]int `json:"numbers,omitempty"`
	// Meta carries the node's string facts (owner, presence, url, status,
	// the pipeline id) that don't fit the numeric map.
	Meta         map[string]string `json:"meta,omitempty"`
	List         []map[string]any  `json:"list"`
	Completeness Completeness      `json:"completeness"`
	Defects      []string          `json:"defects"`
	Source       SourceInfo        `json:"source"`
	// Sections are named row lists that must reach the agent whole, beside
	// the capped List — set by the work-task tools (a task's time entries and
	// its full status history) and by graph_direction (its section counts,
	// which are no materials), absent everywhere else.
	Sections map[string][]map[string]any `json:"sections,omitempty"`
	// Content is set only by get_document_content — the rendered page.
	Content string `json:"content,omitempty"`
	Error   string `json:"error,omitempty"`
	Hint    string `json:"hint,omitempty"`
}

// NewEnvelope starts a well-formed reply bound to the index.
func (x *Index) NewEnvelope(key, typ, name string) Envelope {
	e := Envelope{
		Key: key, Type: typ, Name: name,
		Numbers: map[string]int{},
		Meta:    map[string]string{},
		List:    []map[string]any{},
		Defects: x.defectsFor(key),
		Source:  x.source(),
	}
	if gid := x.GraphID[key]; gid != "" {
		e.Meta["graphId"] = gid
	}
	return e
}

func (x *Index) source() SourceInfo {
	built := x.BuiltAt
	s := SourceInfo{IndexVersion: x.Version, BuiltAt: &built, Checksum: x.Checksum}
	if x.Passport.Built != "" {
		p := x.Passport
		s.Passport = &p
		if !x.ImportedAt.IsZero() {
			t := x.ImportedAt
			s.ImportedAt = &t
		}
	}
	return s
}

// defectsFor returns the defect ids touching a node, capped. The true
// count goes into numbers separately where it matters.
func (x *Index) defectsFor(key string) []string {
	ids := x.DefectsBy[key]
	if len(ids) > maxDefectRefs {
		ids = ids[:maxDefectRefs]
	}
	out := make([]string, len(ids))
	copy(out, ids)
	return out
}

// SetList installs a row list with the 50-row cap and an honest
// completeness mark. total is the full derived size (pass len(rows) when
// the rows slice is already complete).
func (e *Envelope) SetList(rows []map[string]any, total int) {
	if rows == nil {
		rows = []map[string]any{}
	}
	if len(rows) > MaxListRows {
		rows = rows[:MaxListRows]
	}
	e.List = rows
	e.Completeness = Completeness{Shown: len(rows), Total: total}
}

// SetPage installs one page of a longer list: rows already sliced at
// offset, total the full size.
func (e *Envelope) SetPage(rows []map[string]any, offset, total int) {
	if rows == nil {
		rows = []map[string]any{}
	}
	if len(rows) > MaxListRows {
		rows = rows[:MaxListRows]
	}
	e.List = rows
	e.Numbers["offset"] = offset
	e.Completeness = Completeness{Shown: len(rows), Total: total}
}

// Fail marks the envelope with a contract error code.
func (e *Envelope) Fail(code, hint string) {
	e.Error = code
	e.Hint = hint
}

// page slices rows for a paged method and returns the page plus total.
func page(rows []map[string]any, offset int) ([]map[string]any, int) {
	total := len(rows)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []map[string]any{}, total
	}
	end := offset + MaxListRows
	if end > total {
		end = total
	}
	return rows[offset:end], total
}
