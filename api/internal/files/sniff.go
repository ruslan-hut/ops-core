package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/signedcms"
)

// Office types. Deliberately not in AllowedMimeTypes: that list also lets a
// client's Content-Type stand in for an inconclusive sniff, and these are only
// ever granted by looking inside the file (officeMime).
const (
	MimeXLSX = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	MimeXLSM = "application/vnd.ms-excel.sheet.macroEnabled.12"
	MimeDOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	// MimeSigned is an electronic-signature container (.p7s) with a PDF or
	// a picture inside — how signing services hand out a signed invoice.
	// Granted only by unpacking it (signedMime), like the workbook types.
	MimeSigned = "application/pkcs7-mime"
	// MimeZip is a plain ZIP archive. Only a payment request draft takes one
	// (PaymentArchive): the server unpacks it into the request's files.
	MimeZip = "application/zip"
)

// maxSignedSniff bounds how much of an upload is read to look inside a
// signature container.
const maxSignedSniff = 25 << 20

// IsWorkbookMime reports whether a stored file is a workbook
// GET /files/{id}/sheets can read.
func IsWorkbookMime(mime string) bool { return mime == MimeXLSX || mime == MimeXLSM }

// IsDocumentMime reports whether a stored file is a Word document
// GET /files/{id}/document can read.
func IsDocumentMime(mime string) bool { return mime == MimeDOCX }

// resolveMime decides what an upload is stored as. The bytes decide, never
// the client: a zip passes only when it really is a workbook or a Word document, and the client's
// header counts only when the sniff was the generic fallback. An empty result
// refuses the upload; sniffed is what the refusal reports.
func resolveMime(head []byte, body io.ReaderAt, size int64, name, clientType string) (mime, sniffed string) {
	sniffed = http.DetectContentType(head)
	got := normaliseMime(sniffed)
	switch got {
	case "application/zip":
		return officeMime(body, size), sniffed
	case "text/html":
		// Markdown may open with a tag (<div align="center">…). It is stored
		// as text, so nothing ever renders it as a page; any other HTML stays
		// refused.
		switch strings.ToLower(path.Ext(name)) {
		case ".md", ".markdown":
			return "text/plain", sniffed
		}
	}
	if MimeAllowed(got) {
		return got, sniffed
	}
	if sniffed == "application/octet-stream" && signedMime(body, size) {
		return MimeSigned, sniffed
	}
	if hdr := normaliseMime(clientType); MimeAllowed(hdr) && sniffed == "application/octet-stream" {
		return hdr, sniffed
	}
	return "", sniffed
}

// DetectStored decides what bytes that came from elsewhere are stored as, by
// the rules of an upload with no client header. Empty when an upload would be
// refused.
func DetectStored(data []byte, name string) string {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	mime, _ := resolveMime(head, bytes.NewReader(data), int64(len(data)), name, "")
	return mime
}

// officeMime looks through a zip's directory for the parts every Excel
// workbook or Word document has, without unpacking anything. Empty for any
// other zip — an archive, the binary .xlsb nothing here can read — and for a
// Word document carrying macros (.docm): unlike a workbook's, nothing here
// shows that it has them, and a document is opened in Word to be read.
func officeMime(body io.ReaderAt, size int64) string {
	zr, err := zip.NewReader(body, size)
	if err != nil {
		return ""
	}
	var contentTypes, workbook, xlMacros, document, wordMacros bool
	for _, f := range zr.File {
		// The document part by its exact name: that is the one ParseDOCX reads.
		if f.Name == "word/document.xml" {
			document = true
		}
		switch strings.ToLower(f.Name) {
		case "[content_types].xml":
			contentTypes = true
		case "xl/workbook.xml":
			workbook = true
		case "xl/vbaproject.bin":
			xlMacros = true
		case "word/vbaproject.bin":
			wordMacros = true
		}
	}
	switch {
	case !contentTypes || workbook == document:
		return ""
	case workbook && xlMacros:
		return MimeXLSM
	case workbook:
		return MimeXLSX
	case wordMacros:
		return ""
	default:
		return MimeDOCX
	}
}

// paymentDocMimes are the types a payment request's file may be: what its page
// shows and the invoice parser reads, agreed with 1C (Td81b6fb8).
var paymentDocMimes = map[string]bool{"application/pdf": true, "image/jpeg": true, "image/png": true}

// PaymentDocument reports whether a stored file of type mime may be attached
// to a payment request. A signature container counts by the document inside.
func PaymentDocument(mime string, body io.ReaderAt, size int64) bool {
	if paymentDocMimes[mime] {
		return true
	}
	if mime != MimeSigned || size <= 0 || size > maxSignedSniff {
		return false
	}
	buf := make([]byte, size)
	if _, err := body.ReadAt(buf, 0); err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	inner, err := signedcms.Unwrap(buf)
	return err == nil && paymentDocMimes[normaliseMime(http.DetectContentType(inner))]
}

// PaymentArchive reports whether an upload a payment request draft got is a
// plain ZIP archive: a directory that reads, and not a workbook or a Word
// document (those are no payment document either).
func PaymentArchive(body io.ReaderAt, size int64) bool {
	if size <= 0 {
		return false
	}
	head := make([]byte, 4)
	if _, err := body.ReadAt(head, 0); err != nil || string(head) != "PK\x03\x04" {
		return false
	}
	if _, err := zip.NewReader(body, size); err != nil {
		return false
	}
	return officeMime(body, size) == ""
}

// signedMime reports whether the upload is a signature container whose
// document is itself an allowed PDF or picture.
func signedMime(body io.ReaderAt, size int64) bool {
	if size <= 0 || size > maxSignedSniff {
		return false
	}
	buf := make([]byte, size)
	if _, err := body.ReadAt(buf, 0); err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	inner, err := signedcms.Unwrap(buf)
	if err != nil {
		return false
	}
	switch normaliseMime(http.DetectContentType(inner)) {
	case "application/pdf", "image/jpeg", "image/png", "image/webp", "image/gif":
		return true
	}
	return false
}
