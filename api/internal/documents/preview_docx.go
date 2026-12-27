package documents

import "github.com/ruslan-hut/ops-core/api/internal/files"

// docxPreviewMaxBytes caps an answer of PreviewDOCX: text plus inline images.
const docxPreviewMaxBytes = 8 << 20

// DocxPreview is the body of GET /files/{id}/document. Warnings name what the
// reader skipped (an image it can't show, one past the size cap); Truncated
// means the document goes on past these sections.
type DocxPreview struct {
	Sections  []Section `json:"sections"`
	Warnings  []string  `json:"warnings"`
	Truncated bool      `json:"truncated"`
}

// PreviewDOCX reads a Word document for the file viewer with the importer's
// reader, bounded to docxPreviewMaxBytes and MaxSections: an image past the
// budget is left out with a warning, text past it ends the preview.
func PreviewDOCX(data []byte) (DocxPreview, error) {
	sections, warnings, err := ParseDOCX(data)
	if err != nil {
		return DocxPreview{}, files.ErrUnreadableDocument
	}
	return boundPreview(sections, warnings, docxPreviewMaxBytes), nil
}

func boundPreview(sections []Section, warnings []string, budget int) DocxPreview {
	out := DocxPreview{Sections: []Section{}, Warnings: warnings}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	for _, s := range sections {
		if len(out.Sections) == MaxSections {
			out.Truncated = true
			break
		}
		size := sectionBytes(s)
		if size > budget {
			if s.Type == SecImage {
				out.Warnings = append(out.Warnings, "embedded image skipped: preview size limit")
				continue
			}
			out.Truncated = true
			break
		}
		budget -= size
		out.Sections = append(out.Sections, s)
	}
	return out
}

func sectionBytes(s Section) int {
	n := len(s.Text) + len(s.Src)
	for _, it := range s.Items {
		n += len(it)
	}
	for _, row := range s.Rows {
		for _, c := range row {
			n += len(c)
		}
	}
	return n
}
