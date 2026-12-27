package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func workbookBytes(t *testing.T, fill func(f *excelize.File)) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	fill(f)
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipOf(t *testing.T, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestResolveMime(t *testing.T) {
	xlsx := workbookBytes(t, func(*excelize.File) {})
	macro := zipOf(t, "[Content_Types].xml", "xl/workbook.xml", "xl/vbaProject.bin")
	docx := zipOf(t, "[Content_Types].xml", "word/document.xml")
	docm := zipOf(t, "[Content_Types].xml", "word/document.xml", "word/vbaProject.bin")
	xlsb := zipOf(t, "[Content_Types].xml", "xl/workbook.bin")
	both := zipOf(t, "[Content_Types].xml", "word/document.xml", "xl/workbook.xml")
	archive := zipOf(t, "evil.exe")
	ole := []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1, 0, 0, 0, 0}
	signed, err := os.ReadFile("../signedcms/testdata/stream.p7s")
	if err != nil {
		t.Fatal(err)
	}
	detached, err := os.ReadFile("../signedcms/testdata/detached.p7s")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, file, client string
		body               []byte
		want               string
	}{
		{"a real xlsx", "a.xlsx", "", xlsx, MimeXLSX},
		{"a workbook keeps its type under any name", "a.bin", "", xlsx, MimeXLSX},
		{"a workbook with macros", "a.xlsm", "", macro, MimeXLSM},
		{"a docx", "a.docx", "", docx, MimeDOCX},
		{"a docx keeps its type under any name", "a.xlsx", MimeXLSX, docx, MimeDOCX},
		{"a docx with macros stays out", "a.docm", MimeDOCX, docm, ""},
		{"an xlsb stays out", "a.xlsb", MimeXLSX, xlsb, ""},
		{"a zip that is both stays out", "a.docx", MimeDOCX, both, ""},
		{"a zip without content types", "a.docx", MimeDOCX, zipOf(t, "word/document.xml"), ""},
		{"an archive named docx", "a.docx", MimeDOCX, archive, ""},
		{"a document part the reader wouldn't find", "a.docx", MimeDOCX, zipOf(t, "[Content_Types].xml", "Word/Document.xml"), ""},
		{"an archive named xlsx", "a.xlsx", MimeXLSX, archive, ""},
		{"a broken zip", "a.xlsx", MimeXLSX, []byte("PK\x03\x04\x00\x00\x00\x00"), ""},
		// The client's word stands in for an inconclusive sniff only for the
		// allow-list: it must not make a binary a workbook.
		{"an unknown binary claiming to be xlsx", "a.xlsx", MimeXLSX, ole, ""},
		{"an unknown binary claiming to be pdf", "a.pdf", "application/pdf", ole, "application/pdf"},
		{"markdown", "a.md", "", []byte("# hi\n"), "text/plain"},
		{"csv", "a.csv", "text/csv", []byte("a,b\n1,2\n"), "text/plain"},
		{"markdown opening with a tag", "a.md", "", []byte("<div>hi</div>\n"), "text/plain"},
		{"markdown, upper case extension", "A.MD", "", []byte("<div>hi</div>\n"), "text/plain"},
		{"html stays out", "a.html", "text/plain", []byte("<!doctype html><html>"), ""},
		{"html named txt stays out", "a.txt", "text/plain", []byte("<!doctype html><html>"), ""},
		{"a png", "a.png", "", []byte("\x89PNG\x0d\x0a\x1a\x0a"), "image/png"},
		{"a signed pdf", "a.pdf.p7s", "", signed, MimeSigned},
		{"a detached signature holds no document", "a.p7s", "", detached, ""},
	} {
		head := tc.body
		if len(head) > 512 {
			head = head[:512]
		}
		got, _ := resolveMime(head, bytes.NewReader(tc.body), int64(len(tc.body)), tc.file, tc.client)
		if got != tc.want {
			t.Errorf("%s: resolveMime = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestParseWorkbook(t *testing.T) {
	data := workbookBytes(t, func(f *excelize.File) {
		_ = f.SetSheetRow("Sheet1", "A1", &[]any{"Назва", "Ціна", "Коли"})
		_ = f.SetSheetRow("Sheet1", "A2", &[]any{"Лак", 12.5})
		_ = f.SetCellFormula("Sheet1", "B3", "B2*2")
		_ = f.SetCellDefault("Sheet1", "B3", "25") // the saved result
		style, _ := f.NewStyle(&excelize.Style{NumFmt: 14})
		_ = f.SetCellValue("Sheet1", "C2", time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC))
		_ = f.SetCellStyle("Sheet1", "C2", "C2", style)
		// A formatted but empty row at the end must not count as data.
		_ = f.SetCellStyle("Sheet1", "A9", "A9", style)

		_, _ = f.NewSheet("Друга")
		_ = f.SetCellValue("Друга", "A3", "after a gap")
		_, _ = f.NewSheet("Прихована")
		_ = f.SetCellValue("Прихована", "A1", "secret")
		_ = f.SetSheetVisible("Прихована", false)
	})
	wb, err := ParseWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(wb.Sheets) != 2 || wb.Sheets[0].Name != "Sheet1" || wb.Sheets[1].Name != "Друга" {
		t.Fatalf("sheets = %+v", wb.Sheets)
	}
	first := wb.Sheets[0]
	if len(first.Rows) != 3 || first.Truncated {
		t.Fatalf("rows = %q, truncated = %v", first.Rows, first.Truncated)
	}
	if got := strings.Join(first.Rows[0], "|"); got != "Назва|Ціна|Коли" {
		t.Errorf("header = %q", got)
	}
	if first.Rows[1][1] != "12.5" {
		t.Errorf("number = %q", first.Rows[1][1])
	}
	if first.Rows[1][2] != "05.11.2026" {
		t.Errorf("short date = %q, want day first", first.Rows[1][2])
	}
	if first.Rows[2][1] != "25" {
		t.Errorf("formula = %q, want its saved result", first.Rows[2][1])
	}
	second := wb.Sheets[1]
	if len(second.Rows) != 3 || second.Rows[0] == nil || len(second.Rows[0]) != 0 || second.Rows[2][0] != "after a gap" {
		t.Errorf("gap rows = %#v", second.Rows)
	}
}

func TestParseWorkbookCaps(t *testing.T) {
	data := workbookBytes(t, func(f *excelize.File) {
		sw, _ := f.NewStreamWriter("Sheet1")
		for r := 1; r <= previewMaxRows+5; r++ {
			cell, _ := excelize.CoordinatesToCellName(1, r)
			_ = sw.SetRow(cell, []any{fmt.Sprint(r)})
		}
		_ = sw.Flush()
		_, _ = f.NewSheet("Wide")
		wide := make([]any, previewMaxCols+5)
		for i := range wide {
			wide[i] = "x"
		}
		_ = f.SetSheetRow("Wide", "A1", &wide)
	})
	wb, err := ParseWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	long, wide := wb.Sheets[0], wb.Sheets[1]
	if len(long.Rows) != previewMaxRows || !long.Truncated {
		t.Errorf("long: %d rows, truncated = %v", len(long.Rows), long.Truncated)
	}
	if len(wide.Rows[0]) != previewMaxCols || !wide.Truncated {
		t.Errorf("wide: %d cols, truncated = %v", len(wide.Rows[0]), wide.Truncated)
	}
}

func TestParseWorkbookBudgetStopsAcrossSheets(t *testing.T) {
	big := strings.Repeat("x", 30_000) // under Excel's cell limit
	data := workbookBytes(t, func(f *excelize.File) {
		sw, _ := f.NewStreamWriter("Sheet1")
		for r := 1; r <= previewMaxRows; r++ {
			cell, _ := excelize.CoordinatesToCellName(1, r)
			_ = sw.SetRow(cell, []any{big})
		}
		_ = sw.Flush()
		_, _ = f.NewSheet("Next")
		_ = f.SetCellValue("Next", "A1", "more")
	})
	wb, err := ParseWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	if !wb.Sheets[0].Truncated || len(wb.Sheets[0].Rows) >= previewMaxRows {
		t.Errorf("first sheet: %d rows, truncated = %v", len(wb.Sheets[0].Rows), wb.Sheets[0].Truncated)
	}
	if !wb.Sheets[1].Truncated || len(wb.Sheets[1].Rows) != 0 {
		t.Errorf("past the budget: %d rows, truncated = %v", len(wb.Sheets[1].Rows), wb.Sheets[1].Truncated)
	}
}

func TestParseWorkbookRefusesWhatDoesNotOpen(t *testing.T) {
	for name, data := range map[string][]byte{
		"not a zip":         []byte("hello"),
		"a zip of nonsense": zipOf(t, "[Content_Types].xml", "xl/workbook.xml"),
	} {
		if _, err := ParseWorkbook(data); !errors.Is(err, ErrUnreadableWorkbook) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestPaymentDocument(t *testing.T) {
	signedPDF, err := os.ReadFile("../signedcms/testdata/stream.p7s")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, mime string
		body       []byte
		want       bool
	}{
		{"pdf", "application/pdf", []byte("%PDF-1.4"), true},
		{"jpeg", "image/jpeg", []byte{0xFF, 0xD8, 0xFF}, true},
		{"png", "image/png", []byte("\x89PNG\x0d\x0a\x1a\x0a"), true},
		{"a signed pdf", MimeSigned, signedPDF, true},
		{"a container that is not one", MimeSigned, []byte("nope"), false},
		{"webp", "image/webp", []byte("RIFF"), false},
		{"gif", "image/gif", []byte("GIF89a"), false},
		{"heic", "image/heic", []byte("x"), false},
		{"xlsx", MimeXLSX, []byte("PK"), false},
		{"text", "text/plain", []byte("hi"), false},
	} {
		if got := PaymentDocument(tc.mime, bytes.NewReader(tc.body), int64(len(tc.body))); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPaymentArchive(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []byte
		want bool
	}{
		{"plain zip", zipOf(t, "IMG_1.jpg", "IMG_2.jpg"), true},
		{"workbook", zipOf(t, "[Content_Types].xml", "xl/workbook.xml"), false},
		{"word", zipOf(t, "[Content_Types].xml", "word/document.xml"), false},
		{"cut zip", zipOf(t, "a.jpg")[:20], false},
		{"pdf", []byte("%PDF-1.4"), false},
		{"empty", nil, false},
	} {
		if got := PaymentArchive(bytes.NewReader(tc.body), int64(len(tc.body))); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
