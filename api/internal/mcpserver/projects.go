package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Project is the slice of a project the work-task tools need. The source scopes
// the list to the caller: a closed project doesn't exist for anyone outside it.
type Project struct {
	ID       string
	Slug     string // stable handle, the repository name for a product
	Name     string
	Kind     string // product | initiative
	ParentID string // the product an initiative belongs to
	Status   string // active | completed | archived
	// Restricted: closed to its circle and system admins.
	Restricted bool
	Direction  string
}

// ProjectSource lists and reads projects visible to the caller.
type ProjectSource interface {
	ListProjects(ctx context.Context) ([]Project, error)
	GetProject(ctx context.Context, c *httpx.Claims, id string) (ProjectDetail, error)
}

// ProjectDetail selects the fields exposed by get_project from the REST response.
type ProjectDetail struct {
	Project
	Description     string
	Why             string
	SuccessCriteria string
	StartDate       string
	EndDate         string
	Priority        string
	Tags            []string
	Links           []map[string]any
	Responsible     []map[string]any
	Participants    []map[string]any
	Summary         map[string]any
	Initiatives     []Project
}

// GetProject reads one project through GET /projects/{id} as the caller.
func (t *Tools) GetProject(ctx context.Context, project string) Envelope {
	e := liveEnvelope(strings.TrimSpace(project), "project")
	c, ok := httpx.FromContext(ctx)
	if !ok || c.Email == "" || t.projects == nil {
		e.Fail(ErrUnavailable, errNoProjects.Error())
		return e
	}
	ps, err := t.projects.ListProjects(ctx)
	if err != nil {
		e.Fail(ErrUnavailable, "project store read failed")
		return e
	}
	id, err := projectID(ps, e.Key)
	if errors.Is(err, errAmbiguousProject) {
		e.Fail(ErrBadInput, err.Error())
		return e
	}
	if err != nil || id == "" {
		e.Fail(ErrNotFound, "no visible project with this slug or name")
		return e
	}
	p, err := t.projects.GetProject(ctx, c, id)
	if err != nil {
		var we *WriteError
		if errors.As(err, &we) && we.Status == 404 {
			e.Fail(ErrNotFound, "no visible project with this slug or name")
		} else {
			e.Fail(ErrUnavailable, "project store read failed")
		}
		return e
	}
	e.Key, e.Name = p.ID, p.Name
	e.Meta = map[string]string{
		"slug": p.Slug, "kind": p.Kind, "status": p.Status,
		"priority": p.Priority, "restricted": boolStr(p.Restricted),
		"description": p.Description, "why": p.Why, "successCriteria": p.SuccessCriteria,
		"startDate": p.StartDate, "endDate": p.EndDate,
	}
	if parent := projectNames(ps)[p.ParentID]; parent != "" {
		e.Meta["product"], e.Meta["parentId"] = parent, p.ParentID
	}
	e.Sections = map[string][]map[string]any{"summary": {p.Summary}}
	for key, rows := range map[string][]map[string]any{"responsible": p.Responsible, "participants": p.Participants, "links": p.Links} {
		if len(rows) > 0 {
			e.Sections[key] = rows
		}
	}
	for _, tag := range p.Tags {
		e.Sections["tags"] = append(e.Sections["tags"], map[string]any{"tag": tag})
	}
	rows := make([]map[string]any, 0, len(p.Initiatives))
	for _, child := range p.Initiatives {
		rows = append(rows, map[string]any{"key": child.ID, "slug": child.Slug, "name": child.Name, "status": child.Status, "restricted": child.Restricted})
	}
	e.Numbers["initiatives"] = len(rows)
	e.SetList(rows, len(rows))
	return e
}

// ProjectWriter creates projects as the caller, through the REST handler
// (same replay as TaskWriter). A refused call is a *WriteError.
type ProjectWriter interface {
	CreateProject(ctx context.Context, c *httpx.Claims, body map[string]any) (Project, error)
	UpdateProject(ctx context.Context, c *httpx.Claims, id string, body map[string]any) (Project, error)
}

// WithProjects enables list_projects and the project parameter of the
// work-task tools. Nil leaves them answering E-UNAVAILABLE.
func (t *Tools) WithProjects(src ProjectSource) *Tools {
	t.projects = src
	return t
}

// noProject is the project value that detaches a task — "" can't say it,
// the tool schema can't tell an empty string from an omitted field.
const noProject = "none"

var errNoProjects = errors.New("projects are not wired on this server")

// ListProjects is list_projects: active and completed projects, products
// first, each initiative naming its product.
func (t *Tools) ListProjects(ctx context.Context) Envelope {
	e := liveEnvelope("projects", "project")
	if _, ok := httpx.FromContext(ctx); t.projects == nil || !ok {
		e.Fail(ErrUnavailable, errNoProjects.Error())
		return e
	}
	ps, err := t.projects.ListProjects(ctx)
	if err != nil {
		slog.Error("mcp.projects.list", "err", err)
		e.Fail(ErrUnavailable, "project store read failed")
		return e
	}
	names := projectNames(ps)
	materials := t.projectMaterialCounts(ctx)
	rows := make([]map[string]any, 0, len(ps))
	for _, kind := range []string{"product", "initiative"} {
		for _, p := range ps {
			if p.Kind != kind || p.Status == "archived" {
				continue
			}
			row := map[string]any{"key": p.ID, "slug": p.Slug, "name": p.Name, "kind": p.Kind, "status": p.Status}
			if p.Restricted {
				row["restricted"] = true
			}
			if names[p.ParentID] != "" {
				row["product"] = names[p.ParentID]
			}
			if n := materials[p.ID]; n > 0 {
				row["materials"] = n
			}
			rows = append(rows, row)
		}
	}
	e.Numbers["total"] = len(rows)
	e.SetList(rows, len(rows))
	return e
}

// projectNames maps project id → handle (slug, else name): what task rows
// show and what the project parameter takes back.
func projectNames(ps []Project) map[string]string {
	out := make(map[string]string, len(ps))
	for _, p := range ps {
		out[p.ID] = projectHandle(p)
	}
	return out
}

// projectNameMap is every project's name by id, for labelling task rows;
// nil when projects aren't wired or can't be read (rows then go without).
func (t *Tools) projectNameMap(ctx context.Context) map[string]string {
	if t.projects == nil {
		return nil
	}
	ps, err := t.projects.ListProjects(ctx)
	if err != nil {
		slog.Error("mcp.projects.names", "err", err)
		return nil
	}
	return projectNames(ps)
}

// projectClosed reports whether the project with this id is closed.
func (t *Tools) projectClosed(ctx context.Context, id string) bool {
	if t.projects == nil {
		return false
	}
	ps, err := t.projects.ListProjects(ctx)
	if err != nil {
		slog.Error("mcp.projects.closed", "err", err)
		return false
	}
	for _, p := range ps {
		if p.ID == id {
			return p.Restricted
		}
	}
	return false
}

// resolveProject maps a project slug — or, failing that, a name — to its
// id, case-insensitively, archived projects excluded. "none" resolves to ""
// — detach. A miss or an ambiguous name fails with the slugs to pick from.
func (t *Tools) resolveProject(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, noProject) {
		return "", nil
	}
	if t.projects == nil {
		return "", errNoProjects
	}
	ps, err := t.projects.ListProjects(ctx)
	if err != nil {
		return "", errors.New("project store read failed")
	}
	return projectID(ps, name)
}

var errAmbiguousProject = errors.New("several projects match this name; use the slug")

func projectID(ps []Project, name string) (string, error) {
	var hits []Project
	valid := make([]string, 0, len(ps))
	for _, p := range ps {
		if p.Status == "archived" {
			continue
		}
		if p.Slug != "" && strings.EqualFold(p.Slug, name) {
			return p.ID, nil // slugs are unique
		}
		valid = append(valid, projectHandle(p))
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			hits = append(hits, p)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0].ID, nil
	case 0:
		return "", errors.New("no project " + name + "; projects: " + strings.Join(valid, ", "))
	}
	return "", errAmbiguousProject
}

// projectHandle is how a project is named to an agent: its slug, else (a
// project from before slugs) its name.
func projectHandle(p Project) string {
	if p.Slug != "" {
		return p.Slug
	}
	return p.Name
}

// WithProjectWriter enables create_project. Nil leaves it unregistered.
func (t *Tools) WithProjectWriter(w ProjectWriter) *Tools {
	t.projectWriter = w
	return t
}

// CreateProjectIn is the create_project input.
type CreateProjectIn struct {
	Kind            string
	Slug            string
	Name            string
	Product         string
	Description     string
	Why             string
	SuccessCriteria string
	StartDate       string
	EndDate         string
	Links           []ProjectLink
	Tags            []string
	Responsible     []string
	Participants    []string
	Priority        string
	Restricted      bool
}

// UpdateProjectIn is the update_project input: only the fields given change.
type UpdateProjectIn struct {
	Direction       *string
	Mode            *string
	RetireOn        *string
	Name            string
	Description     string
	Why             string
	SuccessCriteria string
	StartDate       string
	EndDate         string
	Product         string
	Tags            []string
	Links           []ProjectLink
	Project         string
	Status          string
	Priority        string
	Responsible     []string
	Participants    []string
	Restricted      *bool
}

// ProjectLink is one labelled URL on a project.
type ProjectLink struct {
	Label string `json:"label,omitempty" jsonschema:"what it is: repo, prod, docs…; empty → the host"`
	URL   string `json:"url" jsonschema:"absolute http(s) URL"`
}

// CreateProject is create_project: a product or an initiative, as the
// caller, through POST /projects.
func (t *Tools) CreateProject(ctx context.Context, in CreateProjectIn) Envelope {
	e := liveEnvelope("new", "project")
	claims, ok := httpx.FromContext(ctx)
	if t.projectWriter == nil || !ok || claims.Email == "" {
		e.Fail(ErrUnavailable, "project writes are not wired on this server")
		return e
	}
	body := map[string]any{
		"kind": strings.TrimSpace(in.Kind),
		"slug": strings.TrimSpace(in.Slug),
		"name": strings.TrimSpace(in.Name),
	}
	if body["name"] == "" {
		body["name"] = body["slug"]
	}
	putStr(body, "description", in.Description)
	putStr(body, "why", in.Why)
	putStr(body, "successCriteria", in.SuccessCriteria)
	putStr(body, "startDate", in.StartDate)
	putStr(body, "endDate", in.EndDate)
	if len(in.Tags) > 0 {
		body["tags"] = in.Tags
	}
	if len(in.Links) > 0 {
		body["links"] = in.Links
	}
	putStr(body, "priority", in.Priority)
	if in.Restricted {
		body["restricted"] = true
	}
	if !t.putProjectPeople(ctx, &e, body, in.Responsible, in.Participants) {
		return e
	}
	if p := strings.TrimSpace(in.Product); p != "" {
		id, err := t.resolveProject(ctx, p)
		if err != nil || id == "" {
			e.Fail(ErrBadInput, "product: "+errText(err, "none is not a product"))
			return e
		}
		body["parentId"] = id
	}
	p, err := t.projectWriter.CreateProject(ctx, claims, body)
	return t.projectWritten(ctx, e, "create", claims, p, err)
}

// UpdateProject patches the named project as the caller through PATCH /projects/{id}.
func (t *Tools) UpdateProject(ctx context.Context, in UpdateProjectIn) Envelope {
	e := liveEnvelope(strings.TrimSpace(in.Project), "project")
	claims, ok := httpx.FromContext(ctx)
	if t.projectWriter == nil || !ok || claims.Email == "" {
		e.Fail(ErrUnavailable, "project writes are not wired on this server")
		return e
	}
	id, err := t.resolveProject(ctx, in.Project)
	if err != nil || id == "" {
		e.Fail(ErrBadInput, "project: "+errText(err, "name a project"))
		return e
	}
	body := map[string]any{}
	for key, value := range map[string]*string{"direction": in.Direction, "mode": in.Mode, "retireOn": in.RetireOn} {
		if value != nil {
			body[key] = *value
		}
	}
	for key, value := range map[string]string{
		"name": in.Name, "description": in.Description, "why": in.Why,
		"successCriteria": in.SuccessCriteria, "startDate": in.StartDate, "endDate": in.EndDate,
	} {
		if strings.EqualFold(strings.TrimSpace(value), noProject) {
			body[key] = ""
		} else {
			putStr(body, key, value)
		}
	}
	if strings.TrimSpace(in.Product) != "" {
		parent, err := t.resolveProject(ctx, in.Product)
		if err != nil {
			e.Fail(ErrBadInput, "product: "+err.Error())
			return e
		}
		body["parentId"] = parent
	}
	if in.Tags != nil {
		body["tags"] = in.Tags
	}
	if in.Links != nil {
		body["links"] = in.Links
	}
	putStr(body, "status", in.Status)
	putStr(body, "priority", in.Priority)
	if in.Restricted != nil {
		body["restricted"] = *in.Restricted
	}
	if !t.putProjectPeople(ctx, &e, body, in.Responsible, in.Participants) {
		return e
	}
	if len(body) == 0 {
		e.Fail(ErrBadInput, "nothing to change: pass at least one field")
		return e
	}
	p, err := t.projectWriter.UpdateProject(ctx, claims, id, body)
	return t.projectWritten(ctx, e, "update", claims, p, err)
}

// putProjectPeople resolves responsible / participants (emails, or names that
// match one person) into the {email, name} pairs the projects API takes.
// Empty lists are left out, so the API keeps its default.
func (t *Tools) putProjectPeople(ctx context.Context, e *Envelope, body map[string]any, responsible, participants []string) bool {
	for _, f := range []struct {
		key  string
		list []string
	}{{"responsible", responsible}, {"participants", participants}} {
		if len(f.list) == 0 {
			continue
		}
		if t.taskWriter == nil {
			e.Fail(ErrUnavailable, "people lookup is not wired on this server; leave "+f.key+" out")
			return false
		}
		people, ok := t.people(ctx, e, f.list)
		if !ok {
			return false
		}
		body[f.key] = people
	}
	return true
}

// projectWritten turns a project write's outcome into the envelope.
func (t *Tools) projectWritten(ctx context.Context, e Envelope, op string, claims *httpx.Claims, p Project, err error) Envelope {
	var we *WriteError
	switch {
	case err == nil:
		slog.Info("mcp.projects."+op, "project", p.ID, "slug", p.Slug, "caller", claims.Email)
		e.Key, e.Name = p.ID, p.Name
		e.Meta = map[string]string{"slug": p.Slug, "kind": p.Kind, "status": p.Status}
		if p.ParentID != "" {
			if parent := projectNames(t.mustList(ctx))[p.ParentID]; parent != "" {
				e.Meta["product"] = parent
			}
		}
	case errors.As(err, &we) && we.Status == 403:
		e.Fail(ErrForbidden, we.Code+": "+we.Message)
	case errors.As(err, &we) && we.Status < 500:
		e.Fail(ErrRejected, we.Code+": "+we.Message)
	default:
		slog.Error("mcp.projects."+op, "err", err, "caller", claims.Email)
		e.Fail(ErrUnavailable, "project store write failed")
	}
	return e
}

// mustList is ListProjects for labels only: empty on error.
func (t *Tools) mustList(ctx context.Context) []Project {
	if t.projects == nil {
		return nil
	}
	ps, _ := t.projects.ListProjects(ctx)
	return ps
}

func errText(err error, fallback string) string {
	if err != nil {
		return err.Error()
	}
	return fallback
}
