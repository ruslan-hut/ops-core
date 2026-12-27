package documents

import (
	"sort"

	"github.com/ruslan-hut/ops-core/api/internal/responsibility"
)

// InventoryLink is one unique external URL found across the responsibility
// matrix, with every row that references it and the document (if any)
// already registered for it. This is what the import wizard lists.
type InventoryLink struct {
	URL       string         `json:"url"`   // first-seen spelling
	Title     string         `json:"title"` // first-seen label
	Provider  string         `json:"provider"`
	NormKey   string         `json:"normKey"`
	Fetchable bool           `json:"fetchable"`
	Refs      []InventoryRef `json:"references"`
	Document  *InventoryDoc  `json:"document,omitempty"`
}

// FieldDocument marks a reference that comes from another document's link
// sections (the "related pages" lists) rather than a matrix row.
const FieldDocument = "document"

// InventoryRef points back at whatever carries the link: a matrix row
// (rowId/task/processName set) or another document's link section
// (field == "document", docId/docTitle set).
type InventoryRef struct {
	RowID       string `json:"rowId,omitempty"`
	Task        string `json:"task,omitempty"`
	ProcessName string `json:"processName,omitempty"`
	Field       string `json:"field"` // tools | regulations | flowchart | document
	DocID       string `json:"docId,omitempty"`
	DocTitle    string `json:"docTitle,omitempty"`
}

// InventoryDoc is the joined document summary.
type InventoryDoc struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	FetchedAt string `json:"fetchedAt,omitempty"` // RFC3339, empty when never fetched
}

// DocLinks is one document's outbound link sections, as returned by
// Repo.ListLinks — only the fields the inventory needs.
type DocLinks struct {
	ID        string    `bson:"_id"`
	Title     string    `bson:"title"`
	SourceURL string    `bson:"source_url"`
	Links     []Section `bson:"links"` // only URL/Label are populated
}

// BuildInventory groups every URL-bearing matrix entry plus every link
// section inside stored documents ("related pages" lists) by normalized
// key, and joins registered documents on source.norm_key. Pure — feed it
// rows, metas and doc links, get the wizard's list. Sorted by reference
// count desc, then provider, then title, so the most-used documents
// surface first.
func BuildInventory(rows []responsibility.Row, docs []Meta, docLinks []DocLinks) []InventoryLink {
	byKey := make(map[string]*InventoryLink)
	var order []string
	add := func(rawURL, label string, ref InventoryRef) {
		provider, key, fetchable := NormalizeURL(rawURL)
		if key == "" {
			return
		}
		inv, ok := byKey[key]
		if !ok {
			title := label
			if title == rawURL {
				// A bare URL is a poor title; leave it and let the
				// fetch/preview replace it with the real one.
				title = ""
			}
			inv = &InventoryLink{
				URL: rawURL, Title: title,
				Provider: provider, NormKey: key, Fetchable: fetchable,
			}
			byKey[key] = inv
			order = append(order, key)
		}
		if inv.Title == "" && label != rawURL {
			inv.Title = label
		}
		inv.Refs = append(inv.Refs, ref)
	}

	for _, row := range rows {
		for _, l := range responsibility.RowLinkRefs(row) {
			add(l.URL, l.Label, InventoryRef{
				RowID: row.ID, Task: row.Task,
				ProcessName: row.ProcessName, Field: l.Field,
			})
		}
	}

	// Document-borne links: each referencing document counts once per
	// target, and a document's link back to its own source is skipped.
	for _, dl := range docLinks {
		ownKey := ""
		if dl.SourceURL != "" {
			_, ownKey, _ = NormalizeURL(dl.SourceURL)
		}
		seen := map[string]bool{}
		for _, s := range dl.Links {
			_, key, _ := NormalizeURL(s.URL)
			if key == "" || key == ownKey || seen[key] {
				continue
			}
			seen[key] = true
			add(s.URL, s.Label, InventoryRef{
				Field: FieldDocument, DocID: dl.ID, DocTitle: dl.Title,
			})
		}
	}

	for _, d := range docs {
		if d.Source == nil || d.Source.URL == "" && d.Source.NormKey == "" {
			continue
		}
		// Join by a freshly computed key, not the stored one — documents
		// registered before a normalizer upgrade (e.g. the app.notion.com
		// domain) would otherwise detach from their inventory row.
		key := d.Source.NormKey
		if _, k, _ := NormalizeURL(d.Source.URL); k != "" {
			key = k
		}
		inv, ok := byKey[key]
		if !ok {
			continue
		}
		doc := &InventoryDoc{ID: d.ID, Title: d.Title, Status: d.Status}
		if !d.Source.FetchedAt.IsZero() {
			doc.FetchedAt = d.Source.FetchedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
		inv.Document = doc
	}

	out := make([]InventoryLink, 0, len(order))
	for _, key := range order {
		out = append(out, *byKey[key])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].Refs) != len(out[j].Refs) {
			return len(out[i].Refs) > len(out[j].Refs)
		}
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Title < out[j].Title
	})
	return out
}
