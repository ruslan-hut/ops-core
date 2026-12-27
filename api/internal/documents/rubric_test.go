package documents

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The people of the wiki tests: an admin, two chiefs holding the editor grant,
// a chief without it and an employee without it.
var (
	wikiAdmin  = &httpx.Claims{UserID: "u-root", Email: "root@x", SystemRole: auth.SysAdmin}
	wikiChief  = &httpx.Claims{UserID: "u-chief", Email: "chief@x", UnitID: "MKT", Dept: []string{"MKT", "SMM"}, Scope: []string{"MKT", "SMM"}}
	wikiSales  = &httpx.Claims{UserID: "u-sales", Email: "sales@x", UnitID: "SALES", Dept: []string{"SALES"}, Scope: []string{"SALES"}}
	plainChief = &httpx.Claims{UserID: "u-plain", Email: "plain@x", UnitID: "MKT", Dept: []string{"MKT", "SMM"}, Scope: []string{"MKT", "SMM"}}
	plainEmpl  = &httpx.Claims{UserID: "u-mk", Email: "mk@x", UnitID: "MKT", Dept: []string{"MKT", "SMM"}}
)

// fakeUsers holds the editor grant per user id.
type fakeUsers map[string]*auth.User

func (f fakeUsers) FindByID(_ context.Context, id string) (auth.User, error) {
	u, ok := f[id]
	if !ok {
		return auth.User{}, auth.ErrNotFound
	}
	return *u, nil
}

func (f fakeUsers) FindByEmail(_ context.Context, email string) (auth.User, error) {
	for _, u := range f {
		if u.Email == email {
			return *u, nil
		}
	}
	return auth.User{}, auth.ErrNotFound
}

func (f fakeUsers) Update(_ context.Context, id string, fields bson.M) error {
	u, ok := f[id]
	if !ok {
		return auth.ErrNotFound
	}
	if v, ok := fields["wiki_editor"].(bool); ok {
		u.WikiEditor = v
	}
	if v, ok := fields["wiki_editor_by"].(string); ok {
		u.WikiEditorBy = v
	}
	return nil
}

func wikiUsers() fakeUsers {
	return fakeUsers{
		"u-root":  {ID: "u-root", Email: "root@x", SystemRole: auth.SysAdmin},
		"u-chief": {ID: "u-chief", Email: "chief@x", WikiEditor: true},
		"u-sales": {ID: "u-sales", Email: "sales@x", WikiEditor: true},
		"u-plain": {ID: "u-plain", Email: "plain@x"},
		"u-mk":    {ID: "u-mk", Email: "mk@x"},
		"u-left":  {ID: "u-left", Email: "left@x", AccountState: "inactive"},
	}
}

func TestActorReadsTheGrantFromTheRecord(t *testing.T) {
	users := wikiUsers()
	h := (&Handler{}).WithWiki(nil, users)
	ctx := context.Background()
	tests := []struct {
		name   string
		c      *httpx.Claims
		admin  bool
		editor bool
	}{
		{"admin", wikiAdmin, true, false},
		{"chief with the grant", wikiChief, false, true},
		{"chief without the grant", plainChief, false, false},
		{"employee without the grant", plainEmpl, false, false},
		{"unknown user", &httpx.Claims{UserID: "u-gone", Email: "gone@x"}, false, false},
	}
	for _, tt := range tests {
		a, err := h.actor(ctx, tt.c)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if a.Admin != tt.admin || a.Editor != tt.editor {
			t.Errorf("%s: actor = %+v, want admin %v editor %v", tt.name, a, tt.admin, tt.editor)
		}
	}
	// A grant taken away stops working on the next request, token or not.
	users["u-chief"].WikiEditor = false
	if a, _ := h.actor(ctx, wikiChief); a.Editor {
		t.Error("a withdrawn grant still counts")
	}
}

func TestRubricRules(t *testing.T) {
	admin := wikiActor{Email: "root@x", Admin: true}
	author := wikiActor{Email: "chief@x", Editor: true}
	otherEditor := wikiActor{Email: "sales@x", Editor: true}
	noGrant := wikiActor{Email: "plain@x"}
	// A chief without the grant created the rubric back when they held it.
	formerEditor := wikiActor{Email: "chief@x"}

	own := Rubric{ID: "WR1", Title: "Маркетинг", CreatedBy: "Chief@x"}
	theirs := Rubric{ID: "WR2", Title: "Продажі", CreatedBy: "sales@x"}
	admins := Rubric{ID: "WR3", Title: "Інструкції", CreatedBy: "root@x"}

	tests := []struct {
		name string
		a    wikiActor
		// create at the top level, a subsection of own / theirs, edit own / theirs
		top, subOwn, subTheirs, editOwn, editTheirs bool
	}{
		{"admin", admin, true, true, true, true, true},
		{"editor, the author", author, true, true, false, true, false},
		{"editor, not the author", otherEditor, true, false, true, false, true},
		{"no grant (a unit's chief)", noGrant, false, false, false, false, false},
		{"the author whose grant was taken away", formerEditor, false, false, false, false, false},
	}
	for _, tt := range tests {
		if got := tt.a.canCreateRubric(nil); got != tt.top {
			t.Errorf("%s: create a top-level section = %v, want %v", tt.name, got, tt.top)
		}
		if got := tt.a.canCreateRubric(&own); got != tt.subOwn {
			t.Errorf("%s: subsection of chief's = %v, want %v", tt.name, got, tt.subOwn)
		}
		if got := tt.a.canCreateRubric(&theirs); got != tt.subTheirs {
			t.Errorf("%s: subsection of sales' = %v, want %v", tt.name, got, tt.subTheirs)
		}
		if got := tt.a.canEditRubric(own); got != tt.editOwn {
			t.Errorf("%s: edit chief's = %v, want %v", tt.name, got, tt.editOwn)
		}
		if got := tt.a.canEditRubric(theirs); got != tt.editTheirs {
			t.Errorf("%s: edit sales' = %v, want %v", tt.name, got, tt.editTheirs)
		}
	}
	// What the migration made from the old shelves is the admins' alone.
	for _, a := range []wikiActor{author, otherEditor, noGrant} {
		if a.canEditRubric(admins) || a.canCreateRubric(&admins) {
			t.Errorf("%s writes an admin's section", a.Email)
		}
	}
	if (wikiActor{Editor: true}).canEditRubric(Rubric{}) {
		t.Error("an actor without an email owns a rubric without an author")
	}
}

func TestRubricKey(t *testing.T) {
	tests := []struct{ a, b string }{
		{"Інструкції", "  інструкції "},
		{"Обʼєкти", "Об'єкти"},
		{"Об’єкти", "обєкти"},
		{"Регламенти  маркетингу", "регламенти маркетингу"},
	}
	for _, tt := range tests {
		if rubricKey(tt.a) != rubricKey(tt.b) {
			t.Errorf("rubricKey(%q) != rubricKey(%q)", tt.a, tt.b)
		}
	}
	if rubricKey("Маркетинг") == rubricKey("Маркетинг B2B") {
		t.Error("different names share a key")
	}
}
