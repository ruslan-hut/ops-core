package documents

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/files"
)

// maxImageBytes caps one decoded image — kept under files.MaxFileBytes so
// the insert can't trip the collection's own ceiling.
const maxImageBytes = 8 << 20

var imageExt = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif",
	"image/webp": ".webp", "image/heic": ".heic",
}

// ownFileRe matches a reference to a file already stored in our own files
// collection — the absolute or host-relative URL of the download endpoint.
// Manual uploads (video walkthroughs) are referenced this way from
// re-pushed markdown: upload first, then `![alt](/api/v1/files/{id})`.
var ownFileRe = regexp.MustCompile(`^(?:https?://[^/]+)?/api/v1/files/(f[0-9a-fA-F-]{36})$`)

// ownFileID extracts the file id from an own-endpoint reference, "" when
// the src is anything else.
func ownFileID(src string) string {
	m := ownFileRe.FindStringSubmatch(src)
	if m == nil {
		return ""
	}
	return m[1]
}

// MaterialiseMedia resolves every transient media src (remote URL, data:
// URI, or own-file reference) into a stored file under scope=document and
// rewrites the section to reference it. Per-item failures downgrade or
// drop the section with a warning — an import must never fail wholesale
// because one screenshot went missing (matrix-import philosophy).
//
// Images are downloaded and stored. Videos are manual-upload only
// (remote fetch of multi-hundred-MB media at commit time is not worth
// the failure modes): a video section must reference an already-uploaded
// file via /api/v1/files/{id}; a remote
// video URL downgrades to a link with a warning. An own-file reference
// adopts the section type from the stored MIME, so `![…](/api/v1/files/…)`
// works for both images and videos.
//
// Runs at commit time, not preview: Notion's file URLs expire in about an
// hour, which comfortably covers the wizard's edit window but not storage.
func MaterialiseMedia(ctx context.Context, repo *files.Repo, client *http.Client, docID, actor string, sections []Section) ([]Section, []string) {
	var warnings []string
	out := make([]Section, 0, len(sections))
	n := 0
	for _, s := range sections {
		isMedia := s.Type == SecImage || s.Type == SecVideo || (s.Type == SecDiagram && s.Src != "")
		if !isMedia || s.Src == "" {
			out = append(out, s)
			continue
		}
		n++
		if id := ownFileID(s.Src); id != "" {
			// Reference to an already-stored file: resolve metadata, adopt
			// the type from the stored MIME. No bytes move, and the file
			// must belong to this document — a cross-document reference
			// would be deleted by the other document's sweep.
			f, err := repo.Get(ctx, id)
			if err != nil || f.Scope != files.ScopeDocument || f.ScopeRef != docID {
				warnings = append(warnings, fmt.Sprintf("media %d dropped: no stored file %s for this document", n, id))
				continue
			}
			switch {
			case strings.HasPrefix(f.MimeType, "video/"):
				s.Type = SecVideo
			case strings.HasPrefix(f.MimeType, "image/"):
				if s.Type != SecDiagram {
					s.Type = SecImage
				}
			default:
				warnings = append(warnings, fmt.Sprintf("media %d dropped: stored file is %s, not image or video", n, f.MimeType))
				continue
			}
			s.FileID = f.ID
			s.Src = ""
			out = append(out, s)
			continue
		}
		if s.Type == SecVideo {
			warnings = append(warnings, fmt.Sprintf("video %d not imported: upload it via POST /files (scope=document) and reference /api/v1/files/{id}", n))
			if strings.HasPrefix(s.Src, "http") {
				out = append(out, Section{Type: SecLink, URL: s.Src, Label: s.Alt})
			}
			continue
		}
		data, mime, err := loadImage(ctx, client, s.Src)
		if err == nil && !strings.HasPrefix(mime, "image/") {
			err = fmt.Errorf("not an image: %s", mime)
		}
		if err == nil && !files.MimeAllowed(mime) {
			err = fmt.Errorf("unsupported image type: %s", mime)
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("image %d dropped: %v", n, err))
			switch {
			case s.Type == SecDiagram:
				// The diagram survives without its preview.
				s.Src = ""
				out = append(out, s)
			case strings.HasPrefix(s.Src, "http"):
				// Keep at least a pointer to the remote original.
				out = append(out, Section{Type: SecLink, URL: s.Src, Label: s.Alt})
			}
			continue
		}
		f := files.File{
			ID:         "f" + uuid.NewString(),
			Name:       fmt.Sprintf("doc-image-%d%s", n, imageExt[mime]),
			MimeType:   mime,
			SizeBytes:  int64(len(data)),
			UploadedBy: actor,
			UploadedAt: time.Now().UTC(),
			Scope:      files.ScopeDocument,
			ScopeRef:   docID,
			Data:       data,
		}
		if err := repo.Insert(ctx, f); err != nil {
			warnings = append(warnings, fmt.Sprintf("image %d dropped: store failed", n))
			if s.Type == SecDiagram {
				s.Src = ""
				out = append(out, s)
			}
			continue
		}
		s.FileID = f.ID
		s.Src = ""
		out = append(out, s)
	}
	return out, warnings
}

// loadImage resolves a data: URI or downloads an http(s) URL, returning
// bytes + detected MIME.
func loadImage(ctx context.Context, client *http.Client, src string) ([]byte, string, error) {
	if strings.HasPrefix(src, "data:") {
		rest, ok := strings.CutPrefix(src, "data:")
		if !ok {
			return nil, "", fmt.Errorf("bad data uri")
		}
		meta, payload, ok := strings.Cut(rest, ",")
		if !ok {
			return nil, "", fmt.Errorf("bad data uri")
		}
		if !strings.HasSuffix(meta, ";base64") {
			return nil, "", fmt.Errorf("data uri must be base64")
		}
		mime := strings.TrimSuffix(meta, ";base64")
		if base64.StdEncoding.DecodedLen(len(payload)) > maxImageBytes {
			return nil, "", fmt.Errorf("too large")
		}
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, "", fmt.Errorf("bad base64: %w", err)
		}
		return data, mime, nil
	}
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		return nil, "", fmt.Errorf("unsupported src scheme")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, src, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("status %d", resp.StatusCode)
	}
	data, err := readCappedN(resp.Body, maxImageBytes)
	if err != nil {
		return nil, "", err
	}
	mime := resp.Header.Get("Content-Type")
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = mime[:i]
	}
	mime = strings.TrimSpace(strings.ToLower(mime))
	if mime == "" || mime == "application/octet-stream" {
		mime = http.DetectContentType(data)
	}
	return data, mime, nil
}
