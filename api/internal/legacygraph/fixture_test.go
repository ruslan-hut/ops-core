package legacygraph

import (
	"context"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/documents"
	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// fakeOrg maps unit ids to live position names.
type fakeOrg map[string]string

func (f fakeOrg) PositionName(id string) string { return f[id] }

// fakeIdentity maps caller emails to their 1C posts.
type fakeIdentity map[string][]CallerPost

func (f fakeIdentity) PostsForEmail(email string) []CallerPost { return f[email] }

// fixtureIdentity mirrors the fixture rows: Ksenia holds the linked
// marketing position (in the matrix), Bohdan holds CMO (owner-only unit —
// present in the tree, absent from the matrix positions), and
// nobody@example.com has no 1C link at all.
func fixtureIdentity() fakeIdentity {
	return fakeIdentity{
		"ksenia@example.com": {{
			PositionID: "u-mkt", PositionName: "Маркетолог",
			DepartmentID: "u-dept", DepartmentName: "Відділ маркетингу",
		}},
		"bohdan@example.com": {{
			PositionID: "u-cmo", PositionName: "CMO",
			DepartmentID: "u-dept", DepartmentName: "Відділ маркетингу",
			Secondary: true,
		}},
	}
}

const (
	notionURL  = "https://www.notion.so/Sample-Event-Reglament-0123456789abcdef0123456789abcdef"
	gdocURL    = "https://docs.google.com/document/d/UNREG123/edit"
	strayURL   = "https://docs.google.com/document/d/STRAY456/edit"
	wikiDocURL = "https://ops.example.com/wiki/doc/DC2"
)

// fixtureInput models a small but complete slice of the real data: one
// macro, two processes, two subprocesses (one zero-covered), five rows
// including a duplicate and a legitimate fan-out, two registered documents
// (one stitched to the matrix, one a hub with related pages) and one
// matrix link with no registered document.
func fixtureInput() Input {
	nodes := []responsibility.Node{
		{ID: "PC-M1", Kind: responsibility.KindMacro, Name: "Маркетинг"},
		{ID: "PC-P1", Kind: responsibility.KindProcess, Name: "Івенти виїзні", ParentID: "PC-M1",
			Owner: responsibility.PositionRef{Raw: "CMO", UnitID: "u-cmo"}},
		{ID: "PC-P2", Kind: responsibility.KindProcess, Name: "Виставка", ParentID: "PC-M1"},
		{ID: "PC-S1", Kind: responsibility.KindSubprocess, Name: "Бронювання локації", ParentID: "PC-P1"},
		{ID: "PC-S2", Kind: responsibility.KindSubprocess, Name: "Пошук підрядників", ParentID: "PC-P1"},
	}
	rows := []responsibility.Row{
		{
			ID: "RR1", Order: 1,
			ProcessID: "PC-P1", ProcessName: "Івенти виїзні",
			SubprocessID: "PC-S1", SubprocessName: "Бронювання локації",
			Task:     "Бронювання локації під івент",
			Position: responsibility.PositionRef{Raw: "Маркетолог", UnitID: "u-mkt"},
			Employee: responsibility.EmployeeRef{Raw: "Ксенія Артеменко", Email: "ksenia@example.com"},
			Regulations: []string{
				"[Dark Event — Регламент](" + notionURL + ")",
			},
		},
		{
			ID: "RR2", Order: 2,
			ProcessID: "PC-P1", ProcessName: "Івенти виїзні",
			SubprocessID: "PC-S1", SubprocessName: "Бронювання локації",
			Task:     "Визначення вимог до локацій",
			Position: responsibility.PositionRef{Raw: "Івент-менеджер"}, // unlinked
		},
		{
			ID: "RR3", Order: 3,
			ProcessID: "PC-P2", ProcessName: "Виставка",
			Task:     "Підготовка стенду",
			Position: responsibility.PositionRef{Raw: "Маркетолог", UnitID: "u-mkt"},
			Tools:    []string{"[Регламент виставки](" + gdocURL + ")"},
		},
		{
			// Exact duplicate of RR1's identity (same process, subprocess
			// and task after normalization).
			ID: "RR4", Order: 4,
			ProcessID: "PC-P1", ProcessName: "Івенти  виїзні",
			SubprocessID: "PC-S1", SubprocessName: "Бронювання локації",
			Task:     "Бронювання  локації під івент",
			Position: responsibility.PositionRef{Raw: "Маркетолог", UnitID: "u-mkt"},
		},
		{
			// Fan-out: same subprocess+task text as RR1 but a different
			// process — a task done in several processes is several rows,
			// NOT a duplicate.
			ID: "RR5", Order: 5,
			ProcessID: "PC-P2", ProcessName: "Виставка",
			SubprocessName: "Бронювання локації",
			Task:           "Бронювання локації під івент",
			Position:       responsibility.PositionRef{Raw: "Маркетолог", UnitID: "u-mkt"},
		},
	}
	docs := []documents.Meta{
		{
			ID: "DC1", Title: "Dark Event — Регламент", Kind: documents.KindDocument,
			Status: documents.StatusImported,
			Source: &documents.Source{URL: notionURL, Provider: documents.ProviderNotion,
				NormKey: "notion:0123456789abcdef0123456789abcdef"},
		},
		{
			ID: "DC2", Title: "Онбординг хаб", Kind: documents.KindDocument,
			Status: documents.StatusManual,
		},
		{
			ID: "DC3", Title: "Самотній документ", Kind: documents.KindDocument,
			Status: documents.StatusManual,
		},
	}
	docLinks := []documents.DocLinks{
		{
			ID: "DC2", Title: "Онбординг хаб",
			Links: []documents.Section{
				{Type: documents.SecLink, URL: notionURL, Label: "Dark Event — Регламент"},
				{Type: documents.SecLink, URL: strayURL, Label: "Зовнішній матеріал"},
			},
		},
	}
	return Input{
		Nodes: nodes, Rows: rows, Docs: docs, DocLinks: docLinks,
		Org:     fakeOrg{"u-cmo": "CMO", "u-mkt": "Маркетолог"},
		BaseURL: "https://ops.example.com",
		BuiltAt: time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC),
	}
}

// Fake sources for Service-level tests.

type fakeCatalog []responsibility.Node

func (f fakeCatalog) List(context.Context) ([]responsibility.Node, error) { return f, nil }

type fakeMatrix []responsibility.Row

func (f fakeMatrix) List(context.Context, responsibility.MatrixFilter) ([]responsibility.Row, error) {
	return f, nil
}

type fakeDocs struct {
	metas []documents.Meta
	links []documents.DocLinks
	full  map[string]documents.Document
}

func (f fakeDocs) ListMeta(context.Context) ([]documents.Meta, error)      { return f.metas, nil }
func (f fakeDocs) ListLinks(context.Context) ([]documents.DocLinks, error) { return f.links, nil }
func (f fakeDocs) Get(_ context.Context, id string) (documents.Document, error) {
	d, ok := f.full[id]
	if !ok {
		return documents.Document{}, documents.ErrNotFound
	}
	return d, nil
}

// fixtureService builds a refreshed Service over the fixture input.
func fixtureService() *Service {
	in := fixtureInput()
	svc := NewService(
		fakeCatalog(in.Nodes),
		fakeMatrix(in.Rows),
		fakeDocs{
			metas: in.Docs,
			links: in.DocLinks,
			full: map[string]documents.Document{
				"DC1": {
					ID: "DC1", Title: "Dark Event — Регламент", Kind: documents.KindDocument,
					Status: documents.StatusImported, Lang: "uk",
					Sections: []documents.Section{
						{Type: documents.SecH1, Text: "Dark Event — Регламент"},
						{Type: documents.SecP, Text: "Порядок підготовки виїзного івенту."},
						{Type: documents.SecList, Items: []string{"Крок один", "Крок два"}, Ordered: true},
					},
				},
				"DC3": {
					ID: "DC3", Title: "Самотній документ", Kind: documents.KindDocument,
					Status: documents.StatusLinkOnly,
					Source: &documents.Source{URL: gdocURL, Provider: documents.ProviderGDoc},
				},
			},
		},
		in.Org,
		fixtureIdentity(),
		in.BaseURL,
	)
	if err := svc.Refresh(context.Background()); err != nil {
		panic(err)
	}
	return svc
}
