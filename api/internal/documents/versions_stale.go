package documents

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// A translation that may be out of date (T886c84ad; G149, G180, G181). When
// the text of a material's Ukrainian version changes, every other version gets
// Document.StaleSince: the day of the first change it has not caught up with —
// later ones do not move it. It goes when the translation's own text changes,
// when its editor confirms it (ConfirmTranslation) or when it leaves the
// material.
//
// The stored day is never served as it is: it would tell of a Ukrainian
// version to someone who does not read it. Whoever reads both gets it as
// Meta.TranslationStaleSince (fillVersions) or VersionRef.StaleSince.

// originalLang is the language the other versions are translated from.
const originalLang = "uk"

// contentText is the text a document carries, for telling whether it changed:
// a picture stored again under a new id, or other spacing, is no change.
func contentText(sections []Section) string {
	plain := slices.Clone(sections)
	for i := range plain {
		plain[i].FileID, plain[i].Src = "", ""
	}
	return strings.Join(strings.Fields(ToMarkdown(plain)), " ")
}

// noteTextChange keeps the marks of a language version in step with a write of
// its content: the Ukrainian text marks the others, a translation's own drops
// its mark through set, the update about to be written. It runs before that
// update, so a mark that could not be stored fails the write and a repeat still
// sees the change. It reports whether marks changed; the caller tells the
// clients once the write is in.
func (h *Handler) noteTextChange(ctx context.Context, before Document, after []Section, set bson.M, now time.Time) (bool, error) {
	if before.LangGroup == "" || contentText(before.Sections) == contentText(after) {
		return false, nil
	}
	if before.Lang == originalLang {
		return h.repo.markStale(ctx, before.LangGroup, before.ID, now)
	}
	if before.StaleSince == nil {
		return false, nil
	}
	set["stale_since"] = nil
	return true, nil
}

// markStale marks the other versions of a material, leaving earlier marks as
// they are.
func (r *Repo) markStale(ctx context.Context, group, originalID string, at time.Time) (bool, error) {
	res, err := r.coll.UpdateMany(ctx,
		bson.M{"lang_group": group, "_id": bson.M{"$ne": originalID}, "stale_since": nil},
		bson.M{"$set": bson.M{"stale_since": at}})
	if err != nil {
		return false, err
	}
	return res.ModifiedCount > 0, nil
}

// ConfirmTranslation handles POST /documents/{id}/translation-confirmed: an
// editor of a translation read it against the Ukrainian text and found it up
// to date. Where the caller is shown no mark there is nothing to confirm (409),
// the same whether there is none or they do not read the Ukrainian version.
func (h *Handler) ConfirmTranslation(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	h.versionMu.Lock()
	defer h.versionMu.Unlock()

	d, err := h.repo.Get(r.Context(), httpx.PathParam(r, "id"))
	if httpx.LookupError(w, err, ErrNotFound, "document") {
		return
	}
	if !h.mayRead(w, r, claims, d) {
		return
	}
	if !h.canEdit(r.Context(), claims, d) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "you cannot edit this document", nil)
		return
	}
	refs, err := h.versionRefs(r.Context(), claims, d)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "versions lookup failed", nil)
		return
	}
	if !slices.ContainsFunc(refs, func(v VersionRef) bool { return v.ID == d.ID && v.StaleSince != nil }) {
		httpx.Error(w, http.StatusConflict, "not_stale", "the translation is not marked as out of date", nil)
		return
	}
	if err := h.repo.Update(r.Context(), d.ID, bson.M{"stale_since": nil}); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	_ = h.repo.AppendHistory(r.Context(), d.ID, History{At: time.Now().UTC(), By: claims.Email, Action: "translation_confirmed"})
	h.versionsChanged()
	w.WriteHeader(http.StatusNoContent)
}

// VersionRef is a language version as one reader sees it.
type VersionRef struct {
	ID, Title, Lang string
	// StaleSince is set on a translation that may be out of date, for whoever
	// reads the Ukrainian version too.
	StaleSince *time.Time
}

// ReadableVersions returns, for each of the documents that has other language
// versions the caller reads, the whole set of them, itself included, the main
// one first. The caller is whoever ctx carries; a document or a version closed
// to them is left out without a word.
func (h *Handler) ReadableVersions(ctx context.Context, ids []string) (map[string][]VersionRef, error) {
	c, _ := httpx.FromContext(ctx)
	if c == nil {
		return nil, nil
	}
	groups, err := h.repo.versionGroups(ctx, ids)
	if err != nil || len(groups) == 0 {
		return nil, err
	}
	members, err := h.repo.listVersions(ctx, groups)
	if err != nil {
		return nil, err
	}
	byGroup := map[string][]Document{}
	for _, m := range members {
		byGroup[m.LangGroup] = append(byGroup[m.LangGroup], m)
	}
	out := map[string][]VersionRef{}
	for _, set := range byGroup {
		refs, err := h.readableRefs(ctx, c, set)
		if err != nil {
			return nil, err
		}
		for _, v := range refs {
			out[v.ID] = refs
		}
	}
	return out, nil
}

// versionRefs is d's material as the caller reads it, the main version first;
// nil unless they read d and another version of it.
func (h *Handler) versionRefs(ctx context.Context, c *httpx.Claims, d Document) ([]VersionRef, error) {
	if d.LangGroup == "" {
		return nil, nil
	}
	members, err := h.repo.ListVersions(ctx, d.LangGroup)
	if err != nil {
		return nil, err
	}
	refs, err := h.readableRefs(ctx, c, members)
	if err != nil || !slices.ContainsFunc(refs, func(v VersionRef) bool { return v.ID == d.ID }) {
		return nil, err
	}
	return refs, nil
}

// readableRefs are the members of one material the caller reads, the main one
// first; nil for fewer than two. The marks stay only when the Ukrainian version
// is among them.
func (h *Handler) readableRefs(ctx context.Context, c *httpx.Claims, members []Document) ([]VersionRef, error) {
	var refs []VersionRef
	original := false
	for _, m := range members {
		ok, err := h.readable(ctx, c, m)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		original = original || m.Lang == originalLang
		refs = append(refs, VersionRef{ID: m.ID, Title: m.Title, Lang: m.Lang, StaleSince: m.StaleSince})
	}
	if len(refs) < 2 {
		return nil, nil
	}
	for i := range refs {
		if !original || refs[i].Lang == originalLang {
			refs[i].StaleSince = nil
		}
	}
	slices.SortFunc(refs, func(a, b VersionRef) int {
		return slices.Index(docLangs, a.Lang) - slices.Index(docLangs, b.Lang)
	})
	return refs, nil
}

// versionGroups are the language groups the documents belong to.
func (r *Repo) versionGroups(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var groups []string
	err := r.coll.Distinct(ctx, "lang_group", bson.M{"_id": bson.M{"$in": ids}, "lang_group": bson.M{"$gt": ""}}).Decode(&groups)
	return groups, err
}
