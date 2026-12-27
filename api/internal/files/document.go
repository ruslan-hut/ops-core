package files

import (
	"errors"
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// DocumentPreviewer turns a Word document's bytes into the body of
// GET /files/{id}/document. The reader lives in documents, which imports this
// package, so main hands it in (WithDocumentPreview). ErrUnreadableDocument,
// or any error, means the bytes don't read as a document.
type DocumentPreviewer func(data []byte) (any, error)

// ErrUnreadableDocument — the bytes passed the upload check but the document
// doesn't open (corrupt, or it unpacks past the reader's limits).
var ErrUnreadableDocument = errors.New("unreadable document")

// WithDocumentPreview sets what GET /files/{id}/document reads with.
func (h *Handler) WithDocumentPreview(p DocumentPreviewer) *Handler {
	h.document = p
	return h
}

// Document handles GET /files/{id}/document: a Word document as typed
// sections, for the file viewer. Gated and limited like Sheets.
func (h *Handler) Document(w http.ResponseWriter, r *http.Request) {
	if h.document == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "preview_unavailable", "document preview is not configured", nil)
		return
	}
	data, ok := h.previewBytes(w, r, IsDocumentMime, "not_a_document", "file is not a Word document")
	if !ok {
		return
	}
	defer h.releasePreview()
	preview, err := h.document(data)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "unreadable_document", "could not read the document", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	httpx.JSON(w, http.StatusOK, preview)
}
