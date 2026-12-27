package documents

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// A zip packs far tighter than any real document: the upload limit says nothing
// about what comes out of it. Each entry has its own limit below; these hold the
// file as a whole.
const (
	maxDocxEntries  = 5000
	maxDocxUnpacked = 64 << 20
)

// ParseDOCX converts a .docx file into sections without external
// dependencies: word/document.xml carries the block structure,
// word/_rels/document.xml.rels + word/media/* carry embedded images.
// Coverage is deliberately bounded — Heading styles, paragraphs, lists,
// tables and raster images; everything else degrades to a paragraph.
func ParseDOCX(data []byte) ([]Section, []string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, err
	}
	if len(zr.File) > maxDocxEntries {
		return nil, nil, errors.New("docx: too many entries")
	}
	var docXML []byte
	rels := map[string]string{} // rId → media target
	media := map[string][]byte{}
	unpacked := 0
	for _, f := range zr.File {
		var b []byte
		switch {
		case f.Name == "word/document.xml":
			b, err = readZipFile(f, 50<<20)
			docXML = b
		case f.Name == "word/_rels/document.xml.rels":
			if b, err = readZipFile(f, 1<<20); err == nil {
				rels = parseRels(b)
			}
		case strings.HasPrefix(f.Name, "word/media/"):
			if b, err = readZipFile(f, 20<<20); err == nil {
				media[path.Base(f.Name)] = b
			}
		}
		if err != nil {
			return nil, nil, err
		}
		if unpacked += len(b); unpacked > maxDocxUnpacked {
			return nil, nil, errors.New("docx: unpacks too large")
		}
	}
	if docXML == nil {
		return nil, nil, errors.New("docx: word/document.xml missing")
	}
	return parseDocumentXML(docXML, rels, media)
}

// docxDocumentXML pulls word/document.xml for the raw preview pane; nil
// when the zip isn't a docx.
func docxDocumentXML(data []byte) []byte {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil
	}
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			b, err := readZipFile(f, 50<<20)
			if err != nil {
				return nil
			}
			return b
		}
	}
	return nil
}

func readZipFile(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

// parseRels maps relationship ids to their media file basenames.
func parseRels(data []byte) map[string]string {
	type rel struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	}
	type rels struct {
		Rels []rel `xml:"Relationship"`
	}
	var r rels
	if err := xml.Unmarshal(data, &r); err != nil {
		return nil
	}
	out := make(map[string]string, len(r.Rels))
	for _, x := range r.Rels {
		if strings.Contains(x.Target, "media/") {
			out[x.ID] = path.Base(x.Target)
		}
	}
	return out
}

var docxImageMime = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp",
}

// docxState walks document.xml with a streaming decoder, accumulating
// sections. Consecutive list paragraphs coalesce into one list section.
type docxState struct {
	sections []Section
	warnings []string
	listBuf  []string
	rels     map[string]string
	media    map[string][]byte
	imgSeen  map[string]bool
}

func (s *docxState) flushList() {
	if len(s.listBuf) > 0 {
		s.sections = append(s.sections, Section{Type: SecList, Items: s.listBuf})
		s.listBuf = nil
	}
}

func parseDocumentXML(data []byte, rels map[string]string, media map[string][]byte) ([]Section, []string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	st := &docxState{rels: rels, media: media, imgSeen: map[string]bool{}}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("docx: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "p":
			if err := st.paragraph(dec, se); err != nil {
				return nil, nil, err
			}
		case "tbl":
			if err := st.table(dec, se); err != nil {
				return nil, nil, err
			}
		}
	}
	st.flushList()
	return st.sections, st.warnings, nil
}

// pPr metadata pulled while walking a paragraph.
type paraMeta struct {
	style  string
	isList bool
}

// paragraph consumes one <w:p> element.
func (s *docxState) paragraph(dec *xml.Decoder, start xml.StartElement) error {
	var meta paraMeta
	var text strings.Builder
	var images []string // rIds in order of appearance
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("docx: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "pStyle":
				meta.style = attrVal(t, "val")
				depth-- // self-scan: consume to matching end below
				if err := dec.Skip(); err != nil {
					return err
				}
			case "numPr":
				meta.isList = true
				depth--
				if err := dec.Skip(); err != nil {
					return err
				}
			case "t":
				// text run content
				inner, err := collectCharData(dec)
				if err != nil {
					return err
				}
				text.WriteString(inner)
				depth--
			case "tab":
				text.WriteString(" ")
			case "br":
				text.WriteString("\n")
			case "blip":
				if id := attrVal(t, "embed"); id != "" {
					images = append(images, id)
				}
			}
		case xml.EndElement:
			depth--
		}
	}

	content := collapseSpace(text.String())
	styleLower := strings.ToLower(meta.style)
	switch {
	case content == "":
		// image-only or empty paragraph — images still emitted below
	case strings.HasPrefix(styleLower, "heading1") || styleLower == "title" || styleLower == "heading":
		s.flushList()
		s.sections = append(s.sections, Section{Type: SecH1, Text: content})
	case strings.HasPrefix(styleLower, "heading2"):
		s.flushList()
		s.sections = append(s.sections, Section{Type: SecH2, Text: content})
	case strings.HasPrefix(styleLower, "heading"):
		s.flushList()
		s.sections = append(s.sections, Section{Type: SecH3, Text: content})
	case meta.isList:
		s.listBuf = append(s.listBuf, content)
	case styleLower == "quote" || styleLower == "intensequote":
		s.flushList()
		s.sections = append(s.sections, Section{Type: SecQuote, Text: content})
	default:
		s.flushList()
		s.sections = append(s.sections, Section{Type: SecP, Text: content})
	}
	for _, rID := range images {
		s.emitImage(rID)
	}
	return nil
}

// emitImage turns an r:embed reference into an image section with a
// data-URI src (materialised into the files collection at commit).
func (s *docxState) emitImage(rID string) {
	if s.imgSeen[rID] {
		return
	}
	s.imgSeen[rID] = true
	name := s.rels[rID]
	blob, ok := s.media[name]
	if name == "" || !ok {
		s.warnings = append(s.warnings, "embedded image skipped: unresolved reference")
		return
	}
	mime, ok := docxImageMime[strings.ToLower(path.Ext(name))]
	if !ok {
		s.warnings = append(s.warnings, "embedded image skipped: unsupported format "+path.Ext(name))
		return
	}
	s.flushList()
	s.sections = append(s.sections, Section{
		Type: SecImage,
		Src:  "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(blob),
	})
}

// table consumes one <w:tbl>. Nested tables flatten into the parent cell.
func (s *docxState) table(dec *xml.Decoder, start xml.StartElement) error {
	s.flushList()
	var rows [][]string
	var row []string
	var cell strings.Builder
	inCell := 0
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("docx: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "tr":
				if inCell == 0 {
					row = nil
				}
			case "tc":
				inCell++
				if inCell == 1 {
					cell.Reset()
				}
			case "t":
				inner, err := collectCharData(dec)
				if err != nil {
					return err
				}
				if inCell > 0 {
					cell.WriteString(inner)
				}
				depth--
			}
		case xml.EndElement:
			depth--
			switch t.Name.Local {
			case "tc":
				inCell--
				if inCell == 0 {
					row = append(row, collapseSpace(cell.String()))
				}
			case "tr":
				// Nested-table rows flatten into the outer cell's text —
				// only close a row at the outer level.
				if inCell == 0 && len(row) > 0 {
					rows = append(rows, row)
					row = nil
				}
			}
		}
	}
	if len(rows) == 0 {
		return nil
	}
	width := 0
	for _, r := range rows {
		if len(r) > width {
			width = len(r)
		}
	}
	for i, r := range rows {
		for len(r) < width {
			r = append(r, "")
		}
		rows[i] = r
	}
	s.sections = append(s.sections, Section{Type: SecTable, Rows: rows, Header: true})
	return nil
}

// collectCharData reads the character content of the just-opened element
// up to its end tag.
func collectCharData(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("docx: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			b.Write(t)
		}
	}
	return b.String(), nil
}

func attrVal(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}
