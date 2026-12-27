package wikigraph

import (
	"context"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

type cardCatalog struct{}

func (cardCatalog) List(context.Context) ([]responsibility.Node, error) { return nil, nil }

type cardMatrix struct{}

func (cardMatrix) List(context.Context, responsibility.MatrixFilter) ([]responsibility.Row, error) {
	return nil, nil
}

type cardDocs struct{ metas []documents.Meta }

func (d cardDocs) ListCards(context.Context) ([]documents.Meta, error)     { return d.metas, nil }
func (d cardDocs) ListLinks(context.Context) ([]documents.DocLinks, error) { return nil, nil }
func (d cardDocs) Get(context.Context, string) (documents.Document, error) {
	return documents.Document{}, documents.ErrNotFound
}

// Every document is in the graph as its card (G107): a closed one is marked
// so, a project's or a section's only in the full index — the one system
// admins and the graph editors read.
func TestIndexHoldsEveryCard(t *testing.T) {
	open := documents.Meta{ID: "DC-open", Title: "Регламент", Status: documents.StatusManual}
	chiefs := documents.Meta{ID: "DC-chiefs", Title: "Інструкції менеджера", Status: documents.StatusImported,
		Access: documents.AccessChiefs, Source: &documents.Source{URL: "https://notion.so/p-1", NormKey: "notion:1"}}
	project := documents.Meta{ID: "DC-proj", Title: "Бриф", Status: documents.StatusManual,
		Access: documents.AccessProject, ProjectIDs: []string{"pj1"}}
	section := documents.Meta{ID: "DC-sec", Title: "Звіт", Status: documents.StatusManual, Section: "review"}
	metas := []documents.Meta{open, chiefs.Card(), project.Card(), section.Card()}

	svc := NewService(cardCatalog{}, cardMatrix{}, cardDocs{metas}, nil, nil, nil, nil, "https://ops.test")
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	admin := httpx.WithClaims(context.Background(), &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin})
	user := httpx.WithClaims(context.Background(), &httpx.Claims{Email: "u@x"})

	full, pub := svc.IndexFor(admin), svc.IndexFor(user)
	for _, id := range []string{"DC-open", "DC-chiefs", "DC-proj", "DC-sec"} {
		if full.Docs[id] == nil {
			t.Errorf("full index lacks %s", id)
		}
	}
	for id, want := range map[string]bool{"DC-open": true, "DC-chiefs": true, "DC-proj": false, "DC-sec": false} {
		if got := pub.Docs[id] != nil; got != want {
			t.Errorf("public index has %s = %v, want %v", id, got, want)
		}
	}
	if svc.IndexFor(context.Background()) != pub {
		t.Error("a caller without claims is answered from the public index")
	}

	d := pub.Docs["DC-chiefs"]
	if !d.Restricted || d.Access != documents.AccessChiefs || d.URL != "" {
		t.Errorf("closed card: restricted=%v access=%q url=%q", d.Restricted, d.Access, d.URL)
	}
	if pub.Docs["DC-open"].Restricted {
		t.Error("an open document is not restricted")
	}

	e := NewMethods(svc).GetDocument(user, "DC-chiefs")
	if e.Error != "" || e.Meta["contentRestricted"] != "yes" || e.Meta["access"] != documents.AccessChiefs || e.Meta["sourceUrl"] != "" {
		t.Errorf("get_document on a closed card: error=%q meta=%v", e.Error, e.Meta)
	}
	if e := NewMethods(svc).GetDocument(user, "DC-proj"); e.Error == "" {
		t.Error("a project's material is not found by a common user")
	}
	if e := NewMethods(svc).GetDocument(admin, "DC-proj"); e.Error != "" || e.Meta["access"] != documents.AccessProject {
		t.Errorf("admin get_document on a project material: error=%q meta=%v", e.Error, e.Meta)
	}
}
