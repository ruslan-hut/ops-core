package responsibility

import "time"

// The process catalog replaces the seeded process_map blob as the live
// hierarchy: macro → process → subprocess, one document per node, flat
// parent-pointer list (same philosophy as org_units — the tree is assembled
// on read, nothing derived is persisted). Names are display data; every
// reference between collections goes through the stable node ID.
const (
	KindMacro      = "macro"
	KindProcess    = "process"
	KindSubprocess = "subprocess"
)

// ChildKind maps a parent node kind to the only kind its children may have.
// A macro contains processes, a process contains subprocesses; subprocesses
// are leaves.
func ChildKind(parent string) string {
	switch parent {
	case KindMacro:
		return KindProcess
	case KindProcess:
		return KindSubprocess
	default:
		return ""
	}
}

// PositionRef ties a raw spreadsheet cell ("CMO", "Маркетолог") to a real 1C
// position (org_units row with kind=position). Raw is always kept so the UI
// can show what the file said next to what it was matched to; UnitID == ""
// means unlinked — imported as plain text, fixable later from the editor.
type PositionRef struct {
	Raw    string `bson:"raw,omitempty"     json:"raw,omitempty"`
	UnitID string `bson:"unit_id,omitempty" json:"unitId,omitempty"`
}

// EmployeeRef ties a raw cell ("Артеменко Ксенія Андріївна") to an OpsCore user.
// Email is the join key — tasks.responsible, notification fan-out and the
// users screen are all email-keyed; the 1C ref is derivable from the user row.
type EmployeeRef struct {
	Raw   string `bson:"raw,omitempty"   json:"raw,omitempty"`
	Email string `bson:"email,omitempty" json:"email,omitempty"`
}

// Node is one process_catalog document.
type Node struct {
	ID       string `bson:"_id"                 json:"id"` // "PC" + uuid
	Kind     string `bson:"kind"                json:"kind"`
	ParentID string `bson:"parent_id,omitempty" json:"parentId,omitempty"` // "" for a macro
	// ExtraParentIDs lists additional parents of a shared node: a process
	// may sit in several macros, a subprocess in several processes —
	// identity for both is the normalized name alone, not parent+name.
	// Always empty for macros.
	ExtraParentIDs []string    `bson:"extra_parent_ids,omitempty" json:"extraParentIds,omitempty"`
	Name           string      `bson:"name"                json:"name"`
	Owner          PositionRef `bson:"owner"               json:"owner"`
	// Order preserves the sheet's row order so the editor and the computed
	// map render in the sequence the company actually reads them in.
	Order  int    `bson:"order"                json:"order"`
	Source string `bson:"source"               json:"source"` // "import" | "manual"
	// GraphImportedAt marks a node the graph.json import wrote or matched;
	// the sheet import carries it over and never clears it.
	GraphImportedAt *time.Time `bson:"graph_imported_at,omitempty" json:"graphImportedAt,omitempty"`
	CreatedAt       time.Time  `bson:"created_at"                  json:"createdAt"`
	UpdatedAt       time.Time  `bson:"updated_at"                  json:"updatedAt"`
	UpdatedBy       string     `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

const (
	SourceImport = "import"
	SourceManual = "manual"
)

// GraphBacked reports whether the knowledge graph wrote or matched this
// node — the sheet import keeps such nodes on replace and refuses wipe.
func (n Node) GraphBacked() bool { return n.GraphImportedAt != nil }

// ParentIDs returns every parent of the node — the primary plus extras.
func (n Node) ParentIDs() []string {
	if n.ParentID == "" {
		return nil
	}
	return append([]string{n.ParentID}, n.ExtraParentIDs...)
}

// HasParent reports whether id is among the node's parents.
func (n Node) HasParent(id string) bool {
	if n.ParentID == id {
		return true
	}
	for _, p := range n.ExtraParentIDs {
		if p == id {
			return true
		}
	}
	return false
}

// AddParent attaches an additional parent to the node; no-op when the id is
// empty or already present. The first parent becomes the primary.
func (n *Node) AddParent(id string) {
	if id == "" || n.HasParent(id) {
		return
	}
	if n.ParentID == "" {
		n.ParentID = id
		return
	}
	n.ExtraParentIDs = append(n.ExtraParentIDs, id)
}

// SetParents replaces the node's parent set: the first id becomes the
// primary, the rest (deduped) go to ExtraParentIDs.
func (n *Node) SetParents(ids []string) {
	n.ParentID, n.ExtraParentIDs = "", nil
	for _, id := range ids {
		n.AddParent(id)
	}
}
