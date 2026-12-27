package documents

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestNormText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"  Регламент   ПОВЕРНЕННЯ  ", "регламент повернення"},
		{"Ялинка Ёлка", "ялинка елка"},
		{"п’ять п'ять пʼять п`ять", "пять пять пять пять"},
		{"🔥 Знижки та\tакції\n", "знижки та акції"},
		{"Важливо⚠️: ліміт", "важливо: ліміт"},
		{"a ' b", "a b"},
		{"Dark PRO Base (UA)", "dark pro base (ua)"},
		{"™ ©", "™ ©"},
	}
	for _, c := range cases {
		if got := normText(c.in); got != c.want {
			t.Errorf("normText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanText(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  a \n\n b  ", "a b"},
		{"✅ Готово", "Готово"},
		{"п’ять", "п’ять"},
	}
	for _, c := range cases {
		if got := cleanText(c.in); got != c.want {
			t.Errorf("cleanText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// The spelling remembers where each of its characters came from.
func TestNormMapped(t *testing.T) {
	norm, at := normMapped("П’ять Ёжиків")
	if norm != "пять ежиків" {
		t.Fatalf("norm = %q", norm)
	}
	text := []rune("П’ять Ёжиків")
	var back []rune
	for _, i := range at {
		back = append(back, text[i])
	}
	if string(back) != "Пять Ёжиків" {
		t.Errorf("mapped back = %q", string(back))
	}
}

func TestSectionTexts(t *testing.T) {
	cases := []struct {
		name string
		s    Section
		want []string
	}{
		{"paragraph", Section{Type: SecP, Text: "Текст"}, []string{"Текст"}},
		{"list items each", Section{Type: SecList, Items: []string{"раз", "два"}}, []string{"раз", "два"}},
		{"note", Section{Type: SecNote, Title: "Увага", Body: "тіло"}, []string{"Увага", "тіло"}},
		{"table row", Section{Type: SecTable, Rows: [][]string{{"Крок", " ", "Строк"}, {"Оплата", "2 дні", ""}}},
			[]string{"Крок · Строк", "Оплата · 2 дні"}},
		{"code", Section{Type: SecCode, Lang: "go", Text: "func main()"}, []string{"func main()"}},
		{"link label", Section{Type: SecLink, URL: "https://x", Label: "Форма"}, []string{"Форма"}},
		{"image says nothing", Section{Type: SecImage, FileID: "F1", Alt: "photo.png"}, nil},
		{"diagram title only", Section{Type: SecDiagram, Format: DiagramMermaid, Title: "Схема", Source: "graph TD"}, []string{"Схема"}},
	}
	for _, c := range cases {
		var got []string
		for _, s := range sectionTexts(c.s) {
			if s != "" {
				got = append(got, s)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func testIndex() *ContentIndex {
	doc := func(id, title string, secs ...Section) Document {
		return Document{ID: id, Title: title, Sections: secs}
	}
	return BuildContentIndex([]Document{
		doc("DC1", "Повернення товару",
			Section{Type: SecH1, Text: "Повернення товару"},
			Section{Type: SecP, Text: "Клієнт оформлює повернення протягом 14 днів."},
			Section{Type: SecList, Items: []string{"Перевірити чек", "Оформити акт повернення"}}),
		doc("DC2", "Оплата постачальникам",
			Section{Type: SecP, Text: "Рахунок оплачується після погодження. Повернення коштів — окремо."},
			Section{Type: SecTable, Rows: [][]string{{"Крок", "Хто"}, {"Погодження рахунку", "фінансовий директор"}}}),
		doc("DC3", "Порожній", Section{Type: SecImage, FileID: "F1"}),
		doc("DC4", "Ялинка", Section{Type: SecP, Text: "Ёлка і п’ять гірлянд"}),
		doc("DC5", "Абетка", Section{Type: SecP, Text: "Оформити акт повернення можна в CRM"}),
	}, time.Unix(0, 0))
}

func TestContentIndexMatch(t *testing.T) {
	x := testIndex()
	if x.Len() != 4 {
		t.Errorf("Len = %d, want 4 (a document without text is left out)", x.Len())
	}
	cases := []struct {
		name, q string
		want    []string
	}{
		{"heading and occurrences first, then by title", "повернення", []string{"DC1", "DC5", "DC2"}},
		{"phrase ahead of scattered words", normText("акт повернення"), []string{"DC1", "DC5"}},
		{"every word must be there", normText("повернення фінансовий"), []string{"DC2"}},
		{"inflection by substring", "погодж", []string{"DC2"}},
		{"table cells are content", normText("фінансовий директор"), []string{"DC2"}},
		{"ё and apostrophes", normText("ЁЛКА пʼять"), []string{"DC4"}},
		{"nothing", "кавоварка", nil},
		{"a phrase never spans two cells", normText("рахунку фінансовий"), []string{"DC2"}},
	}
	for _, c := range cases {
		var got []string
		for _, m := range x.match(c.q) {
			got = append(got, m.doc.id)
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: match(%q) = %v, want %v", c.name, c.q, got, c.want)
		}
	}
	// A heading holding the phrase outranks the same phrase in the body.
	got := x.match(normText("повернення товару"))
	if len(got) != 1 || got[0].doc.id != "DC1" {
		t.Fatalf("heading phrase: %v", got)
	}
}

// marked returns the marked pieces of a snippet, slicing it the way a browser
// does: by UTF-16 code units.
func marked(s string, marks [][2]int) []string {
	u := utf16.Encode([]rune(s))
	var out []string
	for _, m := range marks {
		out = append(out, string(utf16.Decode(u[m[0]:m[1]])))
	}
	return out
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("вступ ", 40) + "Строк погодження рахунку — три робочі дні. " + strings.Repeat("далі ", 40)
	cases := []struct {
		name      string
		secs      []Section
		q         string
		want      string // the snippet, or a substring of it with ~prefix
		wantMarks []string
	}{
		{
			name:      "short block whole, as written",
			secs:      []Section{{Type: SecP, Text: "Клієнт  оформлює ПОВЕРНЕННЯ 🔥 протягом 14 днів."}},
			q:         "повернення",
			want:      "Клієнт оформлює ПОВЕРНЕННЯ протягом 14 днів.",
			wantMarks: []string{"ПОВЕРНЕННЯ"},
		},
		{
			name:      "phrase marked as one",
			secs:      []Section{{Type: SecP, Text: "Оформити акт повернення, потім акт."}},
			q:         normText("акт повернення"),
			want:      "Оформити акт повернення, потім акт.",
			wantMarks: []string{"акт повернення", "акт"},
		},
		{
			name: "block with the phrase wins over an earlier one with a word",
			secs: []Section{
				{Type: SecP, Text: "Тут лише акт."},
				{Type: SecList, Items: []string{"Підписати акт повернення"}},
			},
			q:         normText("акт повернення"),
			want:      "Підписати акт повернення",
			wantMarks: []string{"акт повернення"},
		},
		{
			name:      "apostrophe kept in the text, matched without it",
			secs:      []Section{{Type: SecP, Text: "Перевірити п’ять позицій"}},
			q:         normText("пять"),
			want:      "Перевірити п’ять позицій",
			wantMarks: []string{"п’ять"},
		},
		{
			name: "scattered words: cut around the rarest",
			secs: []Section{{Type: SecP, Text: strings.Repeat("речення про процес. ", 12) +
				"Бухгалтерія проводить оплату. " + strings.Repeat("інший текст. ", 12)}},
			q:         normText("оплату процес"),
			want:      "~…",
			wantMarks: []string{"процес", "оплату"},
		},
		{
			name:      "a late match in a short block leads its snippet",
			secs:      []Section{{Type: SecP, Text: "Строк погодження рахунку на повернення коштів — три робочі дні, після чого бухгалтерія проводить оплату."}},
			q:         "оплату",
			want:      "…дні, після чого бухгалтерія проводить оплату.",
			wantMarks: []string{"оплату"},
		},
		{
			name:      "long block cut around the match",
			secs:      []Section{{Type: SecP, Text: long}},
			q:         normText("погодження рахунку"),
			want:      "~…",
			wantMarks: []string{"погодження рахунку"},
		},
	}
	for _, c := range cases {
		x := BuildContentIndex([]Document{{ID: "DC1", Sections: c.secs}}, time.Time{})
		got, marks := x.docs[0].snippet(c.q)
		if strings.HasPrefix(c.want, "~") {
			if !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") {
				t.Errorf("%s: %q not cut on both sides", c.name, got)
			}
			if n := len([]rune(got)); n > snippetLen+2 {
				t.Errorf("%s: %d characters", c.name, n)
			}
			if strings.HasPrefix(got, "… ") || strings.HasSuffix(got, " …") || strings.Contains(got, "вступ вступ вступ вступ вступ вступ вступ вступ вступ вступ вступ") {
				t.Errorf("%s: badly cut %q", c.name, got)
			}
		} else if got != c.want {
			t.Errorf("%s: snippet %q, want %q", c.name, got, c.want)
		}
		if m := marked(got, marks); fmt.Sprint(m) != fmt.Sprint(c.wantMarks) {
			t.Errorf("%s: marks %q, want %q (snippet %q)", c.name, m, c.wantMarks, got)
		}
	}
}

func TestMergeMarks(t *testing.T) {
	got := mergeMarks([][2]int{{10, 12}, {0, 3}, {2, 5}, {12, 14}, {20, 21}})
	if fmt.Sprint(got) != "[[0 5] [10 14] [20 21]]" {
		t.Errorf("mergeMarks = %v", got)
	}
}
