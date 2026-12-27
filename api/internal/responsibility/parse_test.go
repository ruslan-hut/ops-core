package responsibility

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// matrixCSV mirrors the real responsibility-matrix export: junk usage-note
// columns on the right, a merged-region blank under Процесс(ы), owner cells
// on some rows only.
const matrixCSV = `Процесс(ы),Оунер Процесса,Подпроцесс,Отв. Подпроцесса,Задача,Відп. за задачу / Посада,Відп. за задачу / Працівник,Інструменти для роботи,Регламенти / Інструкції / Навчання,Регламенти / Політики / Інструкції / Навчання,Блок-схема процессу,,как пользоваться Матрицей:,https://tldv.io/app/meetings/xyz
Управление маркетинговым Road-map,CMO,Управление ассортиментом,,"Определение потребности в позиции, первый заказ",Маркетолог,,https://drive.google.com/d/1,https://notion.so/reg1,,https://miro.com/board/1,,,
,,,,Определение кто разрабатывает позицию,CMO,Артеменко Ксенія Андріївна,,,https://notion.so/reg2,,,,
,,Другой подпроцесс,CMO,Третья задача,,,,,,,,,
`

func TestParseMatrixSheetCSV(t *testing.T) {
	rows, err := ParseMatrixSheet([]byte(matrixCSV))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3: %+v", len(rows), rows)
	}
	r0 := rows[0]
	if len(r0.ProcessNames) != 1 || r0.ProcessNames[0] != "Управление маркетинговым Road-map" || r0.ProcessOwners[0] != "CMO" {
		t.Errorf("row0 process = %v/%v", r0.ProcessNames, r0.ProcessOwners)
	}
	if r0.Subprocess != "Управление ассортиментом" {
		t.Errorf("row0 subprocess = %q", r0.Subprocess)
	}
	if len(r0.Positions) != 1 || r0.Positions[0] != "Маркетолог" {
		t.Errorf("row0 positions = %v", r0.Positions)
	}
	if len(r0.Tools) != 1 || r0.Tools[0] != "https://drive.google.com/d/1" {
		t.Errorf("row0 tools = %v", r0.Tools)
	}
	if len(r0.Regulations) != 1 || r0.Regulations[0] != "https://notion.so/reg1" {
		t.Errorf("row0 regulations = %v", r0.Regulations)
	}
	if r0.Flowchart != "https://miro.com/board/1" {
		t.Errorf("row0 flowchart = %q", r0.Flowchart)
	}

	// Merged-region carry-down: row1 inherits process AND subprocess.
	r1 := rows[1]
	if r1.ProcessNames[0] != "Управление маркетинговым Road-map" || r1.Subprocess != "Управление ассортиментом" {
		t.Errorf("row1 carry-down failed: %v / %q", r1.ProcessNames, r1.Subprocess)
	}
	if len(r1.Regulations) != 1 || r1.Regulations[0] != "https://notion.so/reg2" {
		t.Errorf("row1 regulations = %v", r1.Regulations)
	}

	// Row2: new subprocess replaces the carried one; subprocess owner set.
	r2 := rows[2]
	if r2.Subprocess != "Другой подпроцесс" || r2.SubprocessOwners[0] != "CMO" {
		t.Errorf("row2 subprocess = %q/%v", r2.Subprocess, r2.SubprocessOwners)
	}
}

// List cells: comma-separated values with double quotes protecting embedded
// commas; repeats collapse to unique records.
func TestParseMatrixSheetListCells(t *testing.T) {
	csv := "Процесс;Оунер Процесса;Задача;Відп. за задачу / Посада;Відп. за задачу / Працівник\n" +
		"\"Типсы, Пробники, \"\"Тестовые зоны, бренд зоны (оффлайн)\"\"\";CMO, CMO, CPO;Задача 1;CMO, Маркетолог джун;Іванов Іван, Петров Петро\n"
	rows, err := ParseMatrixSheet([]byte(csv))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	r := rows[0]
	want := []string{"Типсы", "Пробники", "Тестовые зоны, бренд зоны (оффлайн)"}
	if len(r.ProcessNames) != 3 || r.ProcessNames[0] != want[0] || r.ProcessNames[1] != want[1] || r.ProcessNames[2] != want[2] {
		t.Errorf("processes = %v, want %v", r.ProcessNames, want)
	}
	if len(r.ProcessOwners) != 2 || r.ProcessOwners[0] != "CMO" || r.ProcessOwners[1] != "CPO" {
		t.Errorf("owners = %v, want unique [CMO CPO]", r.ProcessOwners)
	}
	if len(r.Positions) != 2 || r.Positions[0] != "CMO" || r.Positions[1] != "Маркетолог джун" {
		t.Errorf("positions = %v", r.Positions)
	}
	if r.Task != "Задача 1" {
		t.Errorf("the «Працівник» column must not be read as the task: %q", r.Task)
	}
}

// Commas inside parentheses or brackets are part of the name, not list
// separators — a clarifying tail like "(условия, поиск, выбор)" must not
// explode one process into three.
func TestParseMatrixSheetParensKeepCommas(t *testing.T) {
	csv := "Процесс;Оунер Процесса;Задача;Відп. за задачу / Працівник\n" +
		"Работа с подрядчиками (условия, поиск, выбор) [маркетинг], Другой процесс;CMO, CPO;Задача 1;Іванов Іван\n"
	rows, err := ParseMatrixSheet([]byte(csv))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	r := rows[0]
	want := []string{"Работа с подрядчиками (условия, поиск, выбор) [маркетинг]", "Другой процесс"}
	if len(r.ProcessNames) != 2 || r.ProcessNames[0] != want[0] || r.ProcessNames[1] != want[1] {
		t.Errorf("processes = %v, want %v", r.ProcessNames, want)
	}
	if len(r.ProcessOwners) != 2 || r.ProcessOwners[1] != "CPO" {
		t.Errorf("owners = %v", r.ProcessOwners)
	}
}

// The subprocess cell is never split as a list — a task line belongs to
// exactly one subprocess, commas and all.
func TestParseMatrixSheetSubprocessCellStaysWhole(t *testing.T) {
	csv := "Процесс;Підпроцес;Задача\n" +
		"Процесс А;Заказы, оплаты и доставка, Возвраты;Задача 1\n"
	rows, err := ParseMatrixSheet([]byte(csv))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	r := rows[0]
	if r.Subprocess != "Заказы, оплаты и доставка, Возвраты" {
		t.Errorf("subprocess = %q, want the whole cell as one name", r.Subprocess)
	}
}

func TestParseMatrixSheetBOMAndSemicolon(t *testing.T) {
	csv := "\uFEFF" + "Процесс;Оунер Процесса;Задача;Відп. за задачу / Посада\nПроцесс А;CMO;Задача 1;Маркетолог\n"
	rows, err := ParseMatrixSheet([]byte(csv))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 1 || rows[0].Task != "Задача 1" || rows[0].Positions[0] != "Маркетолог" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestParseMatrixSheetHeaderDeep(t *testing.T) {
	csv := "Матрица ответственности,,,\nверсия 2,,,\nПроцесс,Задача,Відп. за задачу / Посада,\nП1,Т1,Роль1,\n"
	rows, err := ParseMatrixSheet([]byte(csv))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 1 || rows[0].Task != "Т1" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestParseMatrixSheetNoHeader(t *testing.T) {
	if _, err := ParseMatrixSheet([]byte("a,b,c\n1,2,3\n")); err != ErrHeaderNotFound {
		t.Fatalf("err = %v, want ErrHeaderNotFound", err)
	}
}

func TestParseMatrixSheetTooManyRows(t *testing.T) {
	var b strings.Builder
	b.WriteString("Задача\n")
	for i := 0; i < maxImportRows+1; i++ {
		b.WriteString("t\n")
	}
	if _, err := ParseMatrixSheet([]byte(b.String())); err != ErrTooManyRows {
		t.Fatalf("err = %v, want ErrTooManyRows", err)
	}
}

// The row cap must count data rows, not raw grid rows: XLSX exports carry
// thousands of styled-but-empty trailing rows that GetRows materialises.
func TestParseMatrixSheetTrailingEmptyRowsIgnoredByCap(t *testing.T) {
	var b strings.Builder
	b.WriteString("Процесс,Задача,Відп. за задачу / Посада\n")
	b.WriteString("P1,Т1,Роль1\n")
	for i := 0; i < maxImportRows+10; i++ {
		b.WriteString(",,\n")
	}
	rows, err := ParseMatrixSheet([]byte(b.String()))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 1 || rows[0].Task != "Т1" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestParseCatalogSheetTrailingEmptyRowsIgnoredByCap(t *testing.T) {
	var b strings.Builder
	b.WriteString("Макро-процесс,Процесс,Оунер Процесса\n")
	b.WriteString("М1,P1,CPO\n")
	for i := 0; i < maxImportRows+10; i++ {
		b.WriteString(",,\n")
	}
	rows, err := ParseCatalogSheet([]byte(b.String()))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// The empty rows must not become phantom data rows via macro carry-down.
	if len(rows) != 1 || rows[0].Macro != "М1" {
		t.Fatalf("rows = %+v", rows)
	}
}

// catalogCSV mirrors the real wide export: subprocess names scattered in
// trailing columns, macro carried down by merge.
const catalogCSV = `Макро-процесс,Отв. за Макро-Процесс,Процесс,Оунер Процесса,Подпроцессы,Отв. Подпроцесса,,,
Управление продуктом,CPO,Разработка нового продукта,CPO,Анализ рынка,CPO,Создание карточки,,Категоризация ассортимента
,,Контроль условий,CFO,,,Бухгалтерский учет,,
`

func TestParseCatalogSheetCSV(t *testing.T) {
	rows, err := ParseCatalogSheet([]byte(catalogCSV))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d: %+v", len(rows), rows)
	}
	r0 := rows[0]
	if r0.Macro != "Управление продуктом" || r0.MacroOwner != "CPO" {
		t.Errorf("row0 macro = %q/%q", r0.Macro, r0.MacroOwner)
	}
	if r0.Process != "Разработка нового продукта" || r0.ProcessOwner != "CPO" {
		t.Errorf("row0 process = %q/%q", r0.Process, r0.ProcessOwner)
	}
	if len(r0.Subprocesses) != 3 {
		t.Fatalf("row0 subprocesses = %+v", r0.Subprocesses)
	}
	if r0.Subprocesses[0].Name != "Анализ рынка" || r0.Subprocesses[0].Owner != "CPO" {
		t.Errorf("row0 sub0 = %+v", r0.Subprocesses[0])
	}
	if r0.Subprocesses[1].Name != "Создание карточки" || r0.Subprocesses[2].Name != "Категоризация ассортимента" {
		t.Errorf("row0 subs = %+v", r0.Subprocesses)
	}

	// Carry-down macro; different process on row 1.
	r1 := rows[1]
	if r1.Macro != "Управление продуктом" || r1.Process != "Контроль условий" {
		t.Errorf("row1 = %q / %q", r1.Macro, r1.Process)
	}
	if len(r1.Subprocesses) != 1 || r1.Subprocesses[0].Name != "Бухгалтерский учет" {
		t.Errorf("row1 subs = %+v", r1.Subprocesses)
	}
}

func TestParseXLSX(t *testing.T) {
	f := excelize.NewFile()
	sheet := f.GetSheetName(0)
	data := [][]string{
		{"Процесс(ы)", "Оунер Процесса", "Задача", "Відп. за задачу / Посада"},
		{"Процесс А", "CMO", "Задача 1", "Маркетолог"},
		{"", "", "Задача 2", "CMO"},
	}
	for i, row := range data {
		for j, cell := range row {
			name, _ := excelize.CoordinatesToCellName(j+1, i+1)
			if err := f.SetCellStr(sheet, name, cell); err != nil {
				t.Fatal(err)
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	rows, err := ParseMatrixSheet(buf.Bytes())
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if len(rows[1].ProcessNames) != 1 || rows[1].ProcessNames[0] != "Процесс А" {
		t.Errorf("carry-down in xlsx failed: %+v", rows[1])
	}
}

func TestParseXLSXHyperlinks(t *testing.T) {
	f := excelize.NewFile()
	sheet := f.GetSheetName(0)
	data := [][]string{
		{"Процесс(ы)", "Оунер Процесса", "Задача", "Інструменти для роботи", "Регламенти", "Посилання на блок-схему"},
		{"Процесс А", "CMO", "Задача 1", "Форма Заявки на створення Картки", "https://reg.example/doc", "Блок-схема Процесу"},
		{"Процесс А", "CMO", "Задача 2", "1С, Notion", "", "gid-only link"},
	}
	for i, row := range data {
		for j, cell := range row {
			name, _ := excelize.CoordinatesToCellName(j+1, i+1)
			if err := f.SetCellStr(sheet, name, cell); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Google-style export: the cell text is a human title, the URL rides on
	// the cell as a hyperlink.
	for cell, url := range map[string]string{
		"D2": "https://forms.example/card",
		"E2": "https://reg.example/doc",
		"F2": "https://drive.example/flow",
	} {
		if err := f.SetCellHyperLink(sheet, cell, url, "External"); err != nil {
			t.Fatal(err)
		}
	}
	// Internal workbook link (another tab) must not leak into the import.
	if err := f.SetCellHyperLink(sheet, "F3", "Sheet1!A1", "Location"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	rows, err := ParseMatrixSheet(buf.Bytes())
	if err != nil {
		t.Fatalf("parse xlsx: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	r0 := rows[0]
	if len(r0.Tools) != 1 || r0.Tools[0] != "[Форма Заявки на створення Картки](https://forms.example/card)" {
		t.Errorf("tools = %+v", r0.Tools)
	}
	if len(r0.Regulations) != 1 || r0.Regulations[0] != "https://reg.example/doc" {
		t.Errorf("regulations = %+v", r0.Regulations)
	}
	if r0.Flowchart != "https://drive.example/flow" {
		t.Errorf("flowchart = %q", r0.Flowchart)
	}
	r1 := rows[1]
	if len(r1.Tools) != 1 || r1.Tools[0] != "1С, Notion" {
		t.Errorf("plain tools = %+v", r1.Tools)
	}
	if r1.Flowchart != "gid-only link" {
		t.Errorf("internal link leaked: %q", r1.Flowchart)
	}
}

func TestSplitLinked(t *testing.T) {
	cases := []struct {
		cell, url string
		want      []string
	}{
		{"Назва форми", "", []string{"Назва форми"}},
		{"Назва форми", "https://a.example/x", []string{"[Назва форми](https://a.example/x)"}},
		{"Назва\nу два рядки", "https://a.example/x", []string{"[Назва у два рядки](https://a.example/x)"}},
		{"https://a.example/x", "https://a.example/x", []string{"https://a.example/x"}},
		{"https://a.example/x https://b.example/y", "https://a.example/x", []string{"https://a.example/x", "https://b.example/y"}},
	}
	for _, c := range cases {
		got := splitLinked(c.cell, c.url)
		if len(got) != len(c.want) {
			t.Errorf("splitLinked(%q, %q) = %v, want %v", c.cell, c.url, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("splitLinked(%q, %q)[%d] = %q, want %q", c.cell, c.url, i, got[i], c.want[i])
			}
		}
	}
}

func TestSplitLinks(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"https://a.example/x", []string{"https://a.example/x"}},
		{"https://a.example/x https://b.example/y", []string{"https://a.example/x", "https://b.example/y"}},
		{"1С, Notion", []string{"1С, Notion"}},
		{"https://a.example/x\nNotion workspace", []string{"https://a.example/x", "Notion workspace"}},
	}
	for _, c := range cases {
		got := splitLinks(c.in)
		if len(got) != len(c.want) {
			t.Errorf("splitLinks(%q) = %v, want %v", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("splitLinks(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}
