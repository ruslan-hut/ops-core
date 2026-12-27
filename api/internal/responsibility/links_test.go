package responsibility

import (
	"reflect"
	"testing"
)

func TestParseLinkEntry(t *testing.T) {
	cases := []struct {
		in   string
		want LinkRef
	}{
		{"[Регламент виїзду](https://notion.so/abc123)", LinkRef{Label: "Регламент виїзду", URL: "https://notion.so/abc123"}},
		{"  [T](http://x.com/1)  ", LinkRef{Label: "T", URL: "http://x.com/1"}},
		{"https://miro.com/app/board/uXjV=/", LinkRef{Label: "https://miro.com/app/board/uXjV=/", URL: "https://miro.com/app/board/uXjV=/"}},
		{"1С, Notion", LinkRef{Label: "1С, Notion"}},
		{"", LinkRef{}},
		// Malformed markdown falls back to plain text.
		{"[no url](not-a-url)", LinkRef{Label: "[no url](not-a-url)"}},
	}
	for _, c := range cases {
		if got := ParseLinkEntry(c.in); got != c.want {
			t.Errorf("ParseLinkEntry(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

func TestRowLinkRefs(t *testing.T) {
	r := Row{
		Tools:        []string{"[Дошка](https://miro.com/app/board/x1/)", "1С"},
		Regulations:  []string{"https://docs.google.com/document/d/abc/edit", "усно"},
		FlowchartURL: "https://miro.com/app/board/f1/",
	}
	got := RowLinkRefs(r)
	want := []RowLink{
		{LinkRef{"Дошка", "https://miro.com/app/board/x1/"}, "tools"},
		{LinkRef{"https://docs.google.com/document/d/abc/edit", "https://docs.google.com/document/d/abc/edit"}, "regulations"},
		{LinkRef{"https://miro.com/app/board/f1/", "https://miro.com/app/board/f1/"}, "flowchart"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RowLinkRefs = %+v, want %+v", got, want)
	}
}

func TestRowLinkRefsEmpty(t *testing.T) {
	if got := RowLinkRefs(Row{Tools: []string{"Excel"}}); got != nil {
		t.Errorf("expected nil for row without URLs, got %+v", got)
	}
}
