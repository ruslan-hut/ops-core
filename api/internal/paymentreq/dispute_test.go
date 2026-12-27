package paymentreq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDisputes1C is 1C's /disputes: one appeal per draft id, kept until the
// test resolves it, and PUT refused with DISPUTE_OPEN while it is open.
type fakeDisputes1C struct {
	mu       sync.Mutex
	appeals  map[string]*DisputeAnswer
	bodies   map[string]disputePayload
	posts    int
	puts     int
	disabled bool
}

func newFakeDisputes1C() *fakeDisputes1C {
	return &fakeDisputes1C{appeals: map[string]*DisputeAnswer{}, bodies: map[string]disputePayload{}}
}

func (f *fakeDisputes1C) resolve(id, comment string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appeals[id].Status, f.appeals[id].Comment = DisputeResolved, comment
}

func (f *fakeDisputes1C) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	write := func(status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/disputes/"):
		id := strings.TrimPrefix(r.URL.Path, "/disputes/")
		a := f.appeals[id]
		if r.Method == http.MethodGet {
			if a == nil {
				write(http.StatusNotFound, map[string]string{"error": "Звернення не знайдено", "error_code": "NOT_FOUND"})
				return
			}
			write(http.StatusOK, a)
			return
		}
		f.posts++
		if a != nil {
			out := *a
			out.Created = false
			write(http.StatusOK, out)
			return
		}
		var p disputePayload
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &p)
		f.bodies[id] = p
		f.appeals[id] = &DisputeAnswer{Ref: "S-" + id, Number: "00" + id, Status: DisputeOpen}
		out := *f.appeals[id]
		out.Created = true
		write(http.StatusCreated, out)
	case strings.HasPrefix(r.URL.Path, "/requests/"):
		f.puts++
		id := strings.TrimPrefix(r.URL.Path, "/requests/")
		if a := f.appeals[id]; a != nil && a.Status == DisputeOpen {
			write(http.StatusBadRequest, map[string]string{"error": "Заявка чекає рішення фінвідділу", "error_code": CodeDisputeOpen})
			return
		}
		write(http.StatusCreated, map[string]any{"ref": "R-" + id, "number": "7", "created": true})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type fakeDisputeSink struct{ got []string }

func (f *fakeDisputeSink) WritePaymentDisputeResolved(_ context.Context, draftID, number, comment, recipient string) error {
	f.got = append(f.got, strings.Join([]string{draftID, number, comment, recipient}, "|"))
	return nil
}

func TestOneCDisputeClient(t *testing.T) {
	fake := newFakeDisputes1C()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	c := NewOneCClient(srv.URL, "u", "p", time.Second)
	ctx := context.Background()

	if _, err := c.Dispute(ctx, "d1"); !errors.Is(err, ErrDisputeNotFound) {
		t.Fatalf("no appeal: %v", err)
	}
	a, err := c.OpenDispute(ctx, "d1", disputePayload{Employee: "e1", Reason: DisputeIBAN})
	if err != nil || a.Status != DisputeOpen || !a.Created || a.Number == "" {
		t.Fatalf("open: %+v, %v", a, err)
	}
	if again, err := c.OpenDispute(ctx, "d1", disputePayload{Employee: "e1", Reason: DisputeIBAN}); err != nil || again.Created || again.Ref != a.Ref {
		t.Fatalf("repeat: %+v, %v", again, err)
	}
	if fake.posts != 2 || len(fake.appeals) != 1 {
		t.Fatalf("posts %d, appeals %d", fake.posts, len(fake.appeals))
	}
	fake.resolve("d1", "card fixed")
	if got, err := c.Dispute(ctx, "d1"); err != nil || got.Status != DisputeResolved || got.Comment != "card fixed" {
		t.Fatalf("resolved: %+v, %v", got, err)
	}
}

func TestDisputeRecipient(t *testing.T) {
	tests := []struct {
		name                string
		f                   DraftFields
		code, iban, wantNam string
	}{
		{"new supplier", DraftFields{NewSupplier: &NewSupplier{Code: "14360570", IBAN: "UA1", Name: "N"}}, "14360570", "UA1", "N"},
		{"typed IBAN, code off the document", DraftFields{Analytics: &Pick{Ref: "k1", Name: "K", Code: "1"},
			NewAccount: "UA2", Document: &DocumentRef{RecipientCode: "14360570"}}, "14360570", "UA2", "K"},
		{"typed IBAN, code from 1C", DraftFields{Analytics: &Pick{Ref: "k1", Name: "K", Code: "1"}, NewAccount: "UA2"}, "1", "UA2", "K"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, iban, name := disputeRecipient(tt.f)
			if code != tt.code || iban != tt.iban || name != tt.wantNam {
				t.Fatalf("got %q %q %q", code, iban, name)
			}
		})
	}
}

func TestDisputeLifecycle(t *testing.T) {
	_, db := testRepo(t)
	ctx := context.Background()
	fake := newFakeDisputes1C()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	onec := NewOneCClient(srv.URL, "u", "p", time.Second)
	repo := NewDraftRepo(db)
	sink := &fakeDisputeSink{}
	files := fakeFiles{{Name: "inv.pdf", Data: []byte("%PDF")}}
	svc := NewDisputes(repo, onec, files, sink)
	sender := NewSender(repo, onec, files, time.Second)

	fields := DraftFields{Cash: &Pick{Ref: "c1"}, Operation: OperationSupplier, Analytics: &Pick{Ref: "k1", Name: "K"},
		PayMethod: PayAccount, NewAccount: "UA213223130000026007233566001", Amount: "10.00", Purpose: "p"}
	fields.Normalize()
	insert := func(t *testing.T, id string) Draft {
		t.Helper()
		now := time.Now().UTC()
		d := Draft{ID: id, AuthorID: "u1", AuthorEmail: "a@x", EmployeeRef: "e1", Status: DraftEditing,
			DraftFields: fields, CreatedAt: now, UpdatedAt: now}
		if err := repo.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
		return d
	}

	t.Run("an appeal parks the draft, a repeat makes no second one, the decision gives it back", func(t *testing.T) {
		d := insert(t, "d1")
		out, open, err := svc.Open(ctx, d, DisputeIBAN)
		if err != nil || !open || out.Status != DraftDispute || out.Dispute == nil || out.Dispute.Number != "00d1" {
			t.Fatalf("open: %+v, %v, %v", out.Dispute, open, err)
		}
		if b := fake.bodies["d1"]; b.Reason != DisputeIBAN || b.IBAN != fields.NewAccount || b.Name != "K" ||
			b.Amount != "10.00" || b.Cash != "c1" || len(b.Files) != 1 {
			t.Fatalf("body %+v", b)
		}
		if _, _, err := svc.Open(ctx, out, DisputeIBAN); !errors.Is(err, ErrDraftLocked) {
			t.Fatalf("a parked draft opened again: %v", err)
		}
		if len(fake.appeals) != 1 {
			t.Fatalf("appeals %d", len(fake.appeals))
		}
		if still, err := svc.Refresh(ctx, out); err != nil || still.Status != DraftDispute {
			t.Fatalf("still open: %+v, %v", still.Status, err)
		}
		fake.resolve("d1", "card fixed")
		back, err := svc.Refresh(ctx, out)
		if err != nil || back.Status != DraftEditing || back.Dispute.Status != DisputeResolved ||
			back.Dispute.Comment != "card fixed" || back.Dispute.ResolvedAt == nil {
			t.Fatalf("resolved: %+v %+v, %v", back.Status, back.Dispute, err)
		}
		if len(sink.got) != 1 || sink.got[0] != "d1|00d1|card fixed|a@x" {
			t.Fatalf("notices %v", sink.got)
		}
		// The author sends again: finance fixed the cards, PUT goes through.
		if _, err := repo.Queue(ctx, "d1", ""); err != nil {
			t.Fatal(err)
		}
		sent, err := sender.SendNow(ctx, "d1")
		if err != nil || sent.Status != DraftSent || sent.OneCRef != "R-d1" {
			t.Fatalf("resend: %+v, %v", sent.Status, err)
		}
	})

	t.Run("sending again into a decided appeal leaves the draft with its author", func(t *testing.T) {
		d := insert(t, "d2")
		out, _, err := svc.Open(ctx, d, DisputeSupplier)
		if err != nil {
			t.Fatal(err)
		}
		fake.resolve("d2", "no change")
		back, err := svc.Refresh(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		again, open, err := svc.Open(ctx, back, DisputeSupplier)
		if err != nil || open || again.Status != DraftEditing || again.Dispute.Comment != "no change" {
			t.Fatalf("again: %+v %+v, %v, %v", again.Status, again.Dispute, open, err)
		}
	})

	t.Run("1C refusing PUT with DISPUTE_OPEN parks the draft instead of failing", func(t *testing.T) {
		insert(t, "d3")
		fake.mu.Lock()
		fake.appeals["d3"] = &DisputeAnswer{Ref: "S-d3", Number: "003", Status: DisputeOpen}
		fake.mu.Unlock()
		if _, err := repo.Queue(ctx, "d3", ""); err != nil {
			t.Fatal(err)
		}
		d, err := sender.SendNow(ctx, "d3")
		if err != nil || d.Status != DraftDispute || d.Dispute == nil || d.Dispute.Status != DisputeOpen {
			t.Fatalf("parked: %+v %+v, %v", d.Status, d.Dispute, err)
		}
		ds, err := repo.ListDisputed(ctx)
		if err != nil || len(ds) != 1 || ds[0].ID != "d3" {
			t.Fatalf("listed %d, %v", len(ds), err)
		}
		fake.resolve("d3", "")
		svc.sweep(ctx)
		if got, _ := repo.Get(ctx, "d3"); got.Status != DraftEditing {
			t.Fatalf("after the sweep: %s", got.Status)
		}
	})

	t.Run("a draft waiting on finance may be deleted", func(t *testing.T) {
		d := insert(t, "d5")
		if _, _, err := svc.Open(ctx, d, DisputeIBAN); err != nil {
			t.Fatal(err)
		}
		if err := repo.Delete(ctx, "d5"); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if _, err := repo.Get(ctx, "d5"); !errors.Is(err, ErrDraftNotFound) {
			t.Fatalf("still there: %v", err)
		}
	})

	t.Run("an appeal 1C no longer has counts as decided", func(t *testing.T) {
		now := time.Now().UTC()
		if err := repo.Insert(ctx, Draft{ID: "d4", AuthorID: "u1", Status: DraftDispute, DraftFields: fields,
			Dispute: &Dispute{Status: DisputeOpen, OpenedAt: now}, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		d, _ := repo.Get(ctx, "d4")
		back, err := svc.Refresh(ctx, d)
		if err != nil || back.Status != DraftEditing {
			t.Fatalf("gone: %+v, %v", back.Status, err)
		}
	})
}
