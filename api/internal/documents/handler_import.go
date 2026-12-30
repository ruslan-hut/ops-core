package documents

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// importReq is the agent push payload: raw content plus the source URL it
// was fetched from. No status field — pushed documents are always imported.
type importReq struct {
	SourceURL string `json:"sourceUrl"`
	Format    string `json:"format"` // markdown (default) | html
	Content   string `json:"content"`
	Title     string `json:"title"`
	Icon      string `json:"icon"`
	Summary   string `json:"summary"`
	Kind      string `json:"kind"`
	Lang      string `json:"lang"`
	DryRun    bool   `json:"dryRun"`
}

// parseRaw dispatches pushed content to the format parsers. Deliberately
// not ParseUpload — that routes by filename and accepts DOCX/PDF, which
// the push path doesn't take.
func parseRaw(format string, content []byte, baseURL string) ([]Section, []string, error) {
	switch format {
	case "", "markdown":
		return ParseMarkdown(content)
	case "html":
		return ParseHTML(content, baseURL)
	}
	return nil, nil, ErrUnsupportedFormat
}

// Import handles POST /documents/import — the agent push path. An external
// agent with its own source access (e.g. Claude with a Notion connector)
// fetches page content and pushes it here as raw markdown/HTML; the server
// parses it with the same pipeline as the wizard so pushed documents are
// indistinguishable from fetched ones. Unlike Create, a duplicate norm_key
// updates the existing document in place (keeping its id, matrix
// attachment and history) instead of returning 409.
func (h *Handler) Import(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	var req importReq
	if !decodeBody(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_content", "content required", nil)
		return
	}
	provider, key, _ := NormalizeURL(req.SourceURL)
	if key == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_url", "sourceUrl is not a valid http(s) url", nil)
		return
	}
	if req.Kind != "" && !validKinds[req.Kind] {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_status", "unknown kind", nil)
		return
	}

	if req.Lang != "" && langError(w, req.Lang) {
		return
	}

	sections, warnings, err := parseRaw(req.Format, []byte(req.Content), req.SourceURL)
	if err != nil {
		if errors.Is(err, ErrUnsupportedFormat) {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_format", "format must be markdown or html", nil)
			return
		}
		httpx.Error(w, http.StatusUnprocessableEntity, "parse_failed", "could not parse the content", nil)
		return
	}
	if err := ValidateSections(sections); err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_sections", err.Error(), nil)
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" && len(sections) > 0 && sections[0].Type == SecH1 {
		title = sections[0].Text
	}
	kind := req.Kind
	if kind == "" {
		kind = KindDocument
	}

	if req.DryRun {
		resp := map[string]any{
			"dryRun": true, "provider": provider, "normKey": key,
			"action": "create", "title": title, "kind": kind,
			"sections": sections, "warnings": emptyNotNil(warnings),
		}
		// Advisory peek — no lock needed, the answer is informational.
		if existing, err := h.repo.GetByNormKey(r.Context(), key); err == nil {
			// A restricted document stays unnamed outside its section; the
			// real import refuses it with 409.
			if ok, err := h.readable(r.Context(), claims, existing); err != nil || !ok {
				httpx.Error(w, http.StatusConflict, "duplicate_source", "a document for this source already exists", nil)
				return
			}
			resp["action"] = "update"
			resp["existingId"] = existing.ID
		} else if !errors.Is(err, ErrNotFound) {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
			return
		}
		httpx.JSON(w, http.StatusOK, resp)
		return
	}

	if title == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_title", "title required — supply title or start the content with a heading", nil)
		return
	}

	unlock := h.lockKey(key)
	defer unlock()
	existing, err := h.repo.GetByNormKey(r.Context(), key)
	if err != nil && !errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
		return
	}
	// A closed document is not overwritten by someone it is closed to.
	if ok, rerr := h.readable(r.Context(), claims, existing); err == nil && (rerr != nil || !ok) {
		httpx.Error(w, http.StatusConflict, "duplicate_source", "a document for this source already exists", nil)
		return
	}
	now := time.Now().UTC()
	source := &Source{URL: strings.TrimSpace(req.SourceURL), Provider: provider, NormKey: key, FetchedAt: now}

	if errors.Is(err, ErrNotFound) {
		lang := req.Lang
		if lang == "" {
			lang = "uk"
		}
		doc := Document{
			ID: "DC" + uuid.NewString(), Title: title, Icon: req.Icon,
			Summary: strings.TrimSpace(req.Summary), Kind: kind, Lang: lang,
			Status: StatusImported, Source: source,
			CreatedBy: claims.Email, CreatedAt: now, UpdatedAt: now,
			History: []History{
				{At: now, By: claims.Email, Action: "created"},
				{At: now, By: claims.Email, Action: "imported"},
			},
		}
		var imgWarnings []string
		doc.Sections, imgWarnings = MaterialiseMedia(r.Context(), h.files, h.fetcher.client, doc.ID, claims.Email, sections)
		warnings = append(warnings, imgWarnings...)
		if err := h.repo.Insert(r.Context(), doc); err != nil {
			// Roll the just-stored images back so a failed insert doesn't
			// leak orphan blobs.
			_ = h.files.DeleteByScope(r.Context(), files.ScopeDocument, doc.ID)
			httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
			return
		}
		h.broadcastDoc(r.Context(), EventDocumentCreated, doc, MetaOf(doc))
		httpx.JSON(w, http.StatusCreated, map[string]any{"created": true, "document": doc, "warnings": emptyNotNil(warnings)})
		return
	}

	if req.Lang != "" && h.linkedLangError(w, r, existing, req.Lang) {
		return
	}

	// Update in place — content is fully replaced. Materialise the fresh
	// set first, then sweep files no section references anymore (after the
	// update lands): a referenced manual upload — the video walkthrough
	// case — survives the re-push, replaced images get cleaned up.
	doc := existing
	matSections, imgWarnings := MaterialiseMedia(r.Context(), h.files, h.fetcher.client, doc.ID, claims.Email, sections)
	warnings = append(warnings, imgWarnings...)
	set := bson.M{
		"sections": matSections, "title": title, "status": StatusImported,
		"source": source, "updated_at": now, "updated_by": claims.Email,
	}
	doc.Sections = matSections
	doc.Title = title
	doc.Status = StatusImported
	doc.Source = source
	doc.UpdatedAt = now
	doc.UpdatedBy = claims.Email
	// Metadata is overwritten only when supplied, so hand-curated icon,
	// summary, lang and kind survive a re-push.
	if req.Icon != "" {
		set["icon"] = req.Icon
		doc.Icon = req.Icon
	}
	if s := strings.TrimSpace(req.Summary); s != "" {
		set["summary"] = s
		doc.Summary = s
	}
	if req.Lang != "" {
		set["lang"] = req.Lang
		doc.Lang = req.Lang
	}
	if req.Kind != "" {
		set["kind"] = req.Kind
		doc.Kind = req.Kind
	}
	marked := false
	if doc.LangGroup != "" {
		h.versionMu.Lock()
		defer h.versionMu.Unlock()
		if marked, err = h.noteTextChange(r.Context(), existing, matSections, set, now); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "versions update failed", nil)
			return
		}
	}
	if err := h.repo.Update(r.Context(), doc.ID, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	h.sweepOrphanFiles(r.Context(), doc.ID, matSections)
	_ = h.repo.AppendHistory(r.Context(), doc.ID, History{At: now, By: claims.Email, Action: "imported"})
	h.broadcastDoc(r.Context(), EventDocumentUpdated, doc, MetaOf(doc))
	if marked {
		h.versionsChanged()
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"created": false, "document": doc, "warnings": emptyNotNil(warnings)})
}
