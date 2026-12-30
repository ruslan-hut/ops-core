// Package documents implements the company document portal: external
// documents (Notion, Google Docs/Drive, Miro, uploads) imported into
// OpsCore as structured typed-section content so every authenticated
// user can read them in-app without external permissions.
//
// The section format is a superset of the static wiki's — the frontend
// renders both through one component. Content is always parsed into
// sections at import time; raw files are never stored (images go to the
// files collection under scope "document").
//
// Attachment to responsibility-matrix rows is derived at read time by
// matching normalized source URLs (see norm.go) against the links stored
// in responsibility_rows — nothing is persisted, same derive-don't-store
// philosophy as the org tree.
package documents

import (
	"fmt"
	"strings"
	"time"
)

// Status describes provenance, not workflow — transitions via PATCH are
// unrestricted (admin-only surface).
const (
	StatusImported = "imported"  // content fetched from Source
	StatusManual   = "manual"    // pasted/uploaded content; Source (if set) is reference-only for matrix matching
	StatusLinkOnly = "link_only" // no content; the UI opens Source.URL externally
)

// Kind separates prose documents from diagrams. A diagram document's body
// is typically a single diagram section (Miro preview now; in-portal
// Mermaid diagrams later — the schema is ready, nothing to migrate).
const (
	KindDocument = "document"
	KindDiagram  = "diagram"
)

// Category tells what a project material is for. Optional: a document with no
// category is an ordinary portal document.
const (
	CategoryBrief       = "brief"
	CategorySpec        = "spec"
	CategoryInstruction = "instruction"
	CategoryPlan        = "plan"
	CategoryNotes       = "notes"
	CategoryReview      = "review"
	CategoryOther       = "other"
)

// Access says who reads a document outside the restricted sections. Empty is
// the whole company — every document from before access existed, and every
// document the knowledge graph knows. A project binding alone never narrows
// it: a company document a project cites stays the company's.
const (
	AccessCompany = "company" // stored as "", accepted on the way in
	// AccessDepartment: the department of OwnerUnitID — everyone in it, and
	// whoever heads or leads it.
	AccessDepartment = "department"
	// AccessProject: the people of its projects. A closed project lets in its
	// circle alone, and closes the document whatever else it is bound to; an
	// open one its circle and its unit's department.
	AccessProject = "project"
	// AccessChiefs: every chief of any unit (auth.IsChief), as a task's
	// "chiefs" level — team leads are not chiefs.
	AccessChiefs = "chiefs"
	// AccessPeople: the people named in Readers.
	AccessPeople = "people"
)

var validAccess = map[string]bool{
	"": true, AccessCompany: true, AccessDepartment: true, AccessProject: true, AccessChiefs: true, AccessPeople: true,
}

// MaxReaders caps the people a document is opened to by name.
const MaxReaders = 200

// Provider codes for Source.Provider — see NormalizeURL.
const (
	ProviderNotion = "notion"
	ProviderGDoc   = "gdoc"
	ProviderGDrive = "gdrive"
	ProviderGSheet = "gsheet" // registered for matching; never fetchable
	ProviderGSlide = "gslide"
	ProviderMiro   = "miro" // fetchable: board metadata + preview picture, not content
	ProviderOther  = "other"
)

// MaxRubricLen caps a wiki section's name: it is a shelf label, not a
// description.
const MaxRubricLen = 120

// Section caps — validateSections rejects documents beyond these so a
// runaway import can't produce an unrenderable megadocument.
const (
	MaxSections     = 500
	MaxImages       = 40
	MaxVideos       = 10
	MaxTableRows    = 100
	MaxTableCols    = 20
	MaxHistoryItems = 100
)

// Document is one documents-collection record. ID is "DC" + uuid,
// matching the RR/PC id conventions.
type Document struct {
	ID      string `bson:"_id"               json:"id"`
	Title   string `bson:"title"             json:"title"`
	Icon    string `bson:"icon,omitempty"    json:"icon,omitempty"` // Material Symbols name or an emoji glyph (e.g. the Notion page icon)
	Summary string `bson:"summary,omitempty" json:"summary,omitempty"`
	Kind    string `bson:"kind"              json:"kind"` // document | diagram
	Lang    string `bson:"lang"              json:"lang"` // content language, one of docLangs
	Status  string `bson:"status"            json:"status"`

	Source   *Source   `bson:"source,omitempty"   json:"source,omitempty"`
	Sections []Section `bson:"sections,omitempty" json:"sections,omitempty"`
	History  []History `bson:"history,omitempty"  json:"history,omitempty"`

	// Graph is the knowledge-graph card of the document (Contract v1.3
	// §4.5): type, state, sensitivity, whether its structure was machine-
	// read, alias spellings, catalog position. Written by the graph.json
	// import and the graph editors; nil for a document the graph never saw.
	Graph *GraphCard `bson:"graph,omitempty" json:"graph,omitempty"`

	// ProjectIDs binds the document to projects as their material; one
	// document may serve several. Empty for an ordinary portal document.
	ProjectIDs []string `bson:"project_ids,omitempty" json:"projectIds,omitempty"`
	// Category is the material's kind (Category*), empty when not set.
	Category string `bson:"category,omitempty" json:"category,omitempty"`
	// Section closes the document to everyone outside a restricted section
	// of OpsCore (sections.Registry, e.g. "review" for IT): list, reading,
	// its images, realtime events and the knowledge-graph indexes. Empty for
	// a document every authenticated user reads. A review report lands in
	// the review section unless said otherwise.
	Section string `bson:"section,omitempty" json:"section,omitempty"`
	// OwnerUnitID is the 1C unit that keeps the document: whoever manages it
	// (auth.ManagesUnit) edits the document. On its own it closes nothing.
	OwnerUnitID string `bson:"owner_unit_id,omitempty" json:"ownerUnitId,omitempty"`
	// Access is who reads it (Access*); empty for the whole company. A section
	// overrides it.
	Access string `bson:"access,omitempty" json:"access,omitempty"`
	// Readers are the people an AccessPeople document is open to, lower-case
	// emails; empty under any other access.
	Readers []string `bson:"readers,omitempty" json:"readers,omitempty"`
	// RubricID is the wiki section (wiki_rubrics) the document is filed under.
	// Empty: the portal files it by its training-register section or its type.
	RubricID string `bson:"rubric_id,omitempty" json:"rubricId,omitempty"`
	// Rubric is the free-text shelf from before wiki sections. TRANSITIONAL:
	// read only, until MigrateRubrics turns it into RubricID and unsets it.
	Rubric string `bson:"rubric,omitempty" json:"rubric,omitempty"`
	// LangGroup is the key the language versions of one material share
	// (versions.go); empty for a document without versions. Never served: it
	// would tell a reader of versions they do not see.
	LangGroup string `bson:"lang_group,omitempty" json:"-"`
	// StaleSince marks a translation the Ukrainian text has moved on from
	// (versions_stale.go). Never served as it is, for the same reason.
	StaleSince *time.Time `bson:"stale_since,omitempty" json:"-"`

	CreatedBy string    `bson:"created_by"           json:"createdBy"`
	CreatedAt time.Time `bson:"created_at"           json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at"           json:"updatedAt"`
	UpdatedBy string    `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`

	// ContentRestricted marks a card served without its content to someone
	// who does not read the document (Card). Never stored.
	ContentRestricted bool `bson:"-" json:"contentRestricted,omitempty"`
}

// Meta is the list-endpoint projection: everything except the (potentially
// large) sections and history. NormKey rides along so the client can build
// its url → document map for the matrix link swap.
type Meta struct {
	ID      string     `bson:"_id"               json:"id"`
	Title   string     `bson:"title"             json:"title"`
	Icon    string     `bson:"icon,omitempty"    json:"icon,omitempty"`
	Summary string     `bson:"summary,omitempty" json:"summary,omitempty"`
	Kind    string     `bson:"kind"              json:"kind"`
	Lang    string     `bson:"lang"              json:"lang"`
	Status  string     `bson:"status"            json:"status"`
	Source  *Source    `bson:"source,omitempty"  json:"source,omitempty"`
	Graph   *GraphCard `bson:"graph,omitempty"   json:"graph,omitempty"`
	// ProjectIDs and Category: see Document.
	ProjectIDs []string `bson:"project_ids,omitempty" json:"projectIds,omitempty"`
	Category   string   `bson:"category,omitempty"    json:"category,omitempty"`
	Section    string   `bson:"section,omitempty"     json:"section,omitempty"`
	// OwnerUnitID and Access: see Document.
	OwnerUnitID string   `bson:"owner_unit_id,omitempty" json:"ownerUnitId,omitempty"`
	Access      string   `bson:"access,omitempty"        json:"access,omitempty"`
	Readers     []string `bson:"readers,omitempty"       json:"readers,omitempty"`
	RubricID    string   `bson:"rubric_id,omitempty"     json:"rubricId,omitempty"`
	Rubric      string   `bson:"rubric,omitempty"        json:"rubric,omitempty"`
	// LangGroup: see Document. VersionIDs are the other language versions the
	// caller reads, filled per list (fillVersions). Never stored.
	LangGroup  string   `bson:"lang_group,omitempty" json:"-"`
	VersionIDs []string `bson:"-"                    json:"versionIds,omitempty"`
	// StaleSince: see Document. TranslationStaleSince is the same day for a
	// caller who reads the Ukrainian version too, filled with VersionIDs.
	StaleSince            *time.Time `bson:"stale_since,omitempty" json:"-"`
	TranslationStaleSince *time.Time `bson:"-"                     json:"translationStaleSince,omitempty"`
	// CreatedBy is the author: outside projects, they and the admins edit it.
	CreatedBy string    `bson:"created_by"        json:"createdBy"`
	CreatedAt time.Time `bson:"created_at"        json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at"        json:"updatedAt"`
	UpdatedBy string    `bson:"updated_by,omitempty" json:"updatedBy,omitempty"`
	// ContentRestricted: see Document. Never stored.
	ContentRestricted bool `bson:"-" json:"contentRestricted,omitempty"`
}

// GraphCard holds the knowledge-graph attributes of a document. Values are
// stored verbatim from the graph build (the Contract's vocabularies are
// advisory: the data carries `report`, `checklist`, `folder` too) — the
// bot cites them, it does not validate them.
type GraphCard struct {
	// DocType: reg · instr · flow · form · tool · train · tmpl · tracker ·
	// registry · report · checklist · folder · container · other.
	DocType string `bson:"doc_type,omitempty" json:"docType,omitempty"`
	// DocStatus: free text from the source ("чинний", "active", "unknown").
	DocStatus string `bson:"doc_status,omitempty" json:"docStatus,omitempty"`
	// Sensitivity: low · med · high. Gates the live content read (М-15):
	// only "low" is ever served to the agent.
	Sensitivity string `bson:"sensitivity,omitempty" json:"sensitivity,omitempty"`
	// StructRead: read · unread · unknown — whether the step order of the
	// document was machine-read (Contract 4.13). "unknown" is what the
	// current build ships for almost every document.
	StructRead string `bson:"struct_read,omitempty" json:"structRead,omitempty"`
	// Aliases are every other spelling the sources use for this document
	// (matrix vs catalog vs Notion title). Search matches on all of them.
	Aliases []string `bson:"aliases,omitempty" json:"aliases,omitempty"`
	// Provenance: nt (Notion) · gd (Google Drive) · ex (external).
	Provenance string `bson:"provenance,omitempty" json:"provenance,omitempty"`
	// Lang of the body: uk · ru.
	Lang string `bson:"lang,omitempty" json:"lang,omitempty"`
	// Level (base · work · deep) and Audience (виконавець · керівник ·
	// обидва) of a training material, as the catalog enrichment set them.
	// Only the graph import writes them; Level is not a study order.
	Level    string `bson:"level,omitempty" json:"level,omitempty"`
	Audience string `bson:"audience,omitempty" json:"audience,omitempty"`
	// Catalog position in the training register, when the document is a
	// catalog item: the register row number, its section and the title
	// the register uses.
	Catalog *CatalogRef `bson:"catalog,omitempty" json:"catalog,omitempty"`
	// InMatrix reports that the responsibility matrix names the document.
	InMatrix bool `bson:"in_matrix,omitempty" json:"inMatrix,omitempty"`
	// SubPages lists child pages the document carries (title + address).
	SubPages []SubPage `bson:"sub_pages,omitempty" json:"subPages,omitempty"`
	// ImportedAt is the last graph import that wrote this card.
	ImportedAt *time.Time `bson:"imported_at,omitempty" json:"importedAt,omitempty"`
	// LocalEdit marks a card changed in the portal after its import — the
	// next import shows it as a conflict instead of overwriting silently.
	LocalEdit bool `bson:"local_edit,omitempty" json:"localEdit,omitempty"`
}

// CatalogRef places a document in the training-materials register.
type CatalogRef struct {
	Pos     int    `bson:"pos"               json:"pos"`
	Section string `bson:"section,omitempty" json:"section,omitempty"`
	Title   string `bson:"title,omitempty"   json:"title,omitempty"`
}

// SubPage is a child page of a document, by title and address.
type SubPage struct {
	Title string `bson:"title" json:"title"`
	URL   string `bson:"url"   json:"url"`
}

// Source records where an imported document came from. NormKey is the
// canonical match key (NormalizeURL) used for duplicate detection and the
// derived matrix-row attachment.
type Source struct {
	URL      string `bson:"url"                  json:"url"`
	Provider string `bson:"provider"             json:"provider"`
	NormKey  string `bson:"norm_key"             json:"normKey"`
	// FetchedAt is zero for manual and link_only documents — they were never
	// fetched from anywhere.
	//
	// `omitzero`, not `omitempty`: encoding/json's omitempty has no effect on a
	// struct, so a zero time was serialised as "0001-01-01T00:00:00Z" and the
	// client saw a field that was always present. Both places the portal reads
	// it treat presence as "this was imported", so a link-only document
	// rendered "Imported from … · Dec 31, 1" instead of naming its source, and
	// refreshing one always warned about overwriting edits that did not exist.
	// The Go side already had this right (inventory.go checks IsZero); only the
	// tag failed to say it.
	FetchedAt time.Time `bson:"fetched_at,omitempty" json:"fetchedAt,omitzero"`
}

// History is one audit entry on the document.
type History struct {
	At     time.Time `bson:"at"     json:"at"`
	By     string    `bson:"by"     json:"by"`
	Action string    `bson:"action" json:"action"` // created|imported|refreshed|edited|status_changed|versions_changed|translation_confirmed
}

// Section types: the static wiki union plus image, table, link and diagram.
// Field names deliberately match WikiSection (web/src/app/state/wiki.store.ts)
// so the frontend extends its existing renderer instead of forking one.
const (
	SecH1      = "h1"
	SecH2      = "h2"
	SecH3      = "h3"
	SecP       = "p"
	SecList    = "list"
	SecNote    = "note"
	SecCallout = "callout"
	SecExample = "example"
	SecQuote   = "quote"
	SecImage   = "image"
	SecVideo   = "video"
	SecTable   = "table"
	SecLink    = "link"
	SecDiagram = "diagram"
	// SecCode is a source listing in a named language (bsl, go, sql, …),
	// shown with highlighting. A fence without a language stays SecExample.
	SecCode = "code"
)

// Diagram formats. Miro diagrams carry an external board URL + a preview
// image; mermaid is schema-reserved for the future in-portal editor.
const (
	DiagramMiro    = "miro"
	DiagramMermaid = "mermaid"
)

// Section is one typed content block.
type Section struct {
	Type string `bson:"type" json:"type"`

	// Wiki-union fields (h1/h2/p/quote/example/callout text, list items,
	// note card). Checked marks a list as a checklist: parallel to Items,
	// carrying each item's checkbox state. Ordered marks a numbered list
	// (renders 1./2./3.); Checked takes precedence in the renderer. Start
	// is the first number of an ordered list when it isn't 1 — a step list
	// resuming after an interleaved screenshot keeps its numbering.
	// Strong marks a fully-bold paragraph (FAQ questions, checklist group
	// labels) so it keeps its lead-in weight after inline flattening.
	Text    string   `bson:"text,omitempty"    json:"text,omitempty"`
	Items   []string `bson:"items,omitempty"   json:"items,omitempty"`
	Checked []bool   `bson:"checked,omitempty" json:"checked,omitempty"`
	Ordered bool     `bson:"ordered,omitempty" json:"ordered,omitempty"`
	Start   int      `bson:"start,omitempty"   json:"start,omitempty"`
	Strong  bool     `bson:"strong,omitempty"  json:"strong,omitempty"`
	Icon    string   `bson:"icon,omitempty"  json:"icon,omitempty"`
	Title   string   `bson:"title,omitempty" json:"title,omitempty"`
	Body    string   `bson:"body,omitempty"  json:"body,omitempty"`
	Tone    string   `bson:"tone,omitempty"  json:"tone,omitempty"`

	// image / video + diagram preview. FileID references the files
	// collection (scope "document"). Src is transient: preview/commit
	// payloads carry the remote image URL, a data: URI, or a reference to
	// our own /api/v1/files/{id} endpoint (manual uploads — the video
	// path) there; the commit handler materialises Src into FileID and
	// never persists it.
	FileID string `bson:"file_id,omitempty" json:"fileId,omitempty"`
	Alt    string `bson:"alt,omitempty"     json:"alt,omitempty"`
	Src    string `bson:"-"                 json:"src,omitempty"`

	// table
	Rows   [][]string `bson:"rows,omitempty"   json:"rows,omitempty"`
	Header bool       `bson:"header,omitempty" json:"header,omitempty"` // first row is a header row

	// link (external-link row in the body) + diagram board URL.
	URL   string `bson:"url,omitempty"   json:"url,omitempty"`
	Label string `bson:"label,omitempty" json:"label,omitempty"`

	// diagram
	Format string `bson:"format,omitempty" json:"format,omitempty"` // miro | mermaid
	// Source is the diagram source text — empty for miro, Mermaid source
	// for the in-portal editor to come.
	Source string `bson:"source,omitempty" json:"source,omitempty"`

	// code: the listing's language, lower case (bsl, go, sql, …); the
	// listing itself is in Text.
	Lang string `bson:"lang,omitempty" json:"lang,omitempty"`
}

var validSectionTypes = map[string]bool{
	SecH1: true, SecH2: true, SecH3: true, SecP: true, SecList: true,
	SecNote: true, SecCallout: true, SecExample: true, SecQuote: true,
	SecImage: true, SecVideo: true, SecTable: true, SecLink: true,
	SecDiagram: true, SecCode: true,
}

var validStatuses = map[string]bool{
	StatusImported: true, StatusManual: true, StatusLinkOnly: true,
}

var validKinds = map[string]bool{KindDocument: true, KindDiagram: true}

var validCategories = map[string]bool{
	"": true, CategoryBrief: true, CategorySpec: true, CategoryInstruction: true,
	CategoryPlan: true, CategoryNotes: true, CategoryReview: true, CategoryOther: true,
}

// ValidateSections checks structural sanity of a section list on the way
// in. Returns a human-readable reason; callers map it to invalid_sections.
func ValidateSections(sections []Section) error {
	if len(sections) > MaxSections {
		return fmt.Errorf("too many sections: %d > %d", len(sections), MaxSections)
	}
	images, videos := 0, 0
	for i, s := range sections {
		if !validSectionTypes[s.Type] {
			return fmt.Errorf("section %d: unknown type %q", i, s.Type)
		}
		switch s.Type {
		case SecList:
			if len(s.Checked) > 0 && len(s.Checked) != len(s.Items) {
				return fmt.Errorf("section %d: checked length %d does not match %d items", i, len(s.Checked), len(s.Items))
			}
			if s.Start < 0 {
				return fmt.Errorf("section %d: negative list start %d", i, s.Start)
			}
		case SecImage:
			images++
			if s.FileID == "" && s.Src == "" {
				return fmt.Errorf("section %d: image needs fileId or src", i)
			}
		case SecVideo:
			videos++
			if s.FileID == "" && s.Src == "" {
				return fmt.Errorf("section %d: video needs fileId or src", i)
			}
		case SecTable:
			if len(s.Rows) == 0 {
				return fmt.Errorf("section %d: table needs rows", i)
			}
			if len(s.Rows) > MaxTableRows {
				return fmt.Errorf("section %d: table too tall: %d > %d", i, len(s.Rows), MaxTableRows)
			}
			w := len(s.Rows[0])
			if w == 0 || w > MaxTableCols {
				return fmt.Errorf("section %d: table width %d out of range", i, w)
			}
			for _, row := range s.Rows {
				if len(row) != w {
					return fmt.Errorf("section %d: table rows not rectangular", i)
				}
			}
		case SecLink:
			if s.URL == "" {
				return fmt.Errorf("section %d: link needs url", i)
			}
		case SecCode:
			if !validCodeLang(s.Lang) {
				return fmt.Errorf("section %d: code needs a language, got %q", i, s.Lang)
			}
		case SecDiagram:
			if s.Format != DiagramMiro && s.Format != DiagramMermaid {
				return fmt.Errorf("section %d: unknown diagram format %q", i, s.Format)
			}
			if s.FileID != "" || s.Src != "" {
				images++
			}
		}
	}
	if images > MaxImages {
		return fmt.Errorf("too many images: %d > %d", images, MaxImages)
	}
	if videos > MaxVideos {
		return fmt.Errorf("too many videos: %d > %d", videos, MaxVideos)
	}
	return nil
}

// validCodeLang accepts a fence info word: 1–32 characters, no spaces or
// backticks, so it survives a round trip through a ``` line.
func validCodeLang(lang string) bool {
	if lang == "" || len(lang) > 32 {
		return false
	}
	return !strings.ContainsAny(lang, " \t\r\n`")
}
