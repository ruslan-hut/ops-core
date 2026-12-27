package documents

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/ledongthuc/pdf"
)

// WarnPDFBestEffort always accompanies a PDF parse — text extraction is
// genuinely lossy (headings, lists and tables come out as plain runs, and
// embedded subset fonts can garble Cyrillic). The wizard's preview makes
// the quality visible before anything is committed.
const WarnPDFBestEffort = "pdf_best_effort"

// ParsePDF extracts text per page, best effort. Blank-line-separated
// blocks become paragraphs; every page break inserts a paragraph break.
func ParsePDF(data []byte) ([]Section, []string, error) {
	text, warnings, err := pdfRawText(data)
	if err != nil {
		return nil, nil, err
	}
	var sections []Section
	for _, blk := range strings.Split(text, "\n\n") {
		if t := collapseSpace(blk); t != "" {
			sections = append(sections, Section{Type: SecP, Text: t})
		}
	}
	return sections, warnings, nil
}

// pdfRawText extracts the full plain text (page texts separated by blank
// lines). Shared by ParsePDF and the raw preview pane.
func pdfRawText(data []byte) (text string, warnings []string, err error) {
	// The pdf library panics on some malformed files — degrade to an
	// error instead of taking the process down.
	defer func() {
		if r := recover(); r != nil {
			text, warnings = "", nil
			err = fmt.Errorf("pdf: parse panic: %v", r)
		}
	}()

	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", nil, err
	}
	warnings = []string{WarnPDFBestEffort}
	var b strings.Builder
	for i := 1; i <= r.NumPage(); i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		pt, err := pageText(p)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("page %d unreadable", i))
			continue
		}
		b.WriteString(pt)
		b.WriteString("\n\n")
	}
	return b.String(), warnings, nil
}

// pageText reassembles a page's text rows top-to-bottom. GetTextByRow
// groups words sharing a baseline, which keeps paragraphs readable where
// the raw content stream would interleave columns.
func pageText(p pdf.Page) (string, error) {
	rows, err := p.GetTextByRow()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, row := range rows {
		var line strings.Builder
		for _, w := range row.Content {
			line.WriteString(w.S)
			line.WriteString(" ")
		}
		t := strings.TrimSpace(line.String())
		if t == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(t)
		b.WriteString("\n")
	}
	return b.String(), nil
}
