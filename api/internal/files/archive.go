package files

import (
	"archive/zip"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Archive handles GET /files/archive?scope=&scopeRef= — every file on one
// parent as a single zip, for "download all". Read permission is the
// list's. Entries are stored, not deflated: attachments are mostly
// pictures, video and PDF, which don't shrink, and storing keeps the
// stream cheap.
func (h *Handler) Archive(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	q := r.URL.Query()
	scope, scopeRef := q.Get("scope"), q.Get("scopeRef")
	if !KnownScope(scope) {
		httpx.Error(w, http.StatusBadRequest, "invalid_scope",
			"scope must be task|comment|project|document|payment_request_draft", nil)
		return
	}
	if scopeRef == "" {
		httpx.Error(w, http.StatusBadRequest, "missing_scope_ref", "scopeRef required", nil)
		return
	}
	if !h.resolver.CanReadParent(r.Context(), claims, scope, scopeRef) {
		httpx.Error(w, http.StatusForbidden, "forbidden", "cannot read attachments here", nil)
		return
	}
	rows, err := h.repo.ListByScope(r.Context(), scope, scopeRef)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	if len(rows) == 0 {
		httpx.Error(w, http.StatusNotFound, "no_files", "nothing attached here", nil)
		return
	}

	// Several max-size files outrun the server's 60s WriteTimeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Minute))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="files.zip"`)
	w.Header().Set("Cache-Control", "private, no-store")

	// Past this point the status line is committed — a failure can only
	// cut the stream, which leaves the client a zip without its directory.
	zw := zip.NewWriter(w)
	seen := make(map[string]bool, len(rows))
	for _, f := range rows {
		fw, err := zw.CreateHeader(&zip.FileHeader{
			Name:     zipEntryName(f.Name, seen),
			Method:   zip.Store,
			Modified: f.UploadedAt,
		})
		if err != nil {
			return
		}
		if err := h.repo.StreamTo(r.Context(), f, fw); err != nil {
			return
		}
	}
	_ = zw.Close()
}

// zipEntryName makes a stored name safe and unique inside one archive:
// no directories (a name is never a path out of the folder it unpacks
// into), and a second "photo.png" becomes "photo (2).png".
func zipEntryName(name string, seen map[string]bool) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." {
		name = "file"
	}
	ext := path.Ext(name)
	if ext == name {
		ext = ""
	}
	base := strings.TrimSuffix(name, ext)
	out := name
	for i := 2; seen[strings.ToLower(out)]; i++ {
		out = base + " (" + strconv.Itoa(i) + ")" + ext
	}
	seen[strings.ToLower(out)] = true
	return out
}
