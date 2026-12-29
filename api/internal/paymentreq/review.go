package paymentreq

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode"
)

// The automatic check of a request against its invoice (T22fd2e41, owner's
// decisions 2026-12-06). The document is read by DocParser; what is compared
// here is plain code, never the model. A discrepancy is only a value read off
// the document that differs from the request: a value the document did not
// give, or the request does not carry, is a note in the history and never
// sends the request back.

// Fields the check compares; the codes travel to 1C in the rework payload and
// name the dictionary entries on the web.
const (
	FieldRecipientName = "recipient_name"
	FieldRecipientCode = "recipient_code"
	FieldIBAN          = "iban"
	FieldBank          = "bank"
	FieldAmount        = "amount"
	FieldCurrency      = "currency"
	FieldPurpose       = "purpose"
	FieldInvoiceNumber = "invoice_number"
	FieldInvoiceDate   = "invoice_date"
	// FieldPurposeRef is the invoice's number and date as the purpose names
	// them; FieldPurposeSubject is whether the purpose fits what the invoice
	// is for (T33725aa6). FieldPurpose is no longer checked: old history
	// lines still carry it.
	FieldPurposeRef     = "purpose_reference"
	FieldPurposeSubject = "purpose_subject"
	// FieldDocument is the invoice itself: none attached, or none readable.
	FieldDocument = "document"
)

// Reasons the invoice itself fails, in Discrepancy.Document of FieldDocument.
const (
	DocMissing    = "missing"
	DocUnreadable = "unreadable"
	DocNotInvoice = "not_invoice"
	DocMultiple   = "multiple"
	// DocTooLarge: 1C's answer with the files is past what OpsCore reads.
	DocTooLarge = "too_large"
)

// operationsWithoutInvoice are 1C's kinds of operation (ВидыДвиженияДенег, by
// the name 1C sends) other than settlements with a supplier. A kind that is
// not here, or none, is checked as a supplier's.
var operationsWithoutInvoice = []string{
	"рух між касами", "витрати", "операції з рахунком в банку", "розрахунки з інвестором",
	"розрахунки з покупцем", "розрахунки із робітником", "виторг",
}

// manualDocument is whether a request of this kind of operation whose invoice
// fails for reason is left to finance rather than counted as a discrepancy
// (T0bb8947a): no file at all always, a file that is no readable invoice
// unless the request pays a supplier.
func manualDocument(reason, operation string) bool {
	switch reason {
	case DocMissing:
		return true
	case DocNotInvoice, DocUnreadable:
		return slices.Contains(operationsWithoutInvoice, strings.ToLower(strings.Join(strings.Fields(operation), " ")))
	}
	return false
}

// Discrepancy is one field whose value on the invoice differs from the
// request.
type Discrepancy struct {
	Field    string `bson:"field"    json:"field"`
	Request  string `bson:"request"  json:"request"`
	Document string `bson:"document" json:"document"`
}

// Note kinds: a field the document did not give, or one the request lacks.
const (
	NoteNotRead      = "not_read"
	NoteNotInRequest = "not_in_request"
	NoteBankByIBAN   = "bank_by_iban"
	// NoteNoReference: the purpose names no invoice number or date.
	NoteNoReference = "no_reference"
)

// Note is a remark of the check that is not a discrepancy.
type Note struct {
	Kind  string `bson:"kind"  json:"kind"`
	Field string `bson:"field" json:"field"`
}

// States of a checked field: red on the page is anything but ItemOK and
// ItemManual.
const (
	ItemOK         = "ok"
	ItemDiffer     = "differ"
	ItemNotChecked = "not_checked"
	// ItemManual: no invoice to compare, and none demanded; finance looks.
	ItemManual = "manual"
)

// CheckItem is one field of the check as the request's page lists it: both
// values, and whether they agree. A field left unchecked says why in Note.
type CheckItem struct {
	Field    string `bson:"field"              json:"field"`
	State    string `bson:"state"              json:"state"`
	Request  string `bson:"request,omitempty"  json:"request,omitempty"`
	Document string `bson:"document,omitempty" json:"document,omitempty"`
	// Note is a note kind: why it was not checked, or how it was.
	Note string `bson:"note,omitempty" json:"note,omitempty"`
	// Code is why the invoice or the cash desk does not do (FieldDocument,
	// FieldSender).
	Code string `bson:"code,omitempty" json:"code,omitempty"`
	// Comment is the model's word on the purpose's subject.
	Comment string `bson:"comment,omitempty" json:"comment,omitempty"`
	// Basis is the kind of the document the request stands on (Basis.Kind)
	// on the FieldInvoiceNumber and FieldInvoiceDate items.
	Basis string `bson:"basis,omitempty" json:"basis,omitempty"`
}

// Verdict is what the check concluded. Items lists every field checked, in
// the order the page shows them; Discrepancies and Notes are what of it goes
// to 1C and the history.
type Verdict struct {
	Discrepancies []Discrepancy `bson:"discrepancies,omitempty" json:"discrepancies,omitempty"`
	Notes         []Note        `bson:"notes,omitempty"         json:"notes,omitempty"`
	Items         []CheckItem   `bson:"items,omitempty"         json:"items,omitempty"`
	// Manual is why there was no invoice to compare when that is no
	// discrepancy: the request is left to finance.
	Manual string `bson:"manual,omitempty" json:"manual,omitempty"`
}

// Passed is whether the request may go to the bank by itself.
func (v Verdict) Passed() bool { return len(v.Discrepancies) == 0 && v.Manual == "" }

// NoInvoice is the verdict for a request with no invoice to compare against;
// operation is 1C's kind of operation, which decides whether that is a
// discrepancy or manual control.
func NoInvoice(reason, operation string) Verdict {
	if manualDocument(reason, operation) {
		return Verdict{
			Manual: reason,
			Items:  []CheckItem{{Field: FieldDocument, State: ItemManual, Code: reason}},
		}
	}
	return Verdict{
		Discrepancies: []Discrepancy{{Field: FieldDocument, Document: reason}},
		Items:         []CheckItem{{Field: FieldDocument, State: ItemDiffer, Code: reason}},
	}
}

// Compare checks the request against what was read off its invoice; sense is
// the model's word on the purpose's subject, zero when it was not asked.
func Compare(q Request, doc ParseResult, sense PurposeSense) Verdict {
	switch {
	case doc.NotInvoice:
		return NoInvoice(DocNotInvoice, q.OperationKind)
	case doc.MultipleInvoices:
		return NoInvoice(DocMultiple, q.OperationKind)
	case doc.Amount == nil && doc.IBAN == nil && doc.RecipientCode == nil:
		// None of what identifies a payment was read: the invoice counts as
		// not parsed, whatever else came off it.
		return NoInvoice(DocUnreadable, q.OperationKind)
	}
	var v Verdict
	pair := func(field, req string, read *ParsedField, same func(a, b string) bool) (string, bool) {
		req = strings.TrimSpace(req)
		switch {
		case read == nil || strings.TrimSpace(read.Value) == "":
			v.unchecked(field, NoteNotRead, req, "")
			return "", false
		case req == "":
			v.unchecked(field, NoteNotInRequest, "", read.Value)
			return "", false
		case !same(req, read.Value):
			v.differ(field, req, read.Value)
		default:
			v.ok(field, req, read.Value)
		}
		return read.Value, true
	}

	// An expense names a cost article where a payee would be: there is no
	// payee in the request to compare, nor its code.
	expense := q.RecipientKind == recipientKindCostArticle
	switch {
	case expense:
	case q.Recipient == "" && q.RecipientKind == "":
		v.unchecked(FieldRecipientName, NoteNotInRequest, "", valueOf(doc.RecipientName))
	case q.RecipientKind == recipientKindAccount:
		// The request names an account, not a payee: nothing to compare,
		// and nothing missing either.
	default:
		pair(FieldRecipientName, q.Recipient, doc.RecipientName, sameName)
	}
	if !expense {
		pair(FieldRecipientCode, q.RecipientCode, doc.RecipientCode, sameDigits)
	}
	if q.cashOnly() {
		// Paid in cash: the request carries no bank details to check.
	} else if docIBAN, ok := pair(FieldIBAN, q.Account, doc.IBAN, sameIBAN); ok {
		// The bank is the one the IBAN names: its МФО, digits 5..10. The
		// document's bank name is not read, so a bank name is not compared.
		v.note(NoteBankByIBAN, FieldBank)
		switch a, b := ibanMFO(q.Account), ibanMFO(docIBAN); {
		case a == "" || b == "":
			v.item(CheckItem{Field: FieldBank, State: ItemNotChecked, Request: a, Document: b, Note: NoteNotChecked})
		case a != b:
			v.differ(FieldBank, a, b)
		default:
			v.item(CheckItem{Field: FieldBank, State: ItemOK, Request: a, Document: b, Note: NoteBankByIBAN})
		}
	} else {
		v.item(CheckItem{Field: FieldBank, State: ItemNotChecked, Note: NoteNotChecked})
	}
	pair(FieldAmount, q.Amount, doc.Amount, sameAmount)
	pair(FieldCurrency, currencyOrBase(q.Currency), doc.Currency, sameCurrency)

	// The purpose is checked by what it says, not by its words matching
	// the invoice's: the invoice it names, and what it pays for.
	v.purposeRef(q.Purpose, doc)
	v.purposeSubject(q.Purpose, doc, sense)

	// The document the request stands on, when 1C named one: an empty
	// ДокументОснование is the norm outside marketing, so there is nothing
	// to compare and nothing missing either.
	if b := q.Basis; b != nil && (strings.TrimSpace(b.Number) != "" || b.Date != nil) {
		date := ""
		if b.Date != nil {
			date = b.Date.Format(time.DateOnly)
		}
		basisPair := func(field, req string, read *ParsedField, same func(a, c string) bool) {
			pair(field, req, read, same)
			v.Items[len(v.Items)-1].Basis = b.Kind
		}
		basisPair(FieldInvoiceNumber, b.Number, doc.DocumentNumber, func(a, c string) bool { return docNumberKey(a) == docNumberKey(c) })
		basisPair(FieldInvoiceDate, date, doc.DocumentDate, func(a, c string) bool { return a == c })
	}
	return v
}

func (v *Verdict) note(kind, field string) {
	v.Notes = append(v.Notes, Note{Kind: kind, Field: field})
}

func (v *Verdict) item(it CheckItem) { v.Items = append(v.Items, it) }

func (v *Verdict) ok(field, req, doc string) {
	v.item(CheckItem{Field: field, State: ItemOK, Request: req, Document: doc})
}

// unchecked is a field left unchecked: a note, and a red item on the page.
func (v *Verdict) unchecked(field, kind, req, doc string) {
	v.note(kind, field)
	v.item(CheckItem{Field: field, State: ItemNotChecked, Request: req, Document: doc, Note: kind})
}

func (v *Verdict) differ(field, req, doc string) {
	v.Discrepancies = append(v.Discrepancies, Discrepancy{Field: field, Request: req, Document: doc})
	v.item(CheckItem{Field: field, State: ItemDiffer, Request: req, Document: doc})
}

func valueOf(f *ParsedField) string {
	if f == nil {
		return ""
	}
	return strings.TrimSpace(f.Value)
}

func sameDigits(a, b string) bool {
	return onlyDigits(a) != "" && onlyDigits(a) == onlyDigits(b)
}

func sameIBAN(a, b string) bool { return normalIBAN(a) == normalIBAN(b) }

// ibanMFO is the bank code inside a Ukrainian IBAN, "" for any other.
func ibanMFO(s string) string {
	s = normalIBAN(s)
	if len(s) != ibanLenUA || !strings.HasPrefix(s, "UA") {
		return ""
	}
	return s[4:10]
}

// sameAmount compares two decimal sums exactly; money never passes a float.
func sameAmount(a, b string) bool {
	x, ok1 := new(big.Rat).SetString(normalAmount(a))
	y, ok2 := new(big.Rat).SetString(normalAmount(b))
	return ok1 && ok2 && x.Cmp(y) == 0
}

// currencyCodes reads the ways 1C and documents name a currency.
var currencyCodes = map[string]string{
	"UAH": "UAH", "980": "UAH", "ГРН": "UAH", "ГРН.": "UAH", "ГРИВНЯ": "UAH", "ГРИВНА": "UAH", "₴": "UAH",
	"USD": "USD", "840": "USD", "ДОЛ": "USD", "ДОЛ.": "USD", "ДОЛАР США": "USD", "ДОЛЛАР США": "USD", "$": "USD",
	"EUR": "EUR", "978": "EUR", "ЄВРО": "EUR", "ЕВРО": "EUR", "€": "EUR",
	"PLN": "PLN", "985": "PLN", "ЗЛОТИЙ": "PLN", "ЗЛОТЫЙ": "PLN",
}

// CurrencyCode is a currency's ISO code, or its text upper-cased when unknown.
func CurrencyCode(s string) string {
	s = strings.ToUpper(strings.Join(strings.Fields(s), " "))
	if c, ok := currencyCodes[s]; ok {
		return c
	}
	return s
}

// currencyOrBase reads an empty currency as 1C's base one, the hryvnia: 1C
// leaves it empty only on requests in it.
func currencyOrBase(s string) string {
	if strings.TrimSpace(s) == "" {
		return "UAH"
	}
	return s
}

func sameCurrency(a, b string) bool { return CurrencyCode(a) == CurrencyCode(b) }

// longLegalForms name a company's legal form in full, the way documents
// print it, as single-spaced words without punctuation; shortLegalForms are
// the abbreviations 1C's names mostly carry.
var longLegalForms = []string{
	"товариство з обмеженою відповідальністю", "товариство з додатковою відповідальністю",
	"приватне акціонерне товариство", "публічне акціонерне товариство", "акціонерне товариство",
	"приватне підприємство", "державне підприємство", "комунальне підприємство",
	"фізична особа підприємець",
	"общество с ограниченной ответственностью", "частное предприятие", "физическое лицо предприниматель",
}

var shortLegalForms = []string{
	"тов", "тдв", "прат", "пат", "ат", "пп", "дп", "кп", "фоп", "ооо", "чп", "флп", "спд", "фл-п",
}

// nameKey is a payee's name as compared: lower case, letters and digits only,
// the legal form dropped.
func nameKey(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("’", "'", "ʼ", "'", "`", "'").Replace(s)
	split := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' }
	// Words first: a form's hyphen comes spaced, as a dash or not at all.
	s = " " + strings.Join(strings.FieldsFunc(s, split), " ") + " "
	for _, f := range longLegalForms {
		s = strings.ReplaceAll(s, " "+f+" ", " ")
	}
	words := strings.Fields(s)
	out := words[:0]
	for _, w := range words {
		if !isShortForm(w) {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

func isShortForm(w string) bool { return slices.Contains(shortLegalForms, w) }

// sameName holds when one name, without its legal form, contains the other:
// 1C keeps a short name, the invoice prints the full one.
func sameName(a, b string) bool {
	x, y := nameKey(a), nameKey(b)
	if x == "" || y == "" {
		return false
	}
	if x == y {
		return true
	}
	// Containment only for a name long enough to mean something: «ТОВ А»
	// is "а" once its form is dropped, which is inside almost any name.
	if len([]rune(x)) < minNameKey || len([]rune(y)) < minNameKey {
		return false
	}
	return strings.Contains(x, y) || strings.Contains(y, x)
}

const minNameKey = 4

// fieldLabels name the fields in the comment that goes to 1C and to the
// author: the people reading it work in Ukrainian.
var fieldLabels = map[string]string{
	FieldRecipientName:  "Отримувач",
	FieldRecipientCode:  "ЄДРПОУ/РНОКПП",
	FieldIBAN:           "IBAN",
	FieldBank:           "Банк (МФО)",
	FieldAmount:         "Сума",
	FieldCurrency:       "Валюта",
	FieldPurpose:        "Призначення платежу",
	FieldPurposeRef:     "Призначення: номер і дата рахунку",
	FieldPurposeSubject: "Призначення: суть платежу",
	FieldInvoiceNumber:  "На підставі: номер",
	FieldInvoiceDate:    "На підставі: дата",
}

var docReasons = map[string]string{
	DocMissing:    "До заявки не додано рахунок: додайте файл рахунку і подайте заявку знову.",
	DocUnreadable: "Рахунок не вдалося прочитати: додайте читабельний файл рахунку (PDF або фото) і подайте заявку знову.",
	DocNotInvoice: "Доданий файл не є рахунком на оплату: додайте рахунок і подайте заявку знову.",
	DocMultiple:   "У файлах кілька рахунків, а одна заявка оплачує один рахунок: розділіть заявку.",
	DocTooLarge:   "Не вдалося отримати файли: відповідь 1С більша за ліміт. Файли заявки разом мають бути не більші за 25 МБ: зменште їх і подайте заявку знову.",
}

// maxReworkComment keeps the comment within what a 1C status comment holds.
const maxReworkComment = 1000

// ReworkComment is the text the author reads in 1C and in the notice.
func ReworkComment(v Verdict) string {
	var b strings.Builder
	b.WriteString("Автоматична перевірка OpsCore: ")
	if len(v.Discrepancies) == 1 && v.Discrepancies[0].Field == FieldDocument {
		b.WriteString("немає рахунку. ")
		b.WriteString(docReasons[v.Discrepancies[0].Document])
		return b.String()
	}
	b.WriteString("реквізити заявки не збігаються з рахунком.")
	for _, d := range v.Discrepancies {
		line := fmt.Sprintf("\n- %s: у заявці «%s», у рахунку «%s»", fieldLabels[d.Field], d.Request, d.Document)
		if b.Len()+len(line) > maxReworkComment {
			b.WriteString("\n- …")
			break
		}
		b.WriteString(line)
	}
	return b.String()
}
