package paymentreq

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// textFields is what the text of a PDF gives without a model. Each field is
// filled only when the text leaves no doubt — one candidate, or one in the
// supplier's block; anything less is left for the model.
type textFields struct {
	Number, Date, Name, Code, IBAN, Amount string
}

// minTextRunes is how much text a PDF must carry to count as having any: a
// scan often has a stray line of OCR or a page number.
const minTextRunes = 80

var (
	// Every space separator: a generator may set the thousands gap in
	// «1 200,00» as a thin, figure or no-break space, and a digit group lost
	// to it reads as 200,00 (T6e22eacf).
	spaceRe = regexp.MustCompile(`[\t\p{Zs}]+`)
	// Zero-width characters some generators put between digits.
	zeroWidthRe = regexp.MustCompile(`[\x{200b}\x{200c}\x{200d}\x{2060}\x{feff}\x{00ad}]`)
	ibanRe      = regexp.MustCompile(`UA(?:[ ]?\d){27}`)
	codeRe      = regexp.MustCompile(`(?i)(?:ЄДРПОУ|ЕДРПОУ|ДРФО|РНОКПП|ИНН|ІНН|код)\D{0,20}?(\d{10}|\d{8})(?:\D|$)`)
	// The supplier's and the buyer's blocks, by the labels invoice forms use.
	supplierRe = regexp.MustCompile(`(?i)(постачальник|отримувач|одержувач|виконавець|продавець|поставщик|получатель|исполнитель)`)
	// sellerRe is the supplier's label that names the seller, receiverRe the
	// one that after it names whom the goods go to.
	sellerRe   = regexp.MustCompile(`(?i)^(постачальник|виконавець|продавець|поставщик|исполнитель)$`)
	receiverRe = regexp.MustCompile(`(?i)(отримувач|одержувач|получатель)`)
	paymentRe  = regexp.MustCompile(`(?i)^\s*(платеж|платіж|коштів|средств)`)
	buyerRe    = regexp.MustCompile(`(?i)(покупець|платник|замовник|покупатель|плательщик|заказчик)`)
	// Totals that include VAT: "до сплати", "з/із ПДВ", and the standard
	// closing line "Всього найменувань N, на суму X грн.". A bare "Всього:"
	// may be before VAT and is not one of them.
	amountRe2 = regexp.MustCompile(`(?i)(?:всього|усього|разом|итого|всего)\s*(?:(?:з|із|зі)\s*пдв|с\s*ндс)?\s*до\s*(?:сплати|оплати|оплаты)|(?:сума|сумма)\s*до\s*(?:сплати|оплати|оплаты)|(?:всього|усього|разом|итого|всего)\s*(?:(?:з|із|зі)\s*пдв|с\s*ндс)|(?:всього|усього|всего)\s+(?:найменувань|наименований)\s+\d+\s*,\s*на\s+сум(?:у|му)`)
	// A sum with its kopecks: thousands grouped by a space, an apostrophe or
	// a dot (1 200,00 · 1'200.00 · 1.200,00), or not grouped at all.
	moneyRe    = regexp.MustCompile(`(\d{1,3}(?:[ '’.]\d{3})+|\d+)[.,](\d{2})(?:\D|$)`)
	numberRe   = regexp.MustCompile(`(?i)(?:рахун(?:ок|ку)|сч[её]т|інвойс|invoice)[^\n№]{0,40}№\s*([^\s,;]{1,30})\s*(?:від|от|from|dated)\s*`)
	dateNumRe  = regexp.MustCompile(`^(\d{1,2})[./-](\d{1,2})[./-](\d{4}|\d{2})`)
	dateWordRe = regexp.MustCompile(`(?i)^[«"]?(\d{1,2})[»"]?\s+([а-яіїєґ]+)\s+(\d{4})`)
	dateEnRe   = regexp.MustCompile(`(?i)^(?:([a-z]{3,9})\.?\s+(\d{1,2})(?:st|nd|rd|th)?|(\d{1,2})(?:st|nd|rd|th)?\s+([a-z]{3,9})\.?),?\s+(\d{4})`)
	nameRe     = regexp.MustCompile(`^(?:ТОВ|ТзОВ|ПП|ПрАТ|ПАТ|АТ|ФОП|ФО-П|ФО-підприємець|Фізична особа|Товариство|Приватне|Державне|Комунальне|КП|ДП|ООО|ЧП)(?:\s|"|«|$)`)
)

var monthsUA = map[string]int{
	"січня": 1, "лютого": 2, "березня": 3, "квітня": 4, "травня": 5, "червня": 6,
	"липня": 7, "серпня": 8, "вересня": 9, "жовтня": 10, "листопада": 11, "грудня": 12,
	"января": 1, "февраля": 2, "марта": 3, "апреля": 4, "мая": 5, "июня": 6,
	"июля": 7, "августа": 8, "сентября": 9, "октября": 10, "ноября": 11, "декабря": 12,
}

// monthsEN are keyed by their first three letters: «Dec», «December».
var monthsEN = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

// hasText reports whether a PDF carries its own text layer.
func hasText(t string) bool {
	return len([]rune(strings.Join(strings.Fields(t), ""))) >= minTextRunes
}

// fieldsFromText reads an invoice's text.
func fieldsFromText(raw string) textFields {
	t := spaceRe.ReplaceAllString(zeroWidthRe.ReplaceAllString(raw, ""), " ")
	sup := supplierBlock(t)
	var f textFields

	// With the blocks labelled, only the supplier's counts: a lone IBAN
	// outside it is the buyer's.
	if sup != "" {
		// The seller's own part first; it is widened again when it holds
		// none, since a payee's details may follow a label read as the buyer's.
		seller := sellerBlock(t, sup)
		if f.IBAN = unique(validIBANs(seller)); f.IBAN == "" {
			f.IBAN = unique(validIBANs(sup))
		}
		if f.Code = unique(validCodes(seller)); f.Code == "" {
			f.Code = unique(validCodes(sup))
		}
	} else {
		f.IBAN = unique(validIBANs(t))
		f.Code = unique(validCodes(t))
	}

	var amounts []string
	for _, loc := range amountRe2.FindAllStringIndex(t, -1) {
		tail := t[loc[1]:min(len(t), loc[1]+60)]
		tail = strings.TrimLeft(tail, " :.\n")
		if m := moneyRe.FindStringSubmatchIndex(tail); m != nil && m[0] < 25 {
			amounts = append(amounts, onlyDigits(tail[m[2]:m[3]])+"."+tail[m[4]:m[5]])
		}
	}
	f.Amount = unique(amounts)

	if m := numberRe.FindStringSubmatchIndex(t); m != nil {
		if d := parseDocDate(t[m[1]:min(len(t), m[1]+40)]); d != "" {
			f.Number = strings.TrimRight(t[m[2]:m[3]], ".")
			f.Date = d
		}
	}

	if loc := supplierRe.FindStringIndex(t); loc != nil {
		// The name follows the label, or — after a brand («Постачальник:
		// 4Candles») — opens the next line.
		rest := strings.TrimLeft(t[loc[1]:], " :\n")
		lines := strings.SplitN(rest, "\n", 3)
		for _, line := range lines[:min(2, len(lines))] {
			if i := strings.Index(line, ", "); i > 0 {
				line = line[:i]
			}
			line = strings.TrimSpace(line)
			if nameRe.MatchString(line) && len([]rune(line)) <= 160 {
				f.Name = line
				break
			}
		}
	}
	return f
}

// supplierBlock is the text from the supplier's label to the buyer's, or to
// the end when the buyer comes first or not at all.
func supplierBlock(t string) string {
	loc := supplierRe.FindStringIndex(t)
	if loc == nil {
		return ""
	}
	rest := t[loc[1]:]
	if b := buyerRe.FindStringIndex(rest); b != nil {
		return rest[:b[0]]
	}
	return rest
}

// sellerBlock narrows the supplier's block when it opens with the seller's
// label: «Отримувач» after «Постачальник» is the one the goods go to — the
// buyer — unless it is the payment's (отримувач платежу / коштів).
func sellerBlock(t, sup string) string {
	loc := supplierRe.FindStringSubmatchIndex(t)
	if loc == nil || !sellerRe.MatchString(t[loc[2]:loc[3]]) {
		return sup
	}
	for _, m := range receiverRe.FindAllStringIndex(sup, -1) {
		if !paymentRe.MatchString(sup[m[1]:min(len(sup), m[1]+20)]) {
			return sup[:m[0]]
		}
	}
	return sup
}

func validIBANs(t string) []string {
	var out []string
	for _, m := range ibanRe.FindAllString(t, -1) {
		if s := normalIBAN(m); CheckIBAN(s) == CheckPassed {
			out = append(out, s)
		}
	}
	return out
}

func validCodes(t string) []string {
	var out []string
	for _, m := range codeRe.FindAllStringSubmatch(t, -1) {
		if CheckTaxCode(m[1]) == CheckPassed {
			out = append(out, m[1])
		}
	}
	return out
}

// unique is the one distinct value, or "" when there are none or several.
func unique(vals []string) string {
	out := ""
	for _, v := range vals {
		if out != "" && v != out {
			return ""
		}
		out = v
	}
	return out
}

// parseDocDate reads a date at the start of s: 05.11.2026, 5/11/26,
// "5 листопада 2026", "Nov 5, 2026" or "5 November 2026". The answer is YYYY-MM-DD, or "" when it is no date.
func parseDocDate(s string) string {
	s = strings.TrimSpace(s)
	var d, m, y int
	if g := dateNumRe.FindStringSubmatch(s); g != nil {
		d, _ = strconv.Atoi(g[1])
		m, _ = strconv.Atoi(g[2])
		y, _ = strconv.Atoi(g[3])
		if len(g[3]) == 2 {
			y += 2000
		}
	} else if g := dateWordRe.FindStringSubmatch(s); g != nil {
		d, _ = strconv.Atoi(g[1])
		m = monthsUA[strings.ToLower(g[2])]
		y, _ = strconv.Atoi(g[3])
	} else if g := dateEnRe.FindStringSubmatch(s); g != nil {
		d, _ = strconv.Atoi(g[2] + g[3])
		m = monthsEN[strings.ToLower((g[1] + g[4])[:3])]
		y, _ = strconv.Atoi(g[5])
	}
	return validDate(y, m, d)
}

func validDate(y, m, d int) string {
	if y < 2000 || y > 2100 || m < 1 || m > 12 || d < 1 {
		return ""
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Day() != d {
		return ""
	}
	return t.Format(time.DateOnly)
}

// normalAmount writes a sum as the form keeps it: digits, a dot, no spaces
// or group marks. With both a dot and a comma in it the later one is the
// decimal mark (1,200.00 · 1.200,00); a lone comma is one too.
func normalAmount(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '\'' || r == '’' || zeroWidthRe.MatchString(string(r)) {
			return -1
		}
		return r
	}, s)
	dot, comma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case dot >= 0 && comma >= 0 && comma > dot:
		s = strings.ReplaceAll(s[:comma], ".", "") + "." + s[comma+1:]
	case dot >= 0 && comma >= 0:
		s = strings.ReplaceAll(s[:dot], ",", "") + s[dot:]
	default:
		s = strings.ReplaceAll(s, ",", ".")
	}
	return s
}
