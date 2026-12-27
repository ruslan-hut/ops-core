package documents

import (
	"strings"
	"testing"
)

// skillReport follows the report format of the bsl-review skill.
const skillReport = "# Ревью a1b2c3..d4e5f6 — 3 коммита, 2 файла BSL\n" +
	"Авторы: Иванов\n\n" +
	"## Сводка\n\n| Часть | 🔴 | 🟠 |\n|---|---|---|\n| Документы | 2 | 1 |\n\n" +
	"## 🔴 Баги\n" +
	"### Документы → ДокументОтгрузки\n" +
	"**1. Движения не записываются при перепроведении**\n" +
	"`ConfigFiles/Documents/ДокументОтгрузки/Ext/ObjectModule.bsl:142`\n" +
	"Направление: проведение и учёт · уверенность: подтверждено\n\n" +
	"```bsl\nПроцедура ОбработкаПроведения(Отказ)\n\tДвижения.Затраты.Записать();\nКонецПроцедуры\n```\n\n" +
	"**2. Второй баг**\nТело.\n\n" +
	"## 🟠 Риски\n" +
	"### Документы → ДокументОтгрузки\n" +
	"**3. Риск**\nТело.\n\n" +
	"## ✅ Просмотрено без замечаний\nМодуль менеджера.\n"

func TestBuildReviewOutlineSkillFormat(t *testing.T) {
	secs, _, err := ParseMarkdown([]byte(skillReport))
	if err != nil {
		t.Fatal(err)
	}
	o := BuildReviewOutline(secs)
	want := []struct {
		kind, anchor, text, mark string
		level                    int
	}{
		{OutlineHeading, "s-ревью-a1b2c3-d4e5f6-3-коммита-2-файла-bsl", "Ревью a1b2c3..d4e5f6 — 3 коммита, 2 файла BSL", "", 1},
		{OutlineHeading, "s-сводка", "Сводка", "", 2},
		{OutlineHeading, "s-баги", "Баги", MarkBug, 2},
		{OutlineHeading, "s-документы-документотгрузки", "Документы → ДокументОтгрузки", "", 3},
		{OutlineFinding, "f-1", "1. Движения не записываются при перепроведении", MarkBug, 0},
		{OutlineFinding, "f-2", "2. Второй баг", MarkBug, 0},
		{OutlineHeading, "s-риски", "Риски", MarkRisk, 2},
		{OutlineHeading, "s-документы-документотгрузки-2", "Документы → ДокументОтгрузки", "", 3},
		{OutlineFinding, "f-3", "3. Риск", MarkRisk, 0},
		{OutlineHeading, "s-просмотрено-без-замечаний", "Просмотрено без замечаний", MarkClean, 2},
	}
	if len(o.Items) != len(want) {
		t.Fatalf("got %d items, want %d: %+v", len(o.Items), len(want), o.Items)
	}
	for i, w := range want {
		g := o.Items[i]
		if g.Kind != w.kind || g.Anchor != w.anchor || g.Text != w.text || g.Mark != w.mark || g.Level != w.level {
			t.Errorf("item %d = %+v, want %+v", i, g, w)
		}
		if secs[g.Index].Type == SecP && !strings.HasPrefix(secs[g.Index].Text, g.Text) {
			t.Errorf("item %d points at section %d %q", i, g.Index, secs[g.Index].Text)
		}
	}
	if o.Counts != (FindingCounts{Bug: 2, Risk: 1}) {
		t.Errorf("counts = %+v", o.Counts)
	}
	// The listing stays a code section the reader highlights.
	var code bool
	for _, s := range secs {
		code = code || (s.Type == SecCode && s.Lang == "bsl")
	}
	if !code {
		t.Error("bsl fence did not become a code section")
	}
}

func TestBuildReviewOutline(t *testing.T) {
	tests := []struct {
		name    string
		secs    []Section
		anchors []string
		marks   []string
		counts  FindingCounts
	}{
		{
			name: "severity ends with its heading",
			secs: []Section{
				{Type: SecH2, Text: "🔴 Баги"},
				{Type: SecP, Text: "1. Баг."},
				{Type: SecH2, Text: "Вопросы"},
				{Type: SecP, Text: "2. Не находка под оценкой."},
			},
			anchors: []string{"s-баги", "f-1", "s-вопросы", "f-2"},
			marks:   []string{MarkBug, MarkBug, "", ""},
			counts:  FindingCounts{Bug: 1, Other: 1},
		},
		{
			name: "a marked h3 grades below an unmarked h2",
			secs: []Section{
				{Type: SecH2, Text: "2. Находки"},
				{Type: SecH3, Text: "🟡 Мелкие"},
				{Type: SecP, Text: "2.10. Мелочь."},
			},
			anchors: []string{"s-2-находки", "s-мелкие", "f-2-10"},
			marks:   []string{"", MarkQuality, MarkQuality},
			counts:  FindingCounts{Quality: 1},
		},
		{
			name: "a reference heading under a graded one ungrades",
			secs: []Section{
				{Type: SecH2, Text: "🟠 Риски"},
				{Type: SecH3, Text: "❓ Проверить в базе"},
				{Type: SecP, Text: "1. Что-то."},
			},
			anchors: []string{"s-риски", "s-проверить-в-базе", "f-1"},
			marks:   []string{MarkRisk, MarkCheck, ""},
			counts:  FindingCounts{Other: 1},
		},
		{
			name: "dates, plain text and lists are not findings",
			secs: []Section{
				{Type: SecP, Text: "30.10.2026 у пользователей были проблемы."},
				{Type: SecP, Text: "2.1.без пробела"},
				{Type: SecP, Text: "Пункт 2.1."},
				{Type: SecList, Items: []string{"1. в списке"}},
			},
			anchors: []string{},
			counts:  FindingCounts{},
		},
		{
			name: "repeated numbers and an empty slug",
			secs: []Section{
				{Type: SecP, Text: "1. Первая."},
				{Type: SecP, Text: "1. Повтор."},
				{Type: SecH2, Text: "🔴"},
				{Type: SecH2, Text: "—"},
			},
			anchors: []string{"f-1", "f-1-2", "s-section", "s-section-2"},
			marks:   []string{"", "", MarkBug, ""},
			counts:  FindingCounts{Other: 2},
		},
		{
			name: "a suffix never lands on another anchor",
			secs: []Section{
				{Type: SecH2, Text: "x"},
				{Type: SecH2, Text: "x"},
				{Type: SecH2, Text: "x 2"},
				{Type: SecP, Text: "1. a."},
				{Type: SecP, Text: "1. b."},
				{Type: SecP, Text: "1.2. c."},
			},
			anchors: []string{"s-x", "s-x-2", "s-x-2-2", "f-1", "f-1-2", "f-1-2-2"},
			counts:  FindingCounts{Other: 3},
		},
		{
			name: "typographic symbols are text, emoji are not",
			secs: []Section{
				{Type: SecH2, Text: "№ 5 и ©"},
				{Type: SecH2, Text: "✅ Просмотрено"},
				{Type: SecH2, Text: "❓\uFE0F Проверить"},
				{Type: SecP, Text: "1.2.3.4.5.6. Слишком глубоко."},
			},
			anchors: []string{"s-5-и", "s-просмотрено", "s-проверить"},
			marks:   []string{"", MarkClean, MarkCheck},
			counts:  FindingCounts{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := BuildReviewOutline(tt.secs)
			if len(o.Items) != len(tt.anchors) {
				t.Fatalf("got %+v", o.Items)
			}
			for i, a := range tt.anchors {
				if o.Items[i].Anchor != a {
					t.Errorf("anchor %d = %q, want %q", i, o.Items[i].Anchor, a)
				}
				if tt.marks != nil && o.Items[i].Mark != tt.marks[i] {
					t.Errorf("mark %d = %q, want %q", i, o.Items[i].Mark, tt.marks[i])
				}
			}
			if o.Counts != tt.counts {
				t.Errorf("counts = %+v, want %+v", o.Counts, tt.counts)
			}
		})
	}
}

func TestSplitMarkKeepsTypography(t *testing.T) {
	if mark, text := splitMark("№ 5 и ©"); mark != "" || text != "№ 5 и ©" {
		t.Errorf("splitMark = %q %q", mark, text)
	}
	if mark, text := splitMark("🔴 Баги"); mark != MarkBug || text != "Баги" {
		t.Errorf("splitMark = %q %q", mark, text)
	}
}

func TestReviewOutlineClipsLongFinding(t *testing.T) {
	long := "2.1. " + strings.Repeat("слово ", 60)
	o := BuildReviewOutline([]Section{{Type: SecP, Text: long}})
	got := []rune(o.Items[0].Text)
	if len(got) > maxFindingText+1 || got[len(got)-1] != '…' {
		t.Errorf("clipped = %q", o.Items[0].Text)
	}
}
