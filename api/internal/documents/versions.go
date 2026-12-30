package documents

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Language versions (T9542ff0d). One material in several languages is several
// documents, each with its own text, address, access and history; what makes
// them one material is Document.LangGroup, the key they share. A group holds
// one document per language.
//
// The key never leaves the server: a reader is told only which other versions
// they read themselves (Meta.VersionIDs), so a version closed to them stays
// unmentioned. Events carry neither — EventVersionsChanged is a bare hint to
// load the list again.

// docLangs are the languages a document may be in, in the order a material's
// main version is chosen by: Ukrainian, else the next one that is there.
var docLangs = []string{"uk", "en", "pl", "cs", "de", "ru"}

// EventVersionsChanged tells every client that some documents' language
// versions changed. It carries no payload: which ones, each reader learns from
// their own list.
const EventVersionsChanged = "document.versions"

// Version is one language version of a material.
type Version struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Lang  string `json:"lang"`
}

// langError refuses a language outside docLangs. It writes the response and
// reports whether it did.
func langError(w http.ResponseWriter, lang string) bool {
	if slices.Contains(docLangs, lang) {
		return false
	}
	httpx.Error(w, http.StatusUnprocessableEntity, "invalid_lang", "unknown document language", map[string]string{"lang": lang})
	return true
}

// linkedLangError refuses changing the language of one version on its own: the
// group holds one document per language, so it changes with the group
// (SetVersions). It writes the response and reports whether it did.
func (h *Handler) linkedLangError(w http.ResponseWriter, r *http.Request, d Document, lang string) bool {
	if d.LangGroup == "" || lang == d.Lang {
		return false
	}
	members, err := h.repo.ListVersions(r.Context(), d.LangGroup)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "versions lookup failed", nil)
		return true
	}
	if len(members) < 2 {
		return false
	}
	httpx.Error(w, http.StatusConflict, "lang_linked", "the document is a language version: change its language together with the versions", nil)
	return true
}

// fillVersions names, on every listed document, the other language versions
// of it in the same list, and says which translations may be out of date when
// the Ukrainian version is there too. Cards are left out on both sides: a
// version whose content the caller does not read neither names the others nor
// is named.
func fillVersions(metas []Meta) {
	groups := map[string][]string{}
	original := map[string]bool{}
	for _, m := range metas {
		if m.LangGroup != "" && !m.ContentRestricted {
			groups[m.LangGroup] = append(groups[m.LangGroup], m.ID)
			original[m.LangGroup] = original[m.LangGroup] || m.Lang == originalLang
		}
	}
	for i, m := range metas {
		if m.LangGroup == "" || m.ContentRestricted {
			continue
		}
		if original[m.LangGroup] && m.Lang != originalLang {
			metas[i].TranslationStaleSince = m.StaleSince
		}
		for _, id := range groups[m.LangGroup] {
			if id != m.ID {
				metas[i].VersionIDs = append(metas[i].VersionIDs, id)
			}
		}
	}
}

// SetVersions handles PUT /documents/{id}/versions {versions: [{id, lang}]}:
// the complete set of the material's language versions, the document itself
// included. Fewer than two dissolve the group. Texts, titles, access and
// updatedAt stay as they are.
//
// It takes the right to edit every document of the set and every current
// version, whether it stays or goes.
func (h *Handler) SetVersions(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	var req struct {
		Versions []Version `json:"versions"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	// One lock for every group: a document must not enter two at once.
	h.versionMu.Lock()
	defer h.versionMu.Unlock()

	doc, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	if !h.mayRead(w, r, claims, doc) {
		return
	}
	if !h.canEdit(r.Context(), claims, doc) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot edit this document", nil)
		return
	}

	langs := map[string]string{} // document id → language
	taken := map[string]bool{}
	for _, v := range req.Versions {
		v.ID, v.Lang = strings.TrimSpace(v.ID), strings.TrimSpace(v.Lang)
		if langError(w, v.Lang) {
			return
		}
		if _, dup := langs[v.ID]; dup || taken[v.Lang] {
			httpx.Error(w, http.StatusUnprocessableEntity, "lang_taken", "one document per language, each named once", map[string]string{"id": v.ID, "lang": v.Lang})
			return
		}
		langs[v.ID], taken[v.Lang] = v.Lang, true
	}
	if _, ok := langs[id]; len(langs) > 0 && !ok {
		httpx.Error(w, http.StatusUnprocessableEntity, "self_missing", "the set includes the document itself", nil)
		return
	}
	dissolve := len(langs) < 2

	var current []Document
	if doc.LangGroup != "" {
		if current, err = h.repo.ListVersions(r.Context(), doc.LangGroup); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "versions lookup failed", nil)
			return
		}
	}
	for _, m := range current {
		if !h.editsVersion(r.Context(), claims, m) {
			versionsForbidden(w)
			return
		}
	}

	group := doc.LangGroup
	if group == "" {
		group = "LG" + uuid.NewString()
	}
	next := make([]Document, 0, len(langs))
	for _, v := range req.Versions {
		vid := strings.TrimSpace(v.ID)
		d, err := h.repo.Get(r.Context(), vid)
		if err != nil && !errors.Is(err, ErrNotFound) {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "lookup failed", nil)
			return
		}
		ok := err == nil
		if ok {
			if ok, err = h.readable(r.Context(), claims, d); err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
				return
			}
		}
		if !ok {
			// Closed or gone: the same answer, so neither can be told apart.
			httpx.Error(w, http.StatusUnprocessableEntity, "unknown_version", "no such document", map[string]string{"id": vid})
			return
		}
		if !h.canEdit(r.Context(), claims, d) {
			versionsForbidden(w)
			return
		}
		if d.LangGroup != "" && d.LangGroup != doc.LangGroup {
			others, err := h.repo.ListVersions(r.Context(), d.LangGroup)
			if err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "versions lookup failed", nil)
				return
			}
			if len(others) > 1 {
				httpx.Error(w, http.StatusConflict, "already_linked", "the document is already a version of another material", map[string]string{"id": vid})
				return
			}
		}
		next = append(next, d)
	}

	entry := History{At: time.Now().UTC(), By: claims.Email, Action: "versions_changed"}
	var changes []versionChange
	for _, d := range current {
		if _, stays := langs[d.ID]; dissolve || !stays {
			changes = append(changes, versionChange{ID: d.ID})
		}
	}
	if !dissolve {
		for _, d := range next {
			if d.LangGroup != group || d.Lang != langs[d.ID] {
				changes = append(changes, versionChange{ID: d.ID, Group: group, Lang: langs[d.ID]})
			}
		}
	}
	if len(changes) > 0 {
		if err := h.repo.SetVersions(r.Context(), changes, entry); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
			return
		}
		h.versionsChanged()
	}

	out := make([]Version, 0, len(next))
	if !dissolve {
		for _, d := range next {
			out = append(out, Version{ID: d.ID, Title: d.Title, Lang: langs[d.ID]})
		}
		slices.SortFunc(out, func(a, b Version) int {
			return slices.Index(docLangs, a.Lang) - slices.Index(docLangs, b.Lang)
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"versions": out})
}

// editsVersion reports whether the caller reads and edits a version.
func (h *Handler) editsVersion(ctx context.Context, c *httpx.Claims, d Document) bool {
	ok, err := h.readable(ctx, c, d)
	return err == nil && ok && h.canEdit(ctx, c, d)
}

// versionsForbidden is the one answer to a caller who does not edit every
// version: it does not say which one, or that there is one they do not see.
func versionsForbidden(w http.ResponseWriter) {
	httpx.Error(w, http.StatusForbidden, "versions_forbidden", "linking takes the right to edit every version", nil)
}

// versionsChanged tells the clients to load their lists again.
func (h *Handler) versionsChanged() {
	if h.bus != nil {
		h.bus.Broadcast(EventVersionsChanged, nil)
	}
}

// versionReadersChanged does so when a write changed who reads a language
// version: whoever gained or lost it sees another set of versions now.
func (h *Handler) versionReadersChanged(before, after Document) {
	if after.LangGroup != "" && !before.gate().equal(after.gate()) {
		h.versionsChanged()
	}
}

// versionChange is one document's place among language versions after a write;
// an empty Group takes it out and leaves its language alone.
type versionChange struct {
	ID, Group, Lang string
}

// ListVersions returns the documents of a language group without their content.
func (r *Repo) ListVersions(ctx context.Context, group string) ([]Document, error) {
	return r.listVersions(ctx, []string{group})
}

func (r *Repo) listVersions(ctx context.Context, groups []string) ([]Document, error) {
	cur, err := r.coll.Find(ctx, bson.M{"lang_group": bson.M{"$in": groups}}, options.Find().SetProjection(metaProjection))
	if err != nil {
		return nil, err
	}
	var out []Document
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetVersions writes the changes with their history entry. updated_at stays:
// the text is what it was. A changed place starts without a stale mark: it
// counts from the day of linking (G149). Repeating a write that failed half-way finishes it.
func (r *Repo) SetVersions(ctx context.Context, changes []versionChange, entry History) error {
	models := make([]mongo.WriteModel, 0, len(changes))
	for _, c := range changes {
		upd := bson.M{"$push": bson.M{"history": bson.M{"$each": []History{entry}, "$slice": -MaxHistoryItems}}}
		if c.Group == "" {
			upd["$unset"] = bson.M{"lang_group": "", "stale_since": ""}
		} else {
			upd["$unset"] = bson.M{"stale_since": ""}
			upd["$set"] = bson.M{"lang_group": c.Group, "lang": c.Lang}
		}
		models = append(models, mongo.NewUpdateOneModel().SetFilter(bson.M{"_id": c.ID}).SetUpdate(upd))
	}
	_, err := r.coll.BulkWrite(ctx, models)
	return err
}
