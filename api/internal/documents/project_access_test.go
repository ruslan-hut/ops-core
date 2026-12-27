package documents

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
)

type fakeProjects map[string]projects.Project

func (f fakeProjects) Get(_ context.Context, id string) (projects.Project, error) {
	p, ok := f[id]
	if !ok {
		return projects.Project{}, projects.ErrNotFound
	}
	return p, nil
}

func (f fakeProjects) List(context.Context) ([]projects.Project, error) {
	out := make([]projects.Project, 0, len(f))
	for _, p := range f {
		out = append(out, p)
	}
	return out, nil
}

func newAccessHandler() *Handler {
	return (&Handler{}).WithProjects(fakeProjects{
		"mine":  {ID: "mine", CreatedBy: "ed@x"},
		"other": {ID: "other", CreatedBy: "someone@x"},
	})
}

var (
	editor = &httpx.Claims{Email: "ed@x"}
	admin  = &httpx.Claims{Email: "root@x", SystemRole: "admin"}
)

func TestCanEditProject(t *testing.T) {
	h := newAccessHandler()
	ctx := context.Background()
	tests := []struct {
		name      string
		c         *httpx.Claims
		id        string
		mustExist bool
		want      error
	}{
		{"editor, own project", editor, "mine", true, nil},
		{"editor, someone's project", editor, "other", true, errProjectForbidden},
		{"admin, any project", admin, "other", true, nil},
		{"unknown project when binding", editor, "gone", true, errProjectUnknown},
		{"unknown project when unbinding", editor, "gone", false, nil},
	}
	for _, tt := range tests {
		if got := h.canEditProject(ctx, tt.c, tt.id, tt.mustExist); !errors.Is(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestCanEditProjectWithoutLookup(t *testing.T) {
	h := &Handler{}
	ctx := context.Background()
	if err := h.canEditProject(ctx, editor, "mine", true); !errors.Is(err, errProjectForbidden) {
		t.Errorf("editor without a project lookup: %v", err)
	}
	if err := h.canEditProject(ctx, admin, "mine", true); err != nil {
		t.Errorf("admin without a project lookup: %v", err)
	}
}

func TestEditsAnyAndAllProjects(t *testing.T) {
	h := newAccessHandler()
	ctx := context.Background()
	if !h.editsAnyProject(ctx, editor, []string{"other", "mine"}) {
		t.Error("one own project is enough to edit the document")
	}
	if h.editsAnyProject(ctx, editor, []string{"other"}) || h.editsAnyProject(ctx, editor, nil) {
		t.Error("no own project, no edit")
	}
	if !h.editsAllProjects(ctx, editor, []string{"mine"}) {
		t.Error("a document of own projects only may be deleted by its author")
	}
	if h.editsAllProjects(ctx, editor, []string{"mine", "other"}) {
		t.Error("a document that serves someone else's project is not the editor's to delete")
	}
	if h.editsAllProjects(ctx, editor, nil) {
		t.Error("a document with no project is not a project editor's")
	}
}

func TestIDHelpers(t *testing.T) {
	got := cleanIDs([]string{" a ", "", "b", "a", "  "})
	if want := []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("cleanIDs = %v, want %v", got, want)
	}
	if got := diffIDs([]string{"a", "b", "c"}, []string{"b"}); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Errorf("diffIDs = %v", got)
	}
	if got := diffIDs([]string{"a"}, []string{"a"}); len(got) != 0 {
		t.Errorf("diffIDs of equal sets = %v", got)
	}
}

func TestCategories(t *testing.T) {
	for _, c := range []string{"", "brief", "spec", "instruction", "plan", "notes", "review", "other"} {
		if !validCategories[c] {
			t.Errorf("category %q rejected", c)
		}
	}
	if validCategories["secret"] {
		t.Error("unknown category accepted")
	}
}

func TestListFilterQuery(t *testing.T) {
	if q := (ListFilter{}).query(); len(q) != 1 || q["$or"] == nil {
		t.Errorf("zero filter must match only public documents: %v", q)
	}
	q := ListFilter{ProjectID: "p1", Category: "spec", Search: " a.b "}.query()
	if q["project_ids"] != "p1" || q["category"] != "spec" {
		t.Errorf("query = %v", q)
	}
	title, _ := q["title"].(bson.M)
	if title == nil {
		t.Fatalf("title filter missing: %v", q)
	}
	if title["$regex"] != `a\.b` {
		t.Errorf("search must be an escaped literal, got %v", title["$regex"])
	}
}
