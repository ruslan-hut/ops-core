package documents

import (
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

// SectionAccess is the view of sections.Service the portal needs: who may
// read documents of a restricted section.
type SectionAccess interface {
	Allowed(c *httpx.Claims, key string) bool
	Mine(c *httpx.Claims) []string
}

// WithSections supplies the section access. Without it no restricted
// document is readable by anyone, and none can be created.
func (h *Handler) WithSections(a SectionAccess) *Handler {
	h.sections = a
	return h
}

// visibleSections are the restricted sections whose documents the caller lists.
func (h *Handler) visibleSections(c *httpx.Claims) []string {
	if h.sections == nil {
		return nil
	}
	return h.sections.Mine(c)
}

// sectionError checks a section a caller puts a document into: a known one
// they may open themselves, so nobody hides a document where they cannot
// follow it. It writes the response and reports whether it did.
func (h *Handler) sectionError(w http.ResponseWriter, c *httpx.Claims, key string) bool {
	if key == "" {
		return false
	}
	if !sections.Known(key) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_section", "unknown section", map[string]string{"section": key})
		return true
	}
	if h.sections == nil || !h.sections.Allowed(c, key) {
		httpx.Error(w, http.StatusForbidden, "section_forbidden", "this section is not open to you", map[string]string{"section": key})
		return true
	}
	return false
}

// defaultSection is where a document goes when the request does not say: a
// review report is IT's.
func defaultSection(category string) string {
	if category == CategoryReview {
		return sections.Review
	}
	return ""
}
