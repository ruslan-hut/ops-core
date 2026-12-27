package legacygraph

import "time"

// Error codes of the MCP contract (spec 5.4). An empty list is NOT an
// error — "no gaps" must read as the fact it is, never as missing data.
const (
	ErrNotFound        = "E-NOT-FOUND"       // the key does not exist in the graph
	ErrAmbiguous       = "E-AMBIGUOUS"       // find: more than 5 candidates
	ErrSourceNotFilled = "source_not_filled" // the slice exists, its data is not curated yet
	ErrIndexStale      = "E-INDEX-STALE"     // index rebuilds are failing; data may be old
	ErrUnavailable     = "E-UNAVAILABLE"     // no index has ever been built
	ErrClosed          = "E-CLOSED"          // get_document_content: closed by the document's sensitivity
	ErrBadInput        = "E-BAD-INPUT"       // an argument outside the documented values
	ErrForbidden       = "E-FORBIDDEN"       // write: the caller may not do this to the task
	ErrRejected        = "E-REJECTED"        // write: the task rules refused it; hint = "<api code>: <message>"
)

// MaxListRows caps every envelope list (spec 5.1: a method returns one
// number and one list of at most 50 rows).
const MaxListRows = 50

// maxDefectRefs caps the per-envelope defects array. The full registry
// stays reachable through get_defects; numbers carry the true count.
const maxDefectRefs = 50

// Completeness is the "shown of total" mark. Total comes from build-time
// aggregates — computing it on the fly is exactly what the contract bans.
type Completeness struct {
	Shown int `json:"shown"`
	Total int `json:"total"`
}

// SourceInfo stamps every answer with the index it came from.
type SourceInfo struct {
	IndexVersion string    `json:"indexVersion"`
	BuildDate    time.Time `json:"buildDate"`
	Checksum     string    `json:"checksum"`
}

// Envelope is the uniform response shape of every tool (spec 5.2): same
// form, different content — so the agent learns one format, not fourteen.
type Envelope struct {
	Key     string         `json:"key"`
	Type    string         `json:"type"`
	Name    string         `json:"name,omitempty"`
	Numbers map[string]int `json:"numbers,omitempty"`
	// Meta carries the node's string facts (owner, presence, url, status)
	// that don't fit the numeric map.
	Meta         map[string]string `json:"meta,omitempty"`
	List         []map[string]any  `json:"list"`
	Completeness Completeness      `json:"completeness"`
	Defects      []string          `json:"defects"`
	Source       SourceInfo        `json:"source"`
	// Content is set only by get_document_content — the rendered page of
	// the requested document.
	Content string `json:"content,omitempty"`
	Error   string `json:"error,omitempty"`
	Hint    string `json:"hint,omitempty"`
}

// envelope starts a well-formed reply bound to the given index.
func (x *Index) envelope(key, typ, name string) Envelope {
	return Envelope{
		Key: key, Type: typ, Name: name,
		Numbers: map[string]int{},
		List:    []map[string]any{},
		Defects: x.defectsFor(key),
		Source: SourceInfo{
			IndexVersion: x.Version,
			BuildDate:    x.BuiltAt,
			Checksum:     x.Checksum,
		},
	}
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

// setList installs a row list with the 50-row cap and an honest
// completeness mark. total is the full build-time size (pass len(rows)
// when the rows slice is already complete).
func (e *Envelope) setList(rows []map[string]any, total int) {
	if rows == nil {
		rows = []map[string]any{}
	}
	if len(rows) > MaxListRows {
		rows = rows[:MaxListRows]
	}
	e.List = rows
	e.Completeness = Completeness{Shown: len(rows), Total: total}
}

// fail marks the envelope with a contract error code.
func (e *Envelope) fail(code, hint string) {
	e.Error = code
	e.Hint = hint
}

// refRows converts counted refs to list rows.
func refRows(refs []CountedRef) []map[string]any {
	rows := make([]map[string]any, 0, len(refs))
	for _, r := range refs {
		row := map[string]any{"key": r.Key, "name": r.Name, "count": r.Count}
		if r.NoDoc > 0 {
			row["noDoc"] = r.NoDoc
		}
		rows = append(rows, row)
	}
	return rows
}

// candidateRows converts resolver candidates to list rows.
func candidateRows(cands []Candidate) []map[string]any {
	rows := make([]map[string]any, 0, len(cands))
	for _, c := range cands {
		rows = append(rows, map[string]any{"key": c.Key, "type": c.Type, "name": c.Name, "info": c.Info})
	}
	return rows
}

// taskRow renders one matrix task for a list.
func taskRow(t *TaskEntry) map[string]any {
	row := map[string]any{
		"key":       t.ID,
		"sourceRow": t.Order,
		"task":      t.Name,
		"process":   t.ProcessName,
	}
	if t.ProcessID != "" {
		row["processKey"] = t.ProcessID
	}
	if t.SubprocessName != "" {
		row["subprocess"] = t.SubprocessName
	}
	if t.SubprocessID != "" {
		row["subprocessKey"] = t.SubprocessID
	}
	if t.PositionName != "" {
		row["position"] = t.PositionName
		row["positionKey"] = t.PositionKey
	}
	if t.WorkerName != "" {
		row["worker"] = t.WorkerName
	}
	if t.ProcessOwner != "" {
		row["processOwner"] = t.ProcessOwner
	}
	if len(t.Docs) > 0 {
		docs := make([]map[string]any, 0, len(t.Docs))
		for _, d := range t.Docs {
			// url is the recommended link — the OpsCore viewer for an
			// imported page, the external source otherwise.
			url := d.Link
			if url == "" {
				url = d.URL
			}
			docs = append(docs, map[string]any{
				"key": d.Key, "title": d.Title, "field": d.Field,
				"url": url, "inOpsCore": d.InOpsCore,
			})
		}
		row["documents"] = docs
	} else {
		row["documents"] = []map[string]any{}
	}
	return row
}

// edgeRows renders document dependency edges.
func edgeRows(edges []DocEdge, direction string) []map[string]any {
	rows := make([]map[string]any, 0, len(edges))
	for _, e := range edges {
		row := map[string]any{"title": e.Title, "origin": e.Origin, "direction": direction}
		if e.Key != "" {
			row["key"] = e.Key
		}
		if e.URL != "" {
			row["url"] = e.URL
		}
		rows = append(rows, row)
	}
	return rows
}
