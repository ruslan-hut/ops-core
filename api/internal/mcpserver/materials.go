package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// TypeMaterial is the envelope type of the material tools.
const TypeMaterial = "material"

// maxMaterialChars is one page of get_material's content, in characters —
// the page get_document_content serves too.
const maxMaterialChars = 12000

// categoryReview and statusLinkOnly mirror documents.CategoryReview and
// documents.StatusLinkOnly — mcpserver reads documents only through the
// MaterialSource seam, so it doesn't import the package for two strings.
const (
	categoryReview = "review"
	statusLinkOnly = "link_only"
)

// Material is a portal document as the material tools show it. Markdown is
// filled by GetMaterial only.
type Material struct {
	ID         string
	Title      string
	Category   string
	Summary    string
	Status     string
	SourceURL  string
	ProjectIDs []string
	UpdatedAt  time.Time
	Markdown   string
}

// MaterialFilter narrows ListMaterials; empty fields don't narrow.
type MaterialFilter struct {
	ProjectID string
	Category  string
	Search    string
}

// MaterialSource reads portal documents as the caller, through the documents
// REST handlers (same replay as TaskWriter): what the caller may read there,
// a restricted section included, is exactly what they get here. A refused
// read is a *WriteError.
type MaterialSource interface {
	ListMaterials(ctx context.Context, c *httpx.Claims, f MaterialFilter) ([]Material, error)
	GetMaterial(ctx context.Context, c *httpx.Claims, id string) (Material, error)
}

// MaterialWriter writes portal documents as the caller through the same
// handlers; warnings are the parser's (an image it could not keep, …).
type MaterialWriter interface {
	CreateMaterial(ctx context.Context, c *httpx.Claims, body map[string]any) (Material, []string, error)
	UpdateMaterial(ctx context.Context, c *httpx.Claims, id string, body map[string]any) (Material, []string, error)
	LinkMaterial(ctx context.Context, c *httpx.Claims, id, projectID string, unlink bool) (Material, error)
}

// WithMaterials enables list_materials / get_material. Nil leaves them
// unregistered.
func (t *Tools) WithMaterials(src MaterialSource) *Tools {
	t.materials = src
	return t
}

// WithMaterialWriter enables create / update / link_material on top of the
// reads. Nil leaves them unregistered.
func (t *Tools) WithMaterialWriter(w MaterialWriter) *Tools {
	t.materialWriter = w
	return t
}

// ListMaterialsIn is the list_materials input.
type ListMaterialsIn struct {
	Project  string
	Category string
	Search   string
	Offset   int
}

// ListMaterials is list_materials: the documents the caller may read,
// title-sorted, 50 per page.
func (t *Tools) ListMaterials(ctx context.Context, in ListMaterialsIn) Envelope {
	claims, e, ok := t.materialCaller(ctx, "materials")
	if !ok {
		return e
	}
	f := MaterialFilter{Category: strings.TrimSpace(in.Category), Search: strings.TrimSpace(in.Search)}
	unbound := false
	if p := strings.TrimSpace(in.Project); p != "" {
		id, err := t.resolveProject(ctx, p)
		if err != nil {
			e.Fail(ErrBadInput, "project: "+err.Error())
			return e
		}
		f.ProjectID, unbound = id, id == ""
		e.Meta["project"] = p
	}
	ms, err := t.materials.ListMaterials(ctx, claims, f)
	if err != nil {
		t.materialFail(&e, claims, "list", err)
		return e
	}
	names := t.projectNameMap(ctx)
	rows := make([]map[string]any, 0, len(ms))
	for _, m := range ms {
		if unbound && len(m.ProjectIDs) > 0 {
			continue
		}
		rows = append(rows, t.materialRow(m, names))
	}
	offset := max(in.Offset, 0)
	total := len(rows)
	rows = rows[min(offset, total):]
	if f.Category != "" {
		e.Meta["category"] = f.Category
	}
	e.Numbers["total"] = total
	e.SetPage(rows, offset, total)
	return e
}

// GetMaterial is get_material: one document's card and its content as
// Markdown, a page of maxMaterialChars characters from offset.
func (t *Tools) GetMaterial(ctx context.Context, ref string, offset int) Envelope {
	claims, e, ok := t.materialCaller(ctx, strings.TrimSpace(ref))
	if !ok {
		return e
	}
	id, ok := materialID(&e, ref)
	if !ok {
		return e
	}
	m, err := t.materials.GetMaterial(ctx, claims, id)
	if err != nil {
		t.materialFail(&e, claims, "get", err)
		return e
	}
	t.materialCard(ctx, &e, m)
	offset = max(offset, 0)
	r := []rune(m.Markdown)
	end := min(offset+maxMaterialChars, len(r))
	if offset < end {
		e.Content = string(r[offset:end])
	}
	e.Numbers["contentChars"] = len(r)
	e.Numbers["contentShown"] = max(end-offset, 0)
	e.Numbers["contentOffset"] = offset
	if end < len(r) {
		e.Meta["nextOffset"] = strconv.Itoa(end)
	}
	if len(r) == 0 && m.Status == statusLinkOnly {
		e.Fail(ErrSourceNotFilled, "link-only document — the content lives at its sourceUrl")
	}
	return e
}

// CreateMaterialIn is the create_material input.
type CreateMaterialIn struct {
	Title     string
	Markdown  string
	Projects  []string
	Category  string
	Summary   string
	SourceURL string
}

// CreateMaterial is create_material, through POST /documents as the caller.
func (t *Tools) CreateMaterial(ctx context.Context, in CreateMaterialIn) Envelope {
	claims, e, ok := t.materialWriteCaller(ctx, "new")
	if !ok {
		return e
	}
	body := map[string]any{"title": strings.TrimSpace(in.Title), "markdown": in.Markdown}
	if body["title"] == "" {
		e.Fail(ErrBadInput, "title is required")
		return e
	}
	ids := make([]string, 0, len(in.Projects))
	for _, p := range in.Projects {
		id, err := t.resolveProject(ctx, p)
		if err == nil && id == "" {
			err = errors.New("none is not a project")
		}
		if err != nil {
			e.Fail(ErrBadInput, "projects: "+err.Error())
			return e
		}
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		body["projectIds"] = ids
	}
	putStr(body, "category", in.Category)
	putStr(body, "summary", in.Summary)
	putStr(body, "sourceUrl", in.SourceURL)
	m, warnings, err := t.materialWriter.CreateMaterial(ctx, claims, body)
	return t.materialWritten(ctx, e, "create", claims, m, warnings, err)
}

// UpdateMaterialIn is the update_material input: only the fields given change.
type UpdateMaterialIn struct {
	ID       string
	Title    *string
	Markdown *string
	Summary  *string
	Category *string
}

// UpdateMaterial is update_material, through PATCH /documents/{id}. Markdown
// replaces the whole content.
func (t *Tools) UpdateMaterial(ctx context.Context, in UpdateMaterialIn) Envelope {
	claims, e, ok := t.materialWriteCaller(ctx, strings.TrimSpace(in.ID))
	if !ok {
		return e
	}
	id, ok := materialID(&e, in.ID)
	if !ok {
		return e
	}
	body := map[string]any{}
	for k, v := range map[string]*string{"title": in.Title, "markdown": in.Markdown, "summary": in.Summary, "category": in.Category} {
		if v != nil {
			body[k] = *v
		}
	}
	if len(body) == 0 {
		e.Fail(ErrBadInput, "nothing to change: give title, markdown, summary or category")
		return e
	}
	m, warnings, err := t.materialWriter.UpdateMaterial(ctx, claims, id, body)
	return t.materialWritten(ctx, e, "update", claims, m, warnings, err)
}

// LinkMaterial is link_material: binds a document to a project, or with
// unlink takes it off one.
func (t *Tools) LinkMaterial(ctx context.Context, ref, project string, unlink bool) Envelope {
	claims, e, ok := t.materialWriteCaller(ctx, strings.TrimSpace(ref))
	if !ok {
		return e
	}
	id, ok := materialID(&e, ref)
	if !ok {
		return e
	}
	pid, err := t.resolveProject(ctx, project)
	if err == nil && pid == "" {
		err = errors.New("name a project: its slug or name from list_projects")
	}
	if err != nil {
		e.Fail(ErrBadInput, "project: "+err.Error())
		return e
	}
	op := "link"
	if unlink {
		op = "unlink"
	}
	m, err := t.materialWriter.LinkMaterial(ctx, claims, id, pid, unlink)
	return t.materialWritten(ctx, e, op, claims, m, nil, err)
}

// projectMaterialCounts is how many documents the caller may read are bound
// to each project; nil when materials are off or can't be read.
func (t *Tools) projectMaterialCounts(ctx context.Context) map[string]int {
	claims, ok := httpx.FromContext(ctx)
	if !t.materialsOn() || !ok {
		return nil
	}
	ms, err := t.materials.ListMaterials(ctx, claims, MaterialFilter{})
	if err != nil {
		slog.Error("mcp.materials.count", "err", err, "caller", claims.Email)
		return nil
	}
	out := map[string]int{}
	for _, m := range ms {
		for _, p := range m.ProjectIDs {
			out[p]++
		}
	}
	return out
}

// projectMaterialCount is how many documents the caller may read are bound
// to one project — a filtered read, for get_work_task; 0 when materials
// are off or can't be read.
func (t *Tools) projectMaterialCount(ctx context.Context, projectID string) int {
	claims, ok := httpx.FromContext(ctx)
	if !t.materialsOn() || !ok {
		return 0
	}
	ms, err := t.materials.ListMaterials(ctx, claims, MaterialFilter{ProjectID: projectID})
	if err != nil {
		slog.Error("mcp.materials.count", "err", err, "caller", claims.Email)
		return 0
	}
	return len(ms)
}

func (t *Tools) materialCaller(ctx context.Context, key string) (*httpx.Claims, Envelope, bool) {
	e := liveEnvelope(key, TypeMaterial)
	claims, ok := httpx.FromContext(ctx)
	if t.materials == nil || !ok || claims.Email == "" {
		e.Fail(ErrUnavailable, "materials are not wired on this server")
		return nil, e, false
	}
	return claims, e, true
}

func (t *Tools) materialWriteCaller(ctx context.Context, key string) (*httpx.Claims, Envelope, bool) {
	claims, e, ok := t.materialCaller(ctx, key)
	if ok && t.materialWriter == nil {
		e.Fail(ErrUnavailable, "material writes are not wired on this server")
		return nil, e, false
	}
	return claims, e, ok
}

// docIDPattern finds a document id in an id or a link (/wiki/doc/DC…,
// /review/DC…#f-2-1).
var docIDPattern = regexp.MustCompile(`DC[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func materialID(e *Envelope, ref string) (string, bool) {
	id := docIDPattern.FindString(ref)
	if id == "" {
		e.Fail(ErrBadInput, "id is a material id (DC…) or its link; ids come from list_materials")
		return "", false
	}
	return id, true
}

// materialURL is where a person reads the document: a review report on the
// review screen, anything else in the portal.
func (t *Tools) materialURL(m Material) string {
	base := strings.TrimRight(t.baseURL, "/")
	if m.Category == categoryReview {
		return base + "/review/" + m.ID
	}
	return base + "/wiki/doc/" + m.ID
}

// materialProjects names the bound projects the caller can see, sorted.
func materialProjects(m Material, names map[string]string) []string {
	out := make([]string, 0, len(m.ProjectIDs))
	for _, id := range m.ProjectIDs {
		if n := names[id]; n != "" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func (t *Tools) materialRow(m Material, names map[string]string) map[string]any {
	row := map[string]any{"key": m.ID, "title": m.Title, "updatedAt": m.UpdatedAt, "url": t.materialURL(m)}
	if m.Category != "" {
		row["category"] = m.Category
	}
	if ps := materialProjects(m, names); len(ps) > 0 {
		row["projects"] = ps
	}
	if m.Summary != "" {
		row["summary"] = m.Summary
	}
	return row
}

// materialCard fills the envelope with one document's card.
func (t *Tools) materialCard(ctx context.Context, e *Envelope, m Material) {
	e.Key, e.Name = m.ID, m.Title
	e.Meta["url"] = t.materialURL(m)
	e.Meta["updatedAt"] = m.UpdatedAt.UTC().Format(time.RFC3339)
	put := func(k, v string) {
		if v != "" {
			e.Meta[k] = v
		}
	}
	put("category", m.Category)
	put("summary", m.Summary)
	put("status", m.Status)
	put("sourceUrl", m.SourceURL)
	put("projects", strings.Join(materialProjects(m, t.projectNameMap(ctx)), ", "))
}

// materialWritten turns a write's outcome into the envelope: the document as
// it now stands, without its content.
func (t *Tools) materialWritten(ctx context.Context, e Envelope, op string, claims *httpx.Claims, m Material, warnings []string, err error) Envelope {
	if err != nil {
		t.materialFail(&e, claims, op, err)
		return e
	}
	slog.Info("mcp.materials."+op, "document", m.ID, "caller", claims.Email)
	t.materialCard(ctx, &e, m)
	if len(warnings) > 0 {
		e.Defects = append(e.Defects, warnings...)
	}
	return e
}

func (t *Tools) materialFail(e *Envelope, c *httpx.Claims, op string, err error) {
	var we *WriteError
	switch {
	case errors.As(err, &we) && we.Status == http.StatusNotFound:
		e.Fail(ErrNotFound, "no material with this id that you may read; ids come from list_materials")
	case errors.As(err, &we) && we.Status == http.StatusForbidden:
		e.Fail(ErrForbidden, we.Code+": "+we.Message)
	case errors.As(err, &we) && we.Status < http.StatusInternalServerError:
		e.Fail(ErrRejected, we.Code+": "+we.Message)
	default:
		slog.Error("mcp.materials", "op", op, "err", err, "caller", c.Email)
		e.Fail(ErrUnavailable, "document store failed")
	}
}
