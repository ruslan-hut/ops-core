package tg

import (
	"strings"
	"testing"
)

func TestMarkdownToTelegramHTML(t *testing.T) {
	in := "## Процес «Ивенты»\n**245 задач**, з них `134` без документа.\n- регламент: [Ивенты — Регламент](https://ops.test/wiki/doc/DC1?x=1&y=2)\n- a < b & c"
	got := markdownToTelegramHTML(in)
	for _, want := range []string{
		"<b>Процес «Ивенты»</b>",
		"<b>245 задач</b>",
		"<code>134</code>",
		`<a href="https://ops.test/wiki/doc/DC1?x=1&amp;y=2">Ивенты — Регламент</a>`,
		"• регламент",
		"a &lt; b &amp; c",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "**") || strings.Contains(got, "##") {
		t.Errorf("markdown left in: %s", got)
	}
}

func TestSplitMessagePrefersParagraphs(t *testing.T) {
	p1 := strings.Repeat("а", 1500)
	p2 := strings.Repeat("б", 1500)
	parts := splitMessage(p1+"\n\n"+p2, 4000)
	if len(parts) != 2 || parts[0] != p1 || parts[1] != p2 {
		t.Fatalf("got %d parts, lens %v", len(parts), lens(parts))
	}
	// A hard cut must not split a multi-byte rune.
	hard := strings.Repeat("ї", 3000)
	for _, p := range splitMessage(hard, 4000) {
		if len(p) > 4000 || strings.ContainsRune(p, '�') || !strings.HasPrefix(p, "ї") {
			t.Fatalf("bad part len=%d", len(p))
		}
	}
	if got := splitMessage("short", 4000); len(got) != 1 || got[0] != "short" {
		t.Fatalf("short: %v", got)
	}
}

func lens(ss []string) []int {
	out := make([]int, len(ss))
	for i, s := range ss {
		out[i] = len(s)
	}
	return out
}
