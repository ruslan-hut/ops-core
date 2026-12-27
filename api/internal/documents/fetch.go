package documents

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// Sentinel fetch errors — the handler maps them onto stable error codes.
var (
	ErrNotionNotConfigured = errors.New("documents: notion token not configured")
	ErrMiroNotConfigured   = errors.New("documents: miro token not configured")
	ErrNotPublic           = errors.New("documents: source is not link-shared")
	ErrUnsupportedProvider = errors.New("documents: provider not fetchable")
)

// maxFetchBytes caps any single remote response (document export, board
// picture, image download).
const maxFetchBytes = 20 << 20

// FetchResult is what a provider fetch hands back for the wizard preview.
// Image/diagram sections carry remote URLs in Src — materialisation into
// the files collection happens at commit, not here.
type FetchResult struct {
	Title    string    `json:"title"`
	Kind     string    `json:"kind"` // document | diagram
	Sections []Section `json:"sections"`
	Warnings []string  `json:"warnings"`
	// Raw is the source material before section conversion (Notion block
	// JSON, exported HTML, extracted text) — the wizard shows it next to
	// the parsed preview so conversion losses are visible and reportable.
	Raw string `json:"raw,omitempty"`
}

// maxRawPreview caps the raw pane — enough to inspect any realistic
// document, small enough to keep the preview response light.
const maxRawPreview = 200_000

func capRaw(s string) string {
	if len(s) <= maxRawPreview {
		return s
	}
	return s[:maxRawPreview] + "\n… (truncated)"
}

// Fetcher pulls external content. Tokens may be empty — the matching
// provider then degrades explicitly with a *NotConfigured error.
type Fetcher struct {
	client      *http.Client
	notionToken string
	miroToken   string
}

func NewFetcher(notionToken, miroToken string) *Fetcher {
	return &Fetcher{
		client:      guardedClient(15*time.Second, checkPublicAddress),
		notionToken: notionToken,
		miroToken:   miroToken,
	}
}

// Fetch dispatches by provider (from NormalizeURL). id is the key without
// the provider prefix.
func (f *Fetcher) Fetch(ctx context.Context, provider, id, rawURL string) (FetchResult, error) {
	switch provider {
	case ProviderNotion:
		return f.fetchNotion(ctx, id)
	case ProviderGDoc, ProviderGDrive:
		return f.fetchGoogle(ctx, provider, id)
	case ProviderMiro:
		return f.fetchMiro(ctx, id, rawURL)
	default:
		return FetchResult{}, ErrUnsupportedProvider
	}
}

// readCapped drains a response body under the fetch cap, erroring when
// the source exceeds it — silent truncation would corrupt parses.
func readCapped(body io.Reader) ([]byte, error) {
	return readCappedN(body, maxFetchBytes)
}

func readCappedN(body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("documents: response exceeds size cap")
	}
	return data, nil
}
