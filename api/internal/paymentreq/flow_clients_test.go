package paymentreq

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestBankClient(t *testing.T) {
	var got BankPaymentRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&got)
			if got.Version == 2 {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"success":false,"status_message":"older payment live","error_code":"payment_already_prepared"}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"data":{"request_id":"r1","version":1,"stage":"prepared","bank_payment_id":"p1","bank_state":"DRAFT","prepared_at":"2026-12-06T10:00:00Z"}}`))
		case r.URL.Query().Get("version") == "9":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"status_message":"no","error_code":"payment_not_found"}`))
		default:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`<html>bad gateway</html>`))
		}
	}))
	defer srv.Close()
	c := NewBankClient(srv.URL, "k", time.Second)
	ctx := context.Background()

	p, err := c.Prepare(ctx, BankPaymentRequest{RequestID: "r1", Version: 1, Amount: 100})
	if err != nil || p.BankPaymentID != "p1" || p.BankState != "DRAFT" || p.PreparedAt == nil || got.Amount != 100 {
		t.Fatalf("prepare %+v %v", p, err)
	}
	_, err = c.Prepare(ctx, BankPaymentRequest{RequestID: "r1", Version: 2})
	var be *BankError
	if !errors.As(err, &be) || be.Code != BankAlreadyPrepared || !be.Retryable() {
		t.Fatalf("already prepared %v", err)
	}
	_, err = c.Payment(ctx, "r1", 9)
	if !errors.As(err, &be) || be.Code != BankNotFound || be.Retryable() {
		t.Fatalf("not found %v", err)
	}
	_, err = c.Payment(ctx, "r1", 1)
	if !errors.As(err, &be) || be.Code != BankUnavailable || !be.Retryable() {
		t.Fatalf("gateway %v", err)
	}
	if _, err := NewBankClient("", "", 0).Prepare(ctx, BankPaymentRequest{}); !errors.As(err, &be) || be.Code != BankDisabled {
		t.Fatalf("disabled %v", err)
	}
}

func TestOneCReviewCalls(t *testing.T) {
	var rework ReworkBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/requests/ok/document":
			_, _ = w.Write([]byte(`{"ref":"ok","files":[{"name":"a.pdf","data":"` + base64.StdEncoding.EncodeToString([]byte("%PDF")) + `","source":"files"}]}`))
		case "/requests/ok/rework":
			_ = json.NewDecoder(r.Body).Decode(&rework)
			_, _ = w.Write([]byte(`{"number":"1","status":"Доработка","status_comment":"c","changed":true}`))
		case "/requests/moved/rework":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"x","error_code":"STATUS_CHANGED","fields":[],"status":"Утверждено"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewOneCClient(srv.URL, "u", "p", time.Second)
	ctx := context.Background()

	files, err := c.Document(ctx, "ok")
	if err != nil || len(files) != 1 || string(files[0].Data) != "%PDF" {
		t.Fatalf("document %+v %v", files, err)
	}
	res, err := c.Rework(ctx, "ok", ReworkBody{Comment: "c", Actor: "OpsCore", Discrepancies: []Discrepancy{{Field: FieldAmount}}})
	if err != nil || res.Status != StatusRework || rework.Comment != "c" || len(rework.Discrepancies) != 1 {
		t.Fatalf("rework %+v %v %+v", res, err, rework)
	}

	// 409 is the one conflict that is final: the request moved in 1C.
	_, err = c.Rework(ctx, "moved", ReworkBody{Comment: "c"})
	var oe *OneCError
	if !errors.As(err, &oe) || oe.Code != "STATUS_CHANGED" || errors.Is(err, ErrOneCUnavailable) {
		t.Fatalf("409 %v", err)
	}
	// The method not there yet: a plain 404 from the publication.
	_, err = c.Rework(ctx, "old", ReworkBody{Comment: "c"})
	if !errors.As(err, &oe) || oe.Status != http.StatusNotFound {
		t.Fatalf("404 %v", err)
	}
}

func TestFlowRepo(t *testing.T) {
	_, db := testRepo(t)
	r := NewFlowRepo(db)
	ctx := context.Background()
	if err := r.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)

	if _, err := r.Claim(ctx, now, time.Minute); !errors.Is(err, errNoFlow) {
		t.Fatalf("empty claim %v", err)
	}
	if err := r.Save(ctx, Flow{Ref: "a", Stage: StageCheck, Version: 1, NextAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(ctx, Flow{Ref: "b", Stage: StageIdle, Version: 1}); err != nil {
		t.Fatal(err)
	}
	f, err := r.Claim(ctx, now, time.Minute)
	if err != nil || f.Ref != "a" {
		t.Fatalf("claim %+v %v", f, err)
	}
	if _, err := r.Claim(ctx, now, time.Minute); !errors.Is(err, errNoFlow) {
		t.Fatalf("leased flow claimed twice: %v", err)
	}
	if f, err := r.Claim(ctx, now.Add(2*time.Minute), time.Minute); err != nil || f.Ref != "a" {
		t.Fatalf("expired lease not reclaimed %v", err)
	}
	f.Stage = StageIdle
	if err := r.Save(ctx, f); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Claim(ctx, now.Add(time.Hour), time.Minute); !errors.Is(err, errNoFlow) {
		t.Fatalf("idle claimed %v", err)
	}

	for i, k := range []string{EventStatus, EventCheck, EventReturned} {
		if err := r.Record(ctx, Event{Ref: "a", At: now.Add(time.Duration(i) * time.Second), Kind: k, Actor: ActorOpsCore,
			Discrepancies: []Discrepancy{{Field: FieldIBAN, Request: reviewIBAN, Document: reviewIBANOther}}}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := r.History(ctx, "a")
	if err != nil || len(events) != 3 || events[0].Kind != EventStatus || events[2].Kind != EventReturned {
		t.Fatalf("history %+v %v", events, err)
	}
	if got, err := r.Get(ctx, "a"); err != nil || got.Stage != StageIdle || got.Version != 1 {
		t.Fatalf("get %+v %v", got, err)
	}
}

func TestDropNoAccess(t *testing.T) {
	_, db := testRepo(t)
	r := NewFlowRepo(db)
	ctx := context.Background()
	noAccess := Remark{Field: FieldSender, Request: senderIBAN, Code: SenderNoAccess}
	noAccessItem := CheckItem{Field: FieldSender, State: ItemDiffer, Request: senderIBAN, Code: SenderNoAccess}
	amount := Remark{Field: FieldAmount, Request: "1", Document: "2"}
	amountItem := CheckItem{Field: FieldAmount, State: ItemDiffer, Request: "1", Document: "2"}
	noIBAN := Remark{Field: FieldSender, Code: "no_iban"}
	at := time.Now().UTC().Truncate(time.Millisecond)
	for _, f := range []Flow{
		{Ref: "only", Remarks: []Remark{noAccess}, Items: []CheckItem{{Field: FieldAmount, State: ItemOK}, noAccessItem}, HasRemarks: true},
		{Ref: "both", Remarks: []Remark{amount, noAccess}, Items: []CheckItem{amountItem, noAccessItem}, HasRemarks: true},
		{Ref: "legacy", Remarks: []Remark{noAccess}, HasRemarks: true},
		{Ref: "other", Remarks: []Remark{noIBAN}, HasRemarks: true},
		{Ref: "clean", Items: []CheckItem{{Field: FieldSender, State: ItemOK}}},
	} {
		f.Stage, f.Version, f.UpdatedAt = StageIdle, 1, at
		if err := r.Save(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	for pass, want := range []int64{3, 0} {
		if n, err := r.DropNoAccess(ctx); err != nil || n != want {
			t.Fatalf("pass %d changed %d %v, want %d", pass, n, err, want)
		}
		for ref, want := range map[string]Flow{
			"only":   {Items: []CheckItem{{Field: FieldAmount, State: ItemOK}}},
			"both":   {Remarks: []Remark{amount}, Items: []CheckItem{amountItem}, HasRemarks: true},
			"legacy": {},
			"other":  {Remarks: []Remark{noIBAN}, HasRemarks: true},
			"clean":  {Items: []CheckItem{{Field: FieldSender, State: ItemOK}}},
		} {
			f, err := r.Get(ctx, ref)
			if err != nil || !slices.Equal(f.Remarks, want.Remarks) || !slices.Equal(f.Items, want.Items) ||
				f.HasRemarks != want.HasRemarks || f.Version != 1 || !f.UpdatedAt.Equal(at) {
				t.Errorf("pass %d %s: %+v %v", pass, ref, f, err)
			}
		}
	}
	refs, err := r.RemarkRefs(ctx)
	slices.Sort(refs)
	if err != nil || !slices.Equal(refs, []string{"both", "other"}) {
		t.Errorf("remark refs %v %v", refs, err)
	}
}

// TestPipelineOnMongo runs a match and a mismatch through the real store.
func TestPipelineOnMongo(t *testing.T) {
	_, db := testRepo(t)
	flows := NewFlowRepo(db)
	ctx := context.Background()
	if err := flows.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	mirror := &memMirror{q: matchingRequest()}
	onec := &fakeOneC{files: []DraftFile{{Name: "a.pdf"}}}
	parser := &fakeParser{res: matchingDoc()}
	bank := &fakeBank{accounts: []string{senderIBAN}}
	p := NewPipeline(flows, mirror, onec, parser, bank, time.Minute, 0)

	p.Observe(ctx, []StatusChange{{Ref: "r1", From: "Утверждено", To: StatusAccepted}})
	p.Drain(ctx)
	if len(bank.prepared) != 1 {
		t.Fatalf("bank %d", len(bank.prepared))
	}
	f, err := flows.Get(ctx, "r1")
	if err != nil || f.Stage != StagePoll || f.Payment == nil || f.Payment.BankState != "DRAFT" {
		t.Fatalf("flow %+v %v", f, err)
	}

	mirror.q.Ref, parser.res.Amount = "r2", field("1.00")
	p.Observe(ctx, []StatusChange{{Ref: "r2", From: "Утверждено", To: StatusAccepted}})
	p.Drain(ctx)
	if len(onec.reworks) != 1 || len(bank.prepared) != 1 {
		t.Fatalf("reworks %d bank %d", len(onec.reworks), len(bank.prepared))
	}
	events, err := flows.History(ctx, "r2")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range events {
		kinds = append(kinds, e.Kind)
	}
	if len(kinds) != 3 || kinds[0] != EventStatus || kinds[1] != EventCheck || kinds[2] != EventReturned {
		t.Fatalf("history %v", kinds)
	}

	// r2's amount differs: it is the one with remarks.
	refs, err := flows.RemarkRefs(ctx)
	if err != nil || len(refs) != 1 || refs[0] != "r2" {
		t.Fatalf("remark refs %v %v", refs, err)
	}
	with, err := flows.WithRemarks(ctx, []string{"r1", "r2", "r3"})
	if err != nil || with["r1"] || !with["r2"] || with["r3"] {
		t.Fatalf("with remarks %v %v", with, err)
	}

	// r3 has no invoice file: manual control, which is not a remark.
	mirror.q.Ref, onec.files = "r3", nil
	p.Observe(ctx, []StatusChange{{Ref: "r3", From: "Утверждено", To: StatusAccepted}})
	p.Drain(ctx)
	manual, err := flows.WithManual(ctx, []string{"r1", "r2", "r3"})
	if err != nil || len(manual) != 1 || !manual["r3"] {
		t.Fatalf("with manual %v %v", manual, err)
	}
	if refs, err := flows.RemarkRefs(ctx); err != nil || len(refs) != 1 || refs[0] != "r2" {
		t.Fatalf("remark refs with manual %v %v", refs, err)
	}
}

// TestPurposeCheckOnMongo runs the purpose's checks through the pipeline in
// observation mode and the real store: what the page reads back is the item
// of each field, and a red purpose stops the hand-over like any remark.
func TestPurposeCheckOnMongo(t *testing.T) {
	_, db := testRepo(t)
	flows := NewFlowRepo(db)
	ctx := context.Background()
	if err := flows.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		purpose string
		doc     func(*ParseResult)
		sense   PurposeSense
		ref     string // state of purpose_reference
		subject string // state of purpose_subject
		note    string // note on purpose_subject
		ready   string // the hand-over's reason, "" ready
	}{
		{name: "all match", sense: agreed, ref: ItemOK, subject: ItemOK},
		{name: "another number", purpose: "Оплата за рахунком № 71 від 01.12.2026", sense: agreed,
			ref: ItemDiffer, subject: ItemOK, ready: ReadyRemarks},
		{name: "another date", purpose: "Оплата за рахунком № 17 від 10.12.2026", sense: agreed,
			ref: ItemDiffer, subject: ItemOK, ready: ReadyRemarks},
		{name: "not the invoice's subject", purpose: "Оплата за канцтовари згідно рах. № 17 від 01.12.2026",
			sense: PurposeSense{Verdict: SenseMismatch, Reason: "канцтовари, а рахунок за доставку"},
			ref:   ItemOK, subject: ItemDiffer, ready: ReadyRemarks},
		{name: "subject not read", doc: func(d *ParseResult) { d.Subject = nil }, sense: PurposeSense{Skipped: "no_input"},
			ref: ItemOK, subject: ItemNotChecked, note: NoteNotRead},
		{name: "model unavailable", sense: PurposeSense{Skipped: "ai_rate_limited"},
			ref: ItemOK, subject: ItemNotChecked, note: NoteNotChecked},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := matchingRequest()
			q.Ref = fmt.Sprintf("p%d", i)
			if tc.purpose != "" {
				q.Purpose = tc.purpose
			}
			doc := matchingDoc()
			if tc.doc != nil {
				tc.doc(&doc)
			}
			mirror := &memMirror{q: q}
			parser := &fakeParser{res: doc, sense: tc.sense}
			bank := &fakeBank{accounts: []string{senderIBAN}}
			p := NewPipeline(flows, mirror, &fakeOneC{files: []DraftFile{{Name: "a.pdf"}}}, parser, bank, time.Minute, 0).Observing(true)

			p.Observe(ctx, []StatusChange{{Ref: q.Ref, From: "Утверждено", To: StatusAccepted}})
			p.Drain(ctx)

			f, err := flows.Get(ctx, q.Ref)
			if err != nil || f.Outcome != OutcomeObserved {
				t.Fatalf("flow %+v %v", f, err)
			}
			items := map[string]CheckItem{}
			for _, it := range f.Items {
				items[it.Field] = it
			}
			if got := items[FieldPurposeRef].State; got != tc.ref {
				t.Errorf("purpose_reference %s, want %s (%+v)", got, tc.ref, items[FieldPurposeRef])
			}
			if got := items[FieldPurposeSubject]; got.State != tc.subject || got.Note != tc.note {
				t.Errorf("purpose_subject %s/%s, want %s/%s", got.State, got.Note, tc.subject, tc.note)
			}
			if got := items[FieldSender].State; got != ItemOK {
				t.Errorf("sender %s", got)
			}
			if len(f.Items) != 11 {
				t.Errorf("%d items", len(f.Items))
			}
			if tc.name == "all match" {
				for _, it := range f.Items {
					if it.State != ItemOK {
						t.Errorf("full match has %+v", it)
					}
				}
			}
			// A red purpose is a remark: the list's flag, 1C's «Замечания»
			// and the hand-over's reason, as any other.
			if f.HasRemarks != (tc.ready != "") {
				t.Errorf("has remarks %v", f.HasRemarks)
			}
			r := readiness(q, &f, accountsCheck{accounts: bank.accounts})
			got := ""
			if r.Reason != nil {
				got = r.Reason.Code
			}
			if got != tc.ready {
				t.Errorf("readiness %q, want %q", got, tc.ready)
			}
			if tc.ready != "" && !slices.ContainsFunc(r.Remarks, func(m ReadyRemark) bool {
				return m.Field == FieldPurposeRef || m.Field == FieldPurposeSubject
			}) {
				t.Errorf("1C remarks %+v", r.Remarks)
			}
		})
	}
}

func TestBankPaymentAccounts(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/accounts" || r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":[
			{"account":"UA213052990000026001000000001","bank":"privatbank","client":"A","currency":"UAH","payments":false},
			{"account":"UA05 3220010000026001700000177","bank":"monobank","client":"B","currency":"UAH","payments":true},
			{"account":"UA903220010000026007300000123","bank":"monobank","client":"ФОП","currency":"UAH","payments":false}]}`))
	}))
	defer srv.Close()
	c := NewBankClient(srv.URL, "k", time.Second)
	for range 2 {
		got, err := c.PaymentAccounts(context.Background())
		if err != nil || len(got) != 1 || got[0] != "UA053220010000026001700000177" {
			t.Fatalf("accounts %v %v", got, err)
		}
	}
	if calls != 1 {
		t.Fatalf("calls %d, the list is kept", calls)
	}
}

func TestOneCAnswerOverTheCeiling(t *testing.T) {
	// A file's worth of base64 inside the answer, cut nowhere: what matters
	// is only how much 1C sends.
	pad := func(w http.ResponseWriter, n int64) {
		_, _ = w.Write([]byte(`{"ref":"r","files":[{"name":"a.pdf","data":"`))
		_, _ = io.CopyN(w, zeroB64{}, n)
		_, _ = w.Write([]byte(`"}]}`))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/requests/big/document":
			pad(w, documentMaxBytes)
		case "/requests/fits/document":
			pad(w, 12<<20) // past the ordinary ceiling, within the document's
		case "/choices/counterparty":
			pad(w, answerMaxBytes)
		}
	}))
	defer srv.Close()
	c := NewOneCClient(srv.URL, "u", "p", 30*time.Second)
	ctx := context.Background()

	_, err := c.Document(ctx, "big")
	if !errors.Is(err, ErrOneCTooLarge) || errors.Is(err, ErrOneCUnavailable) {
		t.Fatalf("too large document: %v", err)
	}
	if files, err := c.Document(ctx, "fits"); err != nil || len(files) != 1 {
		t.Fatalf("document within its ceiling: %v", err)
	}
	if _, err := c.Choices(ctx, "counterparty", nil); !errors.Is(err, ErrOneCTooLarge) {
		t.Fatalf("other calls keep 8 MiB: %v", err)
	}
}

// zeroB64 reads as an endless run of "A", base64 for zero bytes.
type zeroB64 struct{}

func (zeroB64) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'A'
	}
	return len(p), nil
}

func TestBankErrorRetryable(t *testing.T) {
	for _, c := range []struct {
		e    BankError
		want bool
	}{
		{BankError{Status: http.StatusUnauthorized, Code: "unauthorized"}, true},
		{BankError{Status: http.StatusBadGateway, Code: BankUnavailable}, true},
		{BankError{Status: http.StatusUnprocessableEntity, Code: BankRejected}, false},
		{BankError{Status: http.StatusNotFound, Code: BankNotFound}, false},
	} {
		if got := c.e.Retryable(); got != c.want {
			t.Errorf("%d %s: retryable %v, want %v", c.e.Status, c.e.Code, got, c.want)
		}
	}
}
