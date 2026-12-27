package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// ParentResolver bridges to the tasks / comments packages without
// importing them — keeps the import direction one-way. The handler
// asks "can this user attach to / read attachments of this parent?"
// and the resolver answers using whatever permission logic the
// owning package defines.
//
// CanReadParent governs Download + List. CanAttachToParent governs
// Upload. The two are usually equal (anyone who can read the task
// can attach to it), but the split lets us tighten one without the
// other later (e.g. archived tasks read-only).
//
// ResolveParentTaskID returns the ultimate owning task for a given
// (scope, scopeRef). For scope=task it's just the scopeRef back;
// for scope=comment it walks comment → task. Empty return = parent
// not found (the upload should already have failed permission gate).
type ParentResolver interface {
	CanReadParent(ctx context.Context, claims *httpx.Claims, scope, scopeRef string) bool
	CanAttachToParent(ctx context.Context, claims *httpx.Claims, scope, scopeRef string) bool
	ResolveParentTaskID(ctx context.Context, scope, scopeRef string) string
}

type Handler struct {
	repo     *Repo
	resolver ParentResolver
	previews chan struct{} // slots for opening a workbook or a document, see previewBytes
	document DocumentPreviewer
	// draftFileRemoved is told before a payment request draft loses a file.
	draftFileRemoved func(ctx context.Context, draftID, fileID string) error
	// draftFileAdded is told once a payment request draft got a file.
	draftFileAdded func(ctx context.Context, f File)
}

// WithDraftFileRemoved wires what a payment request draft does when one of
// its files is deleted (paymentreq drops the reading of its document).
func (h *Handler) WithDraftFileRemoved(fn func(ctx context.Context, draftID, fileID string) error) *Handler {
	h.draftFileRemoved = fn
	return h
}

// WithDraftFileAdded wires what a payment request draft does with a new file
// (paymentreq unpacks a ZIP archive). It must not block the upload.
func (h *Handler) WithDraftFileAdded(fn func(ctx context.Context, f File)) *Handler {
	h.draftFileAdded = fn
	return h
}

func NewHandler(repo *Repo, resolver ParentResolver) *Handler {
	return &Handler{repo: repo, resolver: resolver, previews: make(chan struct{}, previewSlots)}
}

// Upload handles POST /files. Body is multipart/form-data with
// fields `file` (the blob), `scope` ("task" | "comment"), and
// `scopeRef` (the parent id). Returns the persisted metadata.
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	if claims == nil || claims.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	// Hard-cap the entire request body before the multipart parser
	// sees it — ParseMultipartForm's memory arg only limits the
	// in-memory portion; without this a 5 GB client stream would
	// spill to a temp file (filesystem DoS). The 4 KB slack covers
	// the form-field overhead (scope + scopeRef + multipart
	// boundaries) on top of the blob cap.
	r.Body = http.MaxBytesReader(w, r.Body, MaxFileBytes+4096)
	// A max-size upload outruns the server's global 30s ReadTimeout —
	// extend this connection's deadlines for the transfer. The files
	// routes are also excluded from the router's per-request timeout
	// middleware for the same reason (httpx/router.go).
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Minute))
	// 16 MiB in-memory ceiling: parts beyond it spool to a temp file,
	// which MaxBytesReader above keeps bounded.
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_form",
			"could not parse multipart body", nil)
		return
	}

	scope := r.FormValue("scope")
	scopeRef := r.FormValue("scopeRef")
	if !KnownScope(scope) {
		httpx.Error(w, http.StatusBadRequest, "invalid_scope",
			"scope must be task|comment|project|document|payment_request_draft", nil)
		return
	}
	if scopeRef == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_scope_ref",
			"scopeRef required", nil)
		return
	}

	if !h.resolver.CanAttachToParent(r.Context(), claims, scope, scopeRef) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"cannot attach to this parent", nil)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "missing_file",
			"file field required", nil)
		return
	}
	defer file.Close()

	if header.Size > MaxFileBytes {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large",
			"file exceeds 200 MiB limit", nil)
		return
	}

	// MIME sniffing: trust the bytes, not the client-supplied
	// Content-Type header. A malicious upload can label evil.exe as
	// image/png; resolveMime inspects the first 512 bytes (and, for a
	// zip, its directory) and returns the type to store, or nothing.
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		httpx.Error(w, http.StatusBadRequest, "read_failed",
			"could not read file contents", nil)
		return
	}
	head = head[:n]
	mime, sniffed := resolveMime(head, file, header.Size, header.Filename, header.Header.Get("Content-Type"))

	if scope == ScopePaymentRequestDraft && mime == "" && PaymentArchive(file, header.Size) {
		// A plain archive is refused everywhere else: a draft unpacks it.
		mime = MimeZip
	}
	if mime == "" {
		httpx.Error(w, http.StatusUnsupportedMediaType, "unsupported_mime",
			"file type not allowed: "+sniffed, nil)
		return
	}

	if scope == ScopePaymentRequestDraft && mime != MimeZip && !PaymentDocument(mime, file, header.Size) {
		httpx.Error(w, http.StatusUnsupportedMediaType, "bad_type",
			"a payment request takes PDF, JPEG, PNG, a signed .p7s of one or a ZIP of them", nil)
		return
	}

	// Storage split. Read up to InlineMaxBytes+1 first — the actual
	// byte count decides the path, never the client-supplied part
	// header. At or under the threshold the blob stores inline exactly
	// as before; past it the buffered prefix plus the rest of the part
	// stream into GridFS without ever holding the file in memory.
	stream := io.MultiReader(bytes.NewReader(head), file)
	buf, err := io.ReadAll(io.LimitReader(stream, InlineMaxBytes+1))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "read_failed",
			"could not read file contents", nil)
		return
	}

	f := File{
		ID:           "f" + uuid.NewString(),
		Name:         filepath.Base(header.Filename),
		MimeType:     mime,
		UploadedBy:   claims.Email,
		UploadedAt:   time.Now().UTC(),
		Scope:        scope,
		ScopeRef:     scopeRef,
		ParentTaskID: h.resolver.ResolveParentTaskID(r.Context(), scope, scopeRef),
	}
	if int64(len(buf)) <= InlineMaxBytes {
		f.SizeBytes = int64(len(buf))
		f.Data = buf
		if err := h.repo.Insert(r.Context(), f); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error",
				"insert failed", nil)
			return
		}
	} else {
		rest := io.MultiReader(bytes.NewReader(buf), stream)
		// The +1 cap re-checks the real size server-side; the body-wide
		// MaxBytesReader makes overflow nearly impossible, but the part
		// header was client-supplied and we trust nothing.
		stored, err := h.repo.InsertLarge(r.Context(), f, io.LimitReader(rest, MaxFileBytes+1))
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error",
				"insert failed", nil)
			return
		}
		if stored > MaxFileBytes {
			_ = h.repo.Delete(r.Context(), f.ID)
			httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large",
				"file exceeds 200 MiB limit", nil)
			return
		}
		f.SizeBytes = stored
	}
	// Strip data before responding — the client uses the metadata.
	f.Data = nil
	if scope == ScopePaymentRequestDraft && h.draftFileAdded != nil {
		h.draftFileAdded(r.Context(), f)
	}
	httpx.JSON(w, http.StatusCreated, f)
}

// List handles GET /files. Two modes:
//
//   - ?scope=…&scopeRef=…  — files attached to a specific parent
//     (single task / single comment).
//   - ?inTask=…             — every file attached to the task itself
//     OR to any of its comments. One query covers the panel's whole
//     attachment surface; the frontend groups by scope/scopeRef.
//
// Mixing both is allowed; the more specific filter wins. Permission
// is gated via the resolver on the parent task.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	q := r.URL.Query()
	inTask := q.Get("inTask")

	if inTask != "" {
		// Batch mode — must be able to read the task itself.
		if !h.resolver.CanReadParent(r.Context(), claims, ScopeTask, inTask) {
			httpx.Error(w, http.StatusForbidden, "forbidden",
				"cannot read attachments for this task", nil)
			return
		}
		rows, err := h.repo.ListByTask(r.Context(), inTask)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error",
				"list failed", nil)
			return
		}
		httpx.JSON(w, http.StatusOK, rows)
		return
	}

	scope := q.Get("scope")
	scopeRef := q.Get("scopeRef")
	if !KnownScope(scope) {
		httpx.Error(w, http.StatusBadRequest, "invalid_scope",
			"scope must be task|comment|project|document|payment_request_draft (or use ?inTask=)", nil)
		return
	}
	if scopeRef == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_scope_ref",
			"scopeRef required", nil)
		return
	}
	if !h.resolver.CanReadParent(r.Context(), claims, scope, scopeRef) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"cannot read attachments here", nil)
		return
	}
	rows, err := h.repo.ListByScope(r.Context(), scope, scopeRef)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error",
			"list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, rows)
}

// Download streams the file content. Validates the caller against
// the parent before serving — file metadata is never the basis for
// permission. Content-Disposition is `inline` so images preview in
// the browser; the client can override with ?download=1 to force
// the save dialog (sets `attachment` instead).
func (h *Handler) Download(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	// Metadata first — the permission gate must run before any blob
	// bytes are paged in; StreamTo re-fetches inline data afterwards.
	f, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "file") {
		return
	}
	if !h.resolver.CanReadParent(r.Context(), claims, f.Scope, f.ScopeRef) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"cannot access this file", nil)
		return
	}
	// A max-size download on a slow link outruns the server's 60s
	// WriteTimeout — extend this connection's deadline for the transfer.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Minute))
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", f.MimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(f.SizeBytes, 10))
	w.Header().Set("Content-Disposition",
		disposition+`; filename="`+httpFriendlyFilename(f.Name)+`"`)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	// Past this point the status line is committed — a mid-stream error
	// can only cut the connection short, which the client sees as a
	// truncated body against the Content-Length above.
	_ = h.repo.StreamTo(r.Context(), f, w)
}

// Delete removes a file. Only the uploader or a system admin can
// delete, and only while they can still read what the file is attached
// to: an uploader who lost the task, comment or document loses its files
// with it (404, as for Download). Parents losing attachments via
// task/comment-delete cascade are handled in DeleteByScope.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	id := httpx.PathParam(r, "id")
	f, err := h.repo.Get(r.Context(), id)
	if httpx.LookupError(w, err, ErrNotFound, "file") {
		return
	}
	if !h.resolver.CanReadParent(r.Context(), claims, f.Scope, f.ScopeRef) {
		httpx.Error(w, http.StatusNotFound, "not_found", "file not found", nil)
		return
	}
	if !auth.IsSystemAdmin(claims) && !strings.EqualFold(claims.Email, f.UploadedBy) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the uploader or a system admin can delete", nil)
		return
	}
	// A sent payment request draft's files went to 1C with it: they stay.
	if f.Scope == ScopePaymentRequestDraft && !h.resolver.CanAttachToParent(r.Context(), claims, f.Scope, f.ScopeRef) {
		httpx.Error(w, http.StatusConflict, "locked", "the draft is already sent", nil)
		return
	}
	if f.Scope == ScopePaymentRequestDraft && h.draftFileRemoved != nil {
		if err := h.draftFileRemoved(r.Context(), f.ScopeRef, f.ID); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
			return
		}
	}
	if err := h.repo.Delete(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error",
			"delete failed", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// normaliseMime strips parameters (e.g. "text/plain; charset=utf-8"
// → "text/plain") and lower-cases the result so the whitelist check
// matches regardless of client formatting.
func normaliseMime(s string) string {
	if i := strings.IndexByte(s, ';'); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// ContentDisposition is the header that sends a stored file under its name.
func ContentDisposition(disposition, name string) string {
	return disposition + `; filename="` + httpFriendlyFilename(name) + `"`
}

// httpFriendlyFilename strips characters that would break the
// Content-Disposition header without dragging in a full RFC 5987
// implementation. Replaces quotes / control chars with underscore.
func httpFriendlyFilename(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		if r < 0x20 || r == '"' || r == '\\' {
			out = append(out, '_')
			continue
		}
		out = append(out, r)
	}
	return string(out)
}
