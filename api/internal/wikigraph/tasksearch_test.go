package wikigraph

import (
	"context"
	"reflect"
	"testing"
)

// taskIndex is a search index over invented task names, keyed T1, T2, …
func taskIndex(names ...string) *SearchIndex {
	x := &Index{Tasks: map[string]*TaskAgg{}}
	for i, n := range names {
		k := "T" + string(rune('1'+i))
		x.Tasks[k] = &TaskAgg{Key: k, Name: n}
	}
	return buildSearch(x)
}

func TestFindTasks(t *testing.T) {
	s := taskIndex(
		"Ведение Инстраграм страницы Юг",             // T1: a typo in the source
		"Публикация новостей в Инстраграмм магазина", // T2: two of them
		"Ответы в Инстаграм",                         // T3
		"Сверка заказов с Instagram",                 // T4
		"Аренда стенда на выставка-продажа",          // T5
		"Оформление выставки",                        // T6
		"Заказ шкафов для выставок",                  // T7
		"Определение номенклатуры для склада",        // T8
		"Перенос остатков в 1С",                      // T9
	)
	for _, tc := range []struct {
		name, query string
		want        []TaskHit
	}{
		{"words in any order, with gaps", "страницы Юг ведение", []TaskHit{{Key: "T1", Match: MatchWords}}},
		{"as typed first, then other spellings", "Инстаграм", []TaskHit{
			{Key: "T3", Match: MatchName}, {Key: "T4", Match: MatchSpelling}, {Key: "T1", Match: MatchSpelling}, {Key: "T2", Match: MatchSpelling}}},
		{"Latin finds the same tasks", "Instagram", []TaskHit{
			{Key: "T4", Match: MatchName}, {Key: "T3", Match: MatchSpelling}, {Key: "T1", Match: MatchSpelling}, {Key: "T2", Match: MatchSpelling}}},
		{"so does the Ukrainian spelling", "Інстаграм", []TaskHit{
			{Key: "T3", Match: MatchSpelling}, {Key: "T4", Match: MatchSpelling}, {Key: "T1", Match: MatchSpelling}, {Key: "T2", Match: MatchSpelling}}},
		{"a phrase in a name keeps other endings out", "выставка", []TaskHit{{Key: "T5", Match: MatchName}}},
		{"in either alphabet", "виставка", []TaskHit{{Key: "T5", Match: MatchSpelling}}},
		{"without the phrase other endings count", "выставка оформление", []TaskHit{{Key: "T6", Match: MatchWords}}},
		{"a typo and an ending", "склад номинклатура", []TaskHit{{Key: "T8", Match: MatchWords}}},
		{"one of three words missing", "ведение страницы Инстаграм Север", []TaskHit{{Key: "T1", Match: MatchPartial, Missing: "север"}}},
		{"small words do not count towards the three", "ведение на север", nil},
		{"two missing are too many", "ведение страницы Север Запад", nil},
		{"a whole name finds itself alone", "Ответы в Инстаграм", []TaskHit{{Key: "T3", Match: MatchName}}},
		{"look-alike letters", "остатков в 1C", []TaskHit{{Key: "T9", Match: MatchSpelling}}},
		{"nothing", "космический туризм", nil},
		{"only small words", "и для", nil},
		{"empty", "  ", nil},
	} {
		if got := s.FindTasks(tc.query); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q\n got %+v\nwant %+v", tc.name, tc.query, got, tc.want)
		}
	}
}

func TestSameSpelling(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"программа", "програма", true},
		{"коммуникация", "комуникация", true},
		{"инстаграм", "инстаргам", true}, // neighbours swapped
		{"выставка", "виставка", true},
		{"b2b", "в2в", true},        // look-alike letters
		{"аренда", "бренда", false}, // another first letter
		{"продукты", "продукции", false},
		{"создании", "создание", false},
		{"контроль", "контроля", false},
		{"цена", "сцена", false}, // too short for a typo
	} {
		if got := sameSpelling(foldWord(tc.a), foldWord(tc.b)); got != tc.want {
			t.Errorf("%s / %s: %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSearchTasksSaysHowItMatched(t *testing.T) {
	m, _ := miniMethods(t)
	ctx := context.Background()
	if e := m.SearchTasks(ctx, "Задача три", 0); e.List[0]["matchedBy"] != MatchName || e.Meta["match"] != "" {
		t.Errorf("by name: %v %v", e.List[0]["matchedBy"], e.Meta)
	}
	if e := m.SearchTasks(ctx, "три задача", 0); len(e.List) != 1 || e.List[0]["matchedBy"] != MatchWords {
		t.Errorf("by words: %+v", e.List)
	}
	if e := m.SearchTasks(ctx, "RL001", 0); e.List[0]["matchedBy"] != nil {
		t.Errorf("a position's tasks are not a text match: %v", e.List[0])
	}
}
