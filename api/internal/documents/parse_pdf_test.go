package documents

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-pdf/fpdf"
)

// The fixture is generated with the same fpdf library the reports package
// uses — a Latin-only smoke test; Cyrillic fidelity is explicitly
// best-effort and reviewed by eye in the wizard preview.
func TestParsePDF(t *testing.T) {
	gen := fpdf.New("P", "mm", "A4", "")
	gen.AddPage()
	gen.SetFont("Helvetica", "B", 16)
	gen.Cell(40, 10, "Warehouse regulation")
	gen.Ln(12)
	gen.SetFont("Helvetica", "", 11)
	gen.Cell(40, 10, "First paragraph of the document.")
	var buf bytes.Buffer
	if err := gen.Output(&buf); err != nil {
		t.Fatal(err)
	}

	sections, warnings, err := ParsePDF(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) == 0 || warnings[0] != WarnPDFBestEffort {
		t.Errorf("expected %s warning, got %v", WarnPDFBestEffort, warnings)
	}
	var all []string
	for _, s := range sections {
		if s.Type != SecP {
			t.Errorf("unexpected section type %q", s.Type)
		}
		all = append(all, s.Text)
	}
	joined := strings.Join(all, " ")
	if !strings.Contains(joined, "Warehouse regulation") || !strings.Contains(joined, "First paragraph") {
		t.Errorf("extracted text missing content: %q", joined)
	}
}

func TestParsePDFGarbage(t *testing.T) {
	if _, _, err := ParsePDF([]byte("%PDF-1.4 truncated garbage")); err == nil {
		t.Error("expected error for corrupt pdf")
	}
}
