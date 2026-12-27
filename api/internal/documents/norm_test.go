package documents

import "testing"

func TestNormalizeURL(t *testing.T) {
	cases := []struct {
		in        string
		provider  string
		key       string
		fetchable bool
	}{
		{
			"https://www.notion.so/workspace/Регламент-8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c",
			ProviderNotion, "notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c", true,
		},
		{
			"https://workspace.notion.site/Page-8A3F0B2C1D2E4F5A8B3C9D0E1F2A3B4C?pvs=4",
			ProviderNotion, "notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c", true,
		},
		{
			"https://www.notion.so/8a3f0b2c-1d2e-4f5a-8b3c-9d0e1f2a3b4c",
			ProviderNotion, "notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c", true,
		},
		{
			// Notion's current domain — /p/ share links from app.notion.com
			// (this is what the production matrix actually holds).
			"https://app.notion.com/p/workspace/Sample-Event-34f00000a0cc80e5bbcbd1f8d00d431c",
			ProviderNotion, "notion:34f00000a0cc80e5bbcbd1f8d00d431c", true,
		},
		{
			"https://www.notion.com/workspace/Page-8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c",
			ProviderNotion, "notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c", true,
		},
		{
			// Peek-view link: the page id rides in ?p= while the path is
			// the parent database.
			"https://www.notion.so/workspace/0123456789abcdef0123456789abcdef?v=1&p=8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c&pm=s",
			ProviderNotion, "notion:0123456789abcdef0123456789abcdef", true,
		},
		{
			"https://www.notion.so/workspace?p=8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c",
			ProviderNotion, "notion:8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c", true,
		},
		{
			"https://docs.google.com/document/d/1AbC_def-123/edit?usp=sharing",
			ProviderGDoc, "gdoc:1AbC_def-123", true,
		},
		{
			"https://docs.google.com/spreadsheets/d/1XyZ/edit#gid=0",
			ProviderGSheet, "gsheet:1XyZ", false,
		},
		{
			"https://docs.google.com/presentation/d/1Pres/edit",
			ProviderGSlide, "gslide:1Pres", false,
		},
		{
			"https://drive.google.com/file/d/1FileId/view?usp=drive_link",
			ProviderGDrive, "gdrive:1FileId", true,
		},
		{
			"https://drive.google.com/open?id=1OpenId",
			ProviderGDrive, "gdrive:1OpenId", true,
		},
		{
			"https://drive.google.com/uc?export=download&id=1UcId",
			ProviderGDrive, "gdrive:1UcId", true,
		},
		{
			"https://miro.com/app/board/uXjVN0tqEQ0=/",
			ProviderMiro, "miro:uXjVN0tqEQ0=", true,
		},
		{
			"https://miro.com/app/board/uXjVN0tqEQ0=/?share_link_id=123",
			ProviderMiro, "miro:uXjVN0tqEQ0=", true,
		},
		{
			"https://example.com/Wiki/Page/?utm_source=x&a=1#frag",
			ProviderOther, "other:https://example.com/Wiki/Page?a=1", false,
		},
		{
			"https://example.com/page/",
			ProviderOther, "other:https://example.com/page", false,
		},
	}
	for _, c := range cases {
		p, k, f := NormalizeURL(c.in)
		if p != c.provider || k != c.key || f != c.fetchable {
			t.Errorf("NormalizeURL(%q) = (%q, %q, %v), want (%q, %q, %v)",
				c.in, p, k, f, c.provider, c.key, c.fetchable)
		}
	}
}

func TestNormalizeURLInvalid(t *testing.T) {
	for _, in := range []string{"", "not a url", "ftp://x.com/a", "javascript:alert(1)"} {
		if p, k, _ := NormalizeURL(in); p != "" || k != "" {
			t.Errorf("NormalizeURL(%q) = (%q, %q), want empty", in, p, k)
		}
	}
}

func TestNormalizeURLSameKeyAcrossForms(t *testing.T) {
	// The whole point: different spellings of the same target must collide.
	a, ka, _ := NormalizeURL("https://www.notion.so/ws/Title-8a3f0b2c1d2e4f5a8b3c9d0e1f2a3b4c")
	b, kb, _ := NormalizeURL("https://www.notion.so/8a3f0b2c-1d2e-4f5a-8b3c-9d0e1f2a3b4c")
	if a != b || ka != kb {
		t.Errorf("notion forms disagree: (%q,%q) vs (%q,%q)", a, ka, b, kb)
	}
}
