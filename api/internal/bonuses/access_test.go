package bonuses

import (
	"context"
	"errors"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type fakeUsers map[string]string // email → onec ref

func (f fakeUsers) FindByEmail(_ context.Context, email string) (auth.User, error) {
	if ref, ok := f[email]; ok {
		return auth.User{Email: email, OneCRef: ref}, nil
	}
	return auth.User{}, auth.ErrNotFound
}

type fakeOrg struct{ auth.OrgLookup }

func (fakeOrg) UnitFor(ref string) string { return "unit-of-" + ref }

type fakeTasks map[string]tasks.Task

func (f fakeTasks) Get(_ context.Context, id string) (tasks.Task, error) {
	if t, ok := f[id]; ok {
		return t, nil
	}
	return tasks.Task{}, errors.New("gone")
}

func TestReportCutToViewer(t *testing.T) {
	h := (&Handler{}).WithAccess(fakeUsers{"mine@x": "m", "other@x": "o"}, fakeOrg{}, fakeTasks{
		"T1": {ID: "T1", UnitID: "unit-of-m"},
		"T2": {ID: "T2", UnitID: "unit-of-m", Restricted: true},
	})
	recs := []Record{
		{UserEmail: "mine@x", TaskID: "T1", TaskTitle: "open"},
		{UserEmail: "mine@x", TaskID: "T2", TaskTitle: "secret"},
		{UserEmail: "other@x", TaskID: "T1", TaskTitle: "open"},
		{UserEmail: "chief@x", TaskID: "T9", TaskTitle: "own, task gone"},
		{UserEmail: "unknown@x", TaskID: "T1", TaskTitle: "open"},
	}
	ctx := context.Background()
	chief := &httpx.Claims{Email: "chief@x", Scope: []string{"unit-of-m"}}

	got := h.visibleTo(ctx, chief, recs)
	if len(got) != 3 || got[0].UserEmail != "mine@x" || got[2].UserEmail != "chief@x" {
		t.Fatalf("chief sees %+v", got)
	}
	titled := h.hideTitles(ctx, chief, got)
	if titled[0].TaskTitle != "open" || titled[1].TaskTitle != "" || titled[1].TaskID != "" || titled[2].TaskTitle != "" {
		t.Errorf("titles: %+v", titled)
	}
	if got[1].TaskTitle != "secret" {
		t.Error("hiding changed the source records")
	}
	admin := &httpx.Claims{Email: "r@x", SystemRole: auth.SysAdmin}
	if len(h.visibleTo(ctx, admin, recs)) != len(recs) || h.hideTitles(ctx, admin, recs)[1].TaskTitle != "secret" {
		t.Error("admin must see all")
	}
	if n := len(h.visibleTo(ctx, &httpx.Claims{Email: "c@x", Scope: []string{"elsewhere"}}, recs)); n != 0 {
		t.Errorf("chief elsewhere sees %d", n)
	}
	if n := len((&Handler{}).visibleTo(ctx, chief, recs)); n != 1 {
		t.Errorf("without access wiring: %d, want only their own", n)
	}
}
