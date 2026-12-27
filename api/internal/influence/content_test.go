package influence

import (
	"context"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
	"github.com/xuri/excelize/v2"
)

func TestContentMerge(t *testing.T) {
	for _, e := range []TransferEntity{ContentNew, ContentOrders, ContentTiktok} {
		t.Run(string(e), func(t *testing.T) {
			prev := contentDefaults(e, "one")
			prev.Name = "Keep"
			prev.Types = []string{"Custom"}
			head := []string{"name", "types"}
			cells := []string{"", ""}
			if e != ContentNew {
				sum := 12.5
				prev.Sum = &sum
				prev.TgShared = true
				head = append(head, "sum", "tgShared")
				cells = append(cells, "0", "false")
			}
			merged, _, err := mergeContentCells(prev, e, head, cells)
			if err != nil || merged.Name != "Keep" || !reflect.DeepEqual(merged.Types, prev.Types) {
				t.Fatalf("blank merge: %+v %v", merged, err)
			}
			if e != ContentNew && (*merged.Sum != 0 || merged.TgShared || *prev.Sum != 12.5) {
				t.Fatalf("explicit zeros: %+v", merged)
			}
			again, _, err := mergeContentCells(merged, e, head, cells)
			if err != nil || !reflect.DeepEqual(again, merged) {
				t.Fatalf("repeat: %+v %v", again, err)
			}
		})
	}
}
func TestContentSamples(t *testing.T) {
	for _, tc := range []struct {
		csv  string
		want []sampleCandidate
	}{
		{"Назва;Зразок\nBase;\nBASE;так\nРазом;\nOther;ні", []sampleCandidate{{Name: "Base", Ready: true}, {Name: "Other"}}},
		{"Назва,Статус\nBase,готовий\nOther,Зразок готовий", []sampleCandidate{{Name: "Base"}, {Name: "Other", Ready: true}}},
		{"Pro Base", []sampleCandidate{{Name: "Pro Base"}}},
	} {
		got, err := sampleCandidates("sheet.csv", []byte(tc.csv))
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q: %+v %v", tc.csv, got, err)
		}
	}
}

type contentRules struct{}

func (contentRules) All(context.Context) ([]sections.Rule, error) {
	return []sections.Rule{{Key: sections.Influence, UserIDs: []string{"member"}}}, nil
}
func (contentRules) Put(context.Context, sections.Rule) error      { return nil }
func (contentRules) Record(context.Context, sections.Change) error { return nil }
func (contentRules) Changes(context.Context, string, int64) ([]sections.Change, error) {
	return nil, nil
}
func TestContentSectionRights(t *testing.T) {
	svc := sections.NewService(contentRules{}, nil)
	if err := svc.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	router.Use(sections.Require(svc, sections.Influence))
	NewHandler(nil, nil).ContentRoutes(router)
	for _, tc := range []struct {
		method, path, id, role string
		code                   int
	}{
		{"GET", "/influence/content", "other", "user", 403},
		{"POST", "/influence/content/contentNew", "other", "admin", 403},
		{"PATCH", "/influence/content/contentOrders/x", "other", "user", 403},
		{"DELETE", "/influence/content/contentTiktok/x", "other", "admin", 403},
		{"POST", "/influence/content/new-file", "other", "user", 403},
		{"POST", "/influence/content/unknown", "member", "user", 404}, // Reaches the handler.
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r = r.WithContext(httpx.WithClaims(r.Context(), &httpx.Claims{UserID: tc.id, SystemRole: tc.role}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Errorf("%s %s: %d", tc.method, tc.path, w.Code)
		}
	}
}

func TestContentSamplesWorkbook(t *testing.T) {
	workbook := excelize.NewFile()
	defer workbook.Close()
	const ready = "Зразок готовий"
	if _, err := workbook.NewSheet(ready); err != nil {
		t.Fatal(err)
	}
	for _, part := range []struct{ sheet, cell, name string }{
		{"Sheet1", "A1", "Назва"}, {"Sheet1", "A2", "Base"},
		{ready, "B2", "Товар"}, {ready, "B3", "BASE"}, {ready, "B4", "Gel"},
	} {
		if err := workbook.SetCellStr(part.sheet, part.cell, part.name); err != nil {
			t.Fatal(err)
		}
	}
	data, err := workbook.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	got, err := sampleCandidates("new.xlsx", data.Bytes())
	want := []sampleCandidate{{Name: "Base", Ready: true}, {Name: "Gel", Ready: true}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("workbook: %+v %v", got, err)
	}
}

func TestContentFileUnderAnotherEntity(t *testing.T) {
	for _, e := range []TransferEntity{ContentNew, ContentOrders, ContentTiktok} {
		header := append([]string{string(e) + " ID"}, strings.Fields(contentColumns(e))...)
		for _, want := range []TransferEntity{TransferBloggers, TransferCountries, TransferPlans, TransferAds} {
			var wrong *WrongEntityError
			if err := checkEntity(header, want); !errors.As(err, &wrong) || wrong.LooksLike != e {
				t.Errorf("%s as %s: %v", e, want, err)
			}
		}
	}
}
