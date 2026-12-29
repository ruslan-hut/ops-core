package paymentreq

import (
	"strings"
	"testing"
	"time"
)

const (
	reviewIBAN      = "UA213223130000026007233566001"
	reviewIBANOther = "UA903052992990004149123456789"
	reviewCode      = "31316718"
)

func field(v string) *ParsedField { return &ParsedField{Value: v, Source: ParseQR} }

func matchingRequest() Request {
	d := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return Request{
		Ref: "r1", Number: "R-1", Status: StatusAccepted, Active: true,
		Recipient: "Ромашка", RecipientCode: reviewCode, Account: reviewIBAN,
		Amount: "1234.50", Currency: "грн", Purpose: "Оплата за рахунком № 17 від 01.12.2026",
		Basis:   &Basis{Kind: "СчетНаОплату", Number: "17", Date: &d},
		CashRef: "c1", Cash: "МОНОБАНК UAH", CashIBAN: senderIBAN,
	}
}

// senderIBAN is the cash desk's account, one the bank gateway may pay from.
const senderIBAN = "UA053220010000026001700000177"

func matchingDoc() ParseResult {
	return ParseResult{
		Methods:        []string{ParseQR},
		RecipientName:  field("ТОВАРИСТВО З ОБМЕЖЕНОЮ ВІДПОВІДАЛЬНІСТЮ «РОМАШКА»"),
		RecipientCode:  field(reviewCode),
		IBAN:           field(reviewIBAN),
		Amount:         field("1234.5"),
		Currency:       field("UAH"),
		Purpose:        field("Оплата за товар згідно рах. 17"),
		DocumentNumber: field("№17"),
		DocumentDate:   field("2026-12-01"),
		Subject:        field("Папір офісний А4 — 10 пач"),
	}
}

// agreed is the model's word that the purpose fits the invoice.
var agreed = PurposeSense{Verdict: SenseMatch, Reason: "Товар за рахунком"}

func fields(ds []Discrepancy) string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Field)
	}
	return strings.Join(out, ",")
}

func TestCompare(t *testing.T) {
	cases := []struct {
		name   string
		req    func(*Request)
		doc    func(*ParseResult)
		sense  *PurposeSense
		differ string
		note   string
	}{
		{name: "everything matches"},
		{name: "amount differs", doc: func(d *ParseResult) { d.Amount = field("1243.50") }, differ: FieldAmount},
		{name: "iban of another bank", doc: func(d *ParseResult) { d.IBAN = field(reviewIBANOther) }, differ: FieldIBAN + "," + FieldBank},
		{name: "code differs", doc: func(d *ParseResult) { d.RecipientCode = field("00032129") }, differ: FieldRecipientCode},
		{name: "other payee", doc: func(d *ParseResult) { d.RecipientName = field("ФОП Іваненко Петро") }, differ: FieldRecipientName},
		{name: "currency differs", doc: func(d *ParseResult) { d.Currency = field("USD") }, differ: FieldCurrency},
		{name: "invoice number differs", doc: func(d *ParseResult) { d.DocumentNumber = field("18") }, differ: FieldPurposeRef + "," + FieldInvoiceNumber},
		{name: "invoice date differs", doc: func(d *ParseResult) { d.DocumentDate = field("2026-12-02") }, differ: FieldPurposeRef + "," + FieldInvoiceDate},
		{name: "purpose names another invoice", req: func(q *Request) { q.Purpose = "Оплата за рахунком № 71 від 01.12.2026" }, differ: FieldPurposeRef},
		{name: "purpose names another date", req: func(q *Request) { q.Purpose = "Оплата за рахунком № 17 від 11.12.2026" }, differ: FieldPurposeRef},
		{name: "purpose not for the subject", sense: &PurposeSense{Verdict: SenseMismatch, Reason: "канцтовари проти доставки"}, differ: FieldPurposeSubject},
		{name: "purpose without a reference", req: func(q *Request) { q.Purpose = "Оплата за папір" }, note: NoteNoReference},
		{name: "subject not read", doc: func(d *ParseResult) { d.Subject = nil }, note: NoteNotRead},
		{name: "model unavailable", sense: &PurposeSense{Skipped: "ai_disabled"}, note: NoteNotChecked},
		{name: "amount not read is a note", doc: func(d *ParseResult) { d.Amount = nil }, note: NoteNotRead},
		{name: "empty currency is the hryvnia", req: func(q *Request) { q.Currency = "" }},
		{name: "account recipient: name not compared", req: func(q *Request) { q.Recipient, q.RecipientKind = "", recipientKindAccount }},
		{name: "expense: payee and code not compared", req: func(q *Request) {
			q.Recipient, q.RecipientKind, q.RecipientCode = "ВИТРАТИ НА ДІЯЛЬНІСТЬ ОФІСУ", recipientKindCostArticle, ""
		}},
		{name: "cash in hand: bank details not compared", req: func(q *Request) { q.CashIBAN, q.Account = "", "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, doc, sense := matchingRequest(), matchingDoc(), agreed
			if tc.req != nil {
				tc.req(&q)
			}
			if tc.doc != nil {
				tc.doc(&doc)
			}
			if tc.sense != nil {
				sense = *tc.sense
			}
			v := Compare(q, doc, sense)
			if got := fields(v.Discrepancies); got != tc.differ {
				t.Fatalf("discrepancies %q, want %q (%+v)", got, tc.differ, v.Discrepancies)
			}
			if tc.note != "" {
				found := false
				for _, n := range v.Notes {
					found = found || n.Kind == tc.note
				}
				if !found {
					t.Fatalf("no note %s in %+v", tc.note, v.Notes)
				}
			}
			// Every discrepancy is a red item, and an item is green only
			// when it matched.
			differ, unchecked := 0, 0
			for _, it := range v.Items {
				switch it.State {
				case ItemDiffer:
					differ++
				case ItemNotChecked:
					unchecked++
				}
			}
			if differ != len(v.Discrepancies) {
				t.Fatalf("%d red items for %d discrepancies: %+v", differ, len(v.Discrepancies), v.Items)
			}
			if tc.differ == "" && tc.note == "" && unchecked != 0 {
				t.Fatalf("unchecked items on a full match: %+v", v.Items)
			}
		})
	}
}

// TestCompareItems is the check as the page lists it: one item per field, in
// order, each with both values.
func TestCompareItems(t *testing.T) {
	v := Compare(matchingRequest(), matchingDoc(), agreed)
	var got []string
	for _, it := range v.Items {
		got = append(got, it.Field+":"+it.State)
	}
	want := []string{
		"recipient_name:ok", "recipient_code:ok", "iban:ok", "bank:ok", "amount:ok", "currency:ok",
		"purpose_reference:ok", "purpose_subject:ok", "invoice_number:ok", "invoice_date:ok",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("items\n got %v\nwant %v", got, want)
	}
	ref := v.Items[6]
	if ref.Request != "№ 17 від 01.12.2026" || ref.Document != "№ 17 від 01.12.2026" {
		t.Fatalf("reference item %+v", ref)
	}
	if sub := v.Items[7]; sub.Document != "Папір офісний А4 — 10 пач" || sub.Comment == "" {
		t.Fatalf("subject item %+v", sub)
	}
	if bank := v.Items[3]; bank.Request != "322313" || bank.Document != "322313" {
		t.Fatalf("bank item %+v", bank)
	}
}

func TestPurposeReference(t *testing.T) {
	cases := []struct {
		purpose string
		docN    string
		want    string
		note    string
	}{
		{purpose: "Оплата за рахунком № 17 від 01.12.2026", want: ItemOK},
		{purpose: "Оплата згідно рах. №СФ-0017 від 01.12.26, у т.ч. ПДВ 20%", want: ItemOK},
		{purpose: "Оплата за рахунком №17 від «1» грудня 2026 р.", want: ItemOK},
		{purpose: "Оплата за рах. 17, без ПДВ", want: ItemOK},
		{purpose: "Оплата за рахунком № 0017", want: ItemOK},
		{purpose: "Invoice No. 17 dated 01.12.2026", want: ItemOK},
		{purpose: "Оплата за рахунком від 01.12.2026", want: ItemOK},
		{purpose: "Оплата згідно договору № 45/2 від 01.01.2026, рах. № 17 від 01.12.2026", want: ItemOK},
		{purpose: "Оплата за договором поставки, рах. № 17", want: ItemOK},
		{purpose: "Оплата за рахунком № 18 від 01.12.2026", want: ItemDiffer},
		{purpose: "Оплата за рахунком № 17/1 від 01.12.2026", want: ItemDiffer},
		{purpose: "Оплата за рахунком № 171", want: ItemDiffer},
		{purpose: "Оплата за рахунком № 17 від 02.12.2026", want: ItemDiffer},
		{purpose: "Оплата за рахунком від 05.12.2026", want: ItemDiffer},
		{purpose: "Оплата за товар згідно договору поставки № 45", want: ItemNotChecked, note: NoteNoReference},
		{purpose: "Оплата згідно специфікації №3 до договору №12", want: ItemNotChecked, note: NoteNoReference},
		{purpose: "Оплата згідно акту № 5 від 30.11.2026", want: ItemNotChecked, note: NoteNoReference},
		{purpose: "Оплата за видатковою накладною № 88, рах. № 17", want: ItemOK},
		{purpose: "Видаткова накладна № СФ-0017 від 1 грудня 2026", want: ItemOK},
		{purpose: "Видаткова накладна №17 від 01.12.2026 року", want: ItemOK},
		{purpose: "Договір № 45, накладна № 17 від 01.12.2026", want: ItemOK},
		{purpose: "Видаткова накладна № 17 від 02.12.2026", want: ItemDiffer},
		{purpose: "Видаткова накладна № 88 від 01.12.2026", want: ItemNotChecked, note: NoteNoReference},
		{purpose: "Оплата за рахунком № 18, накладна № 17", want: ItemDiffer},
		{purpose: "Оплата згідно договору № 17 від 01.12.2026", want: ItemNotChecked, note: NoteNoReference},
		{purpose: "Видаткова накладна № 17", docN: "-", want: ItemNotChecked, note: NoteNoReference},
		{purpose: "Номер рахунку: INV-0017\nДата рахунку: Dec 1, 2026", want: ItemOK},
		{purpose: ": INV-17\nДата рахунку: 1 December 2026", want: ItemOK},
		{purpose: "Оплата за договором № 45, INV-17", want: ItemOK},
		{purpose: "Номер рахунку: INV-0018\nДата рахунку: Dec 1, 2026", want: ItemDiffer},
		{purpose: "Номер рахунку: INV-0017\nДата рахунку: Dec 2, 2026", want: ItemDiffer},
		{purpose: "Оплата за inventory 2026", want: ItemNotChecked, note: NoteNoReference},
		{purpose: "Оплата згідно № 17 від 01.12.2026", want: ItemOK},
		{purpose: "Оплата згідно № 18 від 01.12.2026", want: ItemDiffer},
		{purpose: "Оплата за канцтовари 2017 року", want: ItemNotChecked, note: NoteNoReference},
		{purpose: "", want: ItemNotChecked, note: NoteNotInRequest},
		{purpose: "Оплата за рахунком № 17", docN: "-", want: ItemNotChecked, note: NoteNotRead},
	}
	for _, tc := range cases {
		t.Run(tc.purpose, func(t *testing.T) {
			doc := ParseResult{DocumentNumber: field("СФ-0017"), DocumentDate: field("2026-12-01")}
			if tc.docN == "-" {
				doc.DocumentNumber = nil
			}
			var v Verdict
			v.purposeRef(tc.purpose, doc)
			it := v.Items[0]
			if it.State != tc.want || it.Note != tc.note {
				t.Fatalf("got %s/%s, want %s/%s (%+v)", it.State, it.Note, tc.want, tc.note, it)
			}
		})
	}
}

func TestSameDocNumber(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"17", "СФ-0017", true}, {"№17", "17", true}, {"сф-17", "СФ-17", true},
		{"17/1", "17", false}, {"171", "17", false}, {"0", "00", false}, {"", "17", false},
	} {
		if got := sameDocNumber(c.a, c.b); got != c.same {
			t.Errorf("%q vs %q: %v", c.a, c.b, got)
		}
	}
}

func TestCompareDocumentItself(t *testing.T) {
	cases := []struct {
		name string
		doc  ParseResult
		want string
	}{
		{"not an invoice", ParseResult{NotInvoice: true, Methods: []string{ParseModel}}, DocNotInvoice},
		{"several invoices", ParseResult{MultipleInvoices: true, Methods: []string{ParseModel}}, DocMultiple},
		{"nothing that identifies a payment", ParseResult{Methods: []string{ParsePDFText}, DocumentNumber: field("1")}, DocUnreadable},
	}
	for _, tc := range cases {
		v := Compare(matchingRequest(), tc.doc, agreed)
		if v.Passed() || v.Discrepancies[0].Field != FieldDocument || v.Discrepancies[0].Document != tc.want {
			t.Fatalf("%s: %+v", tc.name, v)
		}
	}
}

// TestCompareBasis: the items of the document the request stands on exist
// only when 1C named one, and carry its kind.
func TestCompareBasis(t *testing.T) {
	has := func(v Verdict, field string) *CheckItem {
		for i := range v.Items {
			if v.Items[i].Field == field {
				return &v.Items[i]
			}
		}
		return nil
	}
	for name, basis := range map[string]*Basis{"nil": nil, "empty": {Kind: "СчетНаОплату"}} {
		q := matchingRequest()
		q.Basis = basis
		v := Compare(q, matchingDoc(), agreed)
		if has(v, FieldInvoiceNumber) != nil || has(v, FieldInvoiceDate) != nil {
			t.Errorf("%s basis: basis items %+v", name, v.Items)
		}
		for _, n := range v.Notes {
			if n.Field == FieldInvoiceNumber || n.Field == FieldInvoiceDate {
				t.Errorf("%s basis: note %+v", name, n)
			}
		}
		if !v.Passed() {
			t.Errorf("%s basis: %+v", name, v.Discrepancies)
		}
	}

	q := matchingRequest()
	q.Basis.Kind = "ПриобретениеУслуг"
	v := Compare(q, matchingDoc(), agreed)
	num, date := has(v, FieldInvoiceNumber), has(v, FieldInvoiceDate)
	if num == nil || num.State != ItemOK || num.Request != "17" || num.Basis != "ПриобретениеУслуг" {
		t.Errorf("number item %+v", num)
	}
	if date == nil || date.State != ItemOK || date.Request != "2026-12-01" || date.Basis != "ПриобретениеУслуг" {
		t.Errorf("date item %+v", date)
	}

	// A basis with a number and no date: the date is the request's gap.
	q = matchingRequest()
	q.Basis.Date = nil
	v = Compare(q, matchingDoc(), agreed)
	if d := has(v, FieldInvoiceDate); d == nil || d.State != ItemNotChecked || d.Note != NoteNotInRequest {
		t.Errorf("date item without a date %+v", d)
	}
}

// Kinds of operation by the names 1C sends.
const (
	opSupplier = "Розрахунки з постачальником"
	opTransfer = "Рух між касами"
)

// TestNoInvoiceByOperation: which lack of an invoice is manual control and
// which a discrepancy, by the kind of operation.
func TestNoInvoiceByOperation(t *testing.T) {
	suppliers := []string{opSupplier, "", "Щось нове"}
	others := []string{opTransfer, "Витрати", "Операції з рахунком в банку", "Розрахунки з інвестором",
		"Розрахунки з покупцем", "Розрахунки із робітником", "Виторг", " рух  між касами "}
	for _, tc := range []struct {
		reason           string
		supplier, others bool
	}{
		{DocMissing, true, true},
		{DocNotInvoice, false, true},
		{DocUnreadable, false, true},
		{DocMultiple, false, false},
		{DocTooLarge, false, false},
	} {
		check := func(op string, manual bool) {
			v := NoInvoice(tc.reason, op)
			if v.Passed() || (v.Manual == tc.reason) != manual || (len(v.Discrepancies) == 0) != manual || len(v.Notes) != 0 {
				t.Errorf("%s, %q: %+v, want manual %v", tc.reason, op, v, manual)
			}
			state := ItemDiffer
			if manual {
				state = ItemManual
			}
			if len(v.Items) != 1 || v.Items[0].State != state || v.Items[0].Code != tc.reason {
				t.Errorf("%s, %q: items %+v", tc.reason, op, v.Items)
			}
		}
		for _, op := range suppliers {
			check(op, tc.supplier)
		}
		for _, op := range others {
			check(op, tc.others)
		}
	}
}

func TestReworkComment(t *testing.T) {
	c := ReworkComment(Verdict{Discrepancies: []Discrepancy{{Field: FieldAmount, Request: "1", Document: "2"}}})
	if !strings.Contains(c, "Сума: у заявці «1», у рахунку «2»") {
		t.Fatal(c)
	}
	if c := ReworkComment(NoInvoice(DocUnreadable, opSupplier)); !strings.Contains(c, "немає рахунку") {
		t.Fatal(c)
	}
	var many []Discrepancy
	for range 50 {
		many = append(many, Discrepancy{Field: FieldPurpose, Request: strings.Repeat("а", 40), Document: strings.Repeat("б", 40)})
	}
	if c := ReworkComment(Verdict{Discrepancies: many}); len(c) > maxReworkComment+10 {
		t.Fatalf("comment of %d bytes", len(c))
	}
}

func TestKopecks(t *testing.T) {
	for in, want := range map[string]int64{"1234.50": 123450, "1": 100, "0.01": 1, "1 000,5": 100050} {
		if got, err := Kopecks(in); err != nil || got != want {
			t.Fatalf("%s: %d %v", in, got, err)
		}
	}
	for _, in := range []string{"1.005", "0", "-1", "x", ""} {
		if _, err := Kopecks(in); err == nil {
			t.Fatalf("%s: no error", in)
		}
	}
}

func TestSameName(t *testing.T) {
	const person = "Мельник Олена Олегівна"
	tests := []struct {
		name, a, b string
		want       bool
	}{
		{"brand and a spaced hyphen", "(Brand) ФОП " + person, "ФІЗИЧНА ОСОБА - ПІДПРИЄМЕЦЬ МЕЛЬНИК ОЛЕНА ОЛЕГІВНА", true},
		{"plain hyphen", "(Brand) ФОП " + person, "Фізична особа-підприємець " + person, true},
		{"en dash", "(Brand) ФОП " + person, "Фізична особа – підприємець " + person, true},
		{"em dash", "(Brand) ФОП " + person, "Фізична особа — підприємець " + person, true},
		{"no hyphen, line break", "(Brand)ФОП " + person, "Фізична особа\nпідприємець " + person, true},
		{"company in quotes", "(Brand) ТОВ «Приклад»", "ТОВАРИСТВО З ОБМЕЖЕНОЮ ВІДПОВІДАЛЬНІСТЮ \"ПРИКЛАД\"", true},
		{"same brand, another person", "(Brand) ФОП " + person, "Фізична особа - підприємець Іваненко Петро Іванович", false},
		{"the form alone", "ФОП " + person, "Фізична особа - підприємець", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameName(tc.a, tc.b); got != tc.want {
				t.Errorf("sameName(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}
