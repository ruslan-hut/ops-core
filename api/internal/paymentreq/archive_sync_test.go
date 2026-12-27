package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/files"
)

func pdfFile(n int) []byte { return fmt.Appendf(nil, "%%PDF-1.4 document %d\n", n) }

func listDone(a Archive) bool { return a.List != nil && a.List.State == DeliveryDone && !a.Busy() }

func syncNow(t *testing.T, s *ArchiveService, ref string, got ...DraftFile) {
	t.Helper()
	if err := s.Sync(context.Background(), ref, got, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}

func itemNames(items []Item) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Name)
	}
	slices.Sort(out)
	return out
}

func lineOf(name, amount string) ReceiptDoc {
	return ReceiptDoc{IsDocument: true, Type: DocTypeInvoice, Currency: "UAH", Total: amount,
		Lines: []DocLine{{Name: name, Quantity: "1", Amount: amount}}}
}

func TestListOfADraftWithoutAnArchive(t *testing.T) {
	s, fr, reader, onec := archiveService(t)
	ctx := context.Background()
	draftID := uuid.NewString()
	reader.docs[sha256Hex(docPDF)] = lineOf("Папір", "100.00")
	f := uploadDraftFile(t, fr, draftID, "invoice.pdf", "application/pdf", docPDF)
	s.DraftFileAdded(ctx, f)
	a := settle(t, s, draftID, func(a Archive) bool { return len(a.Files) == 1 && !a.Busy() })
	v := ViewOf(a)
	if v.Files[0].Origin != OriginManual || len(v.Items) != 1 || len(v.Zips) != 0 {
		t.Fatalf("view %+v", v)
	}
	if got := v.draftAmount("UAH"); got != "" {
		t.Errorf("the amount of a plain invoice is the parser's, not %q", got)
	}
	if items, err := s.ItemsFor(ctx, draftID); err != nil || items != nil {
		t.Errorf("the PUT carries no list: %v %v", items, err)
	}
	if err := s.Sent(ctx, draftID, "REF-A", true); err != nil {
		t.Fatal(err)
	}
	a = settle(t, s, draftID, listDone)
	if fmt.Sprint(itemNames(onec.items)) != "[Папір]" || len(onec.files) != 0 || len(onec.calls) != 1 || a.Delivery != nil {
		t.Errorf("1C got %v, %d files, %d calls", onec.items, len(onec.files), len(onec.calls))
	}

	// 1C pushes the request back with the same file: nothing is read or sent.
	syncNow(t, s, "REF-A", DraftFile{Name: "invoice.pdf", Data: docPDF})
	a = settle(t, s, draftID, listDone)
	if reader.calls != 1 || len(onec.calls) != 1 || len(a.Files) != 1 {
		t.Errorf("reads %d, calls %d, files %d", reader.calls, len(onec.calls), len(a.Files))
	}
	// The draft's own file is not this package's to delete.
	syncNow(t, s, "REF-A")
	settle(t, s, draftID, func(a Archive) bool { return listDone(a) && len(a.Files) == 0 })
	if left, _ := fr.ListByScope(ctx, files.ScopePaymentRequestDraft, draftID); len(left) != 1 {
		t.Errorf("the draft has %d files", len(left))
	}
}

func TestListFollowsTheFilesIn1C(t *testing.T) {
	s, fr, reader, onec := archiveService(t)
	ctx := context.Background()
	for i, name := range []string{"Папір", "Ручки", "Скоби"} {
		reader.docs[sha256Hex(pdfFile(i))] = lineOf(name, "10.00")
	}
	file := func(n int) DraftFile { return DraftFile{Name: fmt.Sprintf("%d.pdf", n), Data: pdfFile(n)} }
	id := oneCArchiveID("REF-B")
	steps := []struct {
		name  string
		got   []DraftFile
		items string
		reads int
		calls int
	}{
		{"one file", []DraftFile{file(0)}, "[Папір]", 1, 1},
		{"pushed again", []DraftFile{file(0)}, "[Папір]", 1, 1},
		{"attached twice", []DraftFile{file(0), {Name: "copy.pdf", Data: pdfFile(0)}}, "[Папір]", 1, 1},
		{"another added", []DraftFile{file(0), file(1)}, "[Папір Ручки]", 2, 2},
		{"one replaced", []DraftFile{file(2), file(1)}, "[Ручки Скоби]", 3, 3},
		{"the first is back", []DraftFile{file(0), file(1)}, "[Папір Ручки]", 3, 4},
		{"marked a payment instruction", []DraftFile{file(0), {Name: "1.pdf", Data: pdfFile(1), Kind: DocKindPayment}}, "[Папір]", 3, 5},
		{"all removed", nil, "[]", 3, 6},
	}
	for _, step := range steps {
		syncNow(t, s, "REF-B", step.got...)
		a := settle(t, s, id, listDone)
		if got := fmt.Sprint(itemNames(onec.items)); got != step.items || reader.calls != step.reads || len(onec.calls) != step.calls {
			t.Fatalf("%s: items %s, %d reads, %d calls; want %s, %d, %d", step.name, got, reader.calls, len(onec.calls),
				step.items, step.reads, step.calls)
		}
		if v := ViewOf(a); !v.FromOneC || v.draftAmount("UAH") != "" {
			t.Errorf("%s: a request made in 1C keeps its amount: %+v", step.name, v)
		}
	}
	for _, c := range onec.calls {
		raw, _ := json.Marshal(c)
		var body map[string]json.RawMessage
		_ = json.Unmarshal(raw, &body)
		if len(body) != 1 || body["items"] == nil {
			t.Errorf("only the list goes, alone: %s", raw)
		}
	}
	// The copies kept for the reading are gone with it.
	if left, _ := fr.ListByScope(ctx, files.ScopePaymentRequestAuto, id); len(left) != 0 {
		t.Errorf("%d blobs left", len(left))
	}
	// The same bytes in another request are not read again either.
	syncNow(t, s, "REF-C", file(0))
	settle(t, s, oneCArchiveID("REF-C"), listDone)
	if reader.calls != 3 {
		t.Errorf("reads %d", reader.calls)
	}
}

func TestListOfArchiveAndAttachedFile(t *testing.T) {
	s, _, reader, onec := archiveService(t)
	photo, transfer := receiptPhoto(t, 1), receiptPhoto(t, 2)
	reader.docs[sha256Hex(docPDF)] = lineOf("Папір", "100.00")
	reader.docs[sha256Hex(photo)] = lineOf("Кава", "50.00")
	reader.docs[sha256Hex(transfer)] = ReceiptDoc{IsDocument: true, Type: DocTypePayment, Currency: "UAH", Total: "150.00"}
	zipData := makeZip(t, zipEntry{name: "a.jpg", data: photo}, zipEntry{name: "transfer.jpg", data: transfer})
	syncNow(t, s, "REF-D", DraftFile{Name: "invoice.pdf", Data: docPDF}, DraftFile{Name: "docs.zip", Data: zipData})
	id := oneCArchiveID("REF-D")
	a := settle(t, s, id, func(a Archive) bool {
		return listDone(a) && a.Delivery != nil && a.Delivery.State == DeliveryDone
	})
	if got := fmt.Sprint(itemNames(onec.items)); got != "[Кава Папір]" {
		t.Errorf("items %s", got)
	}
	if len(onec.files) != 2 || onec.files[sha256Hex(docPDF)] || fmt.Sprint(onec.removed) != fmt.Sprint([]string{sha256Hex(zipData)}) {
		t.Errorf("1C got files %v, removed %v", onec.files, onec.removed)
	}
	for _, c := range onec.calls {
		if c.Items != nil && (len(c.Files) > 0 || len(c.RemoveSHA256) > 0) {
			t.Errorf("the list goes apart from the files")
		}
	}
	// 1C dropped the archive and lists what was laid out of it.
	reads, calls := reader.calls, len(onec.calls)
	auto := func(b []byte, name string) DraftFile {
		return DraftFile{Name: name, Origin: OriginAuto, SHA256: sha256Hex(b), Kind: DocKindInvoice}
	}
	listed := []DraftFile{{Name: "invoice.pdf", Data: docPDF}, auto(photo, "a.jpg"), auto(transfer, "transfer.jpg")}
	syncNow(t, s, "REF-D", listed...)
	a = settle(t, s, id, listDone)
	if len(a.Files) != 3 || len(a.Zips) != 1 || reader.calls != reads || len(onec.calls) != calls {
		t.Errorf("files %d zips %d reads %d calls %d", len(a.Files), len(a.Zips), reader.calls-reads, len(onec.calls)-calls)
	}
	// An answer fetched before the delivery says nothing about it.
	err := s.Sync(context.Background(), "REF-D", listed[:1], a.FilesSentAt.Add(-time.Second))
	if !errors.Is(err, errStaleSnapshot) {
		t.Errorf("stale: %v", err)
	}
	// A laid-out file deleted in 1C leaves the list.
	syncNow(t, s, "REF-D", listed[0], listed[2])
	settle(t, s, id, func(a Archive) bool { return listDone(a) && len(a.Files) == 2 })
	if got := fmt.Sprint(itemNames(onec.items)); got != "[Папір]" {
		t.Errorf("after the removal: %s", got)
	}
}

func TestListDeliveredWhenTheFilesAreRefused(t *testing.T) {
	s, _, _, onec := archiveService(t)
	onec.filesErr = &OneCError{Status: 409, Code: "STATUS_CHANGED", Message: "status"}
	syncNow(t, s, "REF-E", DraftFile{Name: "docs.zip", Data: makeZip(t, zipEntry{name: "a.jpg", data: receiptPhoto(t, 1)})})
	a := settle(t, s, oneCArchiveID("REF-E"), listDone)
	if a.Delivery.State != DeliveryRefused || a.Delivery.Error != "STATUS_CHANGED" || len(onec.items) != 1 {
		t.Errorf("delivery %+v, items %v", a.Delivery, onec.items)
	}
}

func TestListWaitsOutALockedRequest(t *testing.T) {
	s, _, reader, onec := archiveService(t)
	onec.err = unavailable(ReasonBusy, errors.New("status 409"))
	syncNow(t, s, "REF-F", DraftFile{Name: "a.pdf", Data: docPDF})
	id := oneCArchiveID("REF-F")
	a := settle(t, s, id, func(a Archive) bool { return a.List != nil && a.List.NextAt != nil })
	if a.List.State != DeliveryPending || a.List.Error != ReasonBusy {
		t.Fatalf("%+v", a.List)
	}
	onec.err = nil
	s.kick(id)
	if a = settle(t, s, id, func(Archive) bool { return true }); a.List.State != DeliveryPending {
		t.Errorf("tried before its time: %+v", a.List)
	}
	s.now = func() time.Time { return time.Now().UTC().Add(time.Hour) }
	if ids, err := s.store.Due(context.Background()); err != nil || !slices.Contains(ids, id) {
		t.Fatalf("due %v %v", ids, err)
	}
	s.kick(id)
	settle(t, s, id, listDone)
	if len(onec.items) != 1 || reader.calls != 1 {
		t.Errorf("items %v, reads %d", onec.items, reader.calls)
	}
}

func TestDraftResumesACutUnpacking(t *testing.T) {
	s, fr, _, _ := archiveService(t)
	ctx := context.Background()
	draftID := uuid.NewString()
	data := makeZip(t, zipEntry{name: "a.jpg", data: receiptPhoto(t, 1)})
	zf := uploadDraftFile(t, fr, draftID, "a.zip", files.MimeZip, data)
	if err := s.store.Save(ctx, Archive{ID: draftID, DraftID: draftID, Actor: "author@x", Files: []AutoFile{},
		Zips: []ArchiveZip{{SHA256: sha256Hex(data), Name: "a.zip", FileID: zf.ID, State: ZipUnpacking}}}); err != nil {
		t.Fatal(err)
	}
	s.SyncDraft(ctx, draftID)
	a := settle(t, s, draftID, func(a Archive) bool { return !a.Busy() && len(a.Files) == 1 })
	if len(a.Zips) != 1 || a.Zips[0].State != ZipDone {
		t.Errorf("%+v", a.Zips)
	}
}

func TestSentDropsTheRequestsOwnTwin(t *testing.T) {
	s, fr, _, _ := archiveService(t)
	ctx := context.Background()
	// 1C's push is read before its answer to the PUT comes back.
	syncNow(t, s, "REF-G", DraftFile{Name: "a.pdf", Data: docPDF})
	twin := oneCArchiveID("REF-G")
	settle(t, s, twin, listDone)
	draftID := uuid.NewString()
	s.DraftFileAdded(ctx, uploadDraftFile(t, fr, draftID, "a.pdf", "application/pdf", docPDF))
	settle(t, s, draftID, func(a Archive) bool { return len(a.Files) == 1 && !a.Busy() })
	if err := s.Sent(ctx, draftID, "REF-G", true); err != nil {
		t.Fatal(err)
	}
	settle(t, s, draftID, listDone)
	if _, err := s.store.Get(ctx, twin); !errors.Is(err, ErrArchiveNotFound) {
		t.Errorf("twin: %v", err)
	}
	if a, err := s.ByRef(ctx, "REF-G"); err != nil || a.ID != draftID {
		t.Errorf("by ref %s %v", a.ID, err)
	}
}

func TestSummarizeOnePurchaseOnce(t *testing.T) {
	lines := []DocLine{{Name: "Папір", Quantity: "1", Amount: "60.00"}, {Name: "Ручки", Quantity: "4", Amount: "40.00"}}
	doc := func(typ, number, date string, change func(d *ReceiptDoc)) ReceiptDoc {
		d := ReceiptDoc{Type: typ, SellerCode: "12345678", SellerName: "ТОВ «Канцтовари»", Number: number, DateTime: date, Total: "100.00", Lines: lines}
		if change != nil {
			change(&d)
		}
		return d
	}
	invoice := doc(DocTypeInvoice, "17", "2026-12-01", nil)
	for _, c := range []struct {
		name  string
		docs  []ReceiptDoc
		total string
	}{
		{"invoice and its waybill", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2026-12-10", nil)}, "100.00"},
		{"the waybill first", []ReceiptDoc{doc(DocTypeWaybill, "204", "2026-12-10", nil), invoice}, "100.00"},
		{"goods named otherwise, same sums", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2026-12-10", func(d *ReceiptDoc) {
			d.Lines = []DocLine{{Name: "Ручка кулькова", Amount: "40.00"}, {Name: "Папір А4", Amount: "60.00"}}
		})}, "100.00"},
		{"seller by name", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2026-12-10", func(d *ReceiptDoc) {
			d.SellerCode, d.SellerName = "", "Канцтовари"
		})}, "100.00"},
		{"no lines on the waybill", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "", func(d *ReceiptDoc) { d.Lines = nil })}, "100.00"},
		{"the invoice twice, one undated", []ReceiptDoc{invoice, doc(DocTypeInvoice, "17", "", nil)}, "100.00"},
		{"invoice, waybill and its photo", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2026-12-10", nil),
			doc(DocTypeWaybill, "204", "", nil)}, "100.00"},
		{"one invoice takes one waybill", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2026-12-10", nil),
			doc(DocTypeWaybill, "205", "2026-12-20", nil)}, "200.00"},
		{"another seller", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2026-12-10", func(d *ReceiptDoc) { d.SellerCode = "87654321" })}, "200.00"},
		{"another total", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2026-12-10", func(d *ReceiptDoc) {
			d.Total, d.Lines = "60.00", lines[:1]
		})}, "160.00"},
		{"other goods of the same total", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2026-12-10", func(d *ReceiptDoc) {
			d.Lines = []DocLine{{Name: "Стілець", Amount: "100.00"}}
		})}, "200.00"},
		{"months apart", []ReceiptDoc{invoice, doc(DocTypeWaybill, "204", "2027-03-10", nil)}, "200.00"},
		{"two invoices of one total", []ReceiptDoc{invoice, doc(DocTypeInvoice, "18", "2026-12-10", nil)}, "200.00"},
		{"payment instruction", []ReceiptDoc{invoice, doc(DocTypePayment, "9", "2026-12-02", func(d *ReceiptDoc) { d.Lines = nil })}, "100.00"},
	} {
		var fs []AutoFile
		for i, d := range c.docs {
			fs = append(fs, doneFile(fmt.Sprintf("s%d", i), fmt.Sprintf("%d.pdf", i), d))
		}
		if s := Summarize(fs); len(s.Totals) != 1 || s.Totals[0].Amount != c.total {
			t.Errorf("%s: %v, want %s", c.name, s.Totals, c.total)
		}
	}
	// A laid-out file 1C has as a payment instruction, whatever it reads as.
	f := doneFile("s0", "a.pdf", invoice)
	f.Payment = true
	if s := Summarize([]AutoFile{f}); len(s.Items) != 0 {
		t.Errorf("payment: %v", s.Items)
	}
}

func TestUpsertMarksTheFilesToRead(t *testing.T) {
	r, db := testRepo(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	later := time.Now().UTC().Add(time.Minute)
	push := func(ref, status string, changed time.Time) {
		t.Helper()
		if _, err := r.Upsert(ctx, Request{Ref: ref, Number: ref, Date: changed, Status: status, ChangedAt: changed, SyncedAt: start}); err != nil {
			t.Fatal(err)
		}
	}
	due := func() map[string]FilesDue {
		t.Helper()
		rows, err := r.FilesDue(ctx, later, 100)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]FilesDue{}
		for _, d := range rows {
			out[d.Ref] = d
		}
		return out
	}

	push("before", "Подготовка", start)
	if len(due()) != 0 {
		t.Fatal("nothing is marked until the scan is on")
	}
	if err := r.StartFileScan(ctx, start); err != nil {
		t.Fatal(err)
	}
	// A restart keeps the first start.
	again := NewRepo(db, nil)
	if err := again.StartFileScan(ctx, start.AddDate(0, 1, 0)); err != nil || !again.scanSince.Equal(r.scanSince) {
		t.Fatalf("since %v, want %v (%v)", again.scanSince, r.scanSince, err)
	}

	// The whole base pushed again after the release: rows known at the same
	// ДатаИзменения, and old ones the mirror did not have.
	push("before", "Подготовка", start)
	push("old", "Оплачено", start.AddDate(0, -2, 0))
	if got := due(); len(got) != 0 {
		t.Fatalf("a repeated push marks %v", got)
	}
	push("new", "Подготовка", start.Add(time.Hour))
	push("before", "Подготовка", start.Add(time.Hour))
	got := due()
	if len(got) != 2 || !got["new"].Active {
		t.Fatalf("marked %v", got)
	}

	// Put off, then changed meanwhile: the older outcome does not take the new
	// mark off.
	if err := r.FilesRetry(ctx, got["new"], later.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if d := due()["new"]; d.Tries != 1 {
		t.Errorf("tries %d", d.Tries)
	}
	if err := r.FilesDone(ctx, got["new"]); err != nil {
		t.Fatal(err)
	}
	if _, ok := due()["new"]; !ok {
		t.Error("a stale outcome took the mark off")
	}
	for _, d := range due() {
		if err := r.FilesDone(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	// Only the status moved, with a new ДатаИзменения: one look, no more.
	push("new", "ПринятоКОплате", start.Add(2*time.Hour))
	push("new", "ПринятоКОплате", start.Add(2*time.Hour))
	if got := due(); len(got) != 1 {
		t.Errorf("marked %v", got)
	}
	var row bson.M
	if err := db.Collection("payment_requests").FindOne(ctx, bson.M{"_id": "old"}).Decode(&row); err != nil {
		t.Fatal(err)
	}
	if _, ok := row["files_due"]; ok {
		t.Error("an unmarked row carries the field")
	}
}

type fakeDue struct {
	rows    []FilesDue
	done    []string
	retried map[string]time.Time
}

func (f *fakeDue) FilesDue(context.Context, time.Time, int64) ([]FilesDue, error) { return f.rows, nil }
func (f *fakeDue) FilesDone(_ context.Context, d FilesDue) error {
	f.done = append(f.done, d.Ref)
	return nil
}
func (f *fakeDue) FilesRetry(_ context.Context, d FilesDue, at time.Time) error {
	f.retried[d.Ref] = at
	return nil
}

type fakeSync struct {
	err  error
	refs []string
}

func (f *fakeSync) Sync(_ context.Context, ref string, _ []DraftFile, _ time.Time) error {
	f.refs = append(f.refs, ref)
	return f.err
}

func TestFileScanner(t *testing.T) {
	for _, c := range []struct {
		name          string
		row           FilesDue
		docErr, sync  error
		done, retried int
	}{
		{"read", FilesDue{Active: true}, nil, nil, 2, 0},
		{"deleted in 1C", FilesDue{}, errors.New("not asked"), nil, 2, 0},
		{"1C does not know it", FilesDue{Active: true}, &OneCError{Status: 404, Code: "NOT_FOUND"}, nil, 2, 0},
		{"too large", FilesDue{Active: true}, fmt.Errorf("%w: x", ErrOneCTooLarge), nil, 2, 0},
		{"open in 1C", FilesDue{Active: true}, unavailable(ReasonBusy, errors.New("409")), nil, 0, 2},
		{"1C down: the pass stops", FilesDue{Active: true}, unavailable(ReasonUnreachable, errors.New("dial")), nil, 0, 1},
		{"gateway", FilesDue{Active: true}, &OneCError{Status: 404, Code: codeGateway}, nil, 0, 2},
		{"read before our delivery", FilesDue{Active: true}, nil, errStaleSnapshot, 0, 2},
		{"out of tries", FilesDue{Active: true, Tries: maxFileTries - 1}, nil, errors.New("store"), 2, 0},
	} {
		a, b := c.row, c.row
		a.Ref, b.Ref = "a", "b"
		store := &fakeDue{rows: []FilesDue{a, b}, retried: map[string]time.Time{}}
		list := &fakeSync{err: c.sync}
		NewFileScanner(store, &fakeDocument{err: c.docErr}, list).Drain(context.Background())
		if len(store.done) != c.done || len(store.retried) != c.retried {
			t.Errorf("%s: done %v, retried %v", c.name, store.done, store.retried)
		}
		if !c.row.Active && len(list.refs) != 0 {
			t.Errorf("%s: read %v", c.name, list.refs)
		}
	}
}
