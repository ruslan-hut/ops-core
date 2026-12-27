package mcpserver

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// TypeFile is the envelope type of attach_file and list_files.
const TypeFile = "file"

// The parents an agent attaches to; the REST scopes of the same names.
const (
	fileScopeTask    = "task"
	fileScopeProject = "project"
)

// maxAttachBytes caps one attach_file call. The content travels inside the
// tool call, and the MCP SDK refuses a request body over 4 MiB with a bare 413;
// 2 MiB leaves room for base64 and JSON escaping, so the agent gets this tool's
// own error instead. The upload route itself takes 200 MiB: larger files belong
// in the web UI.
const maxAttachBytes = 2 << 20

// AttachedFile is a file's metadata as the REST route reports it.
type AttachedFile struct {
	ID         string
	Name       string
	MimeType   string
	SizeBytes  int64
	UploadedBy string
	UploadedAt time.Time
}

// FileStore attaches and lists files as the caller, through the REST handler
// (same replay as TaskWriter): rights, the type allow-list and the size cap are
// the API's. A refused call is a *WriteError.
type FileStore interface {
	Attach(ctx context.Context, c *httpx.Claims, scope, scopeRef, name string, content []byte) (AttachedFile, error)
	List(ctx context.Context, c *httpx.Claims, scope, scopeRef string) ([]AttachedFile, error)
}

// WithFiles enables attach_file and list_files. Nil leaves them unregistered.
func (t *Tools) WithFiles(s FileStore) *Tools {
	t.files = s
	return t
}

// AttachFileIn is the attach_file input.
type AttachFileIn struct {
	Task          string
	Project       string
	Name          string
	Text          string
	ContentBase64 string
}

// AttachFile is attach_file.
func (t *Tools) AttachFile(ctx context.Context, in AttachFileIn) Envelope {
	claims, e, ok := t.fileCaller(ctx, "new")
	if !ok {
		return e
	}
	name := attachName(in.Name)
	if name == "" {
		e.Fail(ErrBadInput, "name is required: the file name with its extension")
		return e
	}
	content, ok := attachContent(&e, in.Text, in.ContentBase64)
	if !ok {
		return e
	}
	scope, ref, ok := t.fileParent(ctx, claims, &e, in.Task, in.Project)
	if !ok {
		return e
	}
	f, err := t.files.Attach(ctx, claims, scope, ref, name, content)
	if err != nil {
		t.fileFail(&e, claims, "attach", err)
		return e
	}
	slog.Info("mcp.files.attach", "scope", scope, "ref", ref, "file", f.ID, "size", f.SizeBytes, "caller", claims.Email)
	e.Key = f.ID
	e.Name = f.Name
	e.Meta["scope"] = scope
	e.Meta["scopeRef"] = ref
	e.Meta["mimeType"] = f.MimeType
	e.Meta["sizeBytes"] = strconv.FormatInt(f.SizeBytes, 10)
	e.Meta["uploadedBy"] = f.UploadedBy
	return e
}

// ListFiles is list_files: the files attached directly to a task or project,
// without the task's comment attachments.
func (t *Tools) ListFiles(ctx context.Context, task, project string) Envelope {
	claims, e, ok := t.fileCaller(ctx, "files")
	if !ok {
		return e
	}
	scope, ref, ok := t.fileParent(ctx, claims, &e, task, project)
	if !ok {
		return e
	}
	fs, err := t.files.List(ctx, claims, scope, ref)
	if err != nil {
		t.fileFail(&e, claims, "list", err)
		return e
	}
	rows := make([]map[string]any, 0, len(fs))
	for _, f := range fs {
		rows = append(rows, map[string]any{
			"id": f.ID, "name": f.Name, "mimeType": f.MimeType, "sizeBytes": f.SizeBytes,
			"uploadedBy": f.UploadedBy, "uploadedAt": f.UploadedAt,
		})
	}
	e.Meta["scope"] = scope
	e.Meta["scopeRef"] = ref
	e.Numbers["total"] = len(rows)
	e.SetList(rows, len(rows))
	return e
}

func (t *Tools) fileCaller(ctx context.Context, key string) (*httpx.Claims, Envelope, bool) {
	e := liveEnvelope(key, TypeFile)
	claims, ok := httpx.FromContext(ctx)
	if t.files == nil || !ok || claims.Email == "" {
		e.Fail(ErrUnavailable, "files are not wired on this server")
		return nil, e, false
	}
	return claims, e, true
}

// fileParent resolves the one parent the call names to its REST scope and id.
func (t *Tools) fileParent(ctx context.Context, c *httpx.Claims, e *Envelope, task, project string) (string, string, bool) {
	task, project = strings.TrimSpace(task), strings.TrimSpace(project)
	if (task == "") == (project == "") {
		e.Fail(ErrBadInput, "name exactly one parent: task or project")
		return "", "", false
	}
	if task != "" {
		if t.tasks == nil {
			e.Fail(ErrUnavailable, "work tasks are not wired on this server")
			return "", "", false
		}
		id, ok := t.resolveTaskID(ctx, c, e, task)
		return fileScopeTask, id, ok
	}
	id, err := t.resolveProject(ctx, project)
	if err == nil && id == "" {
		err = errors.New("name a project: its slug or name from list_projects")
	}
	if err != nil {
		e.Fail(ErrBadInput, err.Error())
		return "", "", false
	}
	return fileScopeProject, id, true
}

func (t *Tools) fileFail(e *Envelope, c *httpx.Claims, op string, err error) {
	var we *WriteError
	switch {
	case errors.As(err, &we) && we.Status == http.StatusNotFound:
		e.Fail(ErrNotFound, "no visible parent with this id")
	case errors.As(err, &we) && we.Status == http.StatusForbidden:
		e.Fail(ErrForbidden, we.Code+": "+we.Message)
	case errors.As(err, &we) && we.Status < http.StatusInternalServerError:
		e.Fail(ErrRejected, we.Code+": "+we.Message)
	default:
		slog.Error("mcp.files", "op", op, "err", err, "caller", c.Email)
		e.Fail(ErrUnavailable, "file store failed")
	}
}

// attachName keeps only the last path element, so a pasted path doesn't become
// the name; "" when nothing usable is left.
func attachName(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	if name == "." || name == ".." || name == "/" {
		return ""
	}
	return name
}

// attachContent takes exactly one of text and contentBase64 and enforces the
// call's size cap before anything reaches the store.
func attachContent(e *Envelope, text, encoded string) ([]byte, bool) {
	if (text == "") == (encoded == "") {
		e.Fail(ErrBadInput, "pass exactly one of text or contentBase64, and not an empty file")
		return nil, false
	}
	tooLarge := func() ([]byte, bool) {
		e.Fail(ErrBadInput, "file exceeds the "+strconv.Itoa(maxAttachBytes>>20)+" MiB limit of this tool; upload it in the web UI")
		return nil, false
	}
	if text != "" {
		if len(text) > maxAttachBytes {
			return tooLarge()
		}
		return []byte(text), true
	}
	if base64.StdEncoding.DecodedLen(len(encoded)) > maxAttachBytes+2 {
		return tooLarge()
	}
	content, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		e.Fail(ErrBadInput, "contentBase64 is not valid standard base64")
		return nil, false
	}
	if len(content) == 0 {
		e.Fail(ErrBadInput, "pass exactly one of text or contentBase64, and not an empty file")
		return nil, false
	}
	if len(content) > maxAttachBytes {
		return tooLarge()
	}
	return content, true
}
