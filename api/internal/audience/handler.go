// Package audience answers "who sees this": the groups and people with access to
// a task or project, for the helper in the access block. The rule itself is in
// auth (WhoSeesTask, WhoSeesProject); this package gives it names, and previews
// a choice that hasn't been saved.
package audience

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// accessRestricted is the closed choice of the access block; the others are
// visibility levels.
const accessRestricted = "restricted"

// Org is the view of the org structure this package needs. Satisfied by
// *orgstructure.Resolver through an adapter in cmd/api.
type Org interface {
	UnitOfEmail(email string) string
	HeadedUnitOfEmail(email string) string
	ChiefEmailForUnit(unitID string) string
	UnitName(unitID string) string
	// DepartmentOf is the department a unit belongs to: everyone in it reads
	// the work filed under the unit (auth.InDepartment).
	DepartmentOf(unitID string) string
}

// Directory gives people their names.
type Directory interface {
	NamesByEmail(ctx context.Context) (map[string]string, error)
	// IsAgent reports whether this address is an AI agent's account.
	IsAgent(ctx context.Context, email string) (bool, error)
}

type Handler struct {
	tasks    *tasks.Repo
	projects *projects.Repo
	org      Org
	people   Directory
}

func NewHandler(t *tasks.Repo, p *projects.Repo, org Org, people Directory) *Handler {
	return &Handler{tasks: t, projects: p, org: org, people: people}
}

// Entry is one row of the response.
type Entry struct {
	Kind      auth.AudienceKind `json:"kind"`
	Right     auth.Right        `json:"right"`
	Scope     string            `json:"scope,omitempty"`
	Email     string            `json:"email,omitempty"`
	Name      string            `json:"name,omitempty"`
	Roles     []string          `json:"roles,omitempty"`
	UnitID    string            `json:"unitId,omitempty"`
	UnitName  string            `json:"unitName,omitempty"`
	ChiefName string            `json:"chiefName,omitempty"`
}

type response struct {
	Entries []Entry `json:"entries"`
	// ProjectPeopleLeftOut: the task is closed on its own, and someone in its
	// project's circle can't see it.
	ProjectPeopleLeftOut bool `json:"projectPeopleLeftOut,omitempty"`
}

// validAccess reports whether a is a choice of the access block.
func validAccess(a string) bool { return a == accessRestricted || auth.ValidVisibility(a) }

// accessParam reads ?access=, the unsaved choice to preview. ok is false after
// answering 400; present is false when none was given.
func accessParam(w http.ResponseWriter, r *http.Request) (access string, present, ok bool) {
	q := r.URL.Query()
	if !q.Has("access") {
		return "", false, true
	}
	access = q.Get("access")
	if !validAccess(access) {
		httpx.Error(w, http.StatusBadRequest, "invalid_access", "access must be empty, chiefs, all or restricted", nil)
		return "", false, false
	}
	return access, true, true
}

func applyToTask(t *tasks.Task, access string) {
	t.Restricted = access == accessRestricted
	t.Visibility = ""
	if !t.Restricted {
		t.Visibility = access
	}
}

func applyToProject(p *projects.Project, access string) {
	p.Restricted = access == accessRestricted
	p.Visibility = ""
	if !p.Restricted {
		p.Visibility = access
	}
}

// Task is GET /tasks/{id}/audience: 404 for whoever can't read the task, like
// the task itself.
func (h *Handler) Task(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	t, err := h.tasks.Get(r.Context(), httpx.PathParam(r, "id"))
	if err == nil && !tasks.CanView(claims, t) {
		err = tasks.ErrNotFound
	}
	if httpx.LookupError(w, err, tasks.ErrNotFound, "task") {
		return
	}
	access, present, ok := accessParam(w, r)
	if !ok {
		return
	}
	if present {
		applyToTask(&t, access)
	}
	h.writeTask(w, r, t)
}

type person struct {
	Email string `json:"email"`
}

func taskPeople(in []person) []tasks.Person {
	out := make([]tasks.Person, 0, len(in))
	for _, p := range in {
		out = append(out, tasks.Person{Email: p.Email})
	}
	return out
}

type taskDraft struct {
	Access          string   `json:"access"`
	Responsible     []person `json:"responsible"`
	Participants    []person `json:"participants"`
	Reviewer        *person  `json:"reviewer"`
	UnitID          string   `json:"unitId"`
	LinkedProjectID string   `json:"linkedProjectId"`
}

// TaskDraft is POST /tasks/audience: who would see a task not yet created, with
// the caller as its author. Writes nothing.
func (h *Handler) TaskDraft(w http.ResponseWriter, r *http.Request) {
	var req taskDraft
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if !validAccess(req.Access) {
		httpx.Error(w, http.StatusBadRequest, "invalid_access", "access must be empty, chiefs, all or restricted", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	responsible := taskPeople(req.Responsible)
	t := tasks.Task{
		CreatedBy:    claims.Email,
		Responsible:  responsible,
		Participants: taskPeople(req.Participants),
		UnitID:       strings.TrimSpace(req.UnitID),
	}
	if t.UnitID == "" {
		t.UnitID = tasks.DefaultUnit(h.org, claims.Email, responsible)
	}
	applyToTask(&t, req.Access)
	if id := strings.TrimSpace(req.LinkedProjectID); id != "" {
		p, err := h.projects.Get(r.Context(), id)
		// A closed project the caller is outside of answers like a missing one.
		if errors.Is(err, projects.ErrNotFound) || (err == nil && !projects.CanView(claims, p)) {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_project", "project not found", nil)
			return
		}
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "project lookup failed", nil)
			return
		}
		access := p.Access()
		t.LinkedProjectID = id
		t.ProjectVisibility, t.ProjectRestricted, t.ProjectPeople, t.ProjectLeads = access.Visibility, access.Restricted, access.People, access.Leads
		if strings.TrimSpace(req.UnitID) == "" && p.OwnerUnitID != "" {
			t.UnitID = p.OwnerUnitID
		}
	}
	// The reviewer a create would pick, under the access and project just applied.
	if req.Reviewer != nil {
		t.Reviewer = &tasks.Person{Email: req.Reviewer.Email}
	} else {
		t.Reviewer = tasks.DefaultReviewer(claims.Email, claims.Name, nil, responsible,
			h.reviewerOrg(claims).Within(t.Restricted, t.ProjectRestricted, t.ProjectPeople))
	}
	h.writeTask(w, r, t)
}

// Project is GET /projects/{id}/audience: 404 for whoever can't read the project.
func (h *Handler) Project(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	p, err := h.projects.Get(r.Context(), httpx.PathParam(r, "id"))
	if err == nil && !projects.CanView(claims, p) {
		err = projects.ErrNotFound
	}
	if httpx.LookupError(w, err, projects.ErrNotFound, "project") {
		return
	}
	access, present, ok := accessParam(w, r)
	if !ok {
		return
	}
	if present {
		applyToProject(&p, access)
	}
	h.write(w, r, auth.WhoSeesProject(p.Zone(), p.Visibility))
}

type projectDraft struct {
	Access       string   `json:"access"`
	Responsible  []person `json:"responsible"`
	Participants []person `json:"participants"`
	OwnerUnitID  string   `json:"ownerUnitId"`
}

// ProjectDraft is POST /projects/audience: who would see a project not yet
// created, with the caller as its author. Writes nothing.
func (h *Handler) ProjectDraft(w http.ResponseWriter, r *http.Request) {
	var req projectDraft
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	if !validAccess(req.Access) {
		httpx.Error(w, http.StatusBadRequest, "invalid_access", "access must be empty, chiefs, all or restricted", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	p := projects.Project{CreatedBy: claims.Email, OwnerUnitID: strings.TrimSpace(req.OwnerUnitID)}
	for _, x := range req.Responsible {
		p.Responsible = append(p.Responsible, projects.Person{Email: x.Email})
	}
	for _, x := range req.Participants {
		p.Participants = append(p.Participants, projects.Person{Email: x.Email})
	}
	if p.OwnerUnitID == "" {
		p.OwnerUnitID = tasks.DefaultUnit(h.org, claims.Email, taskPeople(req.Responsible))
	}
	applyToProject(&p, req.Access)
	h.write(w, r, auth.WhoSeesProject(p.Zone(), p.Visibility))
}

func (h *Handler) isChief(email string) bool {
	return h.org != nil && h.org.HeadedUnitOfEmail(email) != ""
}

func (h *Handler) writeTask(w http.ResponseWriter, r *http.Request, t tasks.Task) {
	z := tasks.Zone(t)
	agent, err := h.people.IsAgent(r.Context(), t.CreatedBy)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "people lookup failed", nil)
		return
	}
	entries := auth.WhoSeesTask(z, h.isChief, func(string) bool { return agent })
	rows, ok := h.named(w, r, entries)
	if ok {
		httpx.JSON(w, http.StatusOK, response{Entries: rows, ProjectPeopleLeftOut: auth.ProjectPeopleLeftOut(z, entries)})
	}
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, entries []auth.AudienceEntry) {
	if rows, ok := h.named(w, r, entries); ok {
		httpx.JSON(w, http.StatusOK, response{Entries: rows})
	}
}

// reviewerOrg is the caller's tasks.ReviewerOrg, so the preview names the
// reviewer a create would.
func (h *Handler) reviewerOrg(c *httpx.Claims) tasks.ReviewerOrg {
	if h.org == nil {
		return tasks.ReviewerOrg{}
	}
	return tasks.ClaimsReviewerOrg(c, h.org)
}

// named gives the entries their names; ok is false after answering 500. A person
// with no account keeps their address: the list must still say they have access.
func (h *Handler) named(w http.ResponseWriter, r *http.Request, entries []auth.AudienceEntry) ([]Entry, bool) {
	names, err := h.people.NamesByEmail(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "people lookup failed", nil)
		return nil, false
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		row := Entry{Kind: e.Kind, Right: e.Right, Scope: e.Scope, Email: e.Email, Roles: e.Roles, UnitID: e.UnitID}
		row.Name = names[strings.ToLower(e.Email)]
		if e.UnitID != "" && h.org != nil {
			row.UnitName = h.org.UnitName(e.UnitID)
			// "Everyone in the unit" is everyone in its department.
			if dept := h.org.DepartmentOf(e.UnitID); e.Kind == auth.AudUnit && dept != "" {
				row.UnitName = h.org.UnitName(dept)
			}
			if e.Kind == auth.AudUnitChiefs {
				row.ChiefName = names[strings.ToLower(h.org.ChiefEmailForUnit(e.UnitID))]
			}
		}
		out = append(out, row)
	}
	return out, true
}
