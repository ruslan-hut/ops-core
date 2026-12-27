package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
)

type projectsByID map[string]projects.Project

func (p projectsByID) Get(_ context.Context, id string) (projects.Project, error) {
	if pr, ok := p[id]; ok {
		return pr, nil
	}
	return projects.Project{}, projects.ErrNotFound
}

func (p projectsByID) List(context.Context) ([]projects.Project, error) {
	out := make([]projects.Project, 0, len(p))
	for _, pr := range p {
		out = append(out, pr)
	}
	return out, nil
}

// reviewSection opens the review section to one email.
type reviewSection struct{ email string }

func (s reviewSection) Allowed(c *httpx.Claims, key string) bool {
	return key == "review" && c.Email == s.email
}

func (s reviewSection) Mine(c *httpx.Claims) []string {
	if c.Email == s.email {
		return []string{"review"}
	}
	return nil
}

// The material tools' replay against the real documents handler: the rights
// are the UI's. A disposable MongoDB, set OPSCORE_TEST_MONGO_URI to run.
func TestMCPMaterialsRealHandler(t *testing.T) {
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("mcpmaterials_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	ps := projectsByID{
		"pj1": {ID: "pj1", Name: "flow", Responsible: []projects.Person{{Email: "lead@x"}}},
		"pj2": {ID: "pj2", Name: "ops", Responsible: []projects.Person{{Email: "lead@x"}}},
		"pj3": {ID: "pj3", Name: "other", Responsible: []projects.Person{{Email: "someone@x"}}},
	}
	h := documents.NewHandler(documents.NewRepo(db), files.NewRepo(db), nil, documents.NewFetcher("", ""), nil).
		WithProjects(ps).WithSections(reviewSection{email: "it@x"})
	m := newMCPMaterials(h)
	ctx := context.Background()
	lead := &httpx.Claims{Email: "lead@x"}
	stranger := &httpx.Claims{Email: "stranger@x"}
	it := &httpx.Claims{Email: "it@x", SystemRole: auth.SysAdmin}

	brief, warnings, err := m.CreateMaterial(ctx, lead, map[string]any{
		"title": "Бриф", "markdown": "# Бриф\n\nЩо робимо.\n\n```bsl\nПроцедура А()\n```\n",
		"projectIds": []string{"pj1"}, "category": "brief", "summary": "коротко",
	})
	if err != nil || len(warnings) != 0 {
		t.Fatalf("create: %v %v", err, warnings)
	}
	if brief.ID == "" || brief.Category != "brief" || brief.Summary != "коротко" || len(brief.ProjectIDs) != 1 {
		t.Fatalf("created = %+v", brief)
	}

	got, err := m.GetMaterial(ctx, lead, brief.ID)
	if err != nil || !strings.Contains(got.Markdown, "Що робимо.") || !strings.Contains(got.Markdown, "```bsl") {
		t.Fatalf("read back: %v %q", err, got.Markdown)
	}

	var we *mcpserver.WriteError
	// A project's material is its people's: for a stranger it does not exist.
	if _, err := m.GetMaterial(ctx, stranger, brief.ID); !errors.As(err, &we) || we.Status != 404 {
		t.Errorf("stranger reads a project material: %v", err)
	}
	if list, err := m.ListMaterials(ctx, stranger, mcpserver.MaterialFilter{ProjectID: "pj1"}); err != nil || len(list) != 0 {
		t.Errorf("stranger lists a project's materials: %v %+v", err, list)
	}
	if _, _, err := m.CreateMaterial(ctx, lead, map[string]any{"title": "x", "markdown": "x", "projectIds": []string{"pj3"}}); !errors.As(err, &we) || we.Status != 403 {
		t.Errorf("another's project: %v", err)
	}
	if _, _, err := m.CreateMaterial(ctx, lead, map[string]any{"title": "x", "markdown": "x"}); !errors.As(err, &we) || we.Status != 403 {
		t.Errorf("no project, not an admin: %v", err)
	}
	if _, _, err := m.UpdateMaterial(ctx, stranger, brief.ID, map[string]any{"title": "y"}); !errors.As(err, &we) || we.Status != 404 {
		t.Errorf("stranger edits: %v", err)
	}

	upd, _, err := m.UpdateMaterial(ctx, lead, brief.ID, map[string]any{"markdown": "Новий текст", "summary": ""})
	if err != nil || upd.Summary != "" {
		t.Fatalf("update: %v %+v", err, upd)
	}
	if got, _ := m.GetMaterial(ctx, lead, brief.ID); strings.TrimSpace(got.Markdown) != "Новий текст" {
		t.Errorf("markdown replaces the content: %q", got.Markdown)
	}

	if l, err := m.LinkMaterial(ctx, lead, brief.ID, "pj2", false); err != nil || len(l.ProjectIDs) != 2 {
		t.Fatalf("link: %v %+v", err, l)
	}
	if l, err := m.LinkMaterial(ctx, lead, brief.ID, "pj1", true); err != nil || len(l.ProjectIDs) != 1 || l.ProjectIDs[0] != "pj2" {
		t.Fatalf("unlink: %v %+v", err, l)
	}
	if list, err := m.ListMaterials(ctx, lead, mcpserver.MaterialFilter{ProjectID: "pj2"}); err != nil || len(list) != 1 || list[0].ID != brief.ID {
		t.Fatalf("list by project: %v %+v", err, list)
	}

	// A review report is closed to its section, on every read.
	report, _, err := m.CreateMaterial(ctx, it, map[string]any{"title": "Ревʼю", "markdown": "## 🔴 Баги", "category": "review"})
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if _, err := m.GetMaterial(ctx, stranger, report.ID); !errors.As(err, &we) || we.Status != 404 {
		t.Errorf("outsider reads a review: %v", err)
	}
	for _, c := range []*httpx.Claims{stranger, it} {
		list, err := m.ListMaterials(ctx, c, mcpserver.MaterialFilter{Category: "review"})
		if err != nil || (len(list) == 1) != (c == it) {
			t.Errorf("%s lists reviews: %v %+v", c.Email, err, list)
		}
	}
	if _, err := m.ListMaterials(ctx, lead, mcpserver.MaterialFilter{Category: "nope"}); !errors.As(err, &we) || we.Status != 422 {
		t.Errorf("bad category: %v", err)
	}
}
