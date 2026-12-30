package documents

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestContentText(t *testing.T) {
	base := []Section{{Type: SecH1, Text: "Safety"}, {Type: SecP, Text: "Wear  gloves."}, {Type: SecImage, FileID: "F1", Alt: "gloves"}}
	for _, tc := range []struct {
		name string
		to   []Section
		same bool
	}{
		{"the same text imported again", []Section{{Type: SecH1, Text: "Safety"}, {Type: SecP, Text: "Wear gloves."}, {Type: SecImage, FileID: "F2", Alt: "gloves"}}, true},
		{"a changed word", []Section{{Type: SecH1, Text: "Safety"}, {Type: SecP, Text: "Wear goggles."}}, false},
		{"a paragraph gone", []Section{{Type: SecH1, Text: "Safety"}}, false},
	} {
		if got := contentText(base) == contentText(tc.to); got != tc.same {
			t.Errorf("%s: same = %v, want %v", tc.name, got, tc.same)
		}
	}
	if base[2].FileID != "F1" {
		t.Error("the sections themselves stay as they are")
	}
}

// The mark is shown to whoever has the Ukrainian version on the same list.
func TestFillVersionsStale(t *testing.T) {
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	metas := []Meta{
		{ID: "ua", Lang: "uk", LangGroup: "g1", StaleSince: &at},
		{ID: "en", Lang: "en", LangGroup: "g1", StaleSince: &at},
		{ID: "pl", Lang: "pl", LangGroup: "g1"},
		{ID: "closedUa", Lang: "uk", LangGroup: "g2", ContentRestricted: true},
		{ID: "en2", Lang: "en", LangGroup: "g2", StaleSince: &at},
		{ID: "pl2", Lang: "pl", LangGroup: "g2", StaleSince: &at},
	}
	fillVersions(metas)
	for _, m := range metas {
		if got, want := m.TranslationStaleSince != nil, m.ID == "en"; got != want {
			t.Errorf("%s: marked %v, want %v", m.ID, got, want)
		}
	}
	d := Document{ID: "DC1", StaleSince: &at}
	for name, v := range map[string]any{"document": d, "event": MetaOf(d), "meta": Meta{ID: "DC1", StaleSince: &at}} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(raw)), "stale") {
			t.Errorf("%s tells of the mark whoever reads it: %s", name, raw)
		}
	}
}
