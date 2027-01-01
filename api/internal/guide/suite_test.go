package guide

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// suiteWorkbook mirrors the architect's file: a readme sheet first, then the
// tests under a header with long multi-line captions.
func suiteWorkbook(t *testing.T, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", "Як читати")
	_ = f.SetCellValue("Як читати", "A1", "Тест-сьют MVP v1.10 — бот-гід")
	_ = f.SetCellValue("Як читати", "A2", "Запит із колонки D віддається боту дослівно.")
	if _, err := f.NewSheet("Тести v1.10"); err != nil {
		t.Fatal(err)
	}
	head := []any{"ID", "Критерій", "Форма\n(Мозок v1.5)", "Запит користувача", "Очікувана відповідь",
		"На що дивимось (умова проходження)", "Звідки число", "Сценарій", "Походження рядка",
		"Звірка з графом 03.11.2026 (зроблена 11.11.2026)"}
	_ = f.SetSheetRow("Тести v1.10", "A1", &head)
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		_ = f.SetSheetRow("Тести v1.10", cell, &r)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseSuiteXLSX(t *testing.T) {
	data := suiteWorkbook(t, [][]any{
		{"T-10", "1 Повнота", "—", "Хто за «ент»?", "e10", "c10", "s10", "С-01", "v1.6 без змін", "Тримається."},
		{"T-2", "1 Повнота", "—", "Скільки задач?", "888", "рівно 888", "граф", "", "v1.6 без змін", ""},
		{"T-20", "4", "—", "Кого зачепить?", "92", "", "", "", "v1.6, знято — замінений T-42", ""},
		{"T-21", "4", "—", "Це інструкція?", "так", "", "", "", "v1.6, позначку «частково» знято", ""},
		{"", "", "", "рядок без id", "", "", "", "", "", ""},
	})
	tests, version, err := ParseSuite(data, "Тестсьют_MVP_v1_10_17_11_2026.xlsx")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if version != "v1.10" {
		t.Errorf("version = %q, want v1.10", version)
	}
	ids := []string{}
	for _, x := range tests {
		ids = append(ids, x.ID)
	}
	if got := len(tests); got != 4 || ids[0] != "T-2" || ids[1] != "T-10" || ids[2] != "T-20" || ids[3] != "T-21" {
		t.Fatalf("ids = %v, want [T-2 T-10 T-20 T-21]", ids)
	}
	x := tests[1]
	if x.Question != "Хто за «ент»?" || x.Expected != "e10" || x.Check != "c10" || x.Source != "s10" ||
		x.Scenario != "С-01" || x.Origin != "v1.6 без змін" || x.Reconcile != "Тримається." || x.Form != "—" {
		t.Errorf("T-10 fields = %+v", x)
	}
	if !tests[2].Retired {
		t.Error("T-20 (знято — замінений) must be retired")
	}
	if tests[3].Retired {
		t.Error("T-21 (позначку знято) must stay active")
	}
}

func TestParseSuiteCSVAndJSON(t *testing.T) {
	csv := "\uFEFF\"test\",\"question\",\"verdict\"\r\nCLOSED-1,Яка собівартість?,pass\r\nT-01,Скільки?,\r\n"
	tests, _, err := ParseSuite([]byte(csv), "export.csv")
	if err != nil || len(tests) != 2 || tests[0].ID != "CLOSED-1" || tests[1].Question != "Скільки?" {
		t.Fatalf("csv: %v %+v", err, tests)
	}
	export := "\uFEFF\"test\",\"question\",\"form\",\"source\",\"scenario\",\"reconcile\",\"retired\"\r\n\"T1\",\"Q\",\"F\",\"S\",\"A\",\"R\",\"yes\"\r\n"
	tests, _, err = ParseSuite([]byte(export), "export.csv")
	if err != nil || len(tests) != 1 || !tests[0].Retired || tests[0].Form != "F" || tests[0].Source != "S" || tests[0].Scenario != "A" || tests[0].Reconcile != "R" {
		t.Fatalf("export: %v %+v", err, tests)
	}
	js := "\uFEFF" + `{"version":"v1.7 (04.11.2026)","tests":[{"id":"T-36","criterion":"1","question":"Q","expected":"E","check":"C","source":"S"}]}`
	tests, version, err := ParseSuite([]byte(js), "test-suite.json")
	if err != nil || version != "v1.7" || len(tests) != 1 || tests[0].Check != "C" {
		t.Fatalf("json: %v %q %+v", err, version, tests)
	}
	if _, _, err := ParseSuite([]byte("a,b\n1,2\n"), "x.csv"); err != ErrSuiteNoHeader {
		t.Errorf("no header: err = %v", err)
	}
}

func TestTestKeyLess(t *testing.T) {
	ts := []SuiteTest{{ID: "T-10"}, {ID: "T-01"}, {ID: "CLOSED-2"}, {ID: "T-2"}, {ID: "CLOSED-1"}}
	SortTests(ts)
	want := []string{"CLOSED-1", "CLOSED-2", "T-01", "T-2", "T-10"}
	for i, w := range want {
		if ts[i].ID != w {
			t.Fatalf("order = %v, want %v", ts, want)
		}
	}
}

type memSuite struct {
	tests map[string]SuiteTest
	meta  SuiteMeta
}

func (m *memSuite) ListTests(context.Context) ([]SuiteTest, error) {
	out := []SuiteTest{}
	for _, t := range m.tests {
		out = append(out, t)
	}
	SortTests(out)
	return out, nil
}
func (m *memSuite) SuiteMeta(context.Context) (SuiteMeta, error) { return m.meta, nil }
func (m *memSuite) UpsertTests(_ context.Context, ts []SuiteTest, meta SuiteMeta) error {
	for _, t := range ts {
		m.tests[t.ID] = t
	}
	m.meta = meta
	return nil
}

func importSuite(t *testing.T, h *SuiteHandler, name string, data []byte) (*httptest.ResponseRecorder, SuiteMeta) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/guide/tests/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(httpx.WithClaims(req.Context(), adminClaims))
	rec := httptest.NewRecorder()
	h.Import(rec, req)
	var m SuiteMeta
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return rec, m
}

func TestSuiteImportUpserts(t *testing.T) {
	store := &memSuite{tests: map[string]SuiteTest{
		"CLOSED-1": {ID: "CLOSED-1", Question: "Яка собівартість?", Version: "v1.7"},
		"T-2":      {ID: "T-2", Question: "Скільки задач?", Criterion: "1 Повнота", Expected: "888", Check: "рівно 888", Source: "граф", Form: "—", Origin: "v1.6 без змін", Version: "v1.7"},
		"T-10":     {ID: "T-10", Question: "старе питання", Version: "v1.7"},
	}}
	h := NewSuiteHandler(store)
	h.now = func() time.Time { return time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC) }
	data := suiteWorkbook(t, [][]any{
		{"T-2", "1 Повнота", "—", "Скільки задач?", "888", "рівно 888", "граф", "", "v1.6 без змін", ""},
		{"T-10", "1", "—", "нове питання", "", "", "", "", "v1.7 новий", ""},
		{"T-42", "4", "—", "Кого зачепить?", "82", "", "", "", "v1.7 новий", ""},
	})
	rec, m := importSuite(t, h, "Тестсьют_MVP_v1_10.xlsx", data)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	if m.Created != 1 || m.Updated != 1 || m.Unchanged != 1 || m.Version != "v1.10" {
		t.Errorf("meta = %+v, want 1 created / 1 updated / 1 unchanged, v1.10", m)
	}
	if got := store.tests["T-2"].Version; got != "v1.7" {
		t.Errorf("unchanged T-2 version = %q, want kept v1.7", got)
	}
	if got := store.tests["T-10"]; got.Question != "нове питання" || got.Version != "v1.10" || got.By != adminClaims.Email {
		t.Errorf("updated T-10 = %+v", got)
	}
	if _, ok := store.tests["CLOSED-1"]; !ok {
		t.Error("a test absent from the file must stay")
	}
	if rec, _ := importSuite(t, h, "x.csv", []byte("a,b\n1,2\n")); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("headerless file: %d, want 422", rec.Code)
	}
}
