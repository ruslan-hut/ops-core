package paymentreq

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/ruslan-hut/ops-core/api/internal/files"
)

// Ceilings of a request's ZIP archive (owner's decisions of 2026-12-21, agreed
// with 1C): the archive itself is a manual file of up to 10 MB; what OpsCore
// lays out of it (origin auto) is up to 100 files and 15 MB a request, each
// file up to 10 MB like any other.
const (
	MaxArchiveBytes      int64 = 10 << 20
	MaxArchiveEntries          = 100
	MaxAutoFiles               = 100
	MaxAutoBytes         int64 = 15 << 20
	MaxAutoFileBytes     int64 = MaxDraftFileBytes
	maxArchiveNameLength       = 120
)

// Why an archive was refused as a whole.
const (
	ArchiveCorrupt     = "corrupt_archive"
	ArchiveTooLarge    = "archive_too_large"
	ArchiveTooMany     = "too_many_entries"
	ArchiveUnpackLimit = "unpacked_too_large"
)

// Why one entry of an archive was not laid out.
const (
	SkipBadType   = "bad_type"
	SkipEncrypted = "encrypted"
	SkipNested    = "nested_archive"
	SkipCorrupt   = "corrupt"
	SkipEmpty     = "empty"
	SkipTooLarge  = "file_too_large"
	SkipDuplicate = "duplicate_file"
	SkipAutoCount = "too_many_auto"
	SkipAutoTotal = "too_large_auto"
)

// ArchiveError refuses a whole archive; Code is one of the Archive* reasons.
type ArchiveError struct{ Code string }

func (e *ArchiveError) Error() string { return "archive: " + e.Code }

// UnpackedFile is one entry laid out of an archive.
type UnpackedFile struct {
	Name   string
	Mime   string
	SHA256 string
	Data   []byte
}

// SkippedEntry is an entry of an archive that was not laid out, and why.
type SkippedEntry struct {
	// Zip is the archive's name; ZipSHA256 tells two archives of one name apart.
	Zip       string `bson:"zip"        json:"zip"`
	ZipSHA256 string `bson:"zip_sha256" json:"-"`
	Name      string `bson:"name"   json:"name"`
	Reason    string `bson:"reason" json:"reason"`
}

// unpackLimits is what is left of a request's auto budget, and the files it
// has already (by SHA-256), which an entry must not repeat.
type unpackLimits struct {
	files int
	bytes int64
	known map[string]bool
	names map[string]bool
}

// unpackArchive lays out the files of a ZIP archive held in memory. Nothing
// is trusted from the archive's directory: sizes are counted as the bytes
// come out, so an archive that claims little and inflates a lot is stopped
// at the budget (a zip bomb), and an entry's type is its bytes, never its
// name. Junk of other systems (__MACOSX, .DS_Store, Thumbs.db) and folders are
// passed over without a word; every other entry not laid out is listed with
// its reason.
func unpackArchive(zipName, zipSHA string, data []byte, lim unpackLimits) ([]UnpackedFile, []SkippedEntry, error) {
	if int64(len(data)) > MaxArchiveBytes {
		return nil, nil, &ArchiveError{Code: ArchiveTooLarge}
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, &ArchiveError{Code: ArchiveCorrupt}
	}
	if len(zr.File) > MaxArchiveEntries*2 {
		// Junk included, a directory this long is no request's papers.
		return nil, nil, &ArchiveError{Code: ArchiveTooMany}
	}
	var entries []*zip.File
	for _, f := range zr.File {
		if !archiveJunk(f) {
			entries = append(entries, f)
		}
	}
	if len(entries) > MaxArchiveEntries {
		return nil, nil, &ArchiveError{Code: ArchiveTooMany}
	}
	if lim.known == nil {
		lim.known = map[string]bool{}
	}
	if lim.names == nil {
		lim.names = map[string]bool{}
	}
	// The whole archive inflates to at most the auto budget plus one file:
	// past it nothing more could be laid out anyway.
	budget := MaxAutoBytes + MaxAutoFileBytes
	var out []UnpackedFile
	var skipped []SkippedEntry
	skip := func(name, reason string) {
		skipped = append(skipped, SkippedEntry{Zip: zipName, ZipSHA256: zipSHA, Name: name, Reason: reason})
	}
	for _, f := range entries {
		name := entryName(f)
		if f.Flags&0x1 != 0 {
			skip(name, SkipEncrypted)
			continue
		}
		body, err := readEntry(f, min(budget, MaxAutoFileBytes)+1)
		budget -= int64(len(body))
		switch {
		case budget < 0:
			return nil, nil, &ArchiveError{Code: ArchiveUnpackLimit}
		case err != nil:
			skip(name, SkipCorrupt)
			continue
		case int64(len(body)) > MaxAutoFileBytes:
			skip(name, SkipTooLarge)
			continue
		case len(body) == 0:
			skip(name, SkipEmpty)
			continue
		case nestedArchive(body):
			skip(name, SkipNested)
			continue
		}
		mime := files.DetectStored(body, name)
		if !files.PaymentDocument(mime, bytes.NewReader(body), int64(len(body))) {
			skip(name, SkipBadType)
			continue
		}
		sum := sha256.Sum256(body)
		sha := hex.EncodeToString(sum[:])
		switch {
		case lim.known[sha]:
			skip(name, SkipDuplicate)
			continue
		case lim.files <= 0:
			skip(name, SkipAutoCount)
			continue
		case int64(len(body)) > lim.bytes:
			skip(name, SkipAutoTotal)
			continue
		}
		lim.known[sha] = true
		lim.files--
		lim.bytes -= int64(len(body))
		name = uniqueName(withExtension(name, mime), lim.names)
		out = append(out, UnpackedFile{Name: name, Mime: mime, SHA256: sha, Data: body})
	}
	return out, skipped, nil
}

// archiveJunk is what other systems put into an archive besides its files.
func archiveJunk(f *zip.File) bool {
	n := strings.ReplaceAll(f.Name, "\\", "/")
	if f.FileInfo().IsDir() || strings.HasSuffix(n, "/") {
		return true
	}
	if strings.HasPrefix(n, "__MACOSX/") || strings.Contains(n, "/__MACOSX/") {
		return true
	}
	base := path.Base(n)
	return base == ".DS_Store" || strings.EqualFold(base, "Thumbs.db") || strings.EqualFold(base, "desktop.ini") ||
		strings.HasPrefix(base, "._")
}

// entryName is the entry's own name, without the folders above it. A name
// written without the UTF-8 flag that is not UTF-8 either comes from a
// Windows archiver: CP866, the OEM code page of its Cyrillic locales.
func entryName(f *zip.File) string {
	raw := f.Name
	if f.NonUTF8 && !utf8.ValidString(raw) {
		if dec, err := charmap.CodePage866.NewDecoder().String(raw); err == nil {
			raw = dec
		}
	}
	raw = strings.ReplaceAll(raw, "\\", "/")
	name := strings.TrimSpace(path.Base(raw))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	if r := []rune(name); len(r) > maxArchiveNameLength {
		ext := path.Ext(name)
		if len([]rune(ext)) > 10 {
			ext = ""
		}
		name = string(r[:maxArchiveNameLength-len([]rune(ext))]) + ext
	}
	return name
}

// readEntry inflates an entry, reading at most limit bytes: the caller sees
// a body longer than it allows and refuses it. A wrong checksum is an error.
func readEntry(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	body, err := io.ReadAll(io.LimitReader(rc, limit))
	if err != nil {
		return body, err
	}
	if int64(len(body)) < limit {
		// Read to the end: the checksum is checked at EOF.
		if _, err := io.Copy(io.Discard, rc); err != nil {
			return body, err
		}
	}
	return body, nil
}

// nestedArchive reports an archive inside the archive by its signature.
func nestedArchive(b []byte) bool {
	for _, sig := range [][]byte{
		[]byte("PK\x03\x04"), []byte("PK\x05\x06"), []byte("Rar!\x1a\x07"),
		[]byte("7z\xbc\xaf\x27\x1c"), {0x1f, 0x8b}, []byte("BZh"), {0xfd, '7', 'z', 'X', 'Z', 0x00},
	} {
		if bytes.HasPrefix(b, sig) {
			return true
		}
	}
	return false
}

// extFor is the extension 1C takes a file of this type by: it decides the
// format by the name.
func extFor(mime string) string {
	switch mime {
	case "application/pdf":
		return ".pdf"
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case files.MimeSigned:
		return ".p7s"
	}
	return ""
}

// withExtension makes the name end as its bytes are: a photo saved as
// «чек.HEIC.jpg» stays, a JPEG named «scan» becomes «scan.jpg».
func withExtension(name, mime string) string {
	want := extFor(mime)
	if want == "" {
		return name
	}
	ext := strings.ToLower(path.Ext(name))
	if ext == want || (want == ".jpg" && ext == ".jpeg") {
		return name
	}
	return name + want
}

// uniqueName gives a name not taken yet: «чек.jpg», «чек (2).jpg», …
func uniqueName(name string, taken map[string]bool) string {
	key := strings.ToLower(name)
	if !taken[key] {
		taken[key] = true
		return name
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if !taken[strings.ToLower(n)] {
			taken[strings.ToLower(n)] = true
			return n
		}
	}
}
