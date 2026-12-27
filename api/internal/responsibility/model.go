package responsibility

// Map mirrors the seeded `process_map` document. Field names match the JSON
// blob produced by the importer; the struct exists so callers see a stable
// contract instead of a free-form bson.M.
type Map struct {
	Macros map[string]Macro `bson:"macros"        json:"macros"`
	Roles  []string         `bson:"roles"         json:"roles"`
	// Glossary in the seed is keyed by role code → person record
	// ({name, title, email}); kept as map[string]any so the shape passes
	// straight through to JSON without a typed schema.
	Glossary    map[string]any `bson:"glossary"      json:"glossary,omitempty"`
	Situations  []Situation    `bson:"situations"    json:"situations,omitempty"`
	GreyZones   []GreyZone     `bson:"grey_zones"    json:"greyZones,omitempty"`
	Stats       any            `bson:"stats"         json:"stats,omitempty"`
	Gaps        any            `bson:"gaps"          json:"gaps,omitempty"`
	Duplicates  any            `bson:"duplicates"    json:"duplicates,omitempty"`
	NotionRoot  string         `bson:"notion_root"   json:"notionRoot,omitempty"`
	DriveRoot   string         `bson:"drive_root"    json:"driveRoot,omitempty"`
	NotionLinks any            `bson:"notion_links"  json:"notionLinks,omitempty"`
}

type Macro struct {
	Owner     string    `bson:"owner"     json:"owner"`
	Processes []Process `bson:"processes" json:"processes"`
}

type Process struct {
	Name      string   `bson:"name"      json:"name"`
	Owner     string   `bson:"owner"     json:"owner"`
	OwnerRaw  string   `bson:"owner_raw" json:"ownerRaw,omitempty"`
	Secondary string   `bson:"secondary" json:"secondary,omitempty"`
	Flags     []string `bson:"flags"     json:"flags,omitempty"`
	// Subprocesses — third tier of the cascade Macro → Process →
	// Subprocess. Populated either from the seeded process_map.json
	// or via the future Sheets sync. Empty / missing means "this
	// process has no defined subprocesses yet" — the third-level
	// dropdown stays empty in the form for that branch.
	Subprocesses []string `bson:"subprocesses" json:"subprocesses,omitempty"`
}

// Situation is the "if X happens, owner is O on process P" lookup row.
// Source data uses tight one-letter keys ("s" / "o" / "p"); we expose the
// full names through JSON tags.
type Situation struct {
	Scenario string `bson:"s" json:"scenario"`
	Owner    string `bson:"o" json:"owner"`
	Process  string `bson:"p" json:"process"`
}

type GreyZone struct {
	Title       string `bson:"t" json:"title"`
	Description string `bson:"d" json:"description"`
}

// MacroDetail is what /responsibility-map/macros/{macro} returns: the macro
// itself plus the situations and grey-zones that reference one of its
// processes, so the consumer doesn't have to filter the full map client-side.
type MacroDetail struct {
	Name       string      `json:"name"`
	Owner      string      `json:"owner"`
	Processes  []Process   `json:"processes"`
	Situations []Situation `json:"situations,omitempty"`
	GreyZones  []GreyZone  `json:"greyZones,omitempty"`
}
