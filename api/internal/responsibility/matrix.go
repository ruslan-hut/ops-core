package responsibility

import "time"

// Row is one responsibility_rows document — one task line of the
// responsibility-matrix sheet, carrying exactly one process/subprocess pair.
// A task performed in several processes is stored as several rows sharing the
// subprocess and task. ProcessName / SubprocessName are denormalized display
// names that survive unlinking: when the referenced catalog node is deleted
// (or was never matched during import) the IDs are cleared but the names
// stay, so the row keeps rendering and can be re-linked later — the same
// never-block philosophy as the 1C ingest path.
type Row struct {
	ID             string `bson:"_id"                       json:"id"`                  // "RR" + uuid
	ProcessID      string `bson:"process_id,omitempty"      json:"processId,omitempty"` // "" = unlinked
	ProcessName    string `bson:"process_name"              json:"processName"`
	SubprocessID   string `bson:"subprocess_id,omitempty"   json:"subprocessId,omitempty"`
	SubprocessName string `bson:"subprocess_name,omitempty" json:"subprocessName,omitempty"`

	Task     string      `bson:"task"     json:"task"`     // free text — the one non-dropdown field
	Position PositionRef `bson:"position" json:"position"` // Відп. за задачу / Посада — the main role
	// ExtraPositions are the task's other roles (G101): one task done by
	// several positions is one row, never a duplicate per role.
	ExtraPositions []PositionRef `bson:"extra_positions,omitempty" json:"extraPositions,omitempty"`

	// Employee and ExtraEmployees are the named workers of the sheet from
	// before the matrix held roles only (G101). TRANSITIONAL: nothing writes
	// them any more and nothing reads them as responsibility — who does a
	// task is the live holders of its positions (AutoEmployees);
	// cmd/migrate -migrate-matrix-roles unsets the stored values. The first
	// MCP schema (legacygraph) still reads the fields, frozen as it is.
	Employee       EmployeeRef   `bson:"employee,omitempty"        json:"employee,omitempty"`
	ExtraEmployees []EmployeeRef `bson:"extra_employees,omitempty" json:"extraEmployees,omitempty"`

	Tools        []string `bson:"tools,omitempty"         json:"tools,omitempty"`       // Інструменти для роботи
	Regulations  []string `bson:"regulations,omitempty"   json:"regulations,omitempty"` // 3 sheet columns merged
	FlowchartURL string   `bson:"flowchart_url,omitempty" json:"flowchartUrl,omitempty"`

	// AutoEmployees is filled at read time with the current holders of the
	// row's linked positions (main and extra, Совместитель included) — the
	// people responsible for the task. Empty with a linked position is a
	// vacancy. bson:"-": derived from the live org tree, never persisted
	// (see the org-structure rules in CLAUDE.md).
	AutoEmployees []Holder `bson:"-" json:"autoEmployees,omitempty"`

	// Knowledge-graph fields, written by the graph.json import and never by
	// the sheet import (which must carry them over on re-import — see
	// preserveGraphFields). GraphTaskID is the pipeline's task id (T0016):
	// the rows of one sheet task fanned out over several processes share
	// it, and it is the key graph edges address the task by. SourceRow is
	// the sheet row the pipeline read, the number people quote in the test
	// suite and in defect objects ("рядок 183").
	GraphTaskID     string     `bson:"graph_task_id,omitempty"     json:"graphTaskId,omitempty"`
	SourceRow       int        `bson:"source_row,omitempty"        json:"sourceRow,omitempty"`
	GraphImportedAt *time.Time `bson:"graph_imported_at,omitempty" json:"graphImportedAt,omitempty"`

	Order     int       `bson:"order"                json:"order"`
	Source    string    `bson:"source"               json:"source"` // "import" | "manual"
	CreatedAt time.Time `bson:"created_at"           json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at"           json:"updatedAt"`
	UpdatedBy string    `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
}

// GraphBacked reports whether the knowledge graph addresses this row — it
// carries a task key edges may point at. The sheet import must never drop
// such a row behind the graph's back: replace keeps it, wipe refuses.
func (r Row) GraphBacked() bool {
	return r.GraphTaskID != "" || r.GraphImportedAt != nil
}

// Positions are the row's roles, the main one first; empty references are
// skipped. A row without any is a plain-text task (G106).
func (r Row) Positions() []PositionRef {
	out := make([]PositionRef, 0, 1+len(r.ExtraPositions))
	for _, p := range append([]PositionRef{r.Position}, r.ExtraPositions...) {
		if p.Raw != "" || p.UnitID != "" {
			out = append(out, p)
		}
	}
	return out
}

// PositionUnitIDs are the 1C ids of the row's linked positions, deduplicated,
// the main one first.
func (r Row) PositionUnitIDs() []string {
	var out []string
	for _, p := range r.Positions() {
		if p.UnitID != "" && !containsStr(out, p.UnitID) {
			out = append(out, p.UnitID)
		}
	}
	return out
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Unlinked reports whether any reference on the row failed to resolve — the
// red-flag predicate shared by the editor's "unlinked only" filter and the
// import preview stats. A row without a position is not unlinked: it is a
// plain-text task (G106). Named workers are no longer references.
func (r Row) Unlinked() bool {
	if r.ProcessName != "" && r.ProcessID == "" {
		return true
	}
	if r.SubprocessName != "" && r.SubprocessID == "" {
		return true
	}
	for _, p := range r.Positions() {
		if p.Raw != "" && p.UnitID == "" {
			return true
		}
	}
	return false
}

// Vacant reports whether the row has a linked position and nobody holds any
// of its positions — the «Без власника» filter. Valid once AutoEmployees
// was filled (MatrixHandler.enrichAuto).
func (r Row) Vacant() bool {
	return len(r.PositionUnitIDs()) > 0 && len(r.AutoEmployees) == 0
}
