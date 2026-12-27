package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Notion API constants.
const (
	notionAPIBase = "https://api.notion.com/v1"
	notionVersion = "2022-06-28"
	// notionMaxBlocks / notionMaxDepth bound the recursive walk so a
	// pathological page can't run the import forever.
	notionMaxBlocks = 2000
	notionMaxDepth  = 4
)

type nText struct {
	PlainText   string `json:"plain_text"`
	Href        string `json:"href"`
	Annotations struct {
		Bold bool `json:"bold"`
	} `json:"annotations"`
}

type nRich struct {
	RichText []nText `json:"rich_text"`
}

type nBlock struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	HasChildren bool   `json:"has_children"`

	Paragraph *nRich `json:"paragraph"`
	Heading1  *nRich `json:"heading_1"`
	Heading2  *nRich `json:"heading_2"`
	Heading3  *nRich `json:"heading_3"`
	Bulleted  *nRich `json:"bulleted_list_item"`
	Numbered  *nRich `json:"numbered_list_item"`
	Quote     *nRich `json:"quote"`
	Callout   *nRich `json:"callout"`
	Code      *nRich `json:"code"`
	Toggle    *nRich `json:"toggle"`

	Image *struct {
		Type string `json:"type"`
		File struct {
			URL string `json:"url"`
		} `json:"file"`
		External struct {
			URL string `json:"url"`
		} `json:"external"`
		Caption []nText `json:"caption"`
	} `json:"image"`

	Table *struct {
		HasColumnHeader bool `json:"has_column_header"`
	} `json:"table"`
	TableRow *struct {
		Cells [][]nText `json:"cells"`
	} `json:"table_row"`

	ChildPage *struct {
		Title string `json:"title"`
	} `json:"child_page"`
}

type nBlockList struct {
	Results    []nBlock `json:"results"`
	HasMore    bool     `json:"has_more"`
	NextCursor string   `json:"next_cursor"`
}

func (f *Fetcher) fetchNotion(ctx context.Context, pageID string) (FetchResult, error) {
	if f.notionToken == "" {
		return FetchResult{}, ErrNotionNotConfigured
	}
	res := FetchResult{Kind: KindDocument}

	title, err := f.notionPageTitle(ctx, pageID)
	if err != nil {
		return FetchResult{}, err
	}
	res.Title = title

	conv := &notionConv{fetcher: f}
	if err := conv.children(ctx, pageID, 0); err != nil {
		return FetchResult{}, err
	}
	conv.flushList()
	res.Sections = conv.sections
	res.Warnings = conv.warnings
	res.Raw = capRaw("[" + strings.Join(conv.raw, ",\n") + "]")
	return res, nil
}

// notionGET performs an authenticated API call, decodes into out and
// returns the raw body (fed into the wizard's raw preview pane).
func (f *Fetcher) notionGET(ctx context.Context, path string, out any) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, notionAPIBase+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+f.notionToken)
	req.Header.Set("Notion-Version", notionVersion)
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("notion: %w", err)
	}
	defer resp.Body.Close()
	body, err := readCapped(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("notion: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusForbidden:
		// The integration hasn't been shared with the page — from the
		// caller's perspective the source isn't accessible.
		return nil, fmt.Errorf("%w: notion %d", ErrNotPublic, resp.StatusCode)
	default:
		return nil, fmt.Errorf("notion: status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}
	return body, json.Unmarshal(body, out)
}

func (f *Fetcher) notionPageTitle(ctx context.Context, pageID string) (string, error) {
	var page struct {
		Properties map[string]struct {
			Type  string  `json:"type"`
			Title []nText `json:"title"`
		} `json:"properties"`
	}
	if _, err := f.notionGET(ctx, "/pages/"+pageID, &page); err != nil {
		return "", err
	}
	for _, p := range page.Properties {
		if p.Type == "title" {
			return plain(p.Title), nil
		}
	}
	return "", nil
}

// notionConv accumulates sections while walking the block tree.
type notionConv struct {
	fetcher  *Fetcher
	sections []Section
	warnings []string
	listBuf  []string
	// listOrdered is the orderedness of the items in listBuf; a run of
	// numbered items becomes an ordered list, bullets stay plain.
	listOrdered bool
	tableBuf    [][]string
	blocks      int
	// raw collects every blocks-API response for the raw preview pane,
	// bounded so a huge page can't inflate the payload.
	raw     []string
	rawSize int
}

func (c *notionConv) keepRaw(body []byte) {
	if c.rawSize >= maxRawPreview {
		return
	}
	c.raw = append(c.raw, string(body))
	c.rawSize += len(body)
}

func (c *notionConv) flushList() {
	if len(c.listBuf) > 0 {
		c.sections = append(c.sections, Section{Type: SecList, Items: c.listBuf, Ordered: c.listOrdered})
		c.listBuf = nil
	}
}

func (c *notionConv) add(s Section) {
	c.flushList()
	c.sections = append(c.sections, s)
}

// children pages through /blocks/{id}/children and converts each block.
func (c *notionConv) children(ctx context.Context, blockID string, depth int) error {
	if depth > notionMaxDepth {
		c.warnings = append(c.warnings, "nested content beyond depth limit skipped")
		return nil
	}
	cursor := ""
	for {
		path := "/blocks/" + blockID + "/children?page_size=100"
		if cursor != "" {
			path += "&start_cursor=" + cursor
		}
		var list nBlockList
		body, err := c.fetcher.notionGET(ctx, path, &list)
		if err != nil {
			return err
		}
		c.keepRaw(body)
		for _, b := range list.Results {
			c.blocks++
			if c.blocks > notionMaxBlocks {
				c.warnings = append(c.warnings, "page truncated at block limit")
				return nil
			}
			if err := c.block(ctx, b, depth); err != nil {
				return err
			}
		}
		if !list.HasMore || list.NextCursor == "" {
			return nil
		}
		cursor = list.NextCursor
	}
}

func (c *notionConv) block(ctx context.Context, b nBlock, depth int) error {
	switch b.Type {
	case "heading_1":
		c.addRich(SecH1, b.Heading1)
	case "heading_2":
		c.addRich(SecH2, b.Heading2)
	case "heading_3":
		c.addRich(SecH3, b.Heading3)
	case "paragraph":
		if t := richPlain(b.Paragraph); t != "" {
			c.add(Section{Type: SecP, Text: t, Strong: richStrong(b.Paragraph)})
		}
		c.emitInlineLinks(b.Paragraph)
	case "bulleted_list_item", "numbered_list_item":
		rich := b.Bulleted
		ordered := b.Type == "numbered_list_item"
		if ordered {
			rich = b.Numbered
		}
		if t := richPlain(rich); t != "" {
			// A bullet after a numbered run (or vice versa) starts a new list.
			if len(c.listBuf) > 0 && c.listOrdered != ordered {
				c.flushList()
			}
			c.listOrdered = ordered
			c.listBuf = append(c.listBuf, t)
		}
		if b.HasChildren {
			// Nested list items flatten into the running list.
			if err := c.children(ctx, b.ID, depth+1); err != nil {
				return err
			}
		}
		return nil
	case "quote":
		c.addRich(SecQuote, b.Quote)
	case "callout":
		if t := richPlain(b.Callout); t != "" {
			c.add(Section{Type: SecCallout, Text: t, Tone: "info"})
		}
	case "code":
		// Keep code verbatim — collapseSpace would destroy line structure.
		if b.Code != nil {
			var raw strings.Builder
			for _, t := range b.Code.RichText {
				raw.WriteString(t.PlainText)
			}
			if t := strings.TrimRight(raw.String(), "\n"); t != "" {
				c.add(Section{Type: SecExample, Text: t})
			}
		}
	case "toggle":
		c.addRich(SecH2, b.Toggle)
		if b.HasChildren {
			return c.children(ctx, b.ID, depth+1)
		}
	case "image":
		if b.Image == nil {
			return nil
		}
		src := b.Image.File.URL
		if b.Image.Type == "external" {
			src = b.Image.External.URL
		}
		if src != "" {
			c.add(Section{Type: SecImage, Src: src, Alt: plain(b.Image.Caption)})
		}
	case "table":
		c.tableBuf = nil
		if b.HasChildren {
			if err := c.children(ctx, b.ID, depth+1); err != nil {
				return err
			}
		}
		if len(c.tableBuf) > 0 {
			header := b.Table != nil && b.Table.HasColumnHeader
			c.add(Section{Type: SecTable, Rows: c.tableBuf, Header: header})
			c.tableBuf = nil
		}
	case "table_row":
		if b.TableRow != nil {
			row := make([]string, 0, len(b.TableRow.Cells))
			for _, cell := range b.TableRow.Cells {
				row = append(row, plain(cell))
			}
			c.tableBuf = append(c.tableBuf, row)
		}
	case "child_page":
		if b.ChildPage != nil && b.ChildPage.Title != "" {
			c.add(Section{
				Type:  SecLink,
				Label: b.ChildPage.Title,
				URL:   "https://www.notion.so/" + strings.ReplaceAll(b.ID, "-", ""),
			})
		}
	case "divider", "table_of_contents", "breadcrumb":
		// structural noise — dropped silently
	default:
		c.warnings = append(c.warnings, "unsupported block skipped: "+b.Type)
		if b.HasChildren && b.Type != "child_database" {
			return c.children(ctx, b.ID, depth+1)
		}
	}
	// Generic nested content (paragraph children etc.).
	if b.HasChildren {
		switch b.Type {
		case "paragraph", "quote", "callout":
			return c.children(ctx, b.ID, depth+1)
		}
	}
	return nil
}

func (c *notionConv) addRich(secType string, r *nRich) {
	if t := richPlain(r); t != "" {
		c.add(Section{Type: secType, Text: t})
	}
}

// emitInlineLinks re-emits hyperlinks buried inside a paragraph as
// explicit link sections — plain-text sections would otherwise lose them.
func (c *notionConv) emitInlineLinks(r *nRich) {
	if r == nil {
		return
	}
	for _, t := range r.RichText {
		if t.Href != "" && strings.TrimSpace(t.PlainText) != "" && t.Href != t.PlainText {
			c.add(Section{Type: SecLink, Label: strings.TrimSpace(t.PlainText), URL: t.Href})
		}
	}
}

func richPlain(r *nRich) string {
	if r == nil {
		return ""
	}
	return plain(r.RichText)
}

func plain(ts []nText) string {
	var b strings.Builder
	for _, t := range ts {
		b.WriteString(t.PlainText)
	}
	return collapseSpace(b.String())
}

// richStrong reports whether every non-whitespace fragment is bold — a
// fully bold paragraph keeps its lead-in weight after text flattening.
func richStrong(r *nRich) bool {
	if r == nil {
		return false
	}
	has := false
	for _, t := range r.RichText {
		if strings.TrimSpace(t.PlainText) == "" {
			continue
		}
		if !t.Annotations.Bold {
			return false
		}
		has = true
	}
	return has
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
