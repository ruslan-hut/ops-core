package notices

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// typeLabels name each type in the subject of a stock notice and the heading
// of a grouped one, in Ukrainian. They match `admin.notices.types.*`.
var typeLabels = map[string]string{
	TypeStockBackInStock:   "Знову в наявності",
	TypeStockLow:           "На мінімальних залишках",
	TypeWorkstationCleanup: "Очищення робочих ПК",
}

// maxGroupExcerpt bounds the inbox text of a grouped notice, in characters.
// Lines past it are cut whole and counted in the last line; Telegram gets
// every line.
const maxGroupExcerpt = 4000

// message is what one delivery says: the inbox row's title / excerpt /
// object key / link, and the Telegram message built from the same.
type message struct {
	subject, text, objectKey, link string
}

// compose turns the fresh events of one type from one batch into the inbox
// message and the Telegram message. One event says what Normalize wrote for
// it; several are one heading (the type, the warehouse when it is the same
// for all, and how many) and a line per event, the key and link kept only
// when every event has the same.
func compose(typ string, evs []Event) (inbox, telegram message) {
	if len(evs) == 1 {
		e := evs[0]
		m := message{e.Subject, e.Text, e.ObjectKey, e.URL}
		return m, m
	}
	label := typeLabels[typ]
	if label == "" {
		label = typ
	}
	head := message{subject: fmt.Sprintf("%s: %d", label, len(evs)),
		objectKey: evs[0].ObjectKey, link: evs[0].URL}
	warehouse := sharedWarehouse(evs)
	if warehouse != "" {
		head.subject = fmt.Sprintf("%s — %s: %d", label, warehouse, len(evs))
	}
	lines := make([]string, len(evs))
	for i, e := range evs {
		if e.Stock != nil {
			lines[i] = stockLine(*e.Stock, warehouse == "")
		} else {
			lines[i] = groupLine(e)
		}
		if e.ObjectKey != head.objectKey {
			head.objectKey = ""
		}
		if e.URL != head.link {
			head.link = ""
		}
	}
	inbox, telegram = head, head
	inbox.text = capLines(lines, maxGroupExcerpt)
	telegram.text = strings.Join(lines, "\n")
	return inbox, telegram
}

// stockSubject is a stock event's title: the type, then the product.
func stockSubject(typ string, s Stock) string {
	return typeLabels[typ] + ": " + product(s)
}

// stockText is a stock event's details: where, how many, against what.
func stockText(s Stock) string {
	return s.Warehouse + ": " + quantity(s)
}

// stockLine is a stock event as a line of a grouped notice; the warehouse
// is named only when the heading doesn't name one for all.
func stockLine(s Stock, withWarehouse bool) string {
	if withWarehouse {
		return product(s) + " — " + stockText(s)
	}
	return product(s) + " — " + quantity(s)
}

// product is the name with the article in brackets, when there is one.
func product(s Stock) string {
	if s.SKU == "" {
		return s.Name
	}
	return s.Name + " (" + s.SKU + ")"
}

// quantity is the stock and the threshold, rounded to whole pieces.
func quantity(s Stock) string {
	return fmt.Sprintf("%s шт. (поріг %s)", whole(*s.Available), whole(*s.Threshold))
}

func whole(v float64) string {
	return fmt.Sprintf("%d", int64(math.Round(v)))
}

// sharedWarehouse is the warehouse every event of the group is about, or ""
// when they differ or one isn't a stock event.
func sharedWarehouse(evs []Event) string {
	if evs[0].Stock == nil {
		return ""
	}
	w := evs[0].Stock.Warehouse
	for _, e := range evs[1:] {
		if e.Stock == nil || e.Stock.Warehouse != w {
			return ""
		}
	}
	return w
}

// groupLine is one event without data as a line of a grouped notice: "subject — text",
// the text folded onto that line.
func groupLine(e Event) string {
	text := strings.Join(strings.Fields(e.Text), " ")
	if text == "" {
		return e.Subject
	}
	return e.Subject + " — " + text
}

// capLines joins lines under max characters, cutting whole lines and saying
// how many were left out, so none disappears unannounced. A first line
// longer than max alone is cut inside.
func capLines(lines []string, max int) string {
	if all := strings.Join(lines, "\n"); utf8.RuneCountInString(all) <= max {
		return all
	}
	var b strings.Builder
	n := 0
	for i, l := range lines {
		rest := len(lines) - i
		tail := ""
		if rest > 1 {
			tail = fmt.Sprintf("\n… і ще %d", rest-1)
		}
		size := utf8.RuneCountInString(l)
		if i > 0 {
			size++
		}
		// Room must stay for the "and N more" line should the next not fit.
		if n+size+utf8.RuneCountInString(tail) > max && i > 0 {
			b.WriteString(fmt.Sprintf("\n… і ще %d", rest))
			return b.String()
		}
		if i == 0 && size+utf8.RuneCountInString(tail) > max {
			b.WriteString(string([]rune(l)[:max-utf8.RuneCountInString(tail)-1]) + "…" + tail)
			return b.String()
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l)
		n += size
	}
	return b.String()
}
