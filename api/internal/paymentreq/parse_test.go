package paymentreq

import (
	"bytes"
	"context"
	"encoding/asn1"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"golang.org/x/text/encoding/charmap"

	"github.com/ruslan-hut/ops-core/api/internal/ai"
)

// Fixture parties: the supplier is paid, the buyer is us.
const (
	supIBAN = "UA253052990000026007000000001"
	supCode = "32000017"
	buyIBAN = "UA053220010000026000000000002"
	buyCode = "12345678"
)

func nbuText(version, enc string) string {
	return strings.Join([]string{"BCD", version, enc, "UCT", "", `ТОВ "Ромашка"`, supIBAN,
		"UAH1234.50", supCode, "", "", "Оплата за товар згідно рахунку № 17", ""}, "\n")
}

func TestParseNBUPayload(t *testing.T) {
	win, err := charmap.Windows1251.NewEncoder().String(nbuText("002", "2"))
	if err != nil {
		t.Fatal(err)
	}
	want := nbuQR{Name: `ТОВ "Ромашка"`, IBAN: supIBAN, Currency: "UAH", Amount: "1234.50", Code: supCode,
		Purpose: "Оплата за товар згідно рахунку № 17"}
	for _, c := range []struct {
		name, text string
		ok         bool
	}{
		{"001 plain UTF-8", nbuText("001", "1"), true},
		{"CRLF lines", strings.ReplaceAll(nbuText("001", "1"), "\n", "\r\n"), true},
		{"002 link, Windows-1251", "https://bank.gov.ua/qr/" + base64.RawURLEncoding.EncodeToString([]byte(win)), true},
		{"003 link with padding", "https://qr.bank.gov.ua/" + base64.URLEncoding.EncodeToString([]byte(nbuText("003", "1"))), true},
		// The reader hands byte mode back as ISO-8859-1 runes.
		{"Windows-1251 read as Latin-1", latin1(win), true},
		{"a link to something else", "https://vchasno.ua/check/abc", false},
		{"no service mark", strings.Replace(nbuText("001", "1"), "BCD", "XYZ", 1), false},
		{"no IBAN", strings.Replace(nbuText("001", "1"), supIBAN, "", 1), false},
	} {
		got, ok := parseNBUPayload(c.text)
		if ok != c.ok || ok && got != want {
			t.Errorf("%s: %+v %v", c.name, got, ok)
		}
	}
}

func latin1(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteRune(rune(s[i]))
	}
	return b.String()
}

func qrImage(t *testing.T, text string, size int) image.Image {
	t.Helper()
	m, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, size, size,
		map[gozxing.EncodeHintType]interface{}{gozxing.EncodeHintType_CHARACTER_SET: "UTF-8"})
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewGray(m.Bounds())
	for y := 0; y < m.GetHeight(); y++ {
		for x := 0; x < m.GetWidth(); x++ {
			if !m.Get(x, y) {
				out.Pix[y*out.Stride+x] = 0xff
			}
		}
	}
	return out
}

func pngBytes(t *testing.T, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegBytes(t *testing.T, img image.Image) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// invoicePDF is a text invoice; with qr set, the payment code is embedded as
// a PNG (fpdf writes it Flate-compressed with a PNG predictor).
func invoicePDF(t *testing.T, qr image.Image, lines ...string) []byte {
	t.Helper()
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8Font("Montserrat", "", "../reports/fonts/Montserrat-Regular.ttf")
	p.SetFont("Montserrat", "", 10)
	p.AddPage()
	for _, l := range lines {
		p.CellFormat(0, 6, l, "", 1, "L", false, 0, "")
	}
	if qr != nil {
		p.RegisterImageOptionsReader("qr", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(pngBytes(t, qr)))
		p.ImageOptions("qr", 150, 20, 40, 40, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
	}
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var invoiceLines = []string{
	"Рахунок на оплату № СФ-0017 від 05 листопада 2026 р.",
	`Постачальник: ТОВ "Ромашка", код за ЄДРПОУ ` + supCode,
	"р/р " + supIBAN + " в АТ «Банк»",
	`Покупець: ТОВ "Покупець", код за ЄДРПОУ ` + buyCode,
	"р/р " + buyIBAN,
	"Разом: 1 028,75",
	"Всього до сплати: 1 234,50",
}

// signedContainer wraps doc in a CMS SignedData with the content attached —
// unsigned, which is all the parser reads.
func signedContainer(t *testing.T, doc []byte) []byte {
	t.Helper()
	oid := func(o asn1.ObjectIdentifier) asn1.RawValue {
		b, _ := asn1.Marshal(o)
		var rv asn1.RawValue
		_, _ = asn1.Unmarshal(b, &rv)
		return rv
	}
	explicit := func(v any) asn1.RawValue {
		b, err := asn1.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 0, IsCompound: true, Bytes: b}
	}
	type eci struct {
		Type    asn1.RawValue
		Content asn1.RawValue
	}
	type signedData struct {
		Version int
		Digests asn1.RawValue
		ECI     eci
		Signers asn1.RawValue
	}
	emptySet := asn1.RawValue{Class: asn1.ClassUniversal, Tag: asn1.TagSet, IsCompound: true}
	sd := signedData{Version: 1, Digests: emptySet, Signers: emptySet,
		ECI: eci{Type: oid(asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}), Content: explicit(doc)}}
	out, err := asn1.Marshal(struct {
		Type    asn1.RawValue
		Content asn1.RawValue
	}{oid(asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}), explicit(sd)})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type fakeDocModel struct {
	ready  bool
	answer string
	err    error
	reqs   []ai.Request
}

func (f *fakeDocModel) Ready() bool { return f.ready }
func (f *fakeDocModel) Generate(_ context.Context, r ai.Request) (ai.Result, error) {
	f.reqs = append(f.reqs, r)
	if f.err != nil {
		return ai.Result{}, f.err
	}
	return ai.Result{JSON: f.answer, Model: r.Model, CostUSD: 0.009}, nil
}

const modelJSON = `{"isPaymentDocument":true,"invoiceCount":1,"documentNumber":"СФ-0017","documentDate":"2026-11-05",
"recipientName":"ТОВ \"Ромашка\"","recipientCode":"3200 0017","recipientIban":"UA25 3052 9900 0002 6007 0000 0000 1",
"amount":"1234,50","currency":"uah","purpose":""}`

func value(f *ParsedField) string {
	if f == nil {
		return ""
	}
	return f.Value + "/" + f.Source + "/" + string(f.Check)
}

func TestParseQRAndTextNeedNoModel(t *testing.T) {
	qr := qrImage(t, nbuText("001", "1"), 240)
	pdfDoc := invoicePDF(t, qr, invoiceLines...)
	for _, c := range []struct {
		name   string
		data   []byte
		signed bool
	}{
		{"pdf", pdfDoc, false},
		{"pdf in a signature container", signedContainer(t, pdfDoc), true},
	} {
		m := &fakeDocModel{ready: true}
		res, err := NewDocParser(m).Parse(context.Background(), []DraftFile{{Data: c.data}}, "a@x", "D1")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(m.reqs) != 0 {
			t.Fatalf("%s: the model was asked although QR and text gave everything", c.name)
		}
		checks := map[string][2]string{
			"iban":   {value(res.IBAN), supIBAN + "/qr/passed"},
			"code":   {value(res.RecipientCode), supCode + "/qr/passed"},
			"amount": {value(res.Amount), "1234.50/qr/passed"},
			"name":   {value(res.RecipientName), `ТОВ "Ромашка"/qr/`},
			"number": {value(res.DocumentNumber), "СФ-0017/pdf_text/"},
			"date":   {value(res.DocumentDate), "2026-11-05/pdf_text/passed"},
		}
		for k, v := range checks {
			if v[0] != v[1] {
				t.Errorf("%s: %s = %q, want %q", c.name, k, v[0], v[1])
			}
		}
		if res.Method != ParsePDFText || strings.Join(res.Methods, ",") != "qr,pdf_text" || res.Signed != c.signed || res.Pages != 1 {
			t.Errorf("%s: %+v", c.name, res)
		}
	}
}

func TestParseTextOnly(t *testing.T) {
	m := &fakeDocModel{ready: true}
	res, err := NewDocParser(m).Parse(context.Background(), []DraftFile{{Data: invoicePDF(t, nil, invoiceLines...)}}, "a@x", "D1")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.reqs) != 0 {
		t.Fatal("the text alone is enough here")
	}
	if value(res.IBAN) != supIBAN+"/pdf_text/passed" || value(res.RecipientCode) != supCode+"/pdf_text/passed" ||
		value(res.Amount) != "1234.50/pdf_text/passed" || value(res.RecipientName) != `ТОВ "Ромашка"/pdf_text/` {
		t.Fatalf("%+v %+v %+v %+v", res.IBAN, res.RecipientCode, res.Amount, res.RecipientName)
	}
	if res.Method != ParsePDFText {
		t.Fatal(res.Method)
	}
}

// TestReadInvoiceAsksForSubject: the check needs what the invoice is for,
// which only the model reads, so it is asked even when the text gave every
// field; its word on the document's kind does not overrule the text.
func TestReadInvoiceAsksForSubject(t *testing.T) {
	m := &fakeDocModel{ready: true, answer: `{"isPaymentDocument":false,"invoiceCount":2,"documentNumber":"X","documentDate":"",
"recipientName":"","recipientCode":"","recipientIban":"","amount":"1","currency":"","purpose":"","subject":"Доставка вантажу — 1 посл"}`}
	res, err := NewDocParser(m).ReadInvoice(context.Background(), []DraftFile{{Data: invoicePDF(t, nil, invoiceLines...)}}, "a@x", "D1")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.reqs) != 1 || !strings.Contains(m.reqs[0].System, "subject:") {
		t.Fatalf("model asked %d times", len(m.reqs))
	}
	if value(res.Subject) != "Доставка вантажу — 1 посл/model/" {
		t.Fatalf("subject %+v", res.Subject)
	}
	if value(res.Amount) != "1234.50/pdf_text/passed" || res.NotInvoice || res.MultipleInvoices {
		t.Fatalf("text overruled: %+v", res)
	}

	// The form's parse does not pay for it.
	m = &fakeDocModel{ready: true}
	if _, err := NewDocParser(m).Parse(context.Background(), []DraftFile{{Data: invoicePDF(t, nil, invoiceLines...)}}, "a@x", "D1"); err != nil || len(m.reqs) != 0 {
		t.Fatalf("form parse asked the model: %v", err)
	}

	// No model: the fields stay, the subject is not read.
	res, err = NewDocParser(&fakeDocModel{}).ReadInvoice(context.Background(), []DraftFile{{Data: invoicePDF(t, nil, invoiceLines...)}}, "a@x", "D1")
	if err != nil || res.Subject != nil || res.Amount == nil || res.ModelSkipped != "ai_disabled" {
		t.Fatalf("without model %+v %v", res, err)
	}
}

func TestJudgePurpose(t *testing.T) {
	doc := ParseResult{Subject: field("Доставка вантажу — 1 посл"), Purpose: field("Оплата за доставку")}
	cases := []struct {
		name    string
		model   *fakeDocModel
		purpose string
		doc     ParseResult
		verdict string
		skipped string
	}{
		{"match", &fakeDocModel{ready: true, answer: `{"verdict":"match","reason":"Доставка"}`}, "Оплата за доставку", doc, SenseMatch, ""},
		{"mismatch", &fakeDocModel{ready: true, answer: `{"verdict":"mismatch","reason":"Канцтовари проти доставки"}`}, "Оплата за канцтовари", doc, SenseMismatch, ""},
		{"odd verdict is unclear", &fakeDocModel{ready: true, answer: `{"verdict":"yes","reason":""}`}, "Оплата", doc, SenseUnclear, ""},
		{"no subject", &fakeDocModel{ready: true}, "Оплата", ParseResult{}, "", "no_input"},
		{"model off", &fakeDocModel{}, "Оплата", doc, "", "ai_disabled"},
		{"model fails", &fakeDocModel{ready: true, err: ai.ErrRateLimited}, "Оплата", doc, "", "ai_rate_limited"},
		{"answer unreadable", &fakeDocModel{ready: true, answer: `{`}, "Оплата", doc, "", "ai_unreadable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewDocParser(tc.model).JudgePurpose(context.Background(), tc.purpose, tc.doc, "a", "r")
			if s.Verdict != tc.verdict || s.Skipped != tc.skipped {
				t.Fatalf("%+v", s)
			}
			if len(tc.model.reqs) == 1 {
				r := tc.model.reqs[0]
				if r.Feature != PurposeFeature || !strings.Contains(r.Prompt, "<invoice_subject>Доставка") || !strings.Contains(r.Prompt, "<invoice_purpose>") {
					t.Fatalf("request %+v", r)
				}
			}
		})
	}
}

func TestParsePhotoGoesToModel(t *testing.T) {
	photo := image.NewGray(image.Rect(0, 0, 3000, 2000))
	for i := range photo.Pix {
		photo.Pix[i] = 0xee
	}
	m := &fakeDocModel{ready: true, answer: modelJSON}
	res, err := NewDocParser(m).Parse(context.Background(), []DraftFile{{Data: jpegBytes(t, photo)}, {Data: []byte("not a document")}}, "a@x", "D1")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.reqs) != 1 {
		t.Fatalf("calls %d", len(m.reqs))
	}
	r := m.reqs[0]
	if r.Model != ParseModelID || r.Feature != ParseFeature || r.Ref != "D1" || r.Actor != "a@x" || len(r.Attachments) != 1 || r.Attachments[0].MediaType != ai.MediaJPEG {
		t.Fatalf("request %+v", r)
	}
	if img, err := jpeg.DecodeConfig(bytes.NewReader(r.Attachments[0].Data)); err != nil || img.Width != modelImageEdge {
		t.Fatalf("the photo goes down to the model's edge: %+v %v", img, err)
	}
	if value(res.IBAN) != supIBAN+"/model/passed" || value(res.RecipientCode) != supCode+"/model/passed" ||
		value(res.Amount) != "1234.50/model/passed" || value(res.Currency) != "UAH/model/" || value(res.DocumentDate) != "2026-11-05/model/passed" {
		t.Fatalf("%+v", res)
	}
	if res.Method != ParseModel || res.Files != 2 || res.Pages != 1 || res.CostUSD == 0 || res.Purpose != nil {
		t.Fatalf("%+v", res)
	}
}

func TestParseModelFillsOnlyWhatIsMissing(t *testing.T) {
	// QR on a photo: everything but the number and date.
	m := &fakeDocModel{ready: true, answer: strings.Replace(modelJSON, supIBAN[4:8], "9999", 1)}
	photo := qrImage(t, nbuText("001", "1"), 600)
	res, err := NewDocParser(m).Parse(context.Background(), []DraftFile{{Data: pngBytes(t, photo)}}, "a@x", "D1")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.reqs) != 1 || m.reqs[0].Attachments[0].MediaType != ai.MediaPNG {
		t.Fatalf("calls %+v", m.reqs)
	}
	if value(res.IBAN) != supIBAN+"/qr/passed" || value(res.DocumentNumber) != "СФ-0017/model/" {
		t.Fatalf("%+v %+v", res.IBAN, res.DocumentNumber)
	}
	if strings.Join(res.Methods, ",") != "qr,model" {
		t.Fatal(res.Methods)
	}
}

func TestParseWithoutModel(t *testing.T) {
	photo := jpegBytes(t, image.NewGray(image.Rect(0, 0, 50, 50)))
	for _, c := range []struct {
		m    *fakeDocModel
		want string
	}{
		{&fakeDocModel{}, "ai_disabled"},
		{&fakeDocModel{ready: true, err: ai.ErrRateLimited}, "ai_rate_limited"},
		{&fakeDocModel{ready: true, answer: "{"}, "ai_unreadable"},
	} {
		res, err := NewDocParser(c.m).Parse(context.Background(), []DraftFile{{Data: photo}}, "a@x", "D1")
		if err != nil || res.ModelSkipped != c.want || res.Method != "none" {
			t.Fatalf("%s: %+v %v", c.want, res, err)
		}
	}
	if _, err := NewDocParser(nil).Parse(context.Background(), []DraftFile{{Data: []byte("hello")}}, "a", "b"); err != ErrNoDocument {
		t.Fatal(err)
	}
}

func TestParseFlagsWrongValues(t *testing.T) {
	m := &fakeDocModel{ready: true, answer: strings.NewReplacer("3200 0017", "32000018", "2026-11-05", "2026-02-30", "1234,50", "1 234.505").Replace(modelJSON)}
	res, err := NewDocParser(m).Parse(context.Background(), []DraftFile{{Data: jpegBytes(t, image.NewGray(image.Rect(0, 0, 50, 50)))}}, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	if value(res.RecipientCode) != "32000018/model/failed" || value(res.Amount) != "1234.505/model/failed" || res.DocumentDate != nil {
		t.Fatalf("%+v %+v %+v", res.RecipientCode, res.Amount, res.DocumentDate)
	}
}

func TestFieldsFromText(t *testing.T) {
	for _, c := range []struct {
		name string
		text string
		want textFields
	}{
		{"labelled blocks", strings.Join(invoiceLines, "\n"),
			textFields{Number: "СФ-0017", Date: "2026-11-05", Name: `ТОВ "Ромашка"`, Code: supCode, IBAN: supIBAN, Amount: "1234.50"}},
		{"no labels, two IBANs: none taken", "IBAN " + supIBAN + "\nIBAN " + buyIBAN + "\nЄДРПОУ " + supCode,
			textFields{Code: supCode}},
		{"only the buyer's IBAN printed", "Постачальник: ФОП Іваненко\nПокупець: ТОВ Покупець р/р " + buyIBAN,
			textFields{Name: "ФОП Іваненко"}},
		{"two different totals", "Всього до сплати: 100,00\nСума до сплати 200,00", textFields{}},
		{"numeric date, Russian", "Счет на оплату № 45 от 01.12.26\nИтого с НДС: 99.10", textFields{Number: "45", Date: "2026-12-01", Amount: "99.10"}},
		{"seller, then whom the goods go to: the second code is the buyer's",
			"Постачальник: ФОП Мельник Олена Олегівна\nIBAN: " + supIBAN + "\nЄДРПОУ: " + supCode +
				"\nОтримувач: ТОВ «ПОКУПЕЦЬ»\nкод ЄДРПОУ: 12345678",
			textFields{Name: "ФОП Мельник Олена Олегівна", Code: supCode, IBAN: supIBAN}},
		{"seller, then the payment's recipient: still the seller's details",
			"Постачальник: ФОП Іваненко\nОтримувач платежу: ФОП Іваненко\nIBAN " + supIBAN + "\nЄДРПОУ " + supCode,
			textFields{Name: "ФОП Іваненко", Code: supCode, IBAN: supIBAN}},
		{"a brand on the label's line, the name on the next",
			"Постачальник: 4Candles\nФОП Мельник Олена Олегівна\nм. Київ",
			textFields{Name: "ФОП Мельник Олена Олегівна"}},
		{"bad checksum code is ignored", "ЄДРПОУ 32000018 р/р " + supIBAN, textFields{IBAN: supIBAN}},
	} {
		if got := fieldsFromText(c.text); got != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// TestFieldsFromTextThousands: invoice №0019 (ФОП Бойко, 04.12.2026) prints
// 1 200,00 and was read as 200 (T6e22eacf). Every way a generator sets the
// thousands gap must give the whole sum.
func TestFieldsFromTextThousands(t *testing.T) {
	for name, gap := range map[string]string{
		"space": " ", "no-break": "\u00a0", "narrow no-break": "\u202f", "thin": "\u2009",
		"figure": "\u2007", "punctuation": "\u2008", "two spaces": "  ", "apostrophe": "'",
		"zero-width inside a space": " \u200b", "dot": ".",
	} {
		text := "Постачальник ФОП Бойко Людмила Василівна\n" +
			"Всього до сплати: 1" + gap + "200,00 грн\nБез ПДВ"
		if got := fieldsFromText(text).Amount; got != "1200.00" {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := fieldsFromText("Разом до сплати: 12" + "\u2009" + "345" + "\u2009" + "678,90").Amount; got != "12345678.90" {
		t.Errorf("millions: %q", got)
	}
}

func TestNormalAmount(t *testing.T) {
	for in, want := range map[string]string{
		"1 200,00": "1200.00", "1\u00a0200,00": "1200.00", "1\u2009200.00": "1200.00",
		"1,200.00": "1200.00", "1.200,00": "1200.00", "1'200,00": "1200.00",
		"1200": "1200", "1234.5": "1234.5", "99,10": "99.10", "": "",
	} {
		if got := normalAmount(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestPickFiles(t *testing.T) {
	all := []DraftFile{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	got := pickFiles(all, []string{"c", "x", "a", "c"})
	if len(got) != 2 || got[0].ID != "c" || got[1].ID != "a" {
		t.Fatal(got)
	}
	if len(pickFiles(all, nil)) != 3 {
		t.Fatal("none named keeps all")
	}
}

func TestCMapDecode(t *testing.T) {
	m := parseCMap(`begincmap
1 begincodespacerange <0000> <FFFF> endcodespacerange
2 beginbfchar <0003> <0020> <0101> <D83DDE00> endbfchar
2 beginbfrange <0400> <04FF> <0400> <0200> <0202> [<0041> <00420043> <0044>] endbfrange
endcmap`)
	// П (U+041F) through the identity range: the library made it U+001F.
	got := m.decode("\x04\x1f\x00\x03\x02\x01\x01\x01")
	if got != "П BC\U0001F600" {
		t.Fatalf("%q", got)
	}
	if parseCMap("no map here") != nil {
		t.Fatal("an empty map is no map")
	}
}

// rawPDF assembles a PDF from object bodies (object i+1 = objs[i], root 1)
// with a correct cross-reference table.
func rawPDF(objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		b.WriteString(itoa(i+1) + " 0 obj\n" + o + "\nendobj\n")
	}
	x := b.Len()
	b.WriteString("xref\n0 " + itoa(len(objs)+1) + "\n0000000000 65535 f \n")
	for _, o := range offs {
		s := itoa(o)
		b.WriteString(strings.Repeat("0", 10-len(s)) + s + " 00000 n \n")
	}
	b.WriteString("trailer\n<< /Size " + itoa(len(objs)+1) + " /Root 1 0 R >>\nstartxref\n" + itoa(x) + "\n%%EOF\n")
	return b.Bytes()
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestReadPDFHostile(t *testing.T) {
	done := make(chan pdfDoc, 1)
	go func() {
		// The page tree is its own kid: the library's page lookup loops forever.
		done <- readPDF(rawPDF("<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [2 0 R 3 0 R] /Count 1000 >>",
			"<< /Type /Page /Parent 2 0 R >>"))
	}()
	select {
	case d := <-done:
		if d.Pages == 0 || d.Pages > maxPDFPages {
			t.Fatalf("pages %d", d.Pages)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a cyclic page tree hangs the reader")
	}

	for _, dict := range []string{
		"<< /Subtype /Image /Width 34359738368 /Height 4294967296 /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /FlateDecode >>",
		"<< /Subtype /Image /Width 40000000 /Height 1 /ImageMask true /Filter /FlateDecode >>",
		"<< /Subtype /Image /Width 4 /Height 4 /ColorSpace /DeviceRGB /BitsPerComponent 1 /Filter /FlateDecode >>",
	} {
		if _, ok := decodeImageObject(dict, []byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01}); ok {
			t.Errorf("accepted %s", dict)
		}
	}
}

func TestAmountPattern(t *testing.T) {
	cases := []struct {
		q       string
		matches []string
		misses  []string
	}{
		{"1 200,00", []string{"1200", "1200.00", "1200.0"}, []string{"11200", "1200.5", "200"}},
		{"1200", []string{"1200", "1200.00"}, []string{"12000", "1200.01"}},
		{"1200.5", []string{"1200.5", "1200.50"}, []string{"1200.05", "1200"}},
		{"0,30", []string{"0.30", "0.3"}, []string{"10.30"}},
	}
	for _, tc := range cases {
		re := amountPattern(tc.q)
		if re == "" {
			t.Fatalf("%q: no pattern", tc.q)
		}
		rx := regexp.MustCompile(re)
		for _, m := range tc.matches {
			if !rx.MatchString(m) {
				t.Errorf("%q should match %q", tc.q, m)
			}
		}
		for _, m := range tc.misses {
			if rx.MatchString(m) {
				t.Errorf("%q should not match %q", tc.q, m)
			}
		}
	}
	for _, q := range []string{"ромашка", "0000000879a", ""} {
		if amountPattern(q) != "" {
			t.Errorf("%q read as a sum", q)
		}
	}
}

// TestReadPDFBrowserPrint is a page as a browser prints it: every word its own
// text object, placed by cm with Tm at y 0. Words on one line join with a
// space, so a sum grouped by a space stays one number (13 750,00).
func TestReadPDFBrowserPrint(t *testing.T) {
	word := func(y, x int, s string) string {
		return "q 0.8 0 0 -0.8 40 " + itoa(y) + " cm BT 10 0 0 -10 " + itoa(x) + " 0 Tm /F1 1 Tf (" + s + ") Tj ET Q\n"
	}
	content := word(700, 0, "Total:") + word(700, 40, "13") + word(700, 55, " ") + word(700, 60, "750,00") +
		word(680, 0, "Next") + word(680, 30, "line")
	d := readPDF(rawPDF(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		"<< /Length "+itoa(len(content))+" >>\nstream\n"+content+"endstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	))
	lines := strings.Split(strings.TrimSpace(strings.Join(strings.Fields(strings.ReplaceAll(d.Text, "\n", " \x00 ")), " ")), "\x00")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	got := strings.Join(slices.DeleteFunc(lines, func(s string) bool { return s == "" }), " | ")
	if got != "Total: 13 750,00 | Next line" {
		t.Fatalf("text %q", d.Text)
	}
}
