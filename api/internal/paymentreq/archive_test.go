package paymentreq

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ruslan-hut/ops-core/api/internal/files"
)

// receiptPhoto is a small distinct JPEG — what a phone's photo of a receipt
// is to the unpacker.
func receiptPhoto(t *testing.T, n int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			img.Set(x, y, color.RGBA{uint8(n * 7), uint8(x * 10), uint8(y * 10), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pngPicture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type zipEntry struct {
	name      string
	data      []byte
	raw       bool // name bytes as they are, without the UTF-8 flag
	encrypted bool
	store     bool
}

func makeZip(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate, NonUTF8: e.raw}
		if e.store {
			h.Method = zip.Store
		}
		if e.encrypted {
			h.Flags |= 0x1
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func freshLimits() unpackLimits {
	return unpackLimits{files: MaxAutoFiles, bytes: MaxAutoBytes}
}

func TestUnpackThirtyReceipts(t *testing.T) {
	var es []zipEntry
	for i := 1; i <= 30; i++ {
		es = append(es, zipEntry{name: fmt.Sprintf("receipts/IMG_%04d.jpg", i), data: receiptPhoto(t, i)})
	}
	es = append(es, zipEntry{name: "receipts/"}, zipEntry{name: "__MACOSX/receipts/._IMG_0001.jpg", data: []byte("junk")},
		zipEntry{name: "receipts/.DS_Store", data: []byte("junk")}, zipEntry{name: "Thumbs.db", data: []byte("junk")})
	laid, skipped, err := unpackArchive("receipts.zip", "z1", makeZip(t, es...), freshLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(laid) != 30 || len(skipped) != 0 {
		t.Fatalf("laid %d, skipped %+v", len(laid), skipped)
	}
	if laid[0].Name != "IMG_0001.jpg" || laid[0].Mime != "image/jpeg" || len(laid[0].SHA256) != 64 {
		t.Errorf("first: %+v", laid[0].Name)
	}
}

func TestUnpackSkipsWithReasons(t *testing.T) {
	pdf := []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF")
	photo := receiptPhoto(t, 1)
	nested := makeZip(t, zipEntry{name: "a.jpg", data: receiptPhoto(t, 2)})
	z := makeZip(t,
		zipEntry{name: "ok.jpg", data: photo},
		zipEntry{name: "again.jpg", data: photo},
		zipEntry{name: "notes.txt", data: []byte("just text, not a document")},
		zipEntry{name: "inner.zip", data: nested},
		zipEntry{name: "secret.jpg", data: receiptPhoto(t, 3), encrypted: true},
		zipEntry{name: "empty.pdf", data: nil},
		zipEntry{name: "scan", data: pdf},
		zipEntry{name: "known.png", data: pngPicture(t)},
	)
	lim := freshLimits()
	lim.known = map[string]bool{sha256Hex(pngPicture(t)): true}
	laid, skipped, err := unpackArchive("mix.zip", "z1", z, lim)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range laid {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "ok.jpg,scan.pdf" {
		t.Errorf("laid %v", names)
	}
	want := map[string]string{
		"again.jpg": SkipDuplicate, "notes.txt": SkipBadType, "inner.zip": SkipNested,
		"secret.jpg": SkipEncrypted, "empty.pdf": SkipEmpty, "known.png": SkipDuplicate,
	}
	if len(skipped) != len(want) {
		t.Fatalf("skipped %+v", skipped)
	}
	for _, s := range skipped {
		if want[s.Name] != s.Reason || s.Zip != "mix.zip" || s.ZipSHA256 != "z1" {
			t.Errorf("%+v, want %s", s, want[s.Name])
		}
	}
}

func TestUnpackBrokenArchive(t *testing.T) {
	z := makeZip(t, zipEntry{name: "a.jpg", data: receiptPhoto(t, 1), store: true})
	if _, _, err := unpackArchive("x.zip", "", z[:len(z)/2], freshLimits()); !isArchiveCode(err, ArchiveCorrupt) {
		t.Errorf("cut archive: %v", err)
	}
	// A body damaged inside a readable directory: that entry is corrupt.
	bad := bytes.Clone(z)
	i := bytes.Index(bad, receiptPhoto(t, 1)[100:120])
	bad[i] ^= 0xff
	laid, skipped, err := unpackArchive("x.zip", "", bad, freshLimits())
	if err != nil || len(laid) != 0 || len(skipped) != 1 || skipped[0].Reason != SkipCorrupt {
		t.Errorf("%v %+v %v", len(laid), skipped, err)
	}
}

func isArchiveCode(err error, code string) bool {
	ae, ok := err.(*ArchiveError)
	return ok && ae.Code == code
}

func TestUnpackZipBomb(t *testing.T) {
	zeros := make([]byte, 12<<20)
	z := makeZip(t, zipEntry{name: "a.pdf", data: zeros}, zipEntry{name: "b.pdf", data: zeros}, zipEntry{name: "c.pdf", data: zeros})
	if len(z) > 1<<20 {
		t.Fatalf("archive %d bytes: not a bomb", len(z))
	}
	if _, _, err := unpackArchive("bomb.zip", "", z, freshLimits()); !isArchiveCode(err, ArchiveUnpackLimit) {
		t.Errorf("bomb: %v", err)
	}
	// One oversized file is the file's problem, not the archive's.
	laid, skipped, err := unpackArchive("big.zip", "", makeZip(t, zipEntry{name: "a.pdf", data: zeros}), freshLimits())
	if err != nil || len(laid) != 0 || len(skipped) != 1 || skipped[0].Reason != SkipTooLarge {
		t.Errorf("%d %+v %v", len(laid), skipped, err)
	}
	many := make([]zipEntry, MaxArchiveEntries+1)
	for i := range many {
		many[i] = zipEntry{name: fmt.Sprintf("%d.txt", i), data: []byte("x")}
	}
	if _, _, err := unpackArchive("many.zip", "", makeZip(t, many...), freshLimits()); !isArchiveCode(err, ArchiveTooMany) {
		t.Errorf("many: %v", err)
	}
	if _, _, err := unpackArchive("huge.zip", "", make([]byte, MaxArchiveBytes+1), freshLimits()); !isArchiveCode(err, ArchiveTooLarge) {
		t.Errorf("huge: %v", err)
	}
}

func TestUnpackAutoBudget(t *testing.T) {
	z := makeZip(t, zipEntry{name: "a.jpg", data: receiptPhoto(t, 1)}, zipEntry{name: "b.jpg", data: receiptPhoto(t, 2)},
		zipEntry{name: "c.jpg", data: receiptPhoto(t, 3)})
	laid, skipped, err := unpackArchive("z.zip", "", z, unpackLimits{files: 1, bytes: MaxAutoBytes})
	if err != nil || len(laid) != 1 || len(skipped) != 2 || skipped[0].Reason != SkipAutoCount {
		t.Errorf("count: %d %+v %v", len(laid), skipped, err)
	}
	laid, skipped, err = unpackArchive("z.zip", "", z, unpackLimits{files: 10, bytes: 10})
	if err != nil || len(laid) != 0 || len(skipped) != 3 || skipped[0].Reason != SkipAutoTotal {
		t.Errorf("bytes: %d %+v %v", len(laid), skipped, err)
	}
}

func TestUnpackNames(t *testing.T) {
	// «Чек 1.jpg» as a Windows archiver writes it: CP866, no UTF-8 flag.
	cp866 := string([]byte{0x97, 0xa5, 0xaa}) + " 1.jpg"
	z := makeZip(t,
		zipEntry{name: cp866, data: receiptPhoto(t, 1), raw: true},
		zipEntry{name: "Квитанція.jpg", data: receiptPhoto(t, 2)},
		zipEntry{name: `a\b\photo`, data: receiptPhoto(t, 3)},
		zipEntry{name: "x/photo.jpg", data: receiptPhoto(t, 4)},
		zipEntry{name: "y/photo.jpg", data: receiptPhoto(t, 5)},
		zipEntry{name: "../../etc/scan.JPEG", data: receiptPhoto(t, 6)},
	)
	laid, skipped, err := unpackArchive("n.zip", "", z, freshLimits())
	if err != nil || len(skipped) != 0 {
		t.Fatal(skipped, err)
	}
	var got []string
	for _, f := range laid {
		got = append(got, f.Name)
	}
	want := "Чек 1.jpg|Квитанція.jpg|photo.jpg|photo (2).jpg|photo (3).jpg|scan.JPEG"
	if strings.Join(got, "|") != want {
		t.Errorf("names %q, want %q", strings.Join(got, "|"), want)
	}
}

// doneFile is a read file of an archive.
func doneFile(sha, name string, d ReceiptDoc) AutoFile {
	d.IsDocument = true
	if d.Currency == "" {
		d.Currency = "UAH"
	}
	return AutoFile{SHA256: sha, Name: name, State: AutoDone, Doc: &d}
}

func TestSummarize(t *testing.T) {
	coffee := DocLine{Name: "Кава  лате", Quantity: "1", Amount: "65.00"}
	fs := []AutoFile{
		doneFile("s1", "1.jpg", ReceiptDoc{Type: DocTypeReceipt, SellerCode: "12345678", FiscalNumber: "4000123",
			Number: "77", DateTime: "2026-12-03T10:15", Total: "130.00",
			Lines: []DocLine{coffee, {Name: "Круасан", Quantity: "1", Amount: "65.00"}}}),
		// The same receipt photographed again: counted once.
		doneFile("s2", "2.jpg", ReceiptDoc{Type: DocTypeReceipt, SellerCode: "12345678", FiscalNumber: "4000123",
			Number: "77", DateTime: "2026-12-03T10:15", Total: "130.00", Lines: []DocLine{coffee}}),
		// Same goods elsewhere: one line, quantity and sum added.
		doneFile("s3", "3.jpg", ReceiptDoc{Type: DocTypeReceipt, SellerCode: "12345678", FiscalNumber: "4000123",
			Number: "78", DateTime: "2026-12-04T09:00", Total: "1 30,00",
			Lines: []DocLine{{Name: "кава лате", Quantity: "2", Amount: "130,00"}}}),
		// Lines that don't meet the total: the difference is a line of its own.
		doneFile("s4", "4.jpg", ReceiptDoc{Type: DocTypeWaybill, SellerCode: "87654321", Number: "Н-5",
			DateTime: "2026-12-05", Total: "100.00", Lines: []DocLine{{Name: "Папір", Quantity: "1", Amount: "90.00"}}}),
		// A sum without legible goods: one line named by the document.
		doneFile("s5", "5.jpg", ReceiptDoc{Type: DocTypeReceipt, Number: "9", DateTime: "2026-12-06T12:00", Total: "50.00"}),
		// Another currency: a total of its own.
		doneFile("s6", "6.pdf", ReceiptDoc{Type: DocTypeInvoice, Currency: "EUR", Total: "10.00",
			Lines: []DocLine{{Name: "Hosting", Amount: "10.00"}}}),
		// Nothing legible at all: named by the file, nothing counted.
		doneFile("s7", "7.jpg", ReceiptDoc{Type: DocTypeOther}),
		{SHA256: "s8", Name: "8.jpg", State: AutoFailed},
		{SHA256: "s9", Name: "9.jpg", State: AutoDone, Doc: &ReceiptDoc{IsDocument: false}},
	}
	s := Summarize(fs)
	if s.Verdict["s2"].DuplicateOf != "s1" {
		t.Errorf("duplicate: %+v", s.Verdict["s2"])
	}
	if s.Verdict["s4"].Check != DocCheckMismatch || s.Verdict["s7"].Check != DocCheckNoAmount {
		t.Errorf("checks: %+v", s.Verdict)
	}
	type row struct{ name, qty, amount, cur string }
	var got []row
	for _, it := range s.Items {
		got = append(got, row{it.Name, it.Quantity, it.Amount, it.Currency})
	}
	want := []row{
		{"Кава  лате", "3.000", "195.00", "UAH"},
		{"Круасан", "1.000", "65.00", "UAH"},
		{"Папір", "1.000", "90.00", "UAH"},
		{"Розбіжність з підсумком Накладна №Н-5 від 05.12.2026", "", "10.00", "UAH"},
		{"Чек №9 від 06.12.2026", "", "50.00", "UAH"},
		{"Hosting", "", "10.00", "EUR"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("items\n got %v\nwant %v", got, want)
	}
	if fmt.Sprint(s.Totals) != fmt.Sprint([]CurrencyTotal{{"UAH", "410.00"}, {"EUR", "10.00"}}) {
		t.Errorf("totals %v", s.Totals)
	}
	if s.Items[0].Files[0] != "s1" || len(s.Items[0].Files) != 2 {
		t.Errorf("sources %v", s.Items[0].Files)
	}
	items := s.OneCItems()
	if items[0].FileSHA256 != "s1" || items[3].Quantity != "0.000" {
		t.Errorf("1C items %+v", items)
	}
	// Three sellers: two by code, the receipt without one doesn't count.
	if s.Sellers != 2 {
		t.Errorf("sellers %d", s.Sellers)
	}
}

func TestSummarizeVAT(t *testing.T) {
	doc := func(number, total, vat, name, amount string) ReceiptDoc {
		return receiptDocOf(receiptAnswer{IsDocument: true, DocType: DocTypeInvoice, Number: number,
			Total: total, VAT: vat, Lines: []DocLine{{Name: name, Quantity: "1", Amount: amount}}}, "")
	}
	const diff = "Розбіжність з підсумком Рахунок №1"
	for _, tc := range []struct {
		name  string
		docs  []ReceiptDoc
		items []ItemRow
		check string
		total string
	}{
		{"prices without VAT", []ReceiptDoc{doc("1", "1 200,00", " 200,00 ", "Папір", "1000.00")},
			[]ItemRow{{Name: "Папір", Quantity: "1.000", Amount: "1000.00"}, {Name: "ПДВ", Amount: "200.00"}}, "", "1200.00"},
		{"VAT in the prices", []ReceiptDoc{doc("1", "1200.00", "200.00", "Папір", "1200.00")},
			[]ItemRow{{Name: "Папір", Quantity: "1.000", Amount: "1200.00"}}, "", "1200.00"},
		{"VAT a kopeck off the gap", []ReceiptDoc{doc("1", "1200.00", "199.99", "Папір", "1000.00")},
			[]ItemRow{{Name: "Папір", Quantity: "1.000", Amount: "1000.00"}, {Name: diff, Amount: "200.00", Difference: true}},
			DocCheckMismatch, "1200.00"},
		{"VAT not read", []ReceiptDoc{doc("1", "1200.00", "", "Папір", "1000.00")},
			[]ItemRow{{Name: "Папір", Quantity: "1.000", Amount: "1000.00"}, {Name: diff, Amount: "200.00", Difference: true}},
			DocCheckMismatch, "1200.00"},
		{"two invoices", []ReceiptDoc{doc("1", "1200.00", "200.00", "Папір", "1000.00"), doc("2", "600.00", "100.00", "Фарба", "500.00")},
			[]ItemRow{{Name: "Папір", Quantity: "1.000", Amount: "1000.00"}, {Name: "ПДВ", Amount: "300.00"},
				{Name: "Фарба", Quantity: "1.000", Amount: "500.00"}}, "", "1800.00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fs []AutoFile
			for i, d := range tc.docs {
				sha := fmt.Sprintf("s%d", i+1)
				fs = append(fs, doneFile(sha, sha+".pdf", d))
			}
			s := Summarize(fs)
			for sha, v := range s.Verdict {
				if v.Check != tc.check {
					t.Errorf("%s: check %q, want %q", sha, v.Check, tc.check)
				}
			}
			var got []ItemRow
			for _, it := range s.Items {
				got = append(got, ItemRow{Name: it.Name, Quantity: it.Quantity, Amount: it.Amount, Difference: it.Difference})
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.items) {
				t.Errorf("items\n got %v\nwant %v", got, tc.items)
			}
			if fmt.Sprint(s.Totals) != fmt.Sprint([]CurrencyTotal{{"UAH", tc.total}}) {
				t.Errorf("totals %v, want %s", s.Totals, tc.total)
			}
		})
	}
}

func TestSummarizeDiscount(t *testing.T) {
	const diff = "Розбіжність з підсумком Накладна №29"
	for _, tc := range []struct {
		name                 string
		total, vat, discount string
		added                []ItemRow
		check                string
	}{
		{"percent", "3266.25", "", "-35%", []ItemRow{{Name: "Знижка", Amount: "-1758.75"}}, ""},
		{"percent with a space and a comma", "4396,87", "", "12,5 %", []ItemRow{{Name: "Знижка", Amount: "-628.13"}}, ""},
		{"sum", "3266.25", "", "1 758,75", []ItemRow{{Name: "Знижка", Amount: "-1758.75"}}, ""},
		{"negative sum", "3266.25", "", "-1758.75", []ItemRow{{Name: "Знижка", Amount: "-1758.75"}}, ""},
		{"discount and VAT", "3919.50", "653.25", "35%",
			[]ItemRow{{Name: "Знижка", Amount: "-1758.75"}, {Name: "ПДВ", Amount: "653.25"}}, ""},
		{"VAT already in the prices", "3266.25", "544.38", "35%", []ItemRow{{Name: "Знижка", Amount: "-1758.75"}}, ""},
		{"already in the lines", "5025.00", "", "35%", nil, ""},
		{"a kopeck off", "3266.24", "", "35%", []ItemRow{{Name: diff, Amount: "-1758.76", Difference: true}}, DocCheckMismatch},
		{"not read", "3266.25", "", "", []ItemRow{{Name: diff, Amount: "-1758.75", Difference: true}}, DocCheckMismatch},
		{"over a hundred percent", "3266.25", "", "350%", []ItemRow{{Name: diff, Amount: "-1758.75", Difference: true}}, DocCheckMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Summarize([]AutoFile{doneFile("s1", "s1.pdf", receiptDocOf(receiptAnswer{IsDocument: true,
				DocType: DocTypeWaybill, Number: "29", Total: tc.total, VAT: tc.vat, Discount: tc.discount,
				Lines: []DocLine{{Name: "Файли 240", Quantity: "3", Amount: "225"},
					{Name: "Файли 80", Quantity: "300", Amount: "1800"}, {Name: "Файли 180", Quantity: "500", Amount: "3000"}}}, ""))})
			if got := s.Verdict["s1"].Check; got != tc.check {
				t.Errorf("check %q, want %q", got, tc.check)
			}
			var got []ItemRow
			for _, it := range s.Items[3:] {
				got = append(got, ItemRow{Name: it.Name, Quantity: it.Quantity, Amount: it.Amount, Difference: it.Difference})
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.added) {
				t.Errorf("added lines\n got %v\nwant %v", got, tc.added)
			}
			kop, _ := parseKop(tc.total)
			if want := formatKop(kop); fmt.Sprint(s.Totals) != fmt.Sprint([]CurrencyTotal{{"UAH", want}}) {
				t.Errorf("totals %v, want %s", s.Totals, want)
			}
		})
	}
}

func TestDuplicateBySellerMomentAndTotal(t *testing.T) {
	a := ReceiptDoc{Type: DocTypeReceipt, SellerName: "ТОВ «Кава Плюс»", DateTime: "2026-12-03T10:15", Total: "40.00"}
	b := a
	b.SellerName = "Кава Плюс"
	s := Summarize([]AutoFile{doneFile("a", "a.jpg", a), doneFile("b", "b.jpg", b)})
	if s.Verdict["b"].DuplicateOf != "a" || s.Totals[0].Amount != "40.00" {
		t.Errorf("%+v %v", s.Verdict, s.Totals)
	}
}

func TestSupplierWithSeveralSellers(t *testing.T) {
	a := Archive{Files: []AutoFile{
		doneFile("a", "a.jpg", ReceiptDoc{SellerCode: "11111111", Total: "1.00"}),
		doneFile("b", "b.jpg", ReceiptDoc{SellerCode: "22222222", Total: "2.00"}),
	}}
	if errs := archiveErrors(DraftFields{Operation: OperationSupplier}, a); len(errs) != 1 || errs[0].Message != "several_suppliers" {
		t.Errorf("supplier: %v", errs)
	}
	if errs := archiveErrors(DraftFields{Operation: OperationExpense}, a); len(errs) != 0 {
		t.Errorf("expense: %v", errs)
	}
	a.Files = a.Files[:1]
	if errs := archiveErrors(DraftFields{Operation: OperationSupplier}, a); len(errs) != 0 {
		t.Errorf("one seller: %v", errs)
	}
}

func TestParseKop(t *testing.T) {
	for in, want := range map[string]int64{"12": 1200, "1 234,50": 123450, "-15.00": -1500, "0.5": 50, "−3,10": -310} {
		if got, ok := parseKop(in); !ok || got != want {
			t.Errorf("%q: %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "abc", "1.234", "12.3.4", "-"} {
		if _, ok := parseKop(in); ok {
			t.Errorf("%q read", in)
		}
	}
	if formatKop(-1500) != "-15.00" || formatMilli(2500) != "2.500" {
		t.Error("format")
	}
}

func TestZipsToRemove(t *testing.T) {
	a := Archive{
		Zips: []ArchiveZip{{SHA256: "z1", Name: "a.zip", State: ZipDone, Laid: 2}, {SHA256: "z2", Name: "b.zip", State: ZipDone, Laid: 1},
			{SHA256: "z3", Name: "c.zip", State: ZipRefused}, {SHA256: "z4", Name: "d.zip", State: ZipDone, Laid: 1}},
		Files: []AutoFile{
			doneFile("f1", "1.jpg", ReceiptDoc{Total: "1.00"}), doneFile("f2", "2.jpg", ReceiptDoc{Total: "1.00"}),
			{SHA256: "f3", State: AutoDone, Doc: &ReceiptDoc{IsDocument: false}},
			doneFile("f4", "4.jpg", ReceiptDoc{Total: "1.00"}),
		},
		Skipped: []SkippedEntry{{ZipSHA256: "z1", Reason: SkipDuplicate}, {ZipSHA256: "z4", Reason: SkipBadType}},
	}
	a.Files[0].Zip, a.Files[1].Zip, a.Files[2].Zip, a.Files[3].Zip = "z1", "z1", "z2", "z4"
	if got := zipsToRemove(a); fmt.Sprint(got) != "[z1]" {
		t.Errorf("remove %v", got)
	}
}

// fakeReceipts reads a file by its bytes' hash.
type fakeReceipts struct {
	mu    sync.Mutex
	docs  map[string]ReceiptDoc
	calls int
	fail  map[string]error
}

func (f *fakeReceipts) Read(_ context.Context, data []byte, _, _ string) (ReceiptDoc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	sha := sha256Hex(data)
	if err := f.fail[sha]; err != nil {
		delete(f.fail, sha)
		return ReceiptDoc{}, err
	}
	if d, ok := f.docs[sha]; ok {
		return d, nil
	}
	return ReceiptDoc{IsDocument: true, Type: DocTypeReceipt, Currency: "UAH", Total: "10.00",
		Lines: []DocLine{{Name: "Товар " + sha[:6], Quantity: "1", Amount: "10.00"}}}, nil
}

// fakeAttach is 1C's /attachments: files by SHA-256, the list replaced.
type fakeAttach struct {
	mu      sync.Mutex
	calls   []AttachmentsBody
	files   map[string]bool
	items   []Item
	removed []string
	err     error
	// filesErr refuses a call that carries files or an archive to remove.
	filesErr error
}

func (f *fakeAttach) Attachments(_ context.Context, _ string, body AttachmentsBody) (AttachmentsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return AttachmentsResult{}, f.err
	}
	if f.filesErr != nil && (len(body.Files) > 0 || len(body.RemoveSHA256) > 0) {
		return AttachmentsResult{}, f.filesErr
	}
	f.calls = append(f.calls, body)
	if f.files == nil {
		f.files = map[string]bool{}
	}
	for _, p := range body.Files {
		data, _ := base64.StdEncoding.DecodeString(p.Data)
		f.files[sha256Hex(data)] = true
	}
	if body.Items != nil {
		f.items = body.Items
	}
	f.removed = append(f.removed, body.RemoveSHA256...)
	return AttachmentsResult{}, nil
}

func archiveService(t *testing.T) (*ArchiveService, *files.Repo, *fakeReceipts, *fakeAttach) {
	t.Helper()
	_, db := testRepo(t)
	repo := NewArchiveRepo(db)
	if err := repo.EnsureIndexes(context.Background()); err != nil {
		t.Fatal(err)
	}
	fr := files.NewRepo(db)
	reader := &fakeReceipts{docs: map[string]ReceiptDoc{}, fail: map[string]error{}}
	onec := &fakeAttach{}
	s := NewArchiveService(context.Background(), repo, fr, reader, nil, onec)
	return s, fr, reader, onec
}

// settle waits for the archive's background work to finish.
func settle(t *testing.T, s *ArchiveService, id string, done func(Archive) bool) Archive {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		a, err := s.store.Get(context.Background(), id)
		_, running := s.running.Load(id)
		if err == nil && !running && done(a) {
			return a
		}
		time.Sleep(20 * time.Millisecond)
	}
	a, _ := s.store.Get(context.Background(), id)
	t.Fatalf("archive did not settle: %+v", a)
	return a
}

func uploadDraftFile(t *testing.T, fr *files.Repo, draftID, name, mime string, data []byte) files.File {
	t.Helper()
	f := files.File{ID: "f" + uuid.NewString(), Name: name, MimeType: mime, SizeBytes: int64(len(data)), Data: data,
		UploadedBy: "author@x", UploadedAt: time.Now(), Scope: files.ScopePaymentRequestDraft, ScopeRef: draftID}
	if err := fr.Insert(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	f.Data = nil
	return f
}

func TestArchiveDraftToOneC(t *testing.T) {
	s, fr, reader, onec := archiveService(t)
	ctx := context.Background()
	draftID := uuid.NewString()
	manual := receiptPhoto(t, 99)
	uploadDraftFile(t, fr, draftID, "invoice.jpg", "image/jpeg", manual)
	var es []zipEntry
	for i := 1; i <= 30; i++ {
		es = append(es, zipEntry{name: fmt.Sprintf("IMG_%02d.jpg", i), data: receiptPhoto(t, i)})
	}
	// The same receipt twice: two files, counted once.
	dup := ReceiptDoc{IsDocument: true, Type: DocTypeReceipt, FiscalNumber: "1", Number: "5", Currency: "UAH",
		Total: "20.00", Lines: []DocLine{{Name: "Вода", Quantity: "2", Amount: "20.00"}}}
	reader.docs[sha256Hex(receiptPhoto(t, 1))] = dup
	reader.docs[sha256Hex(receiptPhoto(t, 2))] = dup
	es = append(es, zipEntry{name: "copy-of-invoice.jpg", data: manual})
	zipData := makeZip(t, es...)
	zf := uploadDraftFile(t, fr, draftID, "receipts.zip", files.MimeZip, zipData)

	s.DraftFileAdded(ctx, zf)
	a := settle(t, s, draftID, func(a Archive) bool { return len(a.Zips) == 1 && !a.Busy() })
	v := ViewOf(a)
	if v.Progress.Total != 31 || v.Progress.Done != 31 || len(v.Skipped) != 1 || v.Skipped[0].Reason != SkipDuplicate {
		t.Fatalf("progress %+v skipped %+v", v.Progress, v.Skipped)
	}
	// The attached invoice and 28 receipts of 10.00, and one receipt of 20.00
	// (its copy doesn't count).
	if fmt.Sprint(v.Totals) != fmt.Sprint([]CurrencyTotal{{"UAH", "310.00"}}) {
		t.Errorf("totals %v", v.Totals)
	}
	if got := v.draftAmount("UAH"); got != "310.00" {
		t.Errorf("amount %q", got)
	}
	if reader.calls != 31 {
		t.Errorf("model calls %d", reader.calls)
	}
	// The same archive again changes nothing.
	s.DraftFileAdded(ctx, zf)
	time.Sleep(100 * time.Millisecond)
	a = settle(t, s, draftID, func(a Archive) bool { return !a.Busy() })
	if len(a.Zips) != 1 || len(a.Files) != 31 {
		t.Fatalf("again: %d zips %d files", len(a.Zips), len(a.Files))
	}

	items, err := s.ItemsFor(ctx, draftID)
	if err != nil || len(items) != 30 {
		t.Fatalf("items %d %v", len(items), err)
	}

	// Sent: the files follow in parts of about 5 MB, then the archive goes —
	// its one skipped entry repeats a file the request has aside. The list
	// went with the PUT, so no items here.
	if err := s.Sent(ctx, draftID, "REF-1", true); err != nil {
		t.Fatal(err)
	}
	a = settle(t, s, draftID, func(a Archive) bool { return a.Delivery != nil && a.Delivery.State == DeliveryDone })
	if len(onec.files) != 30 {
		t.Errorf("1C got %d files", len(onec.files))
	}
	for _, c := range onec.calls {
		if c.Items != nil {
			t.Errorf("the list 1C took with the PUT is not sent again: %+v", c.Items)
		}
		for _, f := range c.Files {
			if f.Origin != OriginAuto || f.Kind != DocKindInvoice {
				t.Errorf("file %s: %s %s", f.Name, f.Origin, f.Kind)
			}
		}
	}
	if fmt.Sprint(onec.removed) != fmt.Sprint([]string{sha256Hex(zipData)}) {
		t.Errorf("removed %v", onec.removed)
	}

	// Delivered again (a lost answer): nothing is sent twice.
	calls := len(onec.calls)
	a.Delivery.State = DeliveryPending
	if err := s.store.Save(ctx, a); err != nil {
		t.Fatal(err)
	}
	s.kick(draftID)
	settle(t, s, draftID, func(a Archive) bool { return a.Delivery.State == DeliveryDone })
	for _, c := range onec.calls[calls:] {
		if len(c.Files) > 0 {
			t.Errorf("files sent again: %d", len(c.Files))
		}
	}

	// 1C lists the laid-out files without bytes: OpsCore has them.
	data, ok, err := s.AutoBlob(ctx, "REF-1", sha256Hex(receiptPhoto(t, 7)))
	if err != nil || !ok || !bytes.Equal(data, receiptPhoto(t, 7)) {
		t.Errorf("auto blob: %v %v", ok, err)
	}
}

func TestArchiveRetriesAFailedRead(t *testing.T) {
	s, fr, reader, _ := archiveService(t)
	ctx := context.Background()
	draftID := uuid.NewString()
	photo := receiptPhoto(t, 1)
	reader.fail[sha256Hex(photo)] = &errModelSkipped{code: "ai_disabled"}
	zf := uploadDraftFile(t, fr, draftID, "a.zip", files.MimeZip, makeZip(t, zipEntry{name: "a.jpg", data: photo}))
	s.DraftFileAdded(ctx, zf)
	a := settle(t, s, draftID, func(a Archive) bool { return len(a.Files) == 1 && !a.Busy() })
	if a.Files[0].State != AutoFailed || a.Files[0].Error != "ai_disabled" {
		t.Fatalf("%+v", a.Files[0])
	}
	if got := zipsToRemove(a); len(got) != 0 {
		t.Errorf("an archive with an unread file stays: %v", got)
	}
	if _, err := s.Retry(ctx, draftID); err != nil {
		t.Fatal(err)
	}
	a = settle(t, s, draftID, func(a Archive) bool { return !a.Busy() })
	if a.Files[0].State != AutoDone {
		t.Errorf("after retry: %+v", a.Files[0])
	}

	// Taking the archive off the draft takes its files along.
	if err := s.DraftFileRemoved(ctx, draftID, zf.ID); err != nil {
		t.Fatal(err)
	}
	a, _ = s.store.Get(ctx, draftID)
	left, _ := fr.ListByScope(ctx, files.ScopePaymentRequestAuto, draftID)
	if len(a.Zips) != 0 || len(a.Files) != 0 || len(left) != 0 {
		t.Errorf("left %d zips, %d files, %d blobs", len(a.Zips), len(a.Files), len(left))
	}
}

func TestArchiveFromOneCKeepsTheAmount(t *testing.T) {
	s, _, _, onec := archiveService(t)
	ctx := context.Background()
	zipData := makeZip(t, zipEntry{name: "a.jpg", data: receiptPhoto(t, 1)}, zipEntry{name: "b.jpg", data: receiptPhoto(t, 2)})
	s.FromOneC(ctx, "REF-2", []DraftFile{{Name: "invoice.pdf", Data: docPDF}, {Name: "чеки.zip", Data: zipData}})
	id := oneCArchiveID("REF-2")
	a := settle(t, s, id, func(a Archive) bool {
		return len(a.Zips) == 1 && !a.Busy() && a.Delivery != nil && a.Delivery.State == DeliveryDone
	})
	if !a.FromOneC || a.Actor != archiveActor || len(onec.files) != 2 || len(onec.items) != 2 {
		t.Fatalf("archive %+v, 1C files %d items %d", a.Zips, len(onec.files), len(onec.items))
	}
	for _, c := range onec.calls {
		raw, _ := json.Marshal(c)
		if strings.Contains(string(raw), `"amount":"20.00"`) || strings.Contains(string(raw), `"sum"`) {
			t.Errorf("the request's amount is not 1C's to change here: %s", raw)
		}
	}
	// Seen again (the page, the check): nothing new is unpacked.
	s.FromOneC(ctx, "REF-2", []DraftFile{{Name: "чеки.zip", Data: zipData},
		{Name: "a.jpg", Origin: OriginAuto, SHA256: sha256Hex(receiptPhoto(t, 1))}})
	time.Sleep(100 * time.Millisecond)
	a = settle(t, s, id, func(a Archive) bool { return !a.Busy() })
	if len(a.Zips) != 1 || len(a.Files) != 2 {
		t.Errorf("again: %d zips %d files", len(a.Zips), len(a.Files))
	}
}

func TestArchiveDeliveryRefusedBy1C(t *testing.T) {
	s, fr, _, onec := archiveService(t)
	ctx := context.Background()
	draftID := uuid.NewString()
	zf := uploadDraftFile(t, fr, draftID, "a.zip", files.MimeZip, makeZip(t, zipEntry{name: "a.jpg", data: receiptPhoto(t, 1)}))
	s.DraftFileAdded(ctx, zf)
	settle(t, s, draftID, func(a Archive) bool { return len(a.Files) == 1 && !a.Busy() })
	onec.err = &OneCError{Status: 409, Code: "STATUS_CHANGED", Message: "status"}
	if err := s.Sent(ctx, draftID, "REF-3", true); err != nil {
		t.Fatal(err)
	}
	a := settle(t, s, draftID, func(a Archive) bool { return a.Delivery != nil && a.Delivery.State != DeliveryPending })
	if a.Delivery.State != DeliveryRefused || a.Delivery.Error != "STATUS_CHANGED" {
		t.Errorf("%+v", a.Delivery)
	}
}

func TestSenderPayloadCarriesItems(t *testing.T) {
	d := Draft{ID: "d1", EmployeeRef: "e", DraftFields: DraftFields{Operation: OperationExpense, Amount: "1.00"}}
	s := NewSender(nil, nil, nil, time.Minute)
	p, err := s.payload(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "items") {
		t.Errorf("a draft without an archive hashes as before: %s", raw)
	}
	s.WithArchives(fixedItems{{Name: "Вода", Quantity: "2.000", Amount: "20.00", Currency: "UAH", FileSHA256: "ab"}})
	p, _ = s.payload(context.Background(), d)
	raw, _ = json.Marshal(p)
	if !strings.Contains(string(raw), `"items":[{"name":"Вода","quantity":"2.000","amount":"20.00","currency":"UAH","file_sha256":"ab"}]`) {
		t.Errorf("payload %s", raw)
	}
}

type fixedItems []Item

func (f fixedItems) ItemsFor(context.Context, string) ([]Item, error) { return f, nil }
func (f fixedItems) Sent(context.Context, string, string, bool) error { return nil }

type fakeArchives struct {
	blobs map[string][]byte
	seen  [][]DraftFile
}

func (f *fakeArchives) AutoBlob(_ context.Context, _, sha string) ([]byte, bool, error) {
	b, ok := f.blobs[sha]
	return b, ok, nil
}

func (f *fakeArchives) FromOneC(_ context.Context, _ string, got []DraftFile) {
	f.seen = append(f.seen, got)
}

func TestDocCacheFillsLaidOutFiles(t *testing.T) {
	photo := receiptPhoto(t, 1)
	m := newMemDocs()
	arch := &fakeArchives{blobs: map[string][]byte{sha256Hex(photo): photo}}
	c := NewDocCache(m, m, &fakeDocument{files: []DraftFile{
		{Name: "invoice.pdf", Data: docPDF},
		{Name: "a.jpg", Origin: OriginAuto, SHA256: sha256Hex(photo)},
		{Name: "gone.jpg", Origin: OriginAuto, SHA256: strings.Repeat("0", 64)},
	}}).WithArchives(arch)
	got, err := c.Files(context.Background(), Request{Ref: "r1", ChangedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 2 || got.Files[1].Origin != OriginAuto || got.Files[1].Mime != "image/jpeg" || len(arch.seen) != 1 {
		t.Errorf("%+v", got.Files)
	}
	if fs := invoiceFiles([]DraftFile{{Name: "a"}, {Name: "b", Origin: OriginAuto}}); len(fs) != 1 {
		t.Errorf("the check reads no laid-out file: %v", fs)
	}
}

func TestDraftAmountByTheArchives(t *testing.T) {
	v := ArchiveView{Totals: []CurrencyTotal{{"UAH", "300.00"}}}
	for cur, want := range map[string]string{"": "300.00", "грн": "300.00", "UAH": "300.00", "EUR": ""} {
		if got := v.draftAmount(cur); got != want {
			t.Errorf("%q: %q, want %q", cur, got, want)
		}
	}
	busy := v
	busy.Busy = true
	two := ArchiveView{Totals: []CurrencyTotal{{"UAH", "1.00"}, {"EUR", "1.00"}}}
	oneC := v
	oneC.FromOneC = true
	for _, x := range []ArchiveView{busy, two, oneC} {
		if got := x.draftAmount("UAH"); got != "" {
			t.Errorf("%+v: %q", x, got)
		}
	}
}
