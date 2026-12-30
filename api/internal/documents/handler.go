package documents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// maxCommitBytes caps document create/patch JSON. Bigger than the usual
// handler caps because DOCX-embedded images travel as base64 data URIs
// (~33% inflation); individual decoded images stay under maxImageBytes.
const maxCommitBytes = 20 << 20

// Realtime event names — payload is the document Meta (sections excluded
// to keep frames small; the reader refetches the body on demand).
const (
	EventDocumentCreated = "document.created"
	EventDocumentUpdated = "document.updated"
	EventDocumentDeleted = "document.deleted"
)

// Broadcaster is the realtime hook, nil-safe like everywhere else.
type Broadcaster interface {
	Broadcast(typ string, payload any)
	// BroadcastWhere sends only to the sockets whose claims pass allow — a
	// restricted document's events reach its section only.
	BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool)
}

// MatrixSource is the narrow view of the responsibility matrix the link
// inventory needs.
type MatrixSource interface {
	List(ctx context.Context, f responsibility.MatrixFilter) ([]responsibility.Row, error)
}

type Handler struct {
	repo    *Repo
	files   *files.Repo
	matrix  MatrixSource
	fetcher *Fetcher
	bus     Broadcaster
	// projects is optional (WithProjects): who may bind documents to projects.
	projects ProjectLookup
	// sections is optional (WithSections): who reads restricted documents.
	sections SectionAccess
	// search is optional (WithSearch): the content index behind
	// GET /documents/search.
	search *SearchService
	// rubrics and users are optional (WithWiki): the wiki's section tree and
	// the editor grant behind writing it.
	rubrics *RubricRepo
	users   WikiUsers
	// rubricMu serialises rubric writes with filing documents into rubrics, so
	// a rubric found empty is not deleted while a document lands in it, and
	// two siblings never take one title.
	rubricMu sync.Mutex
	// versionMu serialises language-version writes: SetVersions, the stale
	// marks and the content writes that move them.
	versionMu sync.Mutex
	// audNames and audOrg are optional (WithAudience): names on the "who sees"
	// list.
	audNames AudienceNames
	audOrg   AudienceOrg
	// reads is optional (WithReads): the journal of closed-document reads.
	reads *ReadRepo

	// keyLocks serialises the norm-key uniqueness check → insert window
	// (same per-key mutex pattern as vacations.Handler.userLocks —
	// single-instance API, no transactions needed).
	keyLocks sync.Map // map[string]*sync.Mutex
}

func NewHandler(repo *Repo, fileRepo *files.Repo, matrix MatrixSource, fetcher *Fetcher, bus Broadcaster) *Handler {
	return &Handler{repo: repo, files: fileRepo, matrix: matrix, fetcher: fetcher, bus: bus}
}

func (h *Handler) lockKey(key string) func() {
	v, _ := h.keyLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// dupDetails names the document that already holds a source — unless it is
// closed to the caller.
func (h *Handler) dupDetails(ctx context.Context, c *httpx.Claims, d Document) map[string]string {
	if ok, err := h.readable(ctx, c, d); err != nil || !ok {
		return nil
	}
	return map[string]string{"id": d.ID, "title": d.Title}
}

// MetaOf is the document's metadata — its card without the sections.
func MetaOf(d Document) Meta {
	return Meta{
		ID: d.ID, Title: d.Title, Icon: d.Icon, Summary: d.Summary,
		Kind: d.Kind, Lang: d.Lang, Status: d.Status, Source: d.Source,
		ProjectIDs: d.ProjectIDs, Category: d.Category, Section: d.Section,
		OwnerUnitID: d.OwnerUnitID, Access: d.Access, Readers: d.Readers, RubricID: d.RubricID, Rubric: d.Rubric,
		CreatedBy: d.CreatedBy, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}

// List handles GET /documents — metadata only, the documents the caller
// reads. Optional filters: projectId, category, search (title substring).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	q := r.URL.Query()
	f, err := h.listFilter(r.Context(), claims)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
		return
	}
	f.ProjectID = strings.TrimSpace(q.Get("projectId"))
	f.Category = strings.TrimSpace(q.Get("category"))
	f.Search = q.Get("search")
	if !validCategories[f.Category] {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_category", "unknown category", nil)
		return
	}
	f.Cards = true
	metas, err := h.repo.ListFiltered(r.Context(), f)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	// The cards open to all come along; whoever does not read one gets it
	// without its content.
	for i, m := range metas {
		if m.OpenToAll() || f.All {
			continue
		}
		g := m.gate()
		v, err := h.view(r.Context(), g)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
			return
		}
		if !v.canRead(claims, g) {
			metas[i] = m.Card()
		}
	}
	fillVersions(metas)
	httpx.JSON(w, http.StatusOK, metas)
}

// Get handles GET /documents/{id} — the full document; with
// ?format=markdown, its content as Markdown (ToMarkdown) instead.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	format := r.URL.Query().Get("format")
	if format != "" && format != "json" && format != "markdown" {
		httpx.Error(w, http.StatusBadRequest, "invalid_format", "format is json or markdown", nil)
		return
	}
	d, err := h.repo.Get(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	ok, err := h.readable(r.Context(), claims, d)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
		return
	}
	if !ok {
		// A document whose card is open to all shows its card, never its
		// content; any other closed document does not exist for them.
		if !d.CardOpen() {
			httpx.Error(w, http.StatusNotFound, "not_found", "document not found", nil)
			return
		}
		if format == "markdown" {
			httpx.Error(w, http.StatusForbidden, "content_restricted", "the content of this document is restricted", map[string]string{"access": normAccess(d.Access)})
			return
		}
		httpx.JSON(w, http.StatusOK, d.Card())
		return
	}
	h.journal(r.Context(), claims, d)
	if format == "markdown" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, ToMarkdown(d.Sections))
		return
	}
	httpx.JSON(w, http.StatusOK, d)
}

// Inventory handles GET /documents/link-inventory — the wizard's list of
// unique links found across matrix rows and inside stored documents'
// link sections, with their references and registered documents.
func (h *Handler) Inventory(w http.ResponseWriter, r *http.Request) {
	rows, err := h.matrix.List(r.Context(), responsibility.MatrixFilter{})
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "matrix scan failed", nil)
		return
	}
	docs, err := h.repo.ListMeta(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "documents scan failed", nil)
		return
	}
	docLinks, err := h.repo.ListLinks(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "documents link scan failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"links": BuildInventory(rows, docs, docLinks)})
}

type upsertReq struct {
	Title     string    `json:"title"`
	Icon      string    `json:"icon"`
	Summary   string    `json:"summary"`
	Kind      string    `json:"kind"`
	Lang      string    `json:"lang"`
	Status    string    `json:"status"`
	SourceURL string    `json:"sourceUrl"`
	Sections  []Section `json:"sections"`
	// Markdown is the content as one Markdown text, parsed into sections
	// (ParseMarkdown) — instead of sections, never together with them.
	Markdown *string `json:"markdown"`
	// ProjectIDs binds the new document to projects; Category says what it is.
	ProjectIDs []string `json:"projectIds"`
	Category   string   `json:"category"`
	// Section restricts the document to a section the caller may open;
	// defaults to review for a review report.
	Section *string `json:"section"`
	// OwnerUnitID is the unit that keeps it; Access is who reads it. Access
	// defaults to the projects when bound to some, else to the owner's
	// department when owned, else the whole company.
	OwnerUnitID string  `json:"ownerUnitId"`
	Access      *string `json:"access"`
	// Readers are the people a "people" document is open to; ignored under
	// any other access.
	Readers []string `json:"readers"`
	// RubricID is the wiki section; empty files it by its register section or
	// type. An editor files only into a section of their own.
	RubricID string `json:"rubricId"`
}

// Create handles POST /documents — the wizard's commit step (fetch, paste,
// upload and link-only all land here).
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	var req upsertReq
	if !decodeBody(w, r, &req) {
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_title", "title required", nil)
		return
	}
	if req.Kind == "" {
		req.Kind = KindDocument
	}
	if req.Lang == "" {
		req.Lang = "uk"
	}
	if langError(w, req.Lang) {
		return
	}
	if req.Status == "" {
		req.Status = StatusManual
	}
	if !validKinds[req.Kind] || !validStatuses[req.Status] {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_status", "unknown kind or status", nil)
		return
	}
	if !validCategories[req.Category] {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_category", "unknown category", nil)
		return
	}
	section := defaultSection(req.Category)
	if req.Section != nil {
		section = *req.Section
	}
	if h.sectionError(w, claims, section) {
		return
	}
	// Admins create anything. A project editor writes a document of their own
	// project; a chief or team lead one their unit keeps; a wiki editor one in
	// a section of their own: pasted content.
	req.ProjectIDs = cleanIDs(req.ProjectIDs)
	req.OwnerUnitID = strings.TrimSpace(req.OwnerUnitID)
	if ownerError(w, claims, "", req.OwnerUnitID) {
		return
	}
	access := ""
	switch {
	case req.Access != nil:
		a, ok := parseAccess(w, *req.Access)
		if !ok {
			return
		}
		access = a
	case len(req.ProjectIDs) > 0:
		access = AccessProject
	case req.OwnerUnitID != "":
		access = AccessDepartment
	}
	rubricID := strings.TrimSpace(req.RubricID)
	if rubricID != "" {
		h.rubricMu.Lock()
		defer h.rubricMu.Unlock()
		rb, ok := h.fileRubric(w, r, claims, rubricID)
		if !ok {
			return
		}
		// A wiki document takes its section's access unless it says otherwise.
		if req.Access == nil && len(req.ProjectIDs) == 0 && rb.Access != "" {
			access = rb.Access
			if req.Readers == nil {
				req.Readers = rb.Readers
			}
			if access == AccessDepartment && req.OwnerUnitID == "" {
				req.OwnerUnitID = rb.OwnerUnitID
				if ownerError(w, claims, "", req.OwnerUnitID) {
					return
				}
			}
		}
	}
	var readers []string
	if access == AccessPeople {
		var ok bool
		if readers, ok = h.cleanReaders(r.Context(), w, req.Readers); !ok {
			return
		}
	}
	if !auth.IsSystemAdmin(claims) {
		if len(req.ProjectIDs) == 0 && req.OwnerUnitID == "" && rubricID == "" {
			httpx.Error(w, http.StatusForbidden, "forbidden", "a document must be bound to a project you edit, kept by a unit you manage or filed in a wiki section of yours", nil)
			return
		}
		if req.Status != StatusManual || req.Kind != KindDocument || strings.TrimSpace(req.SourceURL) != "" {
			httpx.Error(w, http.StatusForbidden, "forbidden", "only admins import or link documents, set a source or make diagrams", nil)
			return
		}
		if section != "" && len(req.ProjectIDs) == 0 {
			httpx.Error(w, http.StatusForbidden, "section_forbidden", "only admins close a wiki document to a section", map[string]string{"section": section})
			return
		}
	}
	for _, pid := range req.ProjectIDs {
		if projectError(w, h.canEditProject(r.Context(), claims, pid, true), pid) {
			return
		}
	}
	if accessError(w, Document{Access: access, OwnerUnitID: req.OwnerUnitID, ProjectIDs: req.ProjectIDs}) {
		return
	}
	var mdWarnings []string
	if req.Markdown != nil {
		if len(req.Sections) > 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "sections_and_markdown", "send sections or markdown, not both", nil)
			return
		}
		req.Sections, mdWarnings, _ = ParseMarkdown([]byte(*req.Markdown))
	}
	if err := ValidateSections(req.Sections); err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_sections", err.Error(), nil)
		return
	}

	var source *Source
	if strings.TrimSpace(req.SourceURL) != "" {
		provider, key, _ := NormalizeURL(req.SourceURL)
		if key == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_url", "sourceUrl is not a valid http(s) url", nil)
			return
		}
		source = &Source{URL: strings.TrimSpace(req.SourceURL), Provider: provider, NormKey: key}
		if req.Status == StatusImported {
			source.FetchedAt = time.Now().UTC()
		}
	} else if req.Status != StatusManual {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_status", "imported and link_only documents need a sourceUrl", nil)
		return
	}

	if source != nil {
		unlock := h.lockKey(source.NormKey)
		defer unlock()
		if existing, err := h.repo.GetByNormKey(r.Context(), source.NormKey); err == nil {
			httpx.Error(w, http.StatusConflict, "duplicate_source",
				"a document for this source already exists", h.dupDetails(r.Context(), claims, existing))
			return
		} else if !errors.Is(err, ErrNotFound) {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
			return
		}
	}

	now := time.Now().UTC()
	doc := Document{
		ID: "DC" + uuid.NewString(), Title: req.Title, Icon: req.Icon,
		Summary: strings.TrimSpace(req.Summary), Kind: req.Kind, Lang: req.Lang,
		Status: req.Status, Source: source,
		ProjectIDs: req.ProjectIDs, Category: req.Category, Section: section,
		OwnerUnitID: req.OwnerUnitID, Access: access, Readers: readers, RubricID: rubricID,
		CreatedBy: claims.Email, CreatedAt: now, UpdatedAt: now,
		History: []History{{At: now, By: claims.Email, Action: "created"}},
	}
	sections, warnings := MaterialiseMedia(r.Context(), h.files, h.fetcher.client, doc.ID, claims.Email, req.Sections)
	warnings = append(mdWarnings, warnings...)
	doc.Sections = sections
	if req.Status == StatusImported {
		doc.History = append(doc.History, History{At: now, By: claims.Email, Action: "imported"})
	}

	if err := h.repo.Insert(r.Context(), doc); err != nil {
		// Roll the just-stored images back so a failed insert doesn't
		// leak orphan blobs.
		_ = h.files.DeleteByScope(r.Context(), files.ScopeDocument, doc.ID)
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcastDoc(r.Context(), EventDocumentCreated, doc, MetaOf(doc))
	httpx.JSON(w, http.StatusCreated, map[string]any{"document": doc, "warnings": warnings})
}

// Patch handles PATCH /documents/{id} — partial metadata/content edits.
func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	doc, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	if !h.mayRead(w, r, claims, doc) {
		return
	}
	admin := auth.IsSystemAdmin(claims)
	if !h.canEdit(r.Context(), claims, doc) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot edit this document", nil)
		return
	}
	before := doc

	var req struct {
		Title     *string    `json:"title"`
		Icon      *string    `json:"icon"`
		Summary   *string    `json:"summary"`
		Kind      *string    `json:"kind"`
		Lang      *string    `json:"lang"`
		Status    *string    `json:"status"`
		SourceURL *string    `json:"sourceUrl"`
		Sections  *[]Section `json:"sections"`
		// Markdown replaces the content like sections do, parsed from one
		// Markdown text; never together with sections.
		Markdown *string `json:"markdown"`
		// ProjectIDs replaces the binding: a project editor adds and removes
		// only projects they can edit and leaves the rest as they are.
		ProjectIDs *[]string `json:"projectIds"`
		Category   *string   `json:"category"`
		// Section moves the document into a section the caller may open, or
		// out of every section with "".
		Section *string `json:"section"`
		// OwnerUnitID hands the document to another unit ("" for none);
		// Access changes who reads it.
		OwnerUnitID *string `json:"ownerUnitId"`
		Access      *string `json:"access"`
		// Readers replace the people a "people" document is open to.
		Readers *[]string `json:"readers"`
		// RubricID moves the document to another wiki section ("" for none):
		// an editor only into a section of their own.
		RubricID *string `json:"rubricId"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if !admin && (req.Status != nil || req.Kind != nil || req.SourceURL != nil) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "only admins change kind, status or source", nil)
		return
	}

	now := time.Now().UTC()
	set := bson.M{"updated_at": now, "updated_by": claims.Email}
	action := "edited"

	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			httpx.Error(w, http.StatusBadRequest, "missing_title", "title cannot be empty", nil)
			return
		}
		set["title"] = t
		doc.Title = t
	}
	if req.Icon != nil {
		set["icon"] = *req.Icon
		doc.Icon = *req.Icon
	}
	if req.Summary != nil {
		set["summary"] = strings.TrimSpace(*req.Summary)
		doc.Summary = set["summary"].(string)
	}
	if req.RubricID != nil && strings.TrimSpace(*req.RubricID) != doc.RubricID {
		to := strings.TrimSpace(*req.RubricID)
		h.rubricMu.Lock()
		defer h.rubricMu.Unlock()
		if _, ok := h.fileRubric(w, r, claims, to); !ok {
			return
		}
		set["rubric_id"] = to
		doc.RubricID = to
	}
	if req.Category != nil {
		if !validCategories[*req.Category] {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_category", "unknown category", nil)
			return
		}
		set["category"] = *req.Category
		doc.Category = *req.Category
		// Turning a document into a review report closes it to IT unless the
		// request says where it goes.
		if req.Section == nil && doc.Section == "" {
			if s := defaultSection(*req.Category); s != "" {
				req.Section = &s
			}
		}
	}
	if req.Section != nil && *req.Section != doc.Section {
		if h.sectionError(w, claims, *req.Section) {
			return
		}
		set["section"] = *req.Section
		doc.Section = *req.Section
	}
	if req.ProjectIDs != nil {
		want := cleanIDs(*req.ProjectIDs)
		if !admin {
			// A project editor cannot drop projects that are not theirs: the
			// request is read as add-and-remove among their own, the rest stay.
			for _, pid := range diffIDs(doc.ProjectIDs, want) {
				if h.canEditProject(r.Context(), claims, pid, false) != nil {
					want = append(want, pid)
				}
			}
		}
		for _, pid := range diffIDs(want, doc.ProjectIDs) {
			if projectError(w, h.canEditProject(r.Context(), claims, pid, true), pid) {
				return
			}
		}
		for _, pid := range diffIDs(doc.ProjectIDs, want) {
			if projectError(w, h.canEditProject(r.Context(), claims, pid, false), pid) {
				return
			}
		}
		set["project_ids"] = want
		doc.ProjectIDs = want
	}
	if req.OwnerUnitID != nil {
		owner := strings.TrimSpace(*req.OwnerUnitID)
		if ownerError(w, claims, doc.OwnerUnitID, owner) {
			return
		}
		set["owner_unit_id"] = owner
		doc.OwnerUnitID = owner
	}
	if req.Access != nil {
		a, ok := parseAccess(w, *req.Access)
		if !ok {
			return
		}
		set["access"] = a
		doc.Access = a
	}
	switch {
	case doc.Access == AccessPeople && req.Readers != nil:
		readers, ok := h.cleanReaders(r.Context(), w, *req.Readers)
		if !ok {
			return
		}
		set["readers"] = readers
		doc.Readers = readers
	case doc.Access != AccessPeople && len(doc.Readers) > 0:
		set["readers"] = nil
		doc.Readers = nil
	}
	if !before.gate().equal(doc.gate()) {
		if accessError(w, doc) {
			return
		}
	}
	// Judged on the document as it ends up: dropping its projects in the same
	// request does not let a section through.
	if !admin && doc.Section != "" && doc.Section != before.Section && len(doc.ProjectIDs) == 0 {
		httpx.Error(w, http.StatusForbidden, "section_forbidden", "only admins close a wiki document to a section", map[string]string{"section": doc.Section})
		return
	}
	// What a non-admin could not create, they cannot leave behind either: a
	// document of nobody's — no project, no unit, no section — is an admin's.
	if !admin && (req.RubricID != nil || req.OwnerUnitID != nil) &&
		len(doc.ProjectIDs) == 0 && doc.OwnerUnitID == "" && doc.RubricID == "" {
		httpx.Error(w, http.StatusForbidden, "forbidden", "a document stays filed in a wiki section of yours, a unit you manage or a project", nil)
		return
	}
	if req.Kind != nil {
		if !validKinds[*req.Kind] {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_status", "unknown kind", nil)
			return
		}
		set["kind"] = *req.Kind
		doc.Kind = *req.Kind
	}
	if req.Lang != nil && *req.Lang != doc.Lang {
		if langError(w, *req.Lang) || h.linkedLangError(w, r, doc, *req.Lang) {
			return
		}
		set["lang"] = *req.Lang
		doc.Lang = *req.Lang
	}
	if req.Status != nil {
		if !validStatuses[*req.Status] {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_status", "unknown status", nil)
			return
		}
		if *req.Status != doc.Status {
			action = "status_changed"
		}
		set["status"] = *req.Status
		doc.Status = *req.Status
	}
	if req.SourceURL != nil {
		u := strings.TrimSpace(*req.SourceURL)
		if u == "" {
			set["source"] = nil
			doc.Source = nil
		} else {
			provider, key, _ := NormalizeURL(u)
			if key == "" {
				httpx.Error(w, http.StatusUnprocessableEntity, "invalid_url", "sourceUrl is not a valid http(s) url", nil)
				return
			}
			if doc.Source == nil || doc.Source.NormKey != key {
				unlock := h.lockKey(key)
				defer unlock()
				if existing, err := h.repo.GetByNormKey(r.Context(), key); err == nil && existing.ID != id {
					httpx.Error(w, http.StatusConflict, "duplicate_source",
						"a document for this source already exists", h.dupDetails(r.Context(), claims, existing))
					return
				} else if err != nil && !errors.Is(err, ErrNotFound) {
					httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
					return
				}
			}
			src := &Source{URL: u, Provider: provider, NormKey: key}
			if doc.Source != nil {
				src.FetchedAt = doc.Source.FetchedAt
			}
			set["source"] = src
			doc.Source = src
		}
	}

	var warnings []string
	if req.Markdown != nil {
		if req.Sections != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "sections_and_markdown", "send sections or markdown, not both", nil)
			return
		}
		parsed, mdWarnings, _ := ParseMarkdown([]byte(*req.Markdown))
		if parsed == nil {
			parsed = []Section{}
		}
		req.Sections = &parsed
		warnings = mdWarnings
	}
	if req.Sections != nil {
		if err := ValidateSections(*req.Sections); err != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_sections", err.Error(), nil)
			return
		}
		sections, mediaWarnings := MaterialiseMedia(r.Context(), h.files, h.fetcher.client, id, claims.Email, *req.Sections)
		warnings = append(warnings, mediaWarnings...)
		set["sections"] = sections
		doc.Sections = sections
		h.sweepOrphanFiles(r.Context(), id, sections)
	}

	marked := false
	if req.Sections != nil && doc.LangGroup != "" {
		h.versionMu.Lock()
		defer h.versionMu.Unlock()
		if marked, err = h.noteTextChange(r.Context(), before, doc.Sections, set, now); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "versions update failed", nil)
			return
		}
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	_ = h.repo.AppendHistory(r.Context(), id, History{At: now, By: claims.Email, Action: action})
	doc.UpdatedAt = now
	doc.UpdatedBy = claims.Email
	// Those who could read it before but not now see it go.
	h.broadcastGone(r.Context(), before, doc)
	h.broadcastDoc(r.Context(), EventDocumentUpdated, doc, MetaOf(doc))
	if marked {
		h.versionsChanged()
	} else {
		h.versionReadersChanged(before, doc)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"document": doc, "warnings": warnings})
}

// Delete handles DELETE /documents/{id} — cascades the section images.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	doc, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	if !h.mayRead(w, r, claims, doc) {
		return
	}
	if !auth.IsSystemAdmin(claims) {
		// The author of a project's material may remove it, but only while it
		// serves projects they can edit — never one that others rely on. A
		// document outside projects, unknown to the knowledge graph, is its
		// author's to remove.
		var allowed bool
		if len(doc.ProjectIDs) > 0 {
			allowed = isAuthor(claims, doc) && h.editsAllProjects(r.Context(), claims, doc.ProjectIDs)
		} else {
			allowed = isAuthor(claims, doc) && doc.Graph == nil
		}
		if !allowed {
			httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot delete this document", nil)
			return
		}
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		if httpx.LookupError(w, err, ErrNotFound, "document") {
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	if err := h.files.DeleteByScope(r.Context(), files.ScopeDocument, id); err != nil {
		// The document itself is gone; orphan blobs are a warning, not a
		// failed delete.
		httpx.Error(w, http.StatusInternalServerError, "db_error", "image sweep failed", nil)
		return
	}
	h.broadcastDoc(r.Context(), EventDocumentDeleted, doc, map[string]string{"id": id})
	w.WriteHeader(http.StatusNoContent)
}

// sweepOrphanFiles removes stored files no section references anymore
// after a sections replace. Referenced files — including manual uploads
// like video walkthroughs — survive; a full cascade (document delete)
// uses DeleteByScope instead.
func (h *Handler) sweepOrphanFiles(ctx context.Context, docID string, sections []Section) {
	referenced := map[string]bool{}
	for _, s := range sections {
		if s.FileID != "" {
			referenced[s.FileID] = true
		}
	}
	stored, err := h.files.ListByScope(ctx, files.ScopeDocument, docID)
	if err != nil {
		return
	}
	for _, f := range stored {
		if !referenced[f.ID] {
			_ = h.files.Delete(ctx, f.ID)
		}
	}
}

// cleanReaders trims, lower-cases and de-duplicates the people a document is
// opened to, each an account that can sign in. It writes the response and
// reports false when one is refused.
func (h *Handler) cleanReaders(ctx context.Context, w http.ResponseWriter, in []string) ([]string, bool) {
	out := make([]string, 0, len(in))
	for _, e := range in {
		e = strings.ToLower(strings.TrimSpace(e))
		if e != "" && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	if len(out) > MaxReaders {
		httpx.Error(w, http.StatusUnprocessableEntity, "too_many_readers", "too many people", map[string]int{"max": MaxReaders})
		return nil, false
	}
	for _, e := range out {
		ok := h.users != nil
		if ok {
			u, err := h.users.FindByEmail(ctx, e)
			if err != nil && !errors.Is(err, auth.ErrNotFound) {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "user lookup failed", nil)
				return nil, false
			}
			ok = err == nil && (u.AccountState == "" || u.AccountState == "active")
		}
		if !ok {
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_reader", "no such person", map[string]string{"email": e})
			return nil, false
		}
	}
	return out, true
}

// decodeBody enforces the commit cap + strict field checking.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxCommitBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_body", "could not decode request body", nil)
		return false
	}
	return true
}
