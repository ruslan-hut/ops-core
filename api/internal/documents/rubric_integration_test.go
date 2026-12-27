package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/files"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type wikiRig struct {
	t     *testing.T
	h     *Handler
	repo  *Repo
	users fakeUsers
	r     chi.Router
}

func newWikiRig(t *testing.T) *wikiRig {
	t.Helper()
	repo := testDocRepo(t)
	db := repo.coll.Database()
	users := wikiUsers()
	h := NewHandler(repo, files.NewRepo(db), nil, NewFetcher("", ""), nil).
		WithSections(itOnly{}).WithWiki(NewRubricRepo(db), users).
		WithProjects(fakeProjects{"p-mkt": {ID: "p-mkt", CreatedBy: "chief@x", OwnerUnitID: "MKT"}})
	r := chi.NewRouter()
	r.Get("/wiki/rubrics", h.ListRubrics)
	r.Post("/wiki/rubrics", h.CreateRubric)
	r.Patch("/wiki/rubrics/{id}", h.PatchRubric)
	r.Delete("/wiki/rubrics/{id}", h.DeleteRubric)
	r.Get("/documents/{id}", h.Get)
	r.Get("/documents/{id}/audience", h.Audience)
	r.Post("/documents/audience", h.AudienceDraft)
	r.Post("/documents", h.Create)
	r.Patch("/documents/{id}", h.Patch)
	r.Delete("/documents/{id}", h.Delete)
	r.Get("/users/{id}/wiki-editor", h.WikiEditor)
	r.Put("/users/{id}/wiki-editor", h.SetWikiEditor)
	return &wikiRig{t: t, h: h, repo: repo, users: users, r: r}
}

// call sends a request as c and decodes a JSON answer into out when given.
func (g *wikiRig) call(c *httpx.Claims, method, path, body string, out any) int {
	g.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(httpx.WithClaims(context.Background(), c))
	rec := httptest.NewRecorder()
	g.r.ServeHTTP(rec, req)
	if out != nil && rec.Code < 300 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			g.t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body.String(), err)
		}
	}
	return rec.Code
}

// rubric creates a rubric as c and returns its id, failing the test unless
// the answer is 201.
func (g *wikiRig) rubric(c *httpx.Claims, title, parent string) string {
	g.t.Helper()
	var rb Rubric
	if code := g.call(c, http.MethodPost, "/wiki/rubrics", fmt.Sprintf(`{"title":%q,"parentId":%q}`, title, parent), &rb); code != http.StatusCreated {
		g.t.Fatalf("%s creates %q: %d", c.Email, title, code)
	}
	return rb.ID
}

// doc creates a document as c and returns its id, failing unless 201.
func (g *wikiRig) doc(c *httpx.Claims, body string) string {
	g.t.Helper()
	var res struct {
		Document Document `json:"document"`
	}
	if code := g.call(c, http.MethodPost, "/documents", body, &res); code != http.StatusCreated {
		g.t.Fatalf("%s creates %s: %d", c.Email, body, code)
	}
	return res.Document.ID
}

type step struct {
	name   string
	c      *httpx.Claims
	method string
	path   string
	body   string
	want   int
}

func (g *wikiRig) run(steps []step) {
	g.t.Helper()
	for _, s := range steps {
		if got := g.call(s.c, s.method, s.path, s.body, nil); got != s.want {
			g.t.Errorf("%s: %s %s = %d, want %d", s.name, s.method, s.path, got, s.want)
		}
	}
}

func TestRubricWrites(t *testing.T) {
	g := newWikiRig(t)
	post, patch, del := http.MethodPost, http.MethodPatch, http.MethodDelete

	admins := g.rubric(wikiAdmin, "Інструкції", "")
	mkt := g.rubric(wikiChief, "Маркетинг", "")
	smm := g.rubric(wikiChief, "SMM", mkt)
	sales := g.rubric(wikiSales, "Продажі", "")

	g.run([]step{
		{"a unit's chief without the grant adds a section", plainChief, post, "/wiki/rubrics", `{"title":"X"}`, 403},
		{"an employee without the grant adds a section", plainEmpl, post, "/wiki/rubrics", `{"title":"X"}`, 403},
		{"an editor adds a subsection to another's section", wikiSales, post, "/wiki/rubrics", fmt.Sprintf(`{"title":"X","parentId":%q}`, mkt), 403},
		{"an editor adds a subsection to an admin's section", wikiChief, post, "/wiki/rubrics", fmt.Sprintf(`{"title":"X","parentId":%q}`, admins), 403},
		{"an admin adds a subsection to an editor's section", wikiAdmin, post, "/wiki/rubrics", fmt.Sprintf(`{"title":"Від адміна","parentId":%q}`, mkt), 201},
		{"a third level", wikiChief, post, "/wiki/rubrics", fmt.Sprintf(`{"title":"X","parentId":%q}`, smm), 422},
		{"an unknown parent", wikiChief, post, "/wiki/rubrics", `{"title":"X","parentId":"WRnone"}`, 422},
		{"a sibling's name, spelled otherwise", wikiChief, post, "/wiki/rubrics", `{"title":"  маркетинг "}`, 409},
		{"a blank name", wikiChief, post, "/wiki/rubrics", `{"title":" "}`, 400},

		{"the author renames", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"title":"Маркетинг і бренд"}`, 200},
		{"the author sorts", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"order":0.5}`, 200},
		{"another editor renames", wikiSales, patch, "/wiki/rubrics/" + mkt, `{"title":"Моє"}`, 403},
		{"a unit's chief without the grant renames", plainChief, patch, "/wiki/rubrics/" + mkt, `{"title":"Моє"}`, 403},
		{"an editor renames an admin's section", wikiChief, patch, "/wiki/rubrics/" + admins, `{"title":"Моє"}`, 403},
		{"an admin renames an editor's section", wikiAdmin, patch, "/wiki/rubrics/" + sales, `{"title":"Продажі B2B"}`, 200},
		{"renaming onto a sibling's name", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"title":"продажі b2b"}`, 409},
		{"the author lifts a subsection to the top", wikiChief, patch, "/wiki/rubrics/" + smm, `{"parentId":""}`, 200},
		{"and puts it back", wikiChief, patch, "/wiki/rubrics/" + smm, fmt.Sprintf(`{"parentId":%q}`, mkt), 200},
		{"the author moves a section under another's", wikiChief, patch, "/wiki/rubrics/" + smm, fmt.Sprintf(`{"parentId":%q}`, sales), 403},
		{"a section with subsections goes under another", wikiAdmin, patch, "/wiki/rubrics/" + mkt, fmt.Sprintf(`{"parentId":%q}`, admins), 422},
		{"an order that is no number", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"order":"x"}`, 400},
		{"an unknown section", wikiAdmin, patch, "/wiki/rubrics/WRnone", `{"title":"X"}`, 404},
	})

	var list []Rubric
	if code := g.call(plainEmpl, http.MethodGet, "/wiki/rubrics", "", &list); code != 200 || len(list) != 5 {
		t.Fatalf("everyone lists the tree: %d, %d rubrics", code, len(list))
	}
	for _, rb := range list {
		if rb.ID == mkt && (rb.Title != "Маркетинг і бренд" || rb.Order != 0.5 || rb.CreatedBy != "chief@x") {
			t.Errorf("the edited section reads %+v", rb)
		}
	}

	// Deleting: only an empty section, whatever is closed to the one asking.
	empty := g.rubric(wikiChief, "Порожній", "")
	now := time.Now().UTC()
	if err := g.repo.Insert(context.Background(), Document{
		ID: "DChidden", Title: "Закритий", Kind: KindDocument, Lang: "uk", Status: StatusManual,
		Access: AccessDepartment, OwnerUnitID: "SALES", RubricID: smm, CreatedBy: "root@x", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	g.run([]step{
		{"a section with subsections", wikiChief, del, "/wiki/rubrics/" + mkt, "", 409},
		{"a subsection holding a document its author cannot read", wikiChief, del, "/wiki/rubrics/" + smm, "", 409},
		{"another editor deletes an empty section", wikiSales, del, "/wiki/rubrics/" + empty, "", 403},
		{"a unit's chief without the grant deletes it", plainChief, del, "/wiki/rubrics/" + empty, "", 403},
		{"the author deletes an empty section", wikiChief, del, "/wiki/rubrics/" + empty, "", 204},
		{"it is gone", wikiChief, del, "/wiki/rubrics/" + empty, "", 404},
		{"an admin deletes an editor's empty section", wikiAdmin, del, "/wiki/rubrics/" + sales, "", 204},
	})

	// The grant taken away: the author's own sections are out of reach too.
	g.users["u-chief"].WikiEditor = false
	g.run([]step{
		{"a former editor adds a section", wikiChief, post, "/wiki/rubrics", `{"title":"Знову"}`, 403},
		{"a former editor renames their own", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"title":"Знову"}`, 403},
	})
}

func TestWikiDocumentWrites(t *testing.T) {
	g := newWikiRig(t)
	post, patch, del := http.MethodPost, http.MethodPatch, http.MethodDelete

	admins := g.rubric(wikiAdmin, "Інструкції", "")
	mkt := g.rubric(wikiChief, "Маркетинг", "")
	smm := g.rubric(wikiChief, "SMM", mkt)
	sales := g.rubric(wikiSales, "Продажі", "")
	in := func(rubric string) string {
		return fmt.Sprintf(`{"title":"Док","markdown":"# Док\n\nТекст","rubricId":%q}`, rubric)
	}

	own := g.doc(wikiChief, in(mkt))
	unitDoc := g.doc(plainChief, `{"title":"Відділу","markdown":"x","ownerUnitId":"MKT"}`)
	adminDoc := g.doc(wikiAdmin, `{"title":"Адмінський","markdown":"x","ownerUnitId":"MKT"}`)
	// A project material the chief edits as the project's author; the same
	// chief sitting in IT may open the review section.
	itChief := &httpx.Claims{UserID: "u-chief", Email: "chief@x", UnitID: "IT", Dept: []string{"IT"}, Scope: []string{"MKT", "SMM"}}
	material := g.doc(wikiAdmin, `{"title":"Матеріал","markdown":"x","projectIds":["p-mkt"],"ownerUnitId":"MKT"}`)

	g.run([]step{
		{"an editor files into another's section", wikiSales, post, "/documents", in(mkt), 403},
		{"an editor files into an admin's section", wikiChief, post, "/documents", in(admins), 403},
		{"a unit's chief without the grant files into a section", plainChief, post, "/documents", in(mkt), 403},
		{"an employee without the grant files into a section", plainEmpl, post, "/documents", in(mkt), 403},
		{"an employee writes a document of nobody's", plainEmpl, post, "/documents", `{"title":"X","markdown":"x"}`, 403},
		{"an unknown section", wikiChief, post, "/documents", in("WRnone"), 422},
		{"an editor files into their own subsection", wikiChief, post, "/documents", in(smm), 201},
		{"an editor's document for their department", wikiChief, post, "/documents",
			fmt.Sprintf(`{"title":"X","markdown":"x","rubricId":%q,"access":"department","ownerUnitId":"MKT"}`, mkt), 201},
		{"an editor's department document without a unit", wikiChief, post, "/documents",
			fmt.Sprintf(`{"title":"X","markdown":"x","rubricId":%q,"access":"department"}`, mkt), 422},
		{"an editor's document for a unit they do not run", wikiChief, post, "/documents",
			fmt.Sprintf(`{"title":"X","markdown":"x","rubricId":%q,"ownerUnitId":"SALES"}`, mkt), 403},
		{"an editor imports", wikiChief, post, "/documents",
			fmt.Sprintf(`{"title":"X","status":"imported","sourceUrl":"https://example.com/a","rubricId":%q}`, mkt), 403},
		{"an editor draws a diagram", wikiChief, post, "/documents", fmt.Sprintf(`{"title":"X","kind":"diagram","rubricId":%q}`, mkt), 403},
		{"an editor closes a document to a section", wikiChief, post, "/documents",
			fmt.Sprintf(`{"title":"X","markdown":"x","rubricId":%q,"section":"review"}`, mkt), 403},
		{"an admin files into an editor's section", wikiAdmin, post, "/documents", in(mkt), 201},
		{"a project editor drops the projects and closes it to a section in one go", itChief, patch, "/documents/" + material,
			`{"projectIds":[],"access":"company","section":"review","ownerUnitId":"MKT"}`, 403},

		{"the author edits", wikiChief, patch, "/documents/" + own, `{"title":"Мій"}`, 200},
		{"another editor edits", wikiSales, patch, "/documents/" + own, `{"title":"Чужий"}`, 403},
		{"the chief over its unit, without the grant, edits", plainChief, patch, "/documents/" + own, `{"ownerUnitId":"MKT"}`, 403},
		{"an employee edits", plainEmpl, patch, "/documents/" + own, `{"title":"Чужий"}`, 403},
		{"an admin edits", wikiAdmin, patch, "/documents/" + own, `{"summary":"від адміна"}`, 200},
		{"a unit's chief edits a document of their own", plainChief, patch, "/documents/" + unitDoc, `{"title":"Мій"}`, 200},
		{"a unit's chief edits an admin's document of their unit", plainChief, patch, "/documents/" + adminDoc, `{"title":"Мій"}`, 403},
		{"an editor edits an admin's document of their unit", wikiChief, patch, "/documents/" + adminDoc, `{"title":"Мій"}`, 403},

		{"the author moves it into their subsection", wikiChief, patch, "/documents/" + own, fmt.Sprintf(`{"rubricId":%q}`, smm), 200},
		{"the author moves it into another's section", wikiChief, patch, "/documents/" + own, fmt.Sprintf(`{"rubricId":%q}`, sales), 403},
		{"the author moves it into an admin's section", wikiChief, patch, "/documents/" + own, fmt.Sprintf(`{"rubricId":%q}`, admins), 403},
		{"the author takes it out of every section", wikiChief, patch, "/documents/" + own, `{"rubricId":""}`, 403},
		{"the author closes it to a section", wikiChief, patch, "/documents/" + own, `{"section":"review"}`, 403},
		{"the author changes its kind", wikiChief, patch, "/documents/" + own, `{"kind":"diagram"}`, 403},
		{"the author opens it to the department", wikiChief, patch, "/documents/" + own, `{"access":"department","ownerUnitId":"SMM"}`, 200},
		{"a unit's chief files their own document into a section", plainChief, patch, "/documents/" + unitDoc, fmt.Sprintf(`{"rubricId":%q}`, mkt), 403},
		{"an admin moves an editor's document into an admin's section", wikiAdmin, patch, "/documents/" + own, fmt.Sprintf(`{"rubricId":%q}`, admins), 200},

		{"another department's editor, the document closed to them", wikiSales, del, "/documents/" + own, "", 404},
		{"an employee of its department deletes it", plainEmpl, del, "/documents/" + own, "", 403},
		{"the chief over its unit, without the grant, deletes it", plainChief, del, "/documents/" + own, "", 403},
		{"a unit's chief deletes an admin's document of their unit", plainChief, del, "/documents/" + adminDoc, "", 403},
		{"the author deletes it", wikiChief, del, "/documents/" + own, "", 204},
		{"a unit's chief deletes a document of their own", plainChief, del, "/documents/" + unitDoc, "", 204},
	})

	// The grant taken away: the author still edits what they wrote, but files
	// nothing into a section.
	mine := g.doc(wikiChief, in(mkt))
	g.users["u-chief"].WikiEditor = false
	g.run([]step{
		{"a former editor edits their own document", wikiChief, patch, "/documents/" + mine, `{"title":"Ще мій"}`, 200},
		{"a former editor files it into their own subsection", wikiChief, patch, "/documents/" + mine, fmt.Sprintf(`{"rubricId":%q}`, smm), 403},
		{"a former editor writes into their own section", wikiChief, post, "/documents", in(mkt), 403},
	})
	d, err := g.repo.Get(context.Background(), mine)
	if err != nil || d.RubricID != mkt {
		t.Errorf("the document stays where it was: %q, %v", d.RubricID, err)
	}
}

func TestWikiEditorGrant(t *testing.T) {
	g := newWikiRig(t)
	var st wikiEditorStatus
	if code := g.call(wikiAdmin, http.MethodPut, "/users/u-plain/wiki-editor", `{"granted":true}`, &st); code != 200 || !st.Granted {
		t.Fatalf("grant: %d %+v", code, st)
	}
	if u := g.users["u-plain"]; !u.WikiEditor || u.WikiEditorBy != "root@x" {
		t.Errorf("the record holds %+v", u)
	}
	if code := g.call(plainChief, http.MethodPost, "/wiki/rubrics", `{"title":"Тепер можна"}`, nil); code != 201 {
		t.Errorf("the granted chief adds a section: %d", code)
	}
	if code := g.call(wikiAdmin, http.MethodPut, "/users/u-plain/wiki-editor", `{"granted":false}`, &st); code != 200 || st.Granted {
		t.Fatalf("withdraw: %d %+v", code, st)
	}
	if code := g.call(plainChief, http.MethodPost, "/wiki/rubrics", `{"title":"Вже ні"}`, nil); code != 403 {
		t.Errorf("the withdrawn chief adds a section: %d", code)
	}
	g.run([]step{
		{"no switch", wikiAdmin, http.MethodPut, "/users/u-plain/wiki-editor", `{}`, 400},
		{"an unknown user", wikiAdmin, http.MethodPut, "/users/u-none/wiki-editor", `{"granted":true}`, 404},
		{"read", wikiAdmin, http.MethodGet, "/users/u-chief/wiki-editor", "", 200},
	})
}

func TestMigrateRubrics(t *testing.T) {
	repo := testDocRepo(t)
	db := repo.coll.Database()
	ctx := context.Background()
	if _, err := db.Collection("users").InsertMany(ctx, []any{
		bson.M{"_id": "u1", "email": "root@x", "system_role": auth.SysAdmin},
		bson.M{"_id": "u2", "email": "chief@x", "system_role": "user"},
	}); err != nil {
		t.Fatal(err)
	}
	rubrics := NewRubricRepo(db)
	now := time.Now().UTC()
	// A top-level section of one of the old names already stands.
	if err := rubrics.Insert(ctx, Rubric{ID: "WRold", Title: "Інструкції", Order: 3, CreatedBy: "root@x", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for id, rubric := range map[string]string{
		"DC1": "Регламенти маркетингу",
		"DC2": "  регламенти   маркетингу ",
		"DC3": "Регламенти маркетингу",
		"DC4": "НАВЧАННЯ CRM",
		"DC5": "інструкції",
		"DC6": "",
		"DC7": "Обʼєкти",
		"DC8": "Об'єкти",
	} {
		if _, err := db.Collection("documents").InsertOne(ctx, bson.M{"_id": id, "title": id, "rubric": rubric}); err != nil {
			t.Fatal(err)
		}
	}
	// A document filed already keeps its section.
	if _, err := db.Collection("documents").InsertOne(ctx, bson.M{"_id": "DC9", "title": "DC9", "rubric": "Навчання CRM", "rubric_id": "WRold"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Collection("documents").InsertOne(ctx, bson.M{"_id": "DC10", "title": "DC10"}); err != nil {
		t.Fatal(err)
	}

	if _, err := MigrateRubrics(ctx, db, "chief@x", false); err == nil {
		t.Error("a non-admin owner is accepted")
	}

	dry, err := MigrateRubrics(ctx, db, "Root@x", true)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := db.Collection("wiki_rubrics").CountDocuments(ctx, bson.M{}); n != 1 {
		t.Errorf("a dry run wrote %d rubrics", n-1)
	}
	if n, _ := db.Collection("documents").CountDocuments(ctx, bson.M{"rubric": bson.M{"$exists": true}}); n != 9 {
		t.Errorf("a dry run touched documents: %d left with a shelf", n)
	}

	res, err := MigrateRubrics(ctx, db, "root@x", false)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(res.Created) != fmt.Sprint(dry.Created) || res.Documents != dry.Documents {
		t.Errorf("the dry run said %+v, the run did %+v", dry, res)
	}
	wantCreated := []string{"Навчання CRM", "Об'єкти", "Регламенти маркетингу"}
	if len(res.Created) != 3 || len(res.Reused) != 1 || res.Documents != 9 {
		t.Fatalf("migration = %+v, want created %v, reused [Інструкції], 9 documents", res, wantCreated)
	}
	byTitle := map[string]Rubric{}
	list, _ := rubrics.List(ctx)
	for _, rb := range list {
		byTitle[rb.Title] = rb
		if rb.ID != "WRold" && (rb.CreatedBy != "root@x" || rb.ParentID != "" || rb.Order <= 3) {
			t.Errorf("a migrated section reads %+v", rb)
		}
	}
	for _, title := range wantCreated {
		if _, ok := byTitle[title]; !ok {
			t.Errorf("no section %q among %v", title, list)
		}
	}
	want := map[string]string{
		"DC1": byTitle["Регламенти маркетингу"].ID, "DC2": byTitle["Регламенти маркетингу"].ID,
		"DC3": byTitle["Регламенти маркетингу"].ID, "DC4": byTitle["Навчання CRM"].ID,
		"DC5": "WRold", "DC6": "", "DC7": byTitle["Об'єкти"].ID, "DC8": byTitle["Об'єкти"].ID,
		"DC9": "WRold", "DC10": "",
	}
	for id, rubric := range want {
		d, err := repo.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if d.RubricID != rubric || d.Rubric != "" {
			t.Errorf("%s: rubric_id %q rubric %q, want %q and none", id, d.RubricID, d.Rubric, rubric)
		}
	}

	again, err := MigrateRubrics(ctx, db, "root@x", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Created)+len(again.Reused)+again.Documents != 0 {
		t.Errorf("a second run changed %+v", again)
	}
	if n, _ := db.Collection("wiki_rubrics").CountDocuments(ctx, bson.M{}); n != 4 {
		t.Errorf("%d rubrics after a second run, want 4", n)
	}
}

func TestDocumentReadersAndSectionDefaults(t *testing.T) {
	g := newWikiRig(t)
	get, post, patch := http.MethodGet, http.MethodPost, http.MethodPatch
	mkt := g.rubric(wikiChief, "Маркетинг", "")

	people := g.doc(wikiChief, fmt.Sprintf(`{"title":"Для двох","markdown":"x","rubricId":%q,"access":"people","readers":[" MK@x ","mk@x"]}`, mkt))
	d, _ := g.repo.Get(context.Background(), people)
	if fmt.Sprint(d.Readers) != "[mk@x]" {
		t.Errorf("readers stored as %v", d.Readers)
	}
	g.run([]step{
		{"a named reader reads it", plainEmpl, get, "/documents/" + people, "", 200},
		// Not named: the card (title, access) without the content (G107).
		{"a chief not named gets only the card", plainChief, get, "/documents/" + people, "", 200},
		{"and not its text", plainChief, get, "/documents/" + people + "?format=markdown", "", 403},
		{"its author reads it", wikiChief, get, "/documents/" + people, "", 200},
		{"an unknown reader", wikiChief, post, "/documents", fmt.Sprintf(`{"title":"X","markdown":"x","rubricId":%q,"access":"people","readers":["nobody@x"]}`, mkt), 422},
		{"a reader who left", wikiChief, post, "/documents", fmt.Sprintf(`{"title":"X","markdown":"x","rubricId":%q,"access":"people","readers":["left@x"]}`, mkt), 422},
		{"for chiefs", wikiChief, post, "/documents", fmt.Sprintf(`{"title":"X","markdown":"x","rubricId":%q,"access":"chiefs"}`, mkt), 201},
		{"opened to the company again", wikiChief, patch, "/documents/" + people, `{"access":"company"}`, 200},
		{"a section's default may not be a project", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"access":"project"}`, 422},
		{"a department default without a unit", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"access":"department"}`, 422},
		{"a department default of a unit not theirs", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"access":"department","ownerUnitId":"SALES"}`, 403},
		{"another editor sets the default", wikiSales, patch, "/wiki/rubrics/" + mkt, `{"access":"chiefs"}`, 403},
	})
	if d, _ = g.repo.Get(context.Background(), people); d.Readers != nil {
		t.Errorf("readers outlive the people access: %v", d.Readers)
	}

	// The section's default fills what a new document leaves out, and only that.
	g.run([]step{{"a people default", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"access":"people","readers":["mk@x"]}`, 200}})
	byDefault := g.doc(wikiChief, fmt.Sprintf(`{"title":"За замовчуванням","markdown":"x","rubricId":%q}`, mkt))
	if d, _ = g.repo.Get(context.Background(), byDefault); d.Access != AccessPeople || fmt.Sprint(d.Readers) != "[mk@x]" {
		t.Errorf("default not taken: %q %v", d.Access, d.Readers)
	}
	own := g.doc(wikiChief, fmt.Sprintf(`{"title":"Своє","markdown":"x","rubricId":%q,"access":"company"}`, mkt))
	if d, _ = g.repo.Get(context.Background(), own); d.Access != "" || d.Readers != nil {
		t.Errorf("an explicit choice lost to the default: %q %v", d.Access, d.Readers)
	}
	g.run([]step{{"a department default", wikiChief, patch, "/wiki/rubrics/" + mkt, `{"access":"department","ownerUnitId":"MKT"}`, 200}})
	dept := g.doc(wikiChief, fmt.Sprintf(`{"title":"Відділу","markdown":"x","rubricId":%q}`, mkt))
	if d, _ = g.repo.Get(context.Background(), dept); d.Access != AccessDepartment || d.OwnerUnitID != "MKT" {
		t.Errorf("department default: %q %q", d.Access, d.OwnerUnitID)
	}
	// Changing the default touches nothing already filed.
	if d, _ = g.repo.Get(context.Background(), byDefault); d.Access != AccessPeople {
		t.Errorf("a filed document followed the section: %q", d.Access)
	}
}

func TestDocumentAudienceEndpoints(t *testing.T) {
	g := newWikiRig(t)
	mkt := g.rubric(wikiChief, "Маркетинг", "")
	id := g.doc(wikiChief, fmt.Sprintf(`{"title":"Для двох","markdown":"x","rubricId":%q,"access":"people","readers":["mk@x"]}`, mkt))
	g.run([]step{
		{"its author sees who reads it", wikiChief, http.MethodGet, "/documents/" + id + "/audience", "", 200},
		{"an admin does", wikiAdmin, http.MethodGet, "/documents/" + id + "/audience", "", 200},
		{"a reader who does not edit it does not", plainEmpl, http.MethodGet, "/documents/" + id + "/audience", "", 403},
		{"to whoever does not read it, it is not there", plainChief, http.MethodGet, "/documents/" + id + "/audience", "", 404},
		{"a draft", plainEmpl, http.MethodPost, "/documents/audience", `{"access":"chiefs"}`, 200},
		{"a draft of an unknown access", plainEmpl, http.MethodPost, "/documents/audience", `{"access":"friends"}`, 422},
		{"a change previewed by someone who does not edit it", plainEmpl, http.MethodPost, "/documents/audience", fmt.Sprintf(`{"id":%q,"access":""}`, id), 403},
	})
	var res struct {
		Entries []AudienceEntry `json:"entries"`
	}
	if code := g.call(wikiChief, http.MethodGet, "/documents/"+id+"/audience", "", &res); code != 200 {
		t.Fatal(code)
	}
	var who []string
	for _, e := range res.Entries {
		who = append(who, string(e.Kind)+":"+e.Email+":"+string(e.Right))
	}
	if fmt.Sprint(who) != "[person:chief@x:manage person:mk@x:read admins::manage]" {
		t.Errorf("audience = %v", who)
	}
}
