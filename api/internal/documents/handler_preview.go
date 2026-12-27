package documents

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// maxUploadBytes caps the parse-preview multipart body — matches the
// fetch cap so an uploaded DOCX can carry the same payload a fetched one
// would.
const maxUploadBytes = maxFetchBytes

// previewResp is the shared preview shape for both fetch and parse paths.
// Raw carries the pre-conversion source (Notion block JSON, exported HTML,
// extracted text) so the wizard can show it next to the parsed sections —
// when the parser loses something, the raw pane is the evidence.
type previewResp struct {
	Provider string    `json:"provider,omitempty"`
	NormKey  string    `json:"normKey,omitempty"`
	Title    string    `json:"title"`
	Kind     string    `json:"kind"`
	Sections []Section `json:"sections"`
	Warnings []string  `json:"warnings"`
	Raw      string    `json:"raw,omitempty"`
}

// FetchPreview handles POST /documents/fetch-preview {url} — a stateless
// dry run: fetch + parse, nothing stored, image srcs stay remote.
func (h *Handler) FetchPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	provider, key, fetchable := NormalizeURL(req.URL)
	if key == "" {
		httpx.Error(w, http.StatusUnprocessableEntity, "invalid_url", "url is not a valid http(s) url", nil)
		return
	}
	if !fetchable {
		httpx.Error(w, http.StatusUnprocessableEntity, "unsupported_provider",
			"this provider cannot be fetched — paste the content or upload a file", map[string]string{"provider": provider})
		return
	}
	res, err := h.fetcher.Fetch(r.Context(), provider, strings.TrimPrefix(key, provider+":"), req.URL)
	if fetchError(w, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, previewResp{
		Provider: provider, NormKey: key,
		Title: res.Title, Kind: res.Kind,
		Sections: res.Sections, Warnings: emptyNotNil(res.Warnings),
		Raw: res.Raw,
	})
}

// ParsePreview handles POST /documents/parse-preview — multipart `file`
// parsed into sections. The wizard's paste path posts pasted text as a
// .md part, so one parser serves both.
func (h *Handler) ParsePreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+4096)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "could not parse multipart body", nil)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "missing_file", "file field required", nil)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "read_failed", "could not read file contents", nil)
		return
	}
	if int64(len(data)) > maxUploadBytes {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "file exceeds the 20 MiB limit", nil)
		return
	}
	if len(data) == 0 {
		httpx.Error(w, http.StatusBadRequest, "empty_file", "file is empty", nil)
		return
	}

	sections, warnings, err := ParseUpload(header.Filename, data)
	if err != nil {
		if errors.Is(err, ErrUnsupportedFormat) {
			httpx.Error(w, http.StatusUnsupportedMediaType, "unsupported_format",
				"supported formats: docx, pdf, md, txt, html", nil)
			return
		}
		httpx.Error(w, http.StatusUnprocessableEntity, "parse_failed", "could not parse the file", nil)
		return
	}

	title := ""
	if len(sections) > 0 && sections[0].Type == SecH1 {
		title = sections[0].Text
	}
	httpx.JSON(w, http.StatusOK, previewResp{
		Title: title, Kind: KindDocument,
		Sections: sections, Warnings: emptyNotNil(warnings),
		Raw: capRaw(RawPreview(header.Filename, data)),
	})
}

// fetchError maps fetch failures onto the stable error codes; reports
// whether an error was written.
func fetchError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrNotionNotConfigured):
		httpx.Error(w, http.StatusServiceUnavailable, "notion_not_configured",
			"notion integration token is not configured", nil)
	case errors.Is(err, ErrMiroNotConfigured):
		httpx.Error(w, http.StatusServiceUnavailable, "miro_not_configured",
			"miro api token is not configured", nil)
	case errors.Is(err, ErrNotPublic):
		httpx.Error(w, http.StatusUnprocessableEntity, "not_public",
			"the source is not accessible — share it publicly or paste/upload the content", nil)
	case errors.Is(err, ErrUnsupportedProvider):
		httpx.Error(w, http.StatusUnprocessableEntity, "unsupported_provider",
			"this provider cannot be fetched", nil)
	case errors.Is(err, ErrUnsupportedFormat):
		httpx.Error(w, http.StatusUnsupportedMediaType, "unsupported_format",
			"the fetched file is not a supported format", nil)
	default:
		httpx.Error(w, http.StatusBadGateway, "fetch_failed", "could not fetch the source", nil)
	}
	return true
}

func emptyNotNil(w []string) []string {
	if w == nil {
		return []string{}
	}
	return w
}

// MarkdownPreview handles POST /documents/markdown-preview {markdown} — the
// sections a Markdown text would be saved as, for a material's editor. Open
// to every authenticated user: it reads nothing and stores nothing, and the
// project editors who write materials are not the admins parse-preview is
// for. Image srcs stay as written.
func (h *Handler) MarkdownPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Markdown string `json:"markdown"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	sections, warnings, err := ParseMarkdown([]byte(req.Markdown))
	if err != nil {
		httpx.Error(w, http.StatusUnprocessableEntity, "parse_failed", "could not parse the markdown", nil)
		return
	}
	if sections == nil {
		sections = []Section{}
	}
	httpx.JSON(w, http.StatusOK, previewResp{
		Kind: KindDocument, Sections: sections, Warnings: emptyNotNil(warnings),
	})
}
