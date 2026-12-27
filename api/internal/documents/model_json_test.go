package documents

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A zero Source.FetchedAt must not reach the client at all.
//
// This is a regression test for a bug that was invisible from Go: the field
// was tagged `omitempty`, which does nothing to a struct, so a manual or
// link-only document was served `"fetchedAt":"0001-01-01T00:00:00Z"`. Both
// places the portal reads it check presence rather than value, so the zero
// date read as a real one — a link-only document claimed to have been
// "imported ... Dec 31, 1", and refreshing one warned about overwriting edits
// that did not exist.
//
// Asserting on the marshalled bytes rather than on a round-trip is the point:
// a round-trip through the same struct would have passed the whole time.
func TestSourceFetchedAtOmittedWhenZero(t *testing.T) {
	cases := []struct {
		name    string
		src     Source
		present bool
	}{
		{
			name: "link-only document was never fetched",
			src:  Source{URL: "https://www.notion.so/x", Provider: ProviderNotion, NormKey: "notion:x"},
		},
		{
			name: "imported document carries its fetch time",
			src: Source{
				URL: "https://www.notion.so/x", Provider: ProviderNotion, NormKey: "notion:x",
				FetchedAt: time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC),
			},
			present: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, err := json.Marshal(c.src)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			got := strings.Contains(string(b), "fetchedAt")
			if got != c.present {
				t.Errorf("fetchedAt present = %v, want %v\n  %s", got, c.present, b)
			}
			// The specific shape that caused the bug, spelled out so a
			// regression names itself.
			if strings.Contains(string(b), "0001-01-01") {
				t.Errorf("zero time leaked into the payload: %s", b)
			}
		})
	}
}

// The whole document marshals without a zero date anywhere, so a manual
// document (no source at all) and a link-only one both stay clean.
func TestDocumentMarshalsNoZeroDates(t *testing.T) {
	now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	d := Document{
		ID: "DC1", Title: "Бренд-бук", Kind: KindDocument, Lang: "uk",
		Status: StatusLinkOnly,
		Source: &Source{URL: "https://www.notion.so/x", Provider: ProviderNotion, NormKey: "notion:x"},
		// History stamps are always set when a row exists, so they are not
		// part of the bug — included to keep the assertion honest about
		// covering the whole document rather than one field.
		History:   []History{{At: now, By: "admin@example.com", Action: "created"}},
		CreatedBy: "admin@example.com", CreatedAt: now, UpdatedAt: now,
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(b), "0001-01-01") {
		t.Errorf("zero time leaked into the payload: %s", b)
	}
}
