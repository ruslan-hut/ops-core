package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

const (
	docPlan   = "DC11111111-1111-4111-8111-111111111111"
	docReview = "DC22222222-2222-4222-8222-222222222222"
	docLoose  = "DC33333333-3333-4333-8333-333333333333"
)

type fakeMaterials struct {
	rows    []Material
	content string
	err     error

	gotFilter        MaterialFilter
	gotID, gotMethod string
	gotProject       string
	gotUnlink        bool
	gotBody          map[string]any
}

func (f *fakeMaterials) ListMaterials(_ context.Context, _ *httpx.Claims, mf MaterialFilter) ([]Material, error) {
	f.gotFilter = mf
	if f.err != nil {
		return nil, f.err
	}
	var out []Material
	for _, m := range f.rows {
		if mf.ProjectID != "" && !contains(m.ProjectIDs, mf.ProjectID) {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

func (f *fakeMaterials) GetMaterial(_ context.Context, _ *httpx.Claims, id string) (Material, error) {
	f.gotID = id
	if f.err != nil {
		return Material{}, f.err
	}
	for _, m := range f.rows {
		if m.ID == id {
			m.Markdown = f.content
			return m, nil
		}
	}
	return Material{}, &WriteError{Status: http.StatusNotFound, Code: "not_found", Message: "document not found"}
}

func (f *fakeMaterials) CreateMaterial(_ context.Context, _ *httpx.Claims, body map[string]any) (Material, []string, error) {
	f.gotMethod, f.gotBody = "create", body
	if f.err != nil {
		return Material{}, nil, f.err
	}
	ids, _ := body["projectIds"].([]string)
	return Material{ID: docLoose, Title: body["title"].(string), ProjectIDs: ids}, []string{"image skipped"}, nil
}

func (f *fakeMaterials) UpdateMaterial(_ context.Context, _ *httpx.Claims, id string, body map[string]any) (Material, []string, error) {
	f.gotMethod, f.gotID, f.gotBody = "update", id, body
	return Material{ID: id, Title: "Plan"}, nil, f.err
}

func (f *fakeMaterials) LinkMaterial(_ context.Context, _ *httpx.Claims, id, projectID string, unlink bool) (Material, error) {
	f.gotMethod, f.gotID, f.gotProject, f.gotUnlink = "link", id, projectID, unlink
	return Material{ID: id, Title: "Plan", ProjectIDs: []string{projectID}}, f.err
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func materialFixture() *fakeMaterials {
	at := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	return &fakeMaterials{rows: []Material{
		{ID: docPlan, Title: "План", Category: "plan", Summary: "що робимо", ProjectIDs: []string{"pj2", "pjHidden"}, UpdatedAt: at},
		{ID: docReview, Title: "Ревʼю", Category: "review", ProjectIDs: []string{"pj1"}, UpdatedAt: at},
		{ID: docLoose, Title: "Нотатки", Category: "notes", UpdatedAt: at},
	}}
}

func materialTools(f *fakeMaterials) *Tools {
	return NewTools(fixtureService(), "https://ops.test").WithProjects(projectFixture()).WithMaterials(f).WithMaterialWriter(f)
}

func TestListMaterials(t *testing.T) {
	f := materialFixture()
	e := materialTools(f).ListMaterials(callerCtx("ops@example.com", "Ops"), ListMaterialsIn{})
	if e.Error != "" || e.Numbers["total"] != 3 || e.Type != TypeMaterial {
		t.Fatalf("envelope = %+v", e)
	}
	plan := e.List[0]
	if plan["url"] != "https://ops.test/wiki/doc/"+docPlan || plan["summary"] != "що робимо" {
		t.Errorf("plan row = %v", plan)
	}
	// A project the caller can't see is left out of the row, not shown by id.
	if ps := plan["projects"].([]string); len(ps) != 1 || ps[0] != "Табель" {
		t.Errorf("projects = %v", plan["projects"])
	}
	if e.List[1]["url"] != "https://ops.test/review/"+docReview {
		t.Errorf("a review report opens on /review: %v", e.List[1]["url"])
	}
	if _, ok := e.List[2]["projects"]; ok {
		t.Errorf("an unbound material has no projects: %v", e.List[2])
	}
}

func TestListMaterialsFilters(t *testing.T) {
	f := materialFixture()
	e := materialTools(f).ListMaterials(callerCtx("ops@example.com", "Ops"), ListMaterialsIn{Project: "pick", Category: " review ", Search: "рев"})
	if e.Error != "" || f.gotFilter != (MaterialFilter{ProjectID: "pj1", Category: "review", Search: "рев"}) {
		t.Fatalf("filter = %+v, envelope = %+v", f.gotFilter, e)
	}
	if e.Numbers["total"] != 1 || e.List[0]["key"] != docReview {
		t.Errorf("rows = %v", e.List)
	}

	e = materialTools(f).ListMaterials(callerCtx("ops@example.com", "Ops"), ListMaterialsIn{Project: "none"})
	if e.Error != "" || e.Numbers["total"] != 1 || e.List[0]["key"] != docLoose {
		t.Errorf("none lists the unbound only: %+v", e)
	}

	e = materialTools(f).ListMaterials(callerCtx("ops@example.com", "Ops"), ListMaterialsIn{Offset: 2})
	if e.Numbers["total"] != 3 || len(e.List) != 1 || e.List[0]["key"] != docLoose || e.Numbers["offset"] != 2 {
		t.Errorf("offset 2 = %+v", e)
	}

	if e := materialTools(f).ListMaterials(callerCtx("ops@example.com", "Ops"), ListMaterialsIn{Project: "nope"}); e.Error != ErrBadInput {
		t.Errorf("unknown project = %q", e.Error)
	}
}

func TestMaterialsNotWired(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithProjects(projectFixture())
	if e := tl.ListMaterials(callerCtx("ops@example.com", "Ops"), ListMaterialsIn{}); e.Error != ErrUnavailable {
		t.Errorf("list = %q", e.Error)
	}
	reads := NewTools(fixtureService(), "https://ops.test").WithProjects(projectFixture()).WithMaterials(materialFixture())
	if e := reads.CreateMaterial(callerCtx("ops@example.com", "Ops"), CreateMaterialIn{Title: "x"}); e.Error != ErrUnavailable {
		t.Errorf("create without a writer = %q", e.Error)
	}
	if e := materialTools(materialFixture()).ListMaterials(context.Background(), ListMaterialsIn{}); e.Error != ErrUnavailable {
		t.Errorf("no caller = %q", e.Error)
	}
}

func TestGetMaterial(t *testing.T) {
	f := materialFixture()
	f.content = "# План\n\nтекст"
	e := materialTools(f).GetMaterial(callerCtx("ops@example.com", "Ops"), "https://ops.test/wiki/doc/"+docPlan, 0)
	if e.Error != "" || f.gotID != docPlan {
		t.Fatalf("id = %s, envelope = %+v", f.gotID, e)
	}
	if e.Key != docPlan || e.Name != "План" || e.Content != f.content || e.Meta["projects"] != "Табель" || e.Meta["category"] != "plan" {
		t.Errorf("envelope = %+v", e)
	}
	if _, ok := e.Meta["nextOffset"]; ok || e.Numbers["contentChars"] != 13 {
		t.Errorf("one page: %+v", e.Numbers)
	}

	// A review link with an anchor names the report.
	if materialTools(f).GetMaterial(callerCtx("ops@example.com", "Ops"), "/review/"+docReview+"#f-2-1", 0); f.gotID != docReview {
		t.Errorf("review link → %s", f.gotID)
	}

	if e := materialTools(f).GetMaterial(callerCtx("ops@example.com", "Ops"), "План", 0); e.Error != ErrBadInput {
		t.Errorf("no id = %q", e.Error)
	}
	if e := materialTools(f).GetMaterial(callerCtx("ops@example.com", "Ops"), "DC99999999-9999-4999-8999-999999999999", 0); e.Error != ErrNotFound {
		t.Errorf("missing = %q", e.Error)
	}
}

func TestGetMaterialPages(t *testing.T) {
	f := materialFixture()
	f.content = strings.Repeat("я", maxMaterialChars+5)
	e := materialTools(f).GetMaterial(callerCtx("ops@example.com", "Ops"), docPlan, 0)
	if len([]rune(e.Content)) != maxMaterialChars || e.Meta["nextOffset"] != "12000" || e.Numbers["contentChars"] != maxMaterialChars+5 {
		t.Fatalf("first page: %d runes, meta %v, numbers %v", len([]rune(e.Content)), e.Meta, e.Numbers)
	}
	e = materialTools(f).GetMaterial(callerCtx("ops@example.com", "Ops"), docPlan, maxMaterialChars)
	if e.Content != "яяяяя" || e.Numbers["contentShown"] != 5 || e.Meta["nextOffset"] != "" {
		t.Errorf("last page: %q %v %v", e.Content, e.Numbers, e.Meta)
	}
	e = materialTools(f).GetMaterial(callerCtx("ops@example.com", "Ops"), docPlan, maxMaterialChars+100)
	if e.Content != "" || e.Numbers["contentShown"] != 0 {
		t.Errorf("past the end: %q %v", e.Content, e.Numbers)
	}
}

func TestCreateMaterial(t *testing.T) {
	f := materialFixture()
	e := materialTools(f).CreateMaterial(callerCtx("ops@example.com", "Ops"), CreateMaterialIn{
		Title: " План ", Markdown: "# x", Projects: []string{"Табель", "pick"}, Category: "plan", Summary: "s",
	})
	if e.Error != "" {
		t.Fatalf("error = %s: %s", e.Error, e.Hint)
	}
	ids, _ := f.gotBody["projectIds"].([]string)
	if f.gotBody["title"] != "План" || f.gotBody["markdown"] != "# x" || len(ids) != 2 || ids[0] != "pj2" || ids[1] != "pj1" ||
		f.gotBody["category"] != "plan" || f.gotBody["summary"] != "s" {
		t.Errorf("body = %v", f.gotBody)
	}
	if _, ok := f.gotBody["sourceUrl"]; ok {
		t.Error("an empty sourceUrl must be left out")
	}
	if e.Key != docLoose || e.Meta["projects"] != "Pick, Табель" || len(e.Defects) != 1 || e.Content != "" {
		t.Errorf("envelope = %+v", e)
	}

	for name, in := range map[string]CreateMaterialIn{
		"no title":     {Markdown: "x"},
		"none project": {Title: "x", Projects: []string{"none"}},
		"bad project":  {Title: "x", Projects: []string{"nope"}},
	} {
		f := materialFixture()
		if e := materialTools(f).CreateMaterial(callerCtx("ops@example.com", "Ops"), in); e.Error != ErrBadInput || f.gotMethod != "" {
			t.Errorf("%s: error = %q, reached = %q", name, e.Error, f.gotMethod)
		}
	}
}

func TestUpdateMaterial(t *testing.T) {
	f := materialFixture()
	empty, title := "", "Новий"
	e := materialTools(f).UpdateMaterial(callerCtx("ops@example.com", "Ops"), UpdateMaterialIn{ID: docPlan, Title: &title, Summary: &empty})
	if e.Error != "" || f.gotID != docPlan || f.gotBody["title"] != "Новий" || f.gotBody["summary"] != "" || len(f.gotBody) != 2 {
		t.Fatalf("body = %v, envelope = %+v", f.gotBody, e)
	}
	f = materialFixture()
	if e := materialTools(f).UpdateMaterial(callerCtx("ops@example.com", "Ops"), UpdateMaterialIn{ID: docPlan}); e.Error != ErrBadInput || f.gotMethod != "" {
		t.Errorf("nothing to change = %q", e.Error)
	}
}

func TestLinkMaterial(t *testing.T) {
	f := materialFixture()
	if e := materialTools(f).LinkMaterial(callerCtx("ops@example.com", "Ops"), docLoose, "Pick", false); e.Error != "" || f.gotProject != "pj1" || f.gotUnlink {
		t.Fatalf("link: %+v, project %s", e, f.gotProject)
	}
	if e := materialTools(f).LinkMaterial(callerCtx("ops@example.com", "Ops"), docLoose, "Табель", true); e.Error != "" || f.gotProject != "pj2" || !f.gotUnlink {
		t.Fatalf("unlink: %+v", e)
	}
	for _, p := range []string{"", "none", "nope"} {
		f := materialFixture()
		if e := materialTools(f).LinkMaterial(callerCtx("ops@example.com", "Ops"), docLoose, p, false); e.Error != ErrBadInput || f.gotMethod != "" {
			t.Errorf("project %q: error = %q", p, e.Error)
		}
	}
}

func TestMaterialRefusals(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&WriteError{Status: http.StatusForbidden, Code: "forbidden", Message: "a document must be bound to a project you edit"}, ErrForbidden},
		{&WriteError{Status: http.StatusUnprocessableEntity, Code: "invalid_category", Message: "unknown category"}, ErrRejected},
		{&WriteError{Status: http.StatusNotFound, Code: "not_found", Message: "x"}, ErrNotFound},
		{errors.New("boom"), ErrUnavailable},
	} {
		f := materialFixture()
		f.err = tc.err
		if e := materialTools(f).CreateMaterial(callerCtx("ops@example.com", "Ops"), CreateMaterialIn{Title: "x"}); e.Error != tc.want {
			t.Errorf("create %v: error = %s, want %s", tc.err, e.Error, tc.want)
		}
		if e := materialTools(f).ListMaterials(callerCtx("ops@example.com", "Ops"), ListMaterialsIn{}); e.Error != tc.want {
			t.Errorf("list %v: error = %s, want %s", tc.err, e.Error, tc.want)
		}
	}
}

// Reads come with mcp.materials, writes only on top; the guide sees neither —
// it reads content only through the sensitivity card.
func TestMaterialDefinitions(t *testing.T) {
	names := func(defs []ToolDef) map[string]bool {
		out := map[string]bool{}
		for _, d := range defs {
			out[d.Name] = true
		}
		return out
	}
	none := names(NewTools(fixtureService(), "https://ops.test").Definitions())
	reads := names(NewTools(fixtureService(), "https://ops.test").WithMaterials(materialFixture()).Definitions())
	all := materialTools(materialFixture())
	both := names(all.Definitions())
	guide := names(all.GraphOnly().Definitions())
	for _, n := range []string{"list_materials", "get_material", "create_material", "update_material", "link_material"} {
		write := n != "list_materials" && n != "get_material"
		if none[n] || reads[n] == write || !both[n] || guide[n] {
			t.Errorf("%s: unwired=%v reads=%v all=%v guide=%v", n, none[n], reads[n], both[n], guide[n])
		}
	}
}

func TestProjectMaterialCounts(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithProjects(projectFixture()).WithMaterials(materialFixture())
	e := tl.ListProjects(callerCtx("ops@example.com", "Ops"))
	got := map[any]any{}
	for _, r := range e.List {
		got[r["name"]] = r["materials"]
	}
	if got["Pick"] != 1 || got["Табель"] != 1 {
		t.Errorf("materials per project = %v", got)
	}

	src := workFixture()
	src.rows[0].LinkedProjectID = "pj2"
	tl = tl.WithTasks(src)
	if e := tl.workTaskEnvelope(callerCtx("ops@example.com", "Ops"), src.rows[0]); e.Meta["projectMaterials"] != "1" {
		t.Errorf("projectMaterials = %q", e.Meta["projectMaterials"])
	}
	// A project the caller can't see shows neither its name nor its count.
	src.rows[0].LinkedProjectID = "pjHidden"
	if e := tl.workTaskEnvelope(callerCtx("ops@example.com", "Ops"), src.rows[0]); e.Meta["projectMaterials"] != "" {
		t.Errorf("hidden project's count = %q", e.Meta["projectMaterials"])
	}
}
