package projects

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/realtime"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Broadcaster is the subset of realtime.Hub the handler uses.
type Broadcaster interface {
	Broadcast(typ string, payload any)
	BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool)
}

// TaskReader is the slice of tasks.Repo the handler reaches for to
// count and page a project's tasks and clear back-references when a
// project is deleted. Declared as an interface so the projects
// package doesn't pull the whole tasks package's surface area.
type TaskReader interface {
	ConflictTasks(ctx context.Context, q tasks.Query) ([]tasks.Task, error)
	ListByProjectID(ctx context.Context, projectID string) ([]tasks.Task, error)
	Page(ctx context.Context, q tasks.Query, p tasks.ListPage) (tasks.TaskPage[tasks.Task], error)
	Tally(ctx context.Context, q tasks.Query, now time.Time) (tasks.Tally, error)
	ProjectTallies(ctx context.Context, q tasks.Query, now time.Time) (map[string]tasks.Tally, error)
	MatchingIDs(ctx context.Context, q tasks.Query) ([]string, error)
	ClearProjectID(ctx context.Context, projectID string, keepClosed bool) error
	SetProjectAccess(ctx context.Context, projectID string, a tasks.ProjectAccess) error
}

type Handler struct {
	workload workloadEmails
	loc      *time.Location
	repo     *Repo
	tasks    TaskReader
	bus      Broadcaster
	org      tasks.UnitLookup // nil-safe; without it units are not resolved
	// tree scopes the project's task list as GET /tasks does
	// (tasks.VisibilityFor); nil narrows it to what the token grants.
	tree tasks.OrgTree
	docs DocumentUnlinker // nil-safe; without it documents keep a deleted project's id
}

// DocumentUnlinker drops a deleted project from the documents bound to it.
type DocumentUnlinker interface {
	PullProject(ctx context.Context, projectID string) error
}

// WithDocuments supplies the document portal, so deleting a project unbinds
// its materials. The documents themselves stay.
func (h *Handler) WithDocuments(d DocumentUnlinker) *Handler {
	h.docs = d
	return h
}

// WithOrgTree supplies the org structure: default units, the assignment
// rule for responsible people, and who heads a project's department.
func (h *Handler) WithOrgTree(org tasks.UnitLookup) *Handler {
	h.org = org
	h.tree, _ = org.(tasks.OrgTree)
	return h
}

// CanEdit reports whether the caller may change a project: its responsible, an
// admin, or the chief over its department (not of a closed project).
func CanEdit(c *httpx.Claims, p Project) bool { return auth.CanEditProject(c, p.Zone()) }

// CanView reports whether the caller may read a project at all.
func CanView(c *httpx.Claims, p Project) bool { return auth.CanViewProject(c, p.Zone()) }

func NewHandler(repo *Repo, t TaskReader, bus Broadcaster) *Handler {
	return &Handler{repo: repo, tasks: t, bus: bus}
}

// Realtime event names — kept here next to the package that emits
// them so renaming the package doesn't strand them in realtime/.
const (
	EventProjectCreated = "project.created"
	EventProjectUpdated = "project.updated"
	EventProjectDeleted = "project.deleted"
	// EventProjectMap carries nothing: relations or decisions changed, read the
	// map again.
	EventProjectMap = "project.map"
)

// broadcastProject ships a project only to those who may read it: the payload
// is the whole document.
func (h *Handler) broadcastProject(typ string, p Project) {
	if h.bus != nil {
		h.bus.BroadcastWhere(typ, p, func(c *httpx.Claims) bool { return CanView(c, p) })
	}
}

// broadcastAccessMoved tells everyone a project's readers just changed: anyone
// who can no longer read it drops it, and all clients refetch their scoped task
// lists, since nobody gets a task event for a task they lost or gained.
func (h *Handler) broadcastAccessMoved(p Project) {
	if h.bus == nil {
		return
	}
	h.bus.BroadcastWhere(EventProjectDeleted, map[string]string{"id": p.ID},
		func(c *httpx.Claims) bool { return !CanView(c, p) })
	h.bus.Broadcast(realtime.EventTasksReload, nil)
}

// SyncTaskAccess stamps every project's access onto its tasks. Run at boot: it
// backfills tasks written before they carried it, and is idempotent. Returns the
// number of projects synced.
func SyncTaskAccess(ctx context.Context, repo *Repo, t TaskReader) (int, error) {
	ps, err := repo.List(ctx)
	if err != nil {
		return 0, err
	}
	for i, p := range ps {
		if err := t.SetProjectAccess(ctx, p.ID, p.Access()); err != nil {
			return i, err
		}
	}
	return len(ps), nil
}

// ---------- List ----------

// List returns every project. Filtering (active / completed /
// archived) happens client-side — the dataset is small and the
// frontend wants to render counts per status without a second query.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	ps, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "list failed", nil)
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	ps, err = h.withMilestones(r.Context(), claims, visibleTo(claims, ps))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "milestone tasks failed", nil)
		return
	}
	if r.URL.Query().Get("progress") != "1" || len(ps) == 0 {
		httpx.JSON(w, http.StatusOK, ps)
		return
	}
	q := tasks.Query{Visibility: tasks.VisibilityFor(claims, h.tree)}
	for _, p := range ps {
		q.LinkedProjectIDs = append(q.LinkedProjectIDs, p.ID)
	}
	counts, err := h.tasks.ProjectTallies(r.Context(), q, nowUTC())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "project tally failed", nil)
		return
	}
	type card struct {
		Project
		CompletionPct *float64 `json:"completionPct,omitempty"`
	}
	cards := make([]card, len(ps))
	for i, p := range ps {
		cards[i].Project = p
		if t := counts[p.ID]; t.Total > 0 {
			s := summaryOf(t)
			cards[i].CompletionPct = &s.CompletionPct
		}
	}
	httpx.JSON(w, http.StatusOK, cards)
}

// visibleTo keeps the projects the caller may read. Non-nil, so an empty result
// encodes as [].
func visibleTo(c *httpx.Claims, ps []Project) []Project {
	out := make([]Project, 0, len(ps))
	for _, p := range ps {
		if CanView(c, p) {
			out = append(out, p)
		}
	}
	return out
}

// ---------- Create ----------

// createReq accepts dates as strings rather than *time.Time because
// the frontend's <input type="date"> binding serialises a bare
// "YYYY-MM-DD", which Go's stdlib json.Unmarshal refuses for
// *time.Time (it wants RFC3339). parseProjectDate accepts both
// shapes plus the empty string (= no date).
type createReq struct {
	Name string `json:"name"`
	// Slug — required; see Project.Slug.
	Slug string `json:"slug"`
	// Kind — product | initiative (default). ParentID — the product an
	// initiative belongs to. Links — see Project.Links.
	Kind            string `json:"kind"`
	ParentID        string `json:"parentId"`
	Links           []Link `json:"links"`
	Description     string `json:"description"`
	Why             string `json:"why"`
	SuccessCriteria string `json:"successCriteria"`
	StartDate       string `json:"startDate"`
	EndDate         string `json:"endDate"`
	Department      string `json:"department"`
	// OwnerUnitID — the department (Project.OwnerUnitID); omit for the
	// default (tasks.DefaultUnit).
	OwnerUnitID   string         `json:"ownerUnitId"`
	Responsible   []Person       `json:"responsible"`
	Participants  []Person       `json:"participants"`
	Tags          []string       `json:"tags"`
	KPIBonus      float64        `json:"kpiBonus"`
	TargetMetrics []TargetMetric `json:"targetMetrics"`
	Priority      string         `json:"priority"`
	// Color — one of tasks.Colors, or omitted for unmarked (Project.Color).
	Color        string `json:"color"`
	ProcessMacro string `json:"processMacro"`
	ProcessName  string `json:"processName"`
	// Visibility — see Project.Visibility. Dropped when Restricted.
	Visibility string `json:"visibility"`
	// Restricted — see Project.Restricted.
	Restricted bool `json:"restricted"`
	// Direction, Mode, RetireOn — see Project.
	Direction string `json:"direction"`
	Mode      string `json:"mode"`
	RetireOn  string `json:"retireOn"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req createReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_name", "name required", nil)
		return
	}
	slug := strings.TrimSpace(req.Slug)
	if slug == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "missing_slug", "slug required: the repository name for a product, a short handle for an initiative", nil)
		return
	}
	if !validSlug(slug) {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_slug", "slug: letters, digits, . _ -, starting with a letter or digit, up to 100", nil)
		return
	}
	if _, err := h.repo.GetBySlug(r.Context(), slug); err == nil {
		httpx.Error(w, http.StatusConflict, "slug_taken", "another project already has slug "+slug, nil)
		return
	} else if !errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "slug lookup failed", nil)
		return
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = KindInitiative
	}
	if !ValidKind(kind) {
		httpx.Error(w, http.StatusBadRequest, "invalid_kind", "kind must be product|initiative", nil)
		return
	}
	parentID := strings.TrimSpace(req.ParentID)
	if kind == KindProduct {
		sent := map[string]bool{
			"startDate": strings.TrimSpace(req.StartDate) != "", "endDate": strings.TrimSpace(req.EndDate) != "",
			"successCriteria": strings.TrimSpace(req.SuccessCriteria) != "", "kpiBonus": req.KPIBonus != 0,
			"targetMetrics": len(req.TargetMetrics) > 0, "parentId": parentID != "",
		}
		for _, f := range initiativeOnly {
			if sent[f] {
				httpx.Error(w, http.StatusUnprocessableEntity, "not_for_product", f+" is for initiatives; a product has none", nil)
				return
			}
		}
	}
	links, err := cleanLinks(req.Links)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_link", err.Error(), nil)
		return
	}
	priority := req.Priority
	if priority == "" {
		priority = PriorityMedium
	}
	if !ValidPriority(priority) {
		httpx.Error(w, http.StatusBadRequest, "invalid_priority", "bad priority value", nil)
		return
	}
	color := strings.TrimSpace(req.Color)
	if color != "" && !tasks.ValidColor(color) {
		httpx.Error(w, http.StatusBadRequest, "invalid_color", "bad colour value", nil)
		return
	}
	start, err := parseProjectDate(req.StartDate)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_start_date", err.Error(), nil)
		return
	}
	end, err := parseProjectDate(req.EndDate)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_end_date", err.Error(), nil)
		return
	}
	if start != nil && end != nil && end.Before(*start) {
		httpx.Error(w, http.StatusUnprocessableEntity, "end_before_start",
			"end date must be on or after start date", nil)
		return
	}
	plan, ok := applyPlan(w, Project{}, &req.Direction, &req.Mode, &req.RetireOn)
	if !ok {
		return
	}
	newID := "pj" + uuid.NewString()
	claims, _ := httpx.FromContext(r.Context())
	parent, err := h.checkParent(r.Context(), claims, newID, parentID)
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_parent", err.Error(), nil)
		return
	}
	// An initiative born inside a closed product is closed from the start.
	restricted := req.Restricted || parent.Restricted
	if restricted {
		req.Visibility = ""
	}
	// KPI bonus is managers-only (same rule as tasks). Reject rather than
	// silently drop so the UI can explain the rejection.
	if req.KPIBonus > 0 && !auth.IsChief(claims) && !auth.IsSystemAdmin(claims) {
		httpx.Error(w, http.StatusForbidden, "kpi_bonus_forbidden",
			"only managers can attach a KPI bonus", nil)
		return
	}
	responsible := cleanPeople(req.Responsible)
	if len(responsible) == 0 {
		responsible = []Person{{Email: claims.Email, Name: claims.Name}}
	}
	// Leading a project is work put on someone: the task assignment rule.
	if !tasks.Assignable(claims, h.org, toTaskPeople(responsible), nil) {
		httpx.Error(w, http.StatusForbidden, "assign_forbidden",
			"only an admin or a chief over their unit can make someone else responsible", nil)
		return
	}
	if !auth.ValidVisibility(req.Visibility) {
		httpx.Error(w, http.StatusBadRequest, "invalid_visibility", "visibility must be empty, chiefs or all", nil)
		return
	}
	unit := strings.TrimSpace(req.OwnerUnitID)
	if unit != "" && !tasks.CanRouteTo(claims, h.org, unit) {
		httpx.Error(w, http.StatusForbidden, "route_forbidden",
			"only an admin or a chief can file a project under a department", nil)
		return
	}
	if unit == "" {
		unit = tasks.DefaultUnit(h.org, claims.Email, toTaskPeople(responsible))
	}
	now := nowUTC()
	p := Project{
		ID:              newID,
		Slug:            slug,
		SlugKey:         slugKey(slug),
		Name:            name,
		Kind:            kind,
		ParentID:        parentID,
		Links:           links,
		Description:     strings.TrimSpace(req.Description),
		Why:             strings.TrimSpace(req.Why),
		SuccessCriteria: strings.TrimSpace(req.SuccessCriteria),
		StartDate:       start,
		EndDate:         end,
		Department:      strings.TrimSpace(req.Department),
		OwnerUnitID:     unit,
		Visibility:      req.Visibility,
		Restricted:      restricted,
		Responsible:     responsible,
		Participants:    cleanPeople(req.Participants),
		Tags:            cleanTags(req.Tags),
		Priority:        priority,
		Color:           color,
		ProcessMacro:    strings.TrimSpace(req.ProcessMacro),
		ProcessName:     strings.TrimSpace(req.ProcessName),
		KPIBonus:        req.KPIBonus,
		TargetMetrics:   cleanTargetMetrics(req.TargetMetrics),
		Direction:       plan.Direction,
		Mode:            plan.Mode,
		RetireOn:        plan.RetireOn,
		Status:          StatusActive,
		CreatedBy:       claims.Email,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := h.repo.Insert(r.Context(), p); err != nil {
		if mongo.IsDuplicateKeyError(err) { // lost a race with another create
			httpx.Error(w, http.StatusConflict, "slug_taken", "another project already has slug "+slug, nil)
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "db_error", "insert failed", nil)
		return
	}
	h.broadcastProject(EventProjectCreated, p)
	httpx.JSON(w, http.StatusCreated, p)
}

// parseProjectDate accepts the lightweight inputs the frontend
// produces: "YYYY-MM-DD" (the natural <input type="date"> shape),
// the empty string (= clear / no date), or a full RFC3339 timestamp
// for API callers that already format properly. Returns nil for
// empty input so Mongo stores `null` and the cleared-field
// semantics are preserved end-to-end. Mirrors users.parseHRDate.
func parseProjectDate(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return &t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return &t, nil
	}
	return nil, errors.New("expected YYYY-MM-DD or RFC3339")
}

// ---------- Get ----------

// detail is the GET /projects/:id response — project metadata plus a
// summary of the tasks the caller may read. The tasks themselves are paged
// by GET /projects/:id/tasks.
type detail struct {
	Project
	Summary summary `json:"summary"`
	// Initiatives — a product's initiatives (products only).
	Initiatives []Project `json:"initiatives,omitempty"`
}

type summary struct {
	Total           int        `json:"total"`
	Done            int        `json:"done"`
	Archived        int        `json:"archived"`
	Overdue         int        `json:"overdue"`
	Blocked         int        `json:"blocked"`
	CompletionPct   float64    `json:"completionPct"`             // 0..1, 0 when total==0
	NearestDeadline *time.Time `json:"nearestDeadline,omitempty"` // among non-done tasks
}

// taskQuery is the project's tasks as the caller may read them: an open
// project is read by everyone, its tasks are not (tasks.CanView, as a filter).
func (h *Handler) taskQuery(c *httpx.Claims, projectID string) tasks.Query {
	return tasks.Query{LinkedProjectID: projectID, Visibility: tasks.VisibilityFor(c, h.tree)}
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	claims, _ := httpx.FromContext(r.Context())
	p, ok := h.visibleProject(w, r, claims, id)
	if !ok {
		return
	}
	if p, ok = h.withOwnMilestones(w, r, claims, p); !ok {
		return
	}
	t, err := h.tasks.Tally(r.Context(), h.taskQuery(claims, id), nowUTC())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "task summary failed", nil)
		return
	}
	d := detail{
		Project: p,
		Summary: summaryOf(t),
	}
	if p.Kind == KindProduct {
		children, err := h.repo.Children(r.Context(), p.ID)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "initiative list failed", nil)
			return
		}
		d.Initiatives, err = h.withMilestones(r.Context(), claims, visibleTo(claims, children))
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "milestone tasks failed", nil)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, d)
}

// Tasks handles GET /projects/:id/tasks?state=active|closed&offset=&limit= —
// one page of the project's tasks the caller may read, and the total of that
// half.
func (h *Handler) Tasks(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	claims, _ := httpx.FromContext(r.Context())
	pg, err := tasks.ParseListPage(r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_page", err.Error(), nil)
		return
	}
	if _, ok := h.visibleProject(w, r, claims, id); !ok {
		return
	}
	page, err := h.tasks.Page(r.Context(), h.taskQuery(claims, id), pg)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "task list failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, page)
}

// visibleProject loads a project for the caller and answers 404 when it doesn't
// exist or is closed to them, so a closed project's id can't be probed.
func (h *Handler) visibleProject(w http.ResponseWriter, r *http.Request, c *httpx.Claims, id string) (Project, bool) {
	p, err := h.repo.Get(r.Context(), id)
	if err == nil && !CanView(c, p) {
		err = ErrNotFound
	}
	if httpx.LookupError(w, err, ErrNotFound, "project") {
		return Project{}, false
	}
	return p, true
}

func summaryOf(t tasks.Tally) summary {
	s := summary{
		Total:           t.Total,
		Done:            t.Closed,
		Archived:        t.Archived,
		Overdue:         t.Overdue,
		Blocked:         t.Blocked,
		NearestDeadline: t.NearestDeadline,
	}
	if s.Total > 0 {
		s.CompletionPct = float64(s.Done) / float64(s.Total)
	}
	return s
}

// ---------- Patch ----------

// patchReq uses *string for the date fields so the frontend can:
//   - omit the key entirely → no-op,
//   - send "" → clear,
//   - send "YYYY-MM-DD" or RFC3339 → set.
//
// Same pattern as users.patchReq for BirthDate / HireDate.
type patchReq struct {
	Name *string `json:"name"`
	// Slug is accepted only to be refused: it never changes after create.
	Slug *string `json:"slug"`
	// Kind — switch product ⇄ initiative. Becoming a product clears the
	// initiative-only fields; a product with initiatives can't become one.
	Kind *string `json:"kind"`
	// ParentID — "" detaches the initiative from its product.
	ParentID        *string   `json:"parentId"`
	Links           *[]Link   `json:"links"`
	Description     *string   `json:"description"`
	Why             *string   `json:"why"`
	SuccessCriteria *string   `json:"successCriteria"`
	StartDate       *string   `json:"startDate"`
	EndDate         *string   `json:"endDate"`
	Status          *string   `json:"status"`
	Department      *string   `json:"department"`
	OwnerUnitID     *string   `json:"ownerUnitId"`
	Responsible     *[]Person `json:"responsible"`
	Participants    *[]Person `json:"participants"`
	Tags            *[]string `json:"tags"`
	KPIBonus        *float64  `json:"kpiBonus"`
	// TargetMetrics — pointer-to-slice so we can distinguish omit (no-op)
	// from [] (clear) from set.
	TargetMetrics *[]TargetMetric `json:"targetMetrics"`
	Priority      *string         `json:"priority"`
	// Color — one of tasks.Colors, or "" to clear the mark (Project.Color).
	Color        *string `json:"color"`
	ProcessMacro *string `json:"processMacro"`
	ProcessName  *string `json:"processName"`
	// Visibility — creator or admin only, like a task's.
	Visibility *string `json:"visibility"`
	// Restricted — close or open the project; creator or admin only.
	Restricted *bool `json:"restricted"`
	// Direction and Mode — "" clears. RetireOn — only while the mode is
	// retiring; any other mode clears it.
	Direction *string `json:"direction"`
	Mode      *string `json:"mode"`
	RetireOn  *string `json:"retireOn"`
}

func (h *Handler) Patch(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	var req patchReq
	if !httpx.ReadJSON(w, r, &req) {
		return
	}
	claims, _ := httpx.FromContext(r.Context())
	cur, ok := h.visibleProject(w, r, claims, id)
	if !ok {
		return
	}
	if !CanEdit(claims, cur) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the creator, a system admin or the chief of its department can edit this project", nil)
		return
	}

	if req.Slug != nil && strings.TrimSpace(*req.Slug) != cur.Slug {
		httpx.Error(w, http.StatusUnprocessableEntity, "slug_immutable", "a project's slug can't change after it is created", nil)
		return
	}
	set := bson.M{"updated_at": nowUTC()}
	kind := cur.Kind
	if req.Kind != nil {
		kind = strings.TrimSpace(*req.Kind)
		if !ValidKind(kind) {
			httpx.Error(w, http.StatusBadRequest, "invalid_kind", "kind must be product|initiative", nil)
			return
		}
		set["kind"] = kind
	}
	if kind == KindProduct {
		sent := map[string]bool{
			"startDate":       req.StartDate != nil && strings.TrimSpace(*req.StartDate) != "",
			"endDate":         req.EndDate != nil && strings.TrimSpace(*req.EndDate) != "",
			"successCriteria": req.SuccessCriteria != nil && strings.TrimSpace(*req.SuccessCriteria) != "",
			"kpiBonus":        req.KPIBonus != nil && *req.KPIBonus != 0,
			"targetMetrics":   req.TargetMetrics != nil && len(*req.TargetMetrics) > 0,
			"parentId":        req.ParentID != nil && strings.TrimSpace(*req.ParentID) != "",
		}
		for _, f := range initiativeOnly {
			if sent[f] {
				httpx.Error(w, http.StatusUnprocessableEntity, "not_for_product", f+" is for initiatives; a product has none", nil)
				return
			}
		}
	}
	if kind != cur.Kind && kind == KindProduct {
		// Becoming a product: drop what a product doesn't have, and a
		// completed status, which a product can't hold.
		for _, f := range initiativeOnlyBSON {
			set[f] = nil
		}
		if cur.Status == StatusCompleted && req.Status == nil {
			set["status"] = StatusActive
		}
	}
	if kind != cur.Kind && cur.Kind == KindProduct {
		n, err := h.repo.CountChildren(r.Context(), id)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "initiative count failed", nil)
			return
		}
		if n > 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "product_has_initiatives",
				"move or detach this product's initiatives first", nil)
			return
		}
	}
	// The product this initiative will sit in after the patch, for the closed
	// rule below.
	next := cur
	if req.ParentID != nil {
		parentID := strings.TrimSpace(*req.ParentID)
		if _, err := h.checkParent(r.Context(), claims, id, parentID); err != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_parent", err.Error(), nil)
			return
		}
		set["parent_id"] = parentID
		next.ParentID = parentID
	}
	if kind == KindProduct {
		next.ParentID = ""
	}
	if req.Links != nil {
		links, err := cleanLinks(*req.Links)
		if err != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_link", err.Error(), nil)
			return
		}
		set["links"] = links
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_name", "name required", nil)
			return
		}
		set["name"] = name
	}
	if req.Description != nil {
		set["description"] = strings.TrimSpace(*req.Description)
	}
	if req.Why != nil {
		set["why"] = strings.TrimSpace(*req.Why)
	}
	if req.SuccessCriteria != nil {
		set["success_criteria"] = strings.TrimSpace(*req.SuccessCriteria)
	}
	// The form sends its people on every save, so only a real change counts.
	if (req.Responsible != nil && !samePeople(*req.Responsible, cur.Responsible)) ||
		(req.Participants != nil && !samePeople(*req.Participants, cur.Participants)) {
		if !auth.CanLeadProject(claims, cur.Zone()) {
			httpx.Error(w, http.StatusForbidden, "forbidden",
				"only the responsible or an admin can change who leads a project or takes part in it", nil)
			return
		}
	}
	if req.Responsible != nil {
		people := cleanPeople(*req.Responsible)
		if len(people) == 0 && len(cur.Responsible) > 0 {
			httpx.Error(w, http.StatusUnprocessableEntity, "missing_responsible",
				"a project needs at least one responsible person", nil)
			return
		}
		// People already leading it are not re-checked, as on tasks.
		if !tasks.Assignable(claims, h.org, toTaskPeople(people), toTaskPeople(cur.Responsible)) {
			httpx.Error(w, http.StatusForbidden, "assign_forbidden",
				"only an admin or a chief over their unit can make someone else responsible", nil)
			return
		}
		set["responsible"] = people
		next.Responsible = people
	}
	if req.OwnerUnitID != nil {
		unit := strings.TrimSpace(*req.OwnerUnitID)
		if unit != cur.OwnerUnitID {
			if !tasks.CanRouteTo(claims, h.org, unit) {
				httpx.Error(w, http.StatusForbidden, "route_forbidden",
					"only an admin or a chief can file a project under a department", nil)
				return
			}
			set["owner_unit_id"] = unit
		}
	}
	if req.Participants != nil {
		people := cleanPeople(*req.Participants)
		set["participants"] = people
		next.Participants = people
	}
	visibilityMoved := req.Visibility != nil && *req.Visibility != cur.Visibility
	restrictedMoved := req.Restricted != nil && *req.Restricted != cur.Restricted
	if (visibilityMoved || restrictedMoved) && !auth.CanLeadProject(claims, cur.Zone()) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible or an admin can change who sees a project", nil)
		return
	}
	if visibilityMoved {
		if !auth.ValidVisibility(*req.Visibility) {
			httpx.Error(w, http.StatusBadRequest, "invalid_visibility", "visibility must be empty, chiefs or all", nil)
			return
		}
		next.Visibility = *req.Visibility
		set["visibility"] = next.Visibility
	}
	if restrictedMoved {
		next.Restricted = *req.Restricted
		set["restricted"] = next.Restricted
	}
	// A closed project has a circle, not a level.
	if next.Restricted && next.Visibility != "" {
		next.Visibility = ""
		set["visibility"] = ""
	}
	// An initiative can't stand open inside a closed product.
	if !next.Restricted && next.ParentID != "" && (req.ParentID != nil || restrictedMoved) {
		parent, err := h.repo.Get(r.Context(), next.ParentID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "parent lookup failed", nil)
			return
		}
		if err == nil && parent.Restricted {
			httpx.Error(w, http.StatusUnprocessableEntity, "parent_restricted",
				"an initiative inside a closed product is closed too", nil)
			return
		}
	}
	// What this patch closes along with the project: a product's open initiatives.
	var closing []Project
	if restrictedMoved && next.Restricted && kind == KindProduct {
		children, err := h.repo.Children(r.Context(), id)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "initiative list failed", nil)
			return
		}
		for _, child := range children {
			if !child.Restricted {
				child.Restricted, child.Visibility = true, ""
				closing = append(closing, child)
			}
		}
	}
	// Nobody may be left named on a live task of a closed project they can't open.
	if next.Restricted && (restrictedMoved || req.Responsible != nil || req.Participants != nil) {
		for _, p := range append([]Project{next}, closing...) {
			ts, err := h.tasks.ListByProjectID(r.Context(), p.ID)
			if err != nil {
				httpx.Error(w, http.StatusInternalServerError, "db_error", "task list failed", nil)
				return
			}
			if out := tasks.PeopleOutsideCircle(ts, p.Zone().Circle()); len(out) > 0 {
				tasks.WritePeopleOutside(w, out)
				return
			}
		}
	}
	if req.Tags != nil {
		set["tags"] = cleanTags(*req.Tags)
	}
	if req.KPIBonus != nil {
		if *req.KPIBonus > 0 && !auth.IsChief(claims) && !auth.IsSystemAdmin(claims) {
			httpx.Error(w, http.StatusForbidden, "kpi_bonus_forbidden",
				"only managers can attach a KPI bonus", nil)
			return
		}
		set["kpi_bonus"] = *req.KPIBonus
	}
	if req.Priority != nil {
		if !ValidPriority(*req.Priority) {
			httpx.Error(w, http.StatusBadRequest, "invalid_priority", "bad priority value", nil)
			return
		}
		set["priority"] = *req.Priority
	}
	if req.Color != nil {
		v := strings.TrimSpace(*req.Color)
		if v != "" && !tasks.ValidColor(v) {
			httpx.Error(w, http.StatusBadRequest, "invalid_color", "bad colour value", nil)
			return
		}
		set["color"] = v
	}
	if req.ProcessMacro != nil {
		set["process_macro"] = strings.TrimSpace(*req.ProcessMacro)
	}
	if req.ProcessName != nil {
		set["process_name"] = strings.TrimSpace(*req.ProcessName)
	}
	if req.TargetMetrics != nil {
		set["target_metrics"] = cleanTargetMetrics(*req.TargetMetrics)
	}
	// Patched dates go through parseProjectDate. A pointer to an
	// empty string is interpreted as "clear" — we write Mongo null
	// rather than the empty string so reads return a clean nil
	// *time.Time on the wire. nil/"" → null; valid date → time.Time.
	var effStart, effEnd *time.Time
	effStart = cur.StartDate
	effEnd = cur.EndDate
	if req.StartDate != nil {
		v, err := parseProjectDate(*req.StartDate)
		if err != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_start_date", err.Error(), nil)
			return
		}
		set["start_date"] = v // nil clears
		effStart = v
	}
	if req.EndDate != nil {
		v, err := parseProjectDate(*req.EndDate)
		if err != nil {
			httpx.Error(w, http.StatusUnprocessableEntity, "invalid_end_date", err.Error(), nil)
			return
		}
		set["end_date"] = v
		effEnd = v
	}
	if req.Status != nil {
		if !ValidStatusFor(kind, *req.Status) {
			httpx.Error(w, http.StatusBadRequest, "invalid_status",
				"status must be active|completed|archived (a product: active|archived)", nil)
			return
		}
		set["status"] = *req.Status
	}
	if req.Direction != nil || req.Mode != nil || req.RetireOn != nil {
		plan, ok := applyPlan(w, cur, req.Direction, req.Mode, req.RetireOn)
		if !ok {
			return
		}
		if req.Direction != nil {
			set["direction"] = plan.Direction
		}
		if req.Mode != nil {
			set["mode"] = plan.Mode
		}
		if req.RetireOn != nil || req.Mode != nil {
			set["retire_on"] = plan.RetireOn
		}
	}
	if req.Department != nil {
		set["department"] = strings.TrimSpace(*req.Department)
	}
	// Cross-field check using whichever values are effective (incoming
	// override falling back to current). Belt-and-suspenders for the
	// already-stored data — a patch that only moves StartDate forward
	// could leave it after EndDate without this check. effStart /
	// effEnd were set above as the date fields were parsed; this just
	// reads them.
	if effStart != nil && effEnd != nil && effEnd.Before(*effStart) {
		httpx.Error(w, http.StatusUnprocessableEntity, "end_before_start",
			"end date must be on or after start date", nil)
		return
	}
	if len(set) == 1 { // only updated_at
		httpx.Error(w, http.StatusBadRequest, "empty_patch", "no fields to update", nil)
		return
	}
	// Tasks and project can't change as one write, so the order fails closed. A
	// narrowing writes the tasks first: if that fails the project keeps its old
	// access and a retry redoes both. Opening writes the project first: if the
	// tasks then fail they stay closed. A retry always rewrites the tasks, so it
	// can't be a no-op against a project already changed.
	accessSent := req.Visibility != nil || req.Restricted != nil || req.Responsible != nil || req.Participants != nil
	opening := restrictedMoved && !next.Restricted
	if accessSent && !opening {
		if err := h.tasks.SetProjectAccess(r.Context(), id, next.Access()); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "task access update failed", nil)
			return
		}
	}
	// Initiatives close before their product does: a failure here leaves the
	// product open, and the retry finds whichever remain.
	for _, child := range closing {
		if err := h.tasks.SetProjectAccess(r.Context(), child.ID, child.Access()); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "task access update failed", nil)
			return
		}
		if err := h.repo.Update(r.Context(), child.ID, bson.M{"restricted": true, "visibility": "", "updated_at": nowUTC()}); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "initiative update failed", nil)
			return
		}
		h.broadcastProject(EventProjectUpdated, child)
		h.broadcastAccessMoved(child)
	}
	if err := h.repo.Update(r.Context(), id, set); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "update failed", nil)
		return
	}
	if accessSent && opening {
		if err := h.tasks.SetProjectAccess(r.Context(), id, next.Access()); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "task access update failed", nil)
			return
		}
	}
	p, err := h.repo.Get(r.Context(), id)
	if httpx.ReloadError(w, err) {
		return
	}
	h.broadcastProject(EventProjectUpdated, p)
	// The form sends its people on every save; only a real change is news.
	if !reflect.DeepEqual(cur.Access(), p.Access()) {
		h.broadcastAccessMoved(p)
	}
	if p, ok = h.withOwnMilestones(w, r, claims, p); !ok {
		return
	}
	httpx.JSON(w, http.StatusOK, p)
}

// ---------- Delete ----------

// Delete drops the project document. Linked tasks are NOT removed —
// their linked_project_id is cleared so they keep their place on the
// kanban / table / calendar. This matches the "container, not parent"
// mental model: deleting a folder shouldn't delete the files inside.
//
// Auth: responsible OR system admin (auth.CanLeadProject). Matches
// the playbooks delete gate.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathParam(r, "id")
	claims, _ := httpx.FromContext(r.Context())
	p, ok := h.visibleProject(w, r, claims, id)
	if !ok {
		return
	}
	if !auth.CanLeadProject(claims, p.Zone()) {
		httpx.Error(w, http.StatusForbidden, "forbidden",
			"only the responsible or a system admin can delete this project", nil)
		return
	}
	// Clear back-references first; if the project delete fails after
	// that, the tasks just lose their link, which is recoverable. The
	// opposite (delete project, tasks still point at a missing id)
	// would leave dangling references the UI has to defend against.
	// A closed project's tasks stay closed, each on its own.
	if err := h.tasks.ClearProjectID(r.Context(), id, p.Restricted); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "task unlink failed", nil)
		return
	}
	// A product's initiatives stay, standing alone — same "container,
	// not parent" rule as the tasks above.
	if p.Kind == KindProduct {
		if err := h.repo.ClearParent(r.Context(), id); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "initiative unlink failed", nil)
			return
		}
	}
	if h.docs != nil {
		if err := h.docs.PullProject(r.Context(), id); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "document unlink failed", nil)
			return
		}
	}
	if err := h.repo.DeleteWithPlan(r.Context(), id); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "delete failed", nil)
		return
	}
	h.broadcastMap()
	if h.bus != nil {
		h.bus.Broadcast(EventProjectDeleted, map[string]string{"id": id})
	}
	// Broadcast a tasks reload so any open kanban / table view drops
	// the now-cleared project_id chips without a manual refresh.
	if h.bus != nil {
		h.bus.Broadcast(realtime.EventTasksReload, nil)
	}
	w.WriteHeader(http.StatusNoContent)
}

func nowUTC() time.Time { return time.Now().UTC() }

// toTaskPeople converts for the task assignment rules.
func toTaskPeople(ps []Person) []tasks.Person {
	out := make([]tasks.Person, 0, len(ps))
	for _, p := range ps {
		out = append(out, tasks.Person{Email: p.Email, Name: p.Name})
	}
	return out
}

// cleanPeople trims + drops blank-email entries and de-dupes by
// lower-cased email. Mirrors the task handler's hygiene so a project's
// responsible[] / participants[] stay well-formed.
func cleanPeople(in []Person) []Person {
	seen := map[string]bool{}
	out := make([]Person, 0, len(in))
	for _, p := range in {
		e := strings.ToLower(strings.TrimSpace(p.Email))
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, Person{Email: e, Name: strings.TrimSpace(p.Name)})
	}
	return out
}

// cleanTargetMetrics trims and drops entries whose Name is empty after
// trim. Returns a non-nil slice so an all-blank input encodes as []
// rather than null — the wire shape stays consistent with the wipe-list
// patch semantic. Mirrors the tasks handler.
func cleanTargetMetrics(in []TargetMetric) []TargetMetric {
	out := make([]TargetMetric, 0, len(in))
	for _, m := range in {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			continue
		}
		out = append(out, TargetMetric{Name: name, Value: m.Value, Unit: strings.TrimSpace(m.Unit)})
	}
	return out
}

// cleanTags trims, drops blanks, and de-dupes case-insensitively
// while preserving the first-seen casing.
func cleanTags(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, t := range in {
		tag := strings.TrimSpace(t)
		if tag == "" {
			continue
		}
		k := strings.ToLower(tag)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, tag)
	}
	return out
}

// samePeople compares two lists by address, whatever their order or casing.
func samePeople(a, b []Person) bool {
	set := func(ps []Person) map[string]bool {
		out := make(map[string]bool, len(ps))
		for _, p := range ps {
			if e := strings.ToLower(strings.TrimSpace(p.Email)); e != "" {
				out[e] = true
			}
		}
		return out
	}
	return maps.Equal(set(a), set(b))
}
