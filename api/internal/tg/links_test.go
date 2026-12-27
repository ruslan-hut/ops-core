package tg

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLinkedHTML(t *testing.T) {
	const a = `<a href="https://t.me/c/1/249">🔗</a>`

	cases := []struct{ name, in, want string }{
		{"no links", "x < y", "x &lt; y"},
		{"bare address", "see https://t.me/c/1/249 now", "see " + a + " now"},
		{"sentence punctuation stays out", "see https://t.me/c/1/249.", "see " + a + "."},
		{"brackets around an address go", "Роман (https://t.me/c/1/249). Далі", "Роман " + a + ". Далі"},
		{"two in a row", "https://t.me/c/1/249 и https://t.me/c/1/249", a + " и " + a},
		{"brackets inside an address stay", "(https://x.io/a_(b))", `<a href="https://x.io/a_(b)">🔗</a>`},
		{"markdown keeps its label", "[бриф](https://x.io/b?a=1&c=2) тут", `<a href="https://x.io/b?a=1&amp;c=2">бриф</a> тут`},
		{"a label is escaped", "[a<b](https://x.io)", `<a href="https://x.io">a&lt;b</a>`},
		{"not a link", "http:// and ftp://x.io", "http:// and ftp://x.io"},
		{"a quote cannot leave the attribute", `https://x.io/"onclick=x`, `<a href="https://x.io/">🔗</a>&#34;onclick=x`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := linkedHTML(c.in, 1000); got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestLinkedHTMLLimit(t *testing.T) {
	address := "https://x.io/" + strings.Repeat("a", 500)

	t.Run("a hidden address does not use up the limit", func(t *testing.T) {
		got := linkedHTML(address+" кінець", 10)
		if !strings.HasSuffix(got, " кінець") {
			t.Errorf("got %q", got)
		}
	})

	t.Run("the cut never lands inside an address", func(t *testing.T) {
		got := linkedHTML(strings.Repeat("я", 10)+" "+address, 11)
		if got != strings.Repeat("я", 10)+" …" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("a long text is cut on a character", func(t *testing.T) {
		got := linkedHTML(strings.Repeat("я", 100), 10)
		if !utf8.ValidString(got) || got != strings.Repeat("я", 10)+"…" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("exactly the limit is not cut", func(t *testing.T) {
		if got := linkedHTML("абв", 3); got != "абв" {
			t.Errorf("got %q", got)
		}
	})
}

func TestPlainTextKeepsLinks(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"a label becomes a markdown link", `<p>див. <a href="https://x.io/a?b=1&amp;c=2" target="_blank"><b>бриф</b></a></p>`, "див. [бриф](https://x.io/a?b=1&c=2)"},
		{"an address as its own label stays bare", `<a href="https://x.io/a">https://x.io/a</a>`, "https://x.io/a"},
		{"an in-app link keeps only its text", `<a href="/file/F1">File #1</a>`, "File #1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := plainText(c.in); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestCommentAlertHidesAddresses(t *testing.T) {
	got := commentAlert(commentHeading, "T", "A", "<p>Роман (https://t.me/c/1/253): так</p>")
	if !strings.Contains(got, `Роман <a href="https://t.me/c/1/253">🔗</a>: так`) {
		t.Errorf("got %q", got)
	}
}
