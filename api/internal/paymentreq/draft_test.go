package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"go.mongodb.org/mongo-driver/v2/bson"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDraftFieldsCheck(t *testing.T) {
	ok := DraftFields{
		Cash: &Pick{Ref: "c1"}, Operation: OperationSupplier, AnalyticsType: AnalyticsCounterparty,
		Analytics: &Pick{Ref: "k1"}, PayMethod: PayAccount, Account: &Pick{Ref: "a1"}, Amount: "1234.50",
	}
	tests := []struct {
		name   string
		edit   func(f *DraftFields)
		fields []string
	}{
		{"complete", func(f *DraftFields) {}, nil},
		{"firm instead of cash", func(f *DraftFields) { f.Cash = nil; f.Firm = &Pick{Ref: "f1"} }, nil},
		{"no cash, no firm", func(f *DraftFields) { f.Cash = nil }, []string{"firm"}},
		{"no operation", func(f *DraftFields) { f.Operation = "" }, []string{"operation"}},
		{"no recipient", func(f *DraftFields) { f.Analytics = nil }, []string{"analytics"}},
		{"account missing", func(f *DraftFields) { f.Account = nil }, []string{"account"}},
		{"card missing", func(f *DraftFields) { f.PayMethod = PayCard }, []string{"card"}},
		{"cash payment needs nothing", func(f *DraftFields) { f.PayMethod = PayCash; f.Account = nil }, nil},
		{"link without a url", func(f *DraftFields) { f.PayMethod = PayLink; f.Account = nil }, []string{"paymentUrl"}},
		{"link over ftp", func(f *DraftFields) { f.PayMethod = PayLink; f.PaymentURL = "ftp://pay.example/x" }, []string{"paymentUrl"}},
		{"link as plain text", func(f *DraftFields) { f.PayMethod = PayLink; f.PaymentURL = "just some text" }, []string{"paymentUrl"}},
		{"link without a host", func(f *DraftFields) { f.PayMethod = PayLink; f.PaymentURL = "https://" }, []string{"paymentUrl"}},
		{"link with a space", func(f *DraftFields) { f.PayMethod = PayLink; f.PaymentURL = "https://pay.example/a b" }, []string{"paymentUrl"}},
		{"link over https", func(f *DraftFields) { f.PayMethod = PayLink; f.PaymentURL = "https://pay.example/x" }, nil},
		{"link for a new supplier", func(f *DraftFields) {
			f.Analytics = nil
			f.NewSupplier = &NewSupplier{Type: &Pick{Ref: "t"}, Kind: &Pick{Ref: "k"}, Name: "N"}
			f.PayMethod = PayLink
			f.PaymentURL = "http://pay.example"
		}, nil},
		{"supplier needs a method", func(f *DraftFields) { f.PayMethod = "" }, []string{"payMethod"}},
		{"expense may skip the method", func(f *DraftFields) {
			f.Operation = OperationExpense
			f.PayMethod = ""
		}, nil},
		{"zero amount", func(f *DraftFields) { f.Amount = "0.00" }, []string{"amount"}},
		{"three decimals", func(f *DraftFields) { f.Amount = "1.005" }, []string{"amount"}},
		{"not a number", func(f *DraftFields) { f.Amount = "12a" }, []string{"amount"}},
		{"purpose too long", func(f *DraftFields) { f.Purpose = strings.Repeat("я", MaxPurposeLen+1) }, []string{"purpose"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := ok
			tt.edit(&f)
			var got []string
			for _, e := range f.Check() {
				got = append(got, e.Field)
			}
			if !slices.Equal(got, tt.fields) {
				t.Fatalf("fields = %v, want %v", got, tt.fields)
			}
		})
	}
}

func TestDraftFieldsNormalize(t *testing.T) {
	f := DraftFields{
		Cash: &Pick{Ref: "c1"}, Firm: &Pick{Ref: "f1"}, Operation: OperationSupplier,
		Warehouse: &Pick{Ref: "w1"}, PayMethod: PayCard, Account: &Pick{Ref: "a1"}, Card: &Pick{Ref: "k1"},
		Amount: " 12,50 ", Purpose: "  за товар  ",
	}
	f.Normalize()
	if f.Firm != nil {
		t.Error("firm must follow the cash desk")
	}
	if f.Warehouse != nil || f.Account != nil {
		t.Error("warehouse and account do not belong to a supplier card payment")
	}
	if f.Card == nil || f.AnalyticsType != AnalyticsCounterparty {
		t.Errorf("card %v, analytics type %q", f.Card, f.AnalyticsType)
	}
	if f.Amount != "12.50" || f.Purpose != "за товар" {
		t.Errorf("amount %q, purpose %q", f.Amount, f.Purpose)
	}
}

func TestDraftFieldsNormalizeLink(t *testing.T) {
	f := DraftFields{Operation: OperationExpense, PayMethod: PayLink, Account: &Pick{Ref: "a1"}, Card: &Pick{Ref: "k1"},
		PaymentURL: "  https://pay.example/x  "}
	f.Normalize()
	if f.Account != nil || f.Card != nil || f.PaymentURL != "https://pay.example/x" {
		t.Fatalf("link: account %v, card %v, url %q", f.Account, f.Card, f.PaymentURL)
	}
	f.PayMethod = PayCash
	f.Normalize()
	if f.PaymentURL != "" {
		t.Errorf("url %q kept for cash", f.PaymentURL)
	}
}

func TestPayloadCarriesPaymentURLOnlyForLink(t *testing.T) {
	tests := []struct {
		name   string
		fields DraftFields
		want   bool
	}{
		{"link", DraftFields{Operation: OperationExpense, PayMethod: PayLink, PaymentURL: "https://pay.example/x"}, true},
		{"account", DraftFields{Operation: OperationSupplier, PayMethod: PayAccount, Account: &Pick{Ref: "a1"},
			PaymentURL: "https://pay.example/x"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := tt.fields
			f.Normalize()
			p, err := (&Sender{}).payload(context.Background(), Draft{ID: "d", DraftFields: f})
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(b), `"payment_url":"https://pay.example/x"`); got != tt.want {
				t.Fatalf("payment_url in %s = %v, want %v", b, got, tt.want)
			}
		})
	}
}

func TestRetryDelay(t *testing.T) {
	for attempts, want := range map[int]time.Duration{0: time.Minute, 1: time.Minute, 3: 5 * time.Minute, 9: 30 * time.Minute} {
		if got := retryDelay(attempts); got != want {
			t.Errorf("retryDelay(%d) = %v, want %v", attempts, got, want)
		}
	}
}

func TestOneCClient(t *testing.T) {
	var gotAuth, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		gotAuth, gotPath = u+":"+p, r.URL.RequestURI()
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		switch {
		case strings.HasPrefix(r.URL.Path, "/requests/ok"):
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"ref":"R1","number":"00042","created":true}`))
		case strings.HasPrefix(r.URL.Path, "/requests/bad"):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"1С не прийняла","error_code":"VALIDATION","fields":[{"field":"account","message":"no IBAN"}]}`))
		case strings.HasPrefix(r.URL.Path, "/requests/gw"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`<html>not found</html>`))
		case strings.HasPrefix(r.URL.Path, "/requests/down"):
			w.WriteHeader(http.StatusServiceUnavailable)
		case strings.HasPrefix(r.URL.Path, "/requests/busy"):
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"in progress","error_code":"BUSY"}`))
		case strings.HasPrefix(r.URL.Path, "/requests/taken"):
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"вже створено","error_code":"ALREADY_CREATED","fields":[],"ref":"R9","number":"00077","status":"Утверждено","created":false}`))
		case strings.HasPrefix(r.URL.Path, "/requests/moved"):
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		default:
			_, _ = w.Write([]byte(`{"items":[]}`))
		}
	}))
	defer srv.Close()
	c := NewOneCClient(srv.URL+"/", "svc", "pw", time.Second)

	raw, err := c.Choices(context.Background(), "counterparty", map[string][]string{"q": {"ТОВ Рог"}, "employee": {"e1"}})
	if err != nil || string(raw) != `{"items":[]}` {
		t.Fatalf("choices: %s, %v", raw, err)
	}
	if gotAuth != "svc:pw" || !strings.HasPrefix(gotPath, "/choices/counterparty?") {
		t.Errorf("auth %q, path %q", gotAuth, gotPath)
	}
	if _, err := c.Choices(context.Background(), "everything", nil); err == nil {
		t.Error("unknown kind must not reach 1C")
	}

	q, err := c.Create(context.Background(), "ok", createPayload{Employee: "e1", Amount: "1.00"})
	if err != nil || q.Ref != "R1" || q.Number != "00042" {
		t.Fatalf("create: %+v, %v", q, err)
	}
	var sent map[string]any
	if json.Unmarshal([]byte(gotBody), &sent) != nil || sent["employee"] != "e1" {
		t.Errorf("body %s", gotBody)
	}

	_, err = c.Create(context.Background(), "bad", createPayload{})
	var oe *OneCError
	if !errors.As(err, &oe) || oe.Code != "VALIDATION" || len(oe.Fields) != 1 || oe.Fields[0].Field != "account" {
		t.Errorf("refusal: %v", err)
	}
	// 409 ALREADY_CREATED is final and names the request.
	if _, err := c.Create(context.Background(), "taken", createPayload{}); !errors.As(err, &oe) ||
		oe.Code != CodeAlreadyCreated || oe.Ref != "R9" || oe.Number != "00077" || oe.RequestStatus != "Утверждено" || !oe.Answered() {
		t.Errorf("already created: %v %+v", err, oe)
	}
	// A gateway's own refusal (no error_code) is final: the same body would
	// get the same answer.
	if _, err := c.Create(context.Background(), "gw", createPayload{}); !errors.As(err, &oe) || oe.Code != "GATEWAY" || oe.Answered() {
		t.Errorf("gateway: %v, want final GATEWAY", err)
	}
	for id, reason := range map[string]string{"down": ReasonServer, "busy": ReasonBusy, "moved": ReasonBusy} {
		_, err := c.Create(context.Background(), id, createPayload{})
		var ue *UnavailableError
		if id == "moved" {
			// 302 is not followed: it reads as a gateway answer, final.
			if !errors.As(err, &oe) {
				t.Errorf("moved: %v, want final", err)
			}
			continue
		}
		if !errors.Is(err, ErrOneCUnavailable) || !errors.As(err, &ue) || ue.Reason != reason {
			t.Errorf("%s: %v, want unavailable %s", id, err, reason)
		}
	}
	if _, err := NewOneCClient("", "", "", 0).Context(context.Background(), "e1"); !errors.Is(err, ErrOneCDisabled) {
		t.Errorf("disabled: %v", err)
	}
}

type fakeSenderStore struct {
	draft   Draft
	status  string
	errs    []FieldError
	reason  string
	at      time.Time
	q       OneCRequest
	attempt int
	// hashes, unconfirmed, answered: what NoteAttempt, MarkSent and
	// MarkRefused were told.
	hashes      []string
	unconfirmed bool
	answered    bool
}

func (f *fakeSenderStore) NoteAttempt(_ context.Context, _ string, _ int, hash string) error {
	f.hashes = append(f.hashes, hash)
	return nil
}

func (f *fakeSenderStore) Claim(_ context.Context, _ string, _ time.Duration) (Draft, error) {
	f.draft.Attempts++
	return f.draft, nil
}
func (f *fakeSenderStore) MarkSent(_ context.Context, _ string, attempt int, q OneCRequest, unconfirmed bool) (Draft, error) {
	f.status, f.q, f.attempt, f.unconfirmed = DraftSent, q, attempt, unconfirmed
	return f.draft, nil
}
func (f *fakeSenderStore) MarkRefused(_ context.Context, _ string, attempt int, errs []FieldError, answered bool) (Draft, error) {
	f.status, f.errs, f.attempt, f.answered = DraftEditing, errs, attempt, answered
	return f.draft, nil
}
func (f *fakeSenderStore) MarkRetry(_ context.Context, _ string, attempt int, reason string, at time.Time) (Draft, error) {
	f.status, f.reason, f.at, f.attempt = DraftQueued, reason, at, attempt
	return f.draft, nil
}

func (f *fakeSenderStore) MarkDisputed(_ context.Context, _ string, attempt int, _ Dispute) (Draft, error) {
	f.status, f.attempt = DraftDispute, attempt
	return f.draft, nil
}

type fakeCreator struct {
	q       OneCRequest
	err     error
	payload any
}

func (f *fakeCreator) Create(_ context.Context, _ string, p any) (OneCRequest, error) {
	f.payload = p
	return f.q, f.err
}

type fakeFiles []DraftFile

type fakeMirror struct{ rows []Request }

func (f *fakeMirror) InsertProvisional(_ context.Context, q Request) (bool, error) {
	f.rows = append(f.rows, q)
	return true, nil
}

func (f fakeFiles) DraftFiles(context.Context, string) ([]DraftFile, error) { return f, nil }

func TestSenderOutcomes(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-time.Hour)
	old := now.Add(-25 * time.Hour)
	base := Draft{ID: "d1", EmployeeRef: "e1", QueuedAt: &fresh, DraftFields: DraftFields{
		Cash: &Pick{Ref: "c1"}, Operation: OperationSupplier, AnalyticsType: AnalyticsCounterparty,
		Analytics: &Pick{Ref: "k1"}, PayMethod: PayAccount, Account: &Pick{Ref: "a1"}, Amount: "10.00",
	}}
	tests := []struct {
		name     string
		onec     *fakeCreator
		files    fakeFiles
		queuedAt *time.Time
		status   string
		check    func(t *testing.T, st *fakeSenderStore, c *fakeCreator)
	}{
		{"sent", &fakeCreator{q: OneCRequest{Ref: "R1", Number: "7"}}, fakeFiles{{Name: "a.pdf", Data: []byte("%PDF")}}, nil, DraftSent,
			func(t *testing.T, st *fakeSenderStore, c *fakeCreator) {
				p := c.payload.(createPayload)
				if p.Employee != "e1" || p.Analytics == nil || p.Analytics.Type != AnalyticsCounterparty || len(p.Files) != 1 {
					t.Errorf("payload %+v", p)
				}
				if st.q.Number != "7" || st.attempt != 1 {
					t.Errorf("number %q, attempt %d", st.q.Number, st.attempt)
				}
			}},
		{"sent without a number leaves the mirror to 1C", &fakeCreator{q: OneCRequest{Ref: "R1"}}, nil, nil, DraftSent,
			func(*testing.T, *fakeSenderStore, *fakeCreator) {}},
		{"refused with fields", &fakeCreator{err: &OneCError{Status: 400, Code: "VALIDATION", Fields: []FieldError{{Field: "account", Message: "x"}}}}, nil, nil, DraftEditing,
			func(t *testing.T, st *fakeSenderStore, _ *fakeCreator) {
				if len(st.errs) != 1 || st.errs[0].Field != "account" {
					t.Errorf("errs %+v", st.errs)
				}
			}},
		{"refused without fields keeps the message", &fakeCreator{err: &OneCError{Status: 404, Code: "EMPLOYEE_NOT_FOUND", Message: "nope"}}, nil, nil, DraftEditing,
			func(t *testing.T, st *fakeSenderStore, _ *fakeCreator) {
				if len(st.errs) != 1 || st.errs[0].Message != "nope" {
					t.Errorf("errs %+v", st.errs)
				}
			}},
		{"1C down is retried", &fakeCreator{err: unavailable(ReasonServer, errors.New("status 503"))}, nil, nil, DraftQueued,
			func(t *testing.T, st *fakeSenderStore, _ *fakeCreator) {
				if !st.at.Equal(now.Add(time.Minute)) || st.reason != ReasonServer {
					t.Errorf("retry at %v, reason %q", st.at, st.reason)
				}
			}},
		{"a day of failures goes back to the author", &fakeCreator{err: unavailable(ReasonTimeout, errors.New("t"))}, nil, &old, DraftEditing,
			func(t *testing.T, st *fakeSenderStore, _ *fakeCreator) {
				if len(st.errs) != 1 || st.errs[0].Message != ReasonGaveUp {
					t.Errorf("errs %+v", st.errs)
				}
			}},
		{"oversized file goes back to the author", &fakeCreator{}, fakeFiles{{Name: "big.jpg", Data: make([]byte, MaxDraftFileBytes+1)}}, nil, DraftEditing,
			func(t *testing.T, st *fakeSenderStore, c *fakeCreator) {
				if c.payload != nil || len(st.errs) != 1 || st.errs[0].Field != "files" {
					t.Errorf("payload %v, errs %+v", c.payload, st.errs)
				}
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := base
			if tt.queuedAt != nil {
				d.QueuedAt = tt.queuedAt
			}
			st := &fakeSenderStore{draft: d}
			m := &fakeMirror{}
			s := NewSender(st, tt.onec, tt.files, time.Minute).WithMirror(m)
			s.now = func() time.Time { return now }
			if _, err := s.SendNow(context.Background(), "d1"); err != nil {
				t.Fatal(err)
			}
			if st.status != tt.status {
				t.Fatalf("status %q, want %q", st.status, tt.status)
			}
			// Only a send 1C accepted with a ref and a number reaches the mirror.
			wantRows := 0
			if tt.status == DraftSent && st.q.Number != "" {
				wantRows = 1
			}
			if len(m.rows) != wantRows {
				t.Fatalf("mirror rows %d, want %d", len(m.rows), wantRows)
			}
			tt.check(t, st, tt.onec)
		})
	}
}

func TestProvisionalRequest(t *testing.T) {
	now := time.Date(2026, 11, 17, 15, 21, 28, 0, time.UTC)
	d := Draft{ID: "d1", EmployeeRef: "e1", UnitRef: "u1", DraftFields: DraftFields{
		Firm: &Pick{Ref: "f1", Name: "Firm"}, Operation: OperationExpense, AnalyticsType: AnalyticsCostArticle,
		Analytics: &Pick{Ref: "k1", Name: "Rent"}, PayMethod: PayAccount, Account: &Pick{Ref: "a1", Name: "UA00"},
		Amount: "12500.00", Purpose: "p",
	}}
	supplier := d
	supplier.Operation, supplier.AnalyticsType = OperationSupplier, AnalyticsCounterparty
	tests := []struct {
		name  string
		d     Draft
		q     OneCRequest
		ok    bool
		check func(t *testing.T, r Request)
	}{
		{"1C's answer and the draft", d, OneCRequest{Ref: " R1 ", Number: "000123", Date: "2026-11-17T17:21:28", Status: "Подготовка"}, true,
			func(t *testing.T, r Request) {
				if r.Ref != "R1" || r.Number != "000123" || r.Status != "Подготовка" || !r.Date.Equal(time.Date(2026, 11, 17, 17, 21, 28, 0, time.UTC)) {
					t.Errorf("head %+v", r)
				}
				if r.ApplicantRef != "e1" || r.UnitRef != "u1" || !r.Active || !r.Provisional {
					t.Errorf("access fields %+v", r)
				}
				if r.Amount != "12500.00" || r.Firm != "Firm" || r.Recipient != "Rent" || r.RecipientKind != recipientKindCostArticle || r.Purpose != "p" {
					t.Errorf("body %+v", r)
				}
				if r.Account != "" || r.CardNumber != "" || r.ApproverRef != "" || r.Currency != "" {
					t.Errorf("guessed what only 1C knows %+v", r)
				}
				if !r.SyncedAt.Equal(now) {
					t.Errorf("synced %v", r.SyncedAt)
				}
			}},
		{"no status or date from 1C", supplier, OneCRequest{Ref: "R1", Number: "7", Date: "0001-01-01T00:00:00"}, true,
			func(t *testing.T, r Request) {
				if r.Status != statusPreparing || !r.Date.Equal(now) || r.RecipientKind != "" || r.Recipient != "Rent" {
					t.Errorf("%+v", r)
				}
			}},
		{"no ref", d, OneCRequest{Number: "7"}, false, nil},
		{"empty ref", d, OneCRequest{Ref: "00000000-0000-0000-0000-000000000000", Number: "7"}, false, nil},
		{"no number", d, OneCRequest{Ref: "R1"}, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, ok := provisionalRequest(tt.d, tt.q, now)
			if ok != tt.ok {
				t.Fatalf("ok %v, want %v", ok, tt.ok)
			}
			if tt.check != nil {
				tt.check(t, r)
			}
		})
	}
}

func TestSenderLease(t *testing.T) {
	if l := NewSender(nil, nil, nil, 60*time.Second).Lease(); l != 3*time.Minute {
		t.Errorf("lease for 60s = %v", l)
	}
	if l := NewSender(nil, nil, nil, 5*time.Minute).Lease(); l != 11*time.Minute {
		t.Errorf("lease for 5m = %v", l)
	}
}

func TestDraftRepoLifecycle(t *testing.T) {
	_, db := testRepo(t)
	r := NewDraftRepo(db)
	ctx := context.Background()
	if err := r.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	d := Draft{ID: "d1", AuthorID: "u1", EmployeeRef: "e1", Status: DraftEditing, CreatedAt: now, UpdatedAt: now,
		DraftFields: DraftFields{Amount: "1.00"}}
	if err := r.Insert(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveFields(ctx, "d1", DraftFields{Amount: "2.00", Purpose: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Claim(ctx, "d1", time.Minute); !errors.Is(err, ErrDraftNotFound) {
		t.Fatalf("an editable draft is not due: %v", err)
	}
	if _, err := r.Queue(ctx, "d1", "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveFields(ctx, "d1", DraftFields{}); !errors.Is(err, ErrDraftLocked) {
		t.Fatalf("queued draft saved: %v", err)
	}
	c, err := r.Claim(ctx, "", time.Minute)
	if err != nil || c.ID != "d1" || c.Status != DraftSending || c.Attempts != 1 || c.Amount != "2.00" {
		t.Fatalf("claim: %+v, %v", c, err)
	}
	if _, err := r.Claim(ctx, "d1", time.Minute); !errors.Is(err, ErrDraftNotFound) {
		t.Fatalf("leased draft claimed twice: %v", err)
	}
	if c.QueuedAt == nil {
		t.Fatal("queued_at not set")
	}
	if _, err := r.MarkRetry(ctx, "d1", 1, ReasonServer, now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if c, err = r.Claim(ctx, "d1", time.Minute); err != nil || c.Attempts != 2 || c.LastError != ReasonServer {
		t.Fatalf("retry claim: %+v, %v", c, err)
	}
	// The first attempt's late answer must not touch the second one.
	if _, err := r.MarkSent(ctx, "d1", 1, OneCRequest{Ref: "R0"}, false); !errors.Is(err, ErrDraftLocked) {
		t.Fatalf("stale attempt recorded: %v", err)
	}
	if d, err = r.MarkRefused(ctx, "d1", 2, []FieldError{{Field: "amount", Message: "x"}}, true); err != nil || !d.Editable() || len(d.Errors) != 1 || d.QueuedAt != nil {
		t.Fatalf("refused: %+v, %v", d, err)
	}
	if _, err := r.Queue(ctx, "d1", "u1"); err != nil {
		t.Fatal(err)
	}
	if d, err = r.Unqueue(ctx, "d1"); err != nil || !d.Editable() {
		t.Fatalf("unqueue: %+v, %v", d, err)
	}
	if _, err := r.Queue(ctx, "d1", "u1"); err != nil {
		t.Fatal(err)
	}
	if c, err = r.Claim(ctx, "d1", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Unqueue(ctx, "d1"); !errors.Is(err, ErrDraftLocked) {
		t.Fatalf("a draft being sent was taken back: %v", err)
	}
	if d, err = r.MarkSent(ctx, "d1", c.Attempts, OneCRequest{Ref: "R1", Number: "9"}, false); err != nil || d.Status != DraftSent || d.OneCNumber != "9" {
		t.Fatalf("sent: %+v, %v", d, err)
	}
	if err := r.Delete(ctx, "d1"); !errors.Is(err, ErrDraftLocked) {
		t.Fatalf("sent draft deleted: %v", err)
	}
	ds, err := r.ListByAuthor(ctx, "u1", false, draftCursor{}, 10)
	if err != nil || len(ds) != 1 {
		t.Fatalf("list: %v, %v", ds, err)
	}
}

func TestOpenDraftPages(t *testing.T) {
	_, db := testRepo(t)
	r := NewDraftRepo(db)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, d := range []Draft{
		{ID: "a", AuthorID: "u", Status: DraftEditing, UpdatedAt: now},
		{ID: "b", AuthorID: "u", Status: DraftQueued, UpdatedAt: now},
		{ID: "c", AuthorID: "u", Status: DraftSent, UpdatedAt: now.Add(time.Hour)},
		{ID: "d", AuthorID: "another", Status: DraftEditing, UpdatedAt: now},
		{ID: "e", AuthorID: "u", Status: DraftEditing, UpdatedAt: now.Add(-time.Hour)},
	} {
		if err := r.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	var after draftCursor
	for i, want := range []string{"b", "a", "e"} {
		ds, err := r.ListByAuthor(ctx, "u", true, after, 1)
		if err != nil || len(ds) != 1 || ds[0].ID != want {
			t.Fatalf("page %d: %+v, %v", i, ds, err)
		}
		after = draftCursor{at: ds[0].UpdatedAt, id: ds[0].ID}
		if i == 0 {
			if _, err := r.coll.UpdateOne(ctx, bson.M{"_id": "b"}, bson.M{"$set": bson.M{"status": DraftSent}}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDraftRepoSavesAndClearsNewSupplier(t *testing.T) {
	_, db := testRepo(t)
	r := NewDraftRepo(db)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := r.Insert(ctx, Draft{ID: "d1", AuthorID: "u1", Status: DraftEditing, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	sup := &NewSupplier{Type: &Pick{Ref: "t"}, Kind: &Pick{Ref: "k"}, Name: "ТОВ", Code: "14360570", IBAN: "UA21"}
	got, err := r.SaveFields(ctx, "d1", DraftFields{NewSupplier: sup, NewAccount: "UA90"})
	if err != nil || got.NewSupplier == nil || got.NewSupplier.Code != "14360570" || got.NewAccount != "UA90" {
		t.Fatalf("saved %+v, %v", got, err)
	}
	got, err = r.SaveFields(ctx, "d1", DraftFields{Analytics: &Pick{Ref: "a"}})
	if err != nil || got.NewSupplier != nil || got.NewAccount != "" || got.Analytics == nil {
		t.Fatalf("a later save must clear them: %+v, %v", got, err)
	}
}

// keyedOneC is 1C's PUT /requests/{id}: the first body under a key makes the
// request; the same body again gets it back with created false; another body
// is applied to it (updated) while it is in Подготовка, else 409
// ALREADY_CREATED. legacy: 1C as before Tb3835f8c, every repeat gets the
// request back as it is. writes false: 1C never got the call; lose: it made
// the request but the answer was lost; down: no call gets through; moved:
// the request has left Подготовка.
type keyedOneC struct {
	byKey  map[string]OneCRequest
	bodies map[string]createPayload
	writes bool
	lose   bool
	down   bool
	legacy bool
	moved  bool
}

func (k *keyedOneC) Create(_ context.Context, id string, p any) (OneCRequest, error) {
	if k.down {
		return OneCRequest{}, unavailable(ReasonUnreachable, errors.New("refused"))
	}
	if q, ok := k.byKey[id]; ok {
		q.Created = false
		body := p.(createPayload)
		if k.legacy || reflect.DeepEqual(k.bodies[id], body) {
			return q, nil
		}
		if k.moved {
			return OneCRequest{}, &OneCError{Status: http.StatusConflict, Code: CodeAlreadyCreated, Ref: q.Ref, Number: q.Number, RequestStatus: "Утверждено"}
		}
		k.bodies[id] = body
		q.Updated = true
		return q, nil
	}
	if !k.writes {
		return OneCRequest{}, unavailable(ReasonTimeout, errors.New("deadline"))
	}
	q := OneCRequest{Ref: "R-" + id, Number: "N" + string(rune('0'+len(k.byKey))), Created: true}
	k.byKey[id], k.bodies[id] = q, p.(createPayload)
	if k.lose {
		return OneCRequest{}, unavailable(ReasonTimeout, errors.New("deadline"))
	}
	return q, nil
}

// Tb3835f8c: a draft sent again after its author took it back (or it gave
// up) and edited it. 1C keys the request by the draft id, so whether the
// edits made it depends on whether the earlier attempt made a request.
func TestSenderResendAfterEdit(t *testing.T) {
	_, db := testRepo(t)
	ctx := context.Background()
	fields := DraftFields{Cash: &Pick{Ref: "c1"}, Operation: OperationSupplier, Analytics: &Pick{Ref: "k1", Name: "Supplier"},
		PayMethod: PayAccount, Account: &Pick{Ref: "a1"}, Amount: "10.00", Purpose: "p"}
	fields.Normalize()

	setup := func(t *testing.T, id string) (*DraftRepo, *keyedOneC, *fakeMirror, *Sender) {
		t.Helper()
		r := NewDraftRepo(db)
		now := time.Now().UTC()
		if err := r.Insert(ctx, Draft{ID: id, AuthorID: "u1", EmployeeRef: "e1", Status: DraftEditing,
			DraftFields: fields, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		onec := &keyedOneC{byKey: map[string]OneCRequest{}, bodies: map[string]createPayload{}}
		mirror := &fakeMirror{}
		return r, onec, mirror, NewSender(r, onec, fakeFiles{{Name: "a.pdf", Data: []byte("%PDF")}}, time.Second).WithMirror(mirror)
	}
	send := func(t *testing.T, r *DraftRepo, s *Sender, id string) Draft {
		t.Helper()
		if _, err := r.Queue(ctx, id, "u1"); err != nil {
			t.Fatal(err)
		}
		d, err := s.SendNow(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	// due makes the queued draft's next attempt due now.
	due := func(t *testing.T, id string) {
		t.Helper()
		if _, err := db.Collection("payment_request_drafts").UpdateOne(ctx, bson.M{"_id": id},
			bson.M{"$set": bson.M{"next_attempt_at": time.Now().UTC().Add(-time.Second)}}); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(t *testing.T, r *DraftRepo, id, amount string) {
		t.Helper()
		if _, err := r.Unqueue(ctx, id); err != nil {
			t.Fatal(err)
		}
		f := fields
		f.Amount = amount
		if _, err := r.SaveFields(ctx, id, f); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("1C made the request before the edit and takes the edited body", func(t *testing.T) {
		r, onec, mirror, s := setup(t, "d0")
		onec.writes, onec.lose = true, true
		if d := send(t, r, s, "d0"); d.Status != DraftQueued {
			t.Fatalf("lost answer: %+v", d)
		}
		edit(t, r, "d0", "20.00")
		onec.lose = false
		d := send(t, r, s, "d0")
		if d.Status != DraftSent || d.OneCRef != "R-d0" || d.EditsUnconfirmed {
			t.Fatalf("resend: %+v", d)
		}
		if len(onec.byKey) != 1 || onec.bodies["d0"].Amount != "20.00" {
			t.Fatalf("1C holds %+v", onec.bodies)
		}
		if len(mirror.rows) != 1 || mirror.rows[0].Amount != "20.00" {
			t.Errorf("mirror %+v", mirror.rows)
		}
	})

	t.Run("the request moved on before the edit: sent, edits flagged, no mirror row", func(t *testing.T) {
		r, onec, mirror, s := setup(t, "d6")
		onec.writes, onec.lose = true, true
		send(t, r, s, "d6")
		edit(t, r, "d6", "60.00")
		onec.lose, onec.moved = false, true
		d := send(t, r, s, "d6")
		if d.Status != DraftSent || d.OneCRef != "R-d6" || d.OneCNumber == "" || !d.EditsUnconfirmed {
			t.Fatalf("resend: %+v", d)
		}
		if onec.bodies["d6"].Amount != "10.00" || len(mirror.rows) != 0 {
			t.Fatalf("1C %+v, mirror %+v", onec.bodies, mirror.rows)
		}
	})

	t.Run("1C before the update made the request before the edit: sent, edits flagged, no mirror row", func(t *testing.T) {
		r, onec, mirror, s := setup(t, "d1")
		onec.writes, onec.lose, onec.legacy = true, true, true
		if d := send(t, r, s, "d1"); d.Status != DraftQueued {
			t.Fatalf("lost answer: %+v", d)
		}
		edit(t, r, "d1", "20.00")
		onec.lose = false
		d := send(t, r, s, "d1")
		if d.Status != DraftSent || d.OneCRef != "R-d1" || !d.EditsUnconfirmed {
			t.Fatalf("resend: %+v", d)
		}
		if len(onec.byKey) != 1 || onec.bodies["d1"].Amount != "10.00" {
			t.Fatalf("1C holds %+v", onec.bodies)
		}
		if len(mirror.rows) != 0 {
			t.Errorf("the mirror got the draft's amount for 1C's request: %+v", mirror.rows)
		}
	})

	t.Run("a plain retry of the same body is not flagged", func(t *testing.T) {
		r, onec, mirror, s := setup(t, "d2")
		onec.writes, onec.lose = true, true
		send(t, r, s, "d2")
		onec.lose = false
		due(t, "d2")
		d, err := s.SendNow(ctx, "d2")
		if err != nil || d.Status != DraftSent || d.EditsUnconfirmed || len(onec.byKey) != 1 {
			t.Fatalf("retry: %+v, %v", d, err)
		}
		if len(mirror.rows) != 1 {
			t.Errorf("mirror %+v", mirror.rows)
		}
	})

	t.Run("1C never got the first body: the edited one makes the request", func(t *testing.T) {
		r, onec, _, s := setup(t, "d3")
		send(t, r, s, "d3")
		edit(t, r, "d3", "30.00")
		onec.writes = true
		d := send(t, r, s, "d3")
		if d.Status != DraftSent || d.EditsUnconfirmed || onec.bodies["d3"].Amount != "30.00" {
			t.Fatalf("resend: %+v, 1C %+v", d, onec.bodies)
		}
	})

	t.Run("after giving up, the edited body is compared too", func(t *testing.T) {
		r, onec, _, s := setup(t, "d4")
		onec.writes, onec.lose = true, true
		send(t, r, s, "d4")
		// A day of silence later the sender gives up.
		s.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
		onec.down, onec.legacy = true, true
		due(t, "d4")
		d, err := s.SendNow(ctx, "d4")
		if err != nil || d.Status != DraftEditing || len(d.Errors) != 1 || d.Errors[0].Message != ReasonGaveUp {
			t.Fatalf("give up: %+v, %v", d, err)
		}
		s.now, onec.down = time.Now, false
		f := fields
		f.Amount = "40.00"
		if _, err := r.SaveFields(ctx, "d4", f); err != nil {
			t.Fatal(err)
		}
		onec.lose = false
		d = send(t, r, s, "d4")
		if d.Status != DraftSent || !d.EditsUnconfirmed {
			t.Fatalf("resend: %+v", d)
		}
	})

	t.Run("1C's own refusal means it holds nothing: the bodies before stop counting", func(t *testing.T) {
		r, onec, _, s := setup(t, "d5")
		send(t, r, s, "d5") // timed out, never reached 1C
		edit(t, r, "d5", "50.00")
		refusing := NewSender(r, &fakeCreator{err: &OneCError{Status: 400, Code: "VALIDATION"}}, fakeFiles{}, time.Second)
		if _, err := r.Queue(ctx, "d5", "u1"); err != nil {
			t.Fatal(err)
		}
		d, err := refusing.SendNow(ctx, "d5")
		if err != nil || d.Status != DraftEditing || len(d.SentHashes) != 0 {
			t.Fatalf("refused: %+v, %v", d, err)
		}
		edit2 := fields
		edit2.Amount = "55.00"
		if _, err := r.SaveFields(ctx, "d5", edit2); err != nil {
			t.Fatal(err)
		}
		onec.writes = true
		if d = send(t, r, s, "d5"); d.Status != DraftSent || d.EditsUnconfirmed || onec.bodies["d5"].Amount != "55.00" {
			t.Fatalf("resend: %+v", d)
		}
	})
}

func TestDraftRepoSavesPaymentURL(t *testing.T) {
	_, db := testRepo(t)
	ctx := context.Background()
	r := NewDraftRepo(db)
	now := time.Now().UTC()
	if err := r.Insert(ctx, Draft{ID: "dl", AuthorID: "u1", Status: DraftEditing, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	f := DraftFields{Operation: OperationExpense, PayMethod: PayLink, PaymentURL: "https://pay.example/x"}
	f.Normalize()
	if _, err := r.SaveFields(ctx, "dl", f); err != nil {
		t.Fatal(err)
	}
	d, err := r.Get(ctx, "dl")
	if err != nil || d.PaymentURL != "https://pay.example/x" {
		t.Fatalf("saved %q, %v", d.PaymentURL, err)
	}
	f.PayMethod = PayCash
	f.Normalize()
	if _, err := r.SaveFields(ctx, "dl", f); err != nil {
		t.Fatal(err)
	}
	if d, err = r.Get(ctx, "dl"); err != nil || d.PaymentURL != "" {
		t.Fatalf("after cash %q, %v", d.PaymentURL, err)
	}
}

func TestDraftFieldsFill(t *testing.T) {
	// 14360570 passes the ЄДРПОУ checksum, 14360571 does not.
	const code = "14360570"
	ok := DraftFields{Operation: OperationSupplier, AnalyticsType: AnalyticsCounterparty, Analytics: &Pick{Ref: "k1"},
		FromDocument: true, Document: &DocumentRef{RecipientCode: code}, Confirmed: &Confirmed{Code: code}}
	tests := []struct {
		name string
		edit func(f *DraftFields)
		want string
	}{
		{"confirmed code of a counterparty from 1C", func(*DraftFields) {}, code},
		{"typed, not from a document", func(f *DraftFields) { f.FromDocument = false }, ""},
		{"code not confirmed", func(f *DraftFields) { f.Confirmed = nil }, ""},
		{"another code confirmed", func(f *DraftFields) { f.Confirmed = &Confirmed{Code: "12345678"} }, ""},
		{"no code on the document", func(f *DraftFields) { f.Document = &DocumentRef{Number: "1"} }, ""},
		{"code fails the checksum", func(f *DraftFields) {
			f.Document = &DocumentRef{RecipientCode: "14360571"}
			f.Confirmed = &Confirmed{Code: "14360571"}
		}, ""},
		{"cost article", func(f *DraftFields) { f.AnalyticsType = AnalyticsCostArticle }, ""},
		{"new supplier", func(f *DraftFields) {
			f.Analytics = nil
			f.NewSupplier = &NewSupplier{Name: "N"}
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := ok
			tt.edit(&f)
			got := ""
			if fl := f.fill(); fl != nil {
				got = fl.EDRPOU
			}
			if got != tt.want {
				t.Fatalf("fill = %q, want %q", got, tt.want)
			}
			p, err := (&Sender{}).payload(context.Background(), Draft{ID: "d", DraftFields: f})
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(p)
			if has := strings.Contains(string(b), `"fill"`); has != (tt.want != "") {
				t.Fatalf("fill in body %s = %v", b, has)
			}
		})
	}
}

func TestOneCFillAnswer(t *testing.T) {
	var q OneCRequest
	raw := `{"ref":"R1","number":"5","created":true,"filled":["edrpou"],
		"mismatches":[{"field":"full_name","card":"A","sent":"B"}],"fill_errors":[{"field":"analytics.fill.edrpou","message":"bad"}]}`
	if err := json.Unmarshal([]byte(raw), &q); err != nil {
		t.Fatal(err)
	}
	f := q.fillResult()
	if f == nil || !slices.Equal(f.Filled, []string{"edrpou"}) || len(f.Mismatches) != 1 || f.Mismatches[0].Card != "A" ||
		len(f.Errors) != 1 || f.Errors[0].Message != "bad" {
		t.Fatalf("fill %+v", f)
	}
	if (OneCRequest{Ref: "R1"}).fillResult() != nil {
		t.Error("an answer without fill has a fill result")
	}
}

func TestDraftRepoKeepsFillResult(t *testing.T) {
	_, db := testRepo(t)
	ctx := context.Background()
	r := NewDraftRepo(db)
	now := time.Now().UTC()
	if err := r.Insert(ctx, Draft{ID: "df", AuthorID: "u1", Status: DraftEditing, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Queue(ctx, "df", "u1"); err != nil {
		t.Fatal(err)
	}
	c, err := r.Claim(ctx, "df", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.MarkSent(ctx, "df", c.Attempts, OneCRequest{Ref: "R1", Number: "9", Filled: []string{"edrpou"}}, false)
	if err != nil || d.Fill == nil || !slices.Equal(d.Fill.Filled, []string{"edrpou"}) {
		t.Fatalf("sent %+v, %v", d.Fill, err)
	}
}
