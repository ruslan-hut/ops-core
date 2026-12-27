package tg

import (
	"fmt"
	"html"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFormatPerson(t *testing.T) {
	cases := []struct {
		name, username, person, email, want string
	}{
		{"handle wins", "roman", "Роман Хоменко", "r@x", "@roman"},
		{"name without a handle", "", "Роман Хоменко", "r@x", "Роман Хоменко"},
		{"email as the last resort", "", "", "r@x", "r@x"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := formatPerson(c.username, c.person, c.email); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestCommentAlert(t *testing.T) {
	t.Run("rich text is flattened and escaped", func(t *testing.T) {
		got := commentAlert(commentHeading, "A & B", "@roman", "<p>x &lt; y</p><p>готово</p>")
		for _, want := range []string{"<b>A &amp; B</b>", "Від: @roman", "x &lt; y", "готово"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q not in %q", want, got)
			}
		}
		if strings.Contains(got, "<p>") {
			t.Errorf("editor markup left in %q", got)
		}
	})

	t.Run("an empty body leaves only the header", func(t *testing.T) {
		if got := commentAlert(commentHeading, "T", "A", "<p></p>"); !strings.HasSuffix(got, "Від: A") {
			t.Errorf("got %q", got)
		}
	})

	t.Run("a long comment fits one message", func(t *testing.T) {
		got := commentAlert(mentionHeading, "T", "A", strings.Repeat("я", 10000))
		if n := utf8.RuneCountInString(got); n > 4096 {
			t.Errorf("%d characters", n)
		}
		if !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
			t.Errorf("bad cut: %q", got[len(got)-16:])
		}
	})
}

func TestCommentAlertRows(t *testing.T) {
	const id = "T4676c16c-c214-4ea3-b98d-f1832ddfe874"

	b := &Bot{publicURL: "https://ops.test"}
	rows := b.commentAlertRows(id)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want the card and the link", len(rows))
	}
	if got := rows[0][0].CallbackData; got == nil || *got != cbOpen(id) {
		t.Errorf("card button = %v", got)
	}
	if got := rows[1][0].URL; got == nil || *got != "https://ops.test/task/T4676c16c" {
		t.Errorf("link = %v", got)
	}

	// Telegram refuses a whole message over a link it won't accept.
	if rows := (&Bot{publicURL: "http://localhost:4200"}).commentAlertRows(id); len(rows) != 1 {
		t.Errorf("rows = %d, want the card alone without a public URL", len(rows))
	}
}

func TestChatsFor(t *testing.T) {
	chats := map[string]string{"a@x": "1", "b@x": "2", "shared@x": "1"}
	got := chatsFor(chats, []string{"A@x", "none@x", "b@x", "shared@x"})
	if want := []string{"1", "2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNoticeMessages(t *testing.T) {
	one := noticeMessages("Мало: A", "UA <3>", "A", "https://x/a")
	if len(one) != 1 || one[0] != "<b>Мало: A</b>\n\nUA &lt;3&gt;\n\n<code>A</code>\nhttps://x/a" {
		t.Errorf("one = %q", one)
	}

	lines := make([]string, 200)
	for i := range lines {
		lines[i] = fmt.Sprintf("Мало: SKU%03d — %s", i, strings.Repeat("я", 80))
	}
	parts := noticeMessages("На мінімальних залишках: 200", strings.Join(lines, "\n"), "", "")
	if len(parts) < 2 {
		t.Fatalf("parts = %d, want a split", len(parts))
	}
	seen := 0
	for i, p := range parts {
		if n := utf8.RuneCountInString(html.UnescapeString(p)); n > 4096 {
			t.Errorf("part %d is %d characters", i, n)
		}
		if !strings.HasPrefix(p, fmt.Sprintf("<b>На мінімальних залишках: 200</b> (%d/%d)", i+1, len(parts))) {
			t.Errorf("part %d heading: %q", i, p[:60])
		}
		seen += strings.Count(p, "Мало: SKU")
	}
	if seen != len(lines) {
		t.Errorf("lines across parts = %d, want %d", seen, len(lines))
	}

	long := noticeMessages("S", strings.Repeat("я", 9000), "K", "")
	if len(long) != 3 || !strings.HasSuffix(long[2], "<code>K</code>") {
		t.Errorf("one long line: %d parts", len(long))
	}
}
