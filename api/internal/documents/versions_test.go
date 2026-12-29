package documents

import (
	"encoding/json"
	"strings"
	"testing"
)

// A list names only the versions in it that the caller reads: a card neither
// names the others nor is named, and a lone readable version shows nothing.
func TestFillVersions(t *testing.T) {
	metas := []Meta{
		{ID: "ua", LangGroup: "g1"},
		{ID: "en", LangGroup: "g1"},
		{ID: "pl", LangGroup: "g1", ContentRestricted: true},
		{ID: "alone", LangGroup: "g2"},
		{ID: "closed", LangGroup: "g2", ContentRestricted: true},
		{ID: "plain"},
	}
	fillVersions(metas)
	want := map[string]string{"ua": "en", "en": "ua"}
	for _, m := range metas {
		if got := strings.Join(m.VersionIDs, ","); got != want[m.ID] {
			t.Errorf("%s: versions %q, want %q", m.ID, got, want[m.ID])
		}
	}
}

// The group key tells of versions a reader does not see, so no answer and no
// event carries it.
func TestLangGroupIsNeverServed(t *testing.T) {
	d := Document{ID: "DC1", LangGroup: "LGsecret"}
	for name, v := range map[string]any{"document": d, "card": d.Card(), "meta": Meta{ID: "DC1", LangGroup: "LGsecret"}, "event": MetaOf(d)} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "LGsecret") {
			t.Errorf("%s carries the group key: %s", name, raw)
		}
	}
}
