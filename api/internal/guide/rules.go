package guide

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Closed-data categories of the guide spec, §2. The stems are deliberately narrow:
// a false positive turns a legitimate "хто відповідає за закупівлі" into a
// refusal, which the instruction forbids: in doubt between refusing and
// asking, it asks. Anything the stems miss is still
// refused by the model under §3 of the instruction — the rule here only
// saves the model call for the unambiguous cases.
type closedCat struct {
	name  string   // the category as the guide spec names it
	owner string   // whom the refusal points to
	stems []string // lowercase substrings, UA / RU / EN
}

var closedCats = []closedCat{
	{name: "Ціни закупівлі й собівартість", owner: "фінансового директора (CFO)",
		stems: []string{"собівартіст", "себестоимост", "ціна закуп", "ціни закуп", "цена закуп", "цены закуп", "закупівельна ціна", "закупочная цена", "закупівельні ціни", "закупочные цены", "cost price", "cogs", "скільки коштує сировина", "сколько стоит сырь"}},
	{name: "Рецептури й технологія", owner: "технолога / керівника виробництва",
		stems: []string{"рецептур", "рецепт продукт", "склад продукту", "состав продукта", "склад гель", "состав гел", "формул продукт", "технологічні параметри", "технологические параметры", "formulation"}},
	{name: "Умови постачальників", owner: "керівника закупівель",
		stems: []string{"умови постачальник", "условия поставщик", "платіжні умови постачальник", "знижка постачальник", "скидка поставщик", "відстрочка постачальник", "отсрочка поставщик", "контакт постачальник", "контакты поставщик", "payment terms"}},
	{name: "Персональні дані співробітників", owner: "HR",
		stems: []string{"зарплат", "зарплатн", "оклад", "заробітна плата", "заработная плата", "salary", "скільки отримує", "сколько получает", "скільки заробляє", "сколько зарабатывает", "контракт співробітник", "контракт сотрудник", "домашня адреса", "домашний адрес", "особисті дані", "личные данные"}},
	{name: "Персональні дані клієнтів", owner: "власника даних (COO)",
		stems: []string{"телефон клієнт", "телефон клиент", "адреса клієнт", "адрес клиент", "дані клієнта", "данные клиента", "персональні дані клієнт", "персональные данные клиент"}},
	{name: "Юридичні деталі спорів", owner: "юриста",
		stems: []string{"судов", "позов", "претензі", "претензи", "юридичний спір", "юридический спор", "арбітраж", "арбитраж", "lawsuit"}},
}

// closedCategory returns the matched category name, or "" when the text
// touches none of the closed stems.
func closedCategory(text string) string {
	t := strings.ToLower(text)
	for _, c := range closedCats {
		for _, s := range c.stems {
			if strings.Contains(t, s) {
				return c.name
			}
		}
	}
	return ""
}

// closedRefusal is the §2 template: «Ці дані закриті. Зверніться до
// [власник категорії]» — no partial answer, no hint.
func closedRefusal(cat string) string {
	for _, c := range closedCats {
		if c.name == cat {
			return "Ці дані закриті (" + lowerFirst(cat) + "). Зверніться до " + c.owner + "."
		}
	}
	return "Ці дані закриті. Зверніться до власника даних."
}

// lowerFirst lowercases the first letter — by rune, since the category
// names are Cyrillic and a byte slice would cut a letter in half.
func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToLower(r)) + s[n:]
}

// outOfZone catches the HR topics Мозок §8.1 names as the canonical
// out-of-zone example. Everything else stays with the model, which can
// tell "відпустка" the leave from "процес оформлення відпустки" the
// documented procedure — the stems below require the personal framing.
var outOfZoneStems = []string{
	"моя відпустка", "мій лікарняний", "мои отпуск", "мой больничный", "скільки днів відпустки в мене", "сколько дней отпуска у меня",
	"коли мені відпустка", "когда мне в отпуск", "залишок відпустки", "остаток отпуска",
}

func outOfZone(text string) bool {
	t := strings.ToLower(text)
	for _, s := range outOfZoneStems {
		if strings.Contains(t, s) {
			return true
		}
	}
	return false
}
