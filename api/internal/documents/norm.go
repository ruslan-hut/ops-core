package documents

import (
	"net/url"
	"regexp"
	"strings"
)

// NormalizeURL canonicalises an external document URL into a provider code
// and a stable match key. Two URLs pointing at the same Notion page /
// Google doc / Miro board yield the same key regardless of workspace
// prefixes, page titles, query params or trailing slashes — the key is
// what duplicate detection and the derived matrix attachment match on.
//
// Mirrored by normalizeDocUrl in web/src/app/state/doc-url.ts — keep the
// two in sync.
//
// fetchable reports whether the server can pull content (or, for Miro, a
// board preview) for the provider; gsheet/gslide/miro-less providers are
// registered for matching only.
func NormalizeURL(raw string) (provider, key string, fetchable bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", false
	}
	host := strings.ToLower(u.Hostname())
	path := u.EscapedPath()

	switch {
	case isNotionHost(host):
		if id := notionPageID(path); id != "" {
			return ProviderNotion, ProviderNotion + ":" + id, true
		}
		// Peek-view links keep the page id in ?p= (or ?page_id=) while the
		// path points at the parent database.
		for _, param := range []string{"p", "page_id"} {
			if id := notionPageID(u.Query().Get(param)); id != "" {
				return ProviderNotion, ProviderNotion + ":" + id, true
			}
		}
	case host == "docs.google.com":
		if id := googlePathID(path, "/document/d/"); id != "" {
			return ProviderGDoc, ProviderGDoc + ":" + id, true
		}
		if id := googlePathID(path, "/spreadsheets/d/"); id != "" {
			return ProviderGSheet, ProviderGSheet + ":" + id, false
		}
		if id := googlePathID(path, "/presentation/d/"); id != "" {
			return ProviderGSlide, ProviderGSlide + ":" + id, false
		}
	case host == "drive.google.com":
		if id := googlePathID(path, "/file/d/"); id != "" {
			return ProviderGDrive, ProviderGDrive + ":" + id, true
		}
		if id := u.Query().Get("id"); id != "" {
			return ProviderGDrive, ProviderGDrive + ":" + id, true
		}
	case host == "miro.com" || host == "www.miro.com":
		if id := miroBoardID(path); id != "" {
			return ProviderMiro, ProviderMiro + ":" + id, true
		}
	}
	return ProviderOther, ProviderOther + ":" + genericKey(u), false
}

// isNotionHost covers the legacy notion.so domain, published sites and the
// current notion.com URLs (app.notion.com/p/… share links included).
func isNotionHost(host string) bool {
	return host == "notion.so" || host == "www.notion.so" ||
		host == "notion.com" || strings.HasSuffix(host, ".notion.com") ||
		strings.HasSuffix(host, ".notion.site")
}

// notionHex matches the 32-hex page id Notion appends to pretty URLs; the
// uuid-dashed form appears in API links.
var notionHex = regexp.MustCompile(`([0-9a-fA-F]{32})$`)
var notionUUID = regexp.MustCompile(`([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})$`)

func notionPageID(path string) string {
	p := strings.TrimRight(path, "/")
	if m := notionUUID.FindStringSubmatch(p); m != nil {
		return strings.ToLower(strings.ReplaceAll(m[1], "-", ""))
	}
	if m := notionHex.FindStringSubmatch(p); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// googlePathID pulls the opaque id following prefix ("/document/d/…").
func googlePathID(path, prefix string) string {
	i := strings.Index(path, prefix)
	if i < 0 {
		return ""
	}
	rest := path[i+len(prefix):]
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// miroBoardID pulls the board id from /app/board/<id>/ — ids routinely end
// in "=" so the segment is taken verbatim.
func miroBoardID(path string) string {
	const prefix = "/app/board/"
	i := strings.Index(path, prefix)
	if i < 0 {
		return ""
	}
	rest := strings.TrimRight(path[i+len(prefix):], "/")
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// genericKey is the fallback canonical form: lowercase scheme+host, path
// without trailing slash, query minus tracking params, no fragment.
func genericKey(u *url.URL) string {
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(k, "utm_") || k == "usp" {
			q.Del(k)
		}
	}
	key := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + strings.TrimRight(u.EscapedPath(), "/")
	if enc := q.Encode(); enc != "" {
		key += "?" + enc
	}
	return key
}
