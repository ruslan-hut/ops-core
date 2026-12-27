package documents

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// fetchGoogle pulls a Google Doc (HTML export) or Drive file (direct
// download) without authentication — this works exactly for documents
// shared as "anyone with the link". Restricted documents redirect to the
// Google login wall, which surfaces as ErrNotPublic so the wizard can
// steer the admin to paste/upload instead.
func (f *Fetcher) fetchGoogle(ctx context.Context, provider, id string) (FetchResult, error) {
	var fetchURL string
	switch provider {
	case ProviderGDoc:
		fetchURL = "https://docs.google.com/document/d/" + id + "/export?format=html"
	case ProviderGDrive:
		fetchURL = "https://drive.google.com/uc?export=download&id=" + id
	default:
		return FetchResult{}, ErrUnsupportedProvider
	}

	body, finalURL, contentType, err := f.getFollowing(ctx, fetchURL)
	if err != nil {
		return FetchResult{}, err
	}
	if isGoogleAuthWall(finalURL, body) {
		return FetchResult{}, ErrNotPublic
	}

	// Drive's virus-scan interstitial for larger files is an HTML form
	// pointing at a confirm URL — retry once with confirm=t.
	if provider == ProviderGDrive && strings.Contains(contentType, "text/html") &&
		strings.Contains(string(body), "download-form") {
		body, finalURL, contentType, err = f.getFollowing(ctx, fetchURL+"&confirm=t")
		if err != nil {
			return FetchResult{}, err
		}
		if isGoogleAuthWall(finalURL, body) {
			return FetchResult{}, ErrNotPublic
		}
	}

	res := FetchResult{Kind: KindDocument}
	var sections []Section
	var warnings []string
	if provider == ProviderGDoc {
		sections, warnings, err = ParseHTML(body, fetchURL)
		res.Title = htmlTitle(body)
		res.Raw = capRaw(string(body))
	} else {
		name := driveFilename(contentType, finalURL)
		sections, warnings, err = ParseUpload(name, body)
		res.Title = ""
		res.Raw = capRaw(RawPreview(name, body))
	}
	if err != nil {
		return FetchResult{}, err
	}
	res.Sections = sections
	res.Warnings = warnings
	return res, nil
}

// getFollowing performs a GET following redirects (the default client
// behaviour), returning body, the final URL after redirects, and the
// content type.
func (f *Fetcher) getFollowing(ctx context.Context, url string) (body []byte, finalURL, contentType string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", "", err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, "", "", fmt.Errorf("google: %w", err)
	}
	defer resp.Body.Close()
	body, err = readCapped(resp.Body)
	if err != nil {
		return nil, "", "", fmt.Errorf("google: %w", err)
	}
	finalURL = resp.Request.URL.String()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
		return nil, "", "", ErrNotPublic
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("google: status %d", resp.StatusCode)
	}
	return body, finalURL, resp.Header.Get("Content-Type"), nil
}

// isGoogleAuthWall detects the login redirect a restricted document
// produces instead of its content.
func isGoogleAuthWall(finalURL string, body []byte) bool {
	if strings.Contains(finalURL, "accounts.google.com") {
		return true
	}
	head := body
	if len(head) > 2048 {
		head = head[:2048]
	}
	s := string(head)
	return strings.Contains(s, "accounts.google.com/ServiceLogin") ||
		strings.Contains(s, "id=\"gaia_loginform\"")
}

// htmlTitle pulls <title> for the document name; Google's export sets it
// to the doc title.
func htmlTitle(body []byte) string {
	s := string(body)
	start := strings.Index(strings.ToLower(s), "<title>")
	if start < 0 {
		return ""
	}
	start += len("<title>")
	end := strings.Index(strings.ToLower(s[start:]), "</title>")
	if end < 0 {
		return ""
	}
	return collapseSpace(s[start : start+end])
}

// driveFilename synthesises a filename for ParseUpload's format routing
// when Drive doesn't tell us more than a content type.
func driveFilename(contentType, finalURL string) string {
	ct := strings.ToLower(contentType)
	switch {
	case strings.Contains(ct, "pdf"):
		return "drive.pdf"
	case strings.Contains(ct, "wordprocessingml"):
		return "drive.docx"
	case strings.Contains(ct, "text/html"):
		return "drive.html"
	case strings.Contains(ct, "markdown"):
		return "drive.md"
	case strings.Contains(ct, "text/plain"):
		return "drive.txt"
	default:
		// Let the magic-byte sniffing decide; extension-less falls back
		// to text, and binaries fail with unsupported_format.
		_ = finalURL
		return "drive"
	}
}
