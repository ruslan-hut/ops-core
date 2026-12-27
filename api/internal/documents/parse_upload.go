package documents

import (
	"bytes"
	"errors"
	"path"
	"strings"
)

// ErrUnsupportedFormat maps to the unsupported_format error code.
var ErrUnsupportedFormat = errors.New("documents: unsupported file format")

// ParseUpload routes an uploaded (or fetched) file to the right parser by
// magic bytes first, filename extension second. Every format lands in the
// same []Section shape — raw files are never stored.
func ParseUpload(filename string, data []byte) ([]Section, []string, error) {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF")):
		return ParsePDF(data)
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		// A zip: docx if it holds word/document.xml, otherwise unsupported.
		if bytes.Contains(data, []byte("word/document.xml")) {
			return ParseDOCX(data)
		}
		return nil, nil, ErrUnsupportedFormat
	}
	if looksHTML(data) {
		return ParseHTML(data, "")
	}
	switch strings.ToLower(path.Ext(filename)) {
	case ".md", ".markdown":
		return ParseMarkdown(data)
	case ".txt", "":
		return ParseText(data)
	case ".html", ".htm":
		return ParseHTML(data, "")
	case ".docx":
		return ParseDOCX(data)
	case ".pdf":
		return ParsePDF(data)
	default:
		return nil, nil, ErrUnsupportedFormat
	}
}

// RawPreview returns the human-inspectable raw form of an uploaded (or
// drive-fetched) file for the wizard's raw pane: text formats verbatim,
// DOCX as its document.xml, PDF as the extracted text. Binary formats
// with no useful text form return "".
func RawPreview(filename string, data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF")):
		text, _, err := pdfRawText(data)
		if err != nil {
			return ""
		}
		return text
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		if xml := docxDocumentXML(data); xml != nil {
			return string(xml)
		}
		return ""
	}
	switch strings.ToLower(path.Ext(filename)) {
	case ".md", ".markdown", ".txt", ".html", ".htm", "":
		return string(data)
	default:
		if looksHTML(data) {
			return string(data)
		}
		return ""
	}
}

func looksHTML(data []byte) bool {
	head := bytes.ToLower(bytes.TrimSpace(data))
	if len(head) > 256 {
		head = head[:256]
	}
	return bytes.HasPrefix(head, []byte("<!doctype html")) ||
		bytes.HasPrefix(head, []byte("<html"))
}
