package paymentreq

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type fakeRecipient struct {
	rows      []Request
	err       error
	recipient string
}

func (f *fakeRecipient) ToRecipient(_ context.Context, recipient string, _ time.Time, _ int64) ([]Request, error) {
	f.recipient = recipient
	return f.rows, f.err
}

func similarRouter(v Viewer, store recipientRequests) http.Handler {
	h := (&DraftHandler{viewers: fixedViewer{v: v}}).WithSimilar(store)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(httpx.WithClaims(req.Context(), &httpx.Claims{UserID: "u"})))
		})
	})
	r.Get("/similar", h.FormSimilar)
	return r
}

func TestFormSimilar(t *testing.T) {
	author := Viewer{EmployeeRef: "me", Granted: true}
	store := &fakeRecipient{rows: []Request{
		{Ref: "mine", Number: "N-1", ApplicantRef: "me", Amount: "1000", Status: "Утверждено"},
		{Ref: "theirs", Number: "N-2", ApplicantRef: "other", UnitRef: "u9", Amount: "1000.00"},
		{Ref: "other-sum", Number: "N-3", ApplicantRef: "me", Amount: "1000.50"},
		{Ref: "sent", Number: "N-4", ApplicantRef: "me", Amount: "1000"},
	}}
	path := "/similar?" + url.Values{"recipient": {"ТОВ Ромашка"}, "amount": {"1000.00"}, "exclude": {"SENT"}}.Encode()
	rec, out := call(t, similarRouter(author, store), http.MethodGet, path, "")
	if rec.Code != http.StatusOK || store.recipient != "ТОВ Ромашка" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	matches := out["matches"].([]any)
	if len(matches) != 1 || matches[0].(map[string]any)["number"] != "N-1" || out["hidden"] != float64(1) || out["days"] != float64(60) {
		t.Errorf("answer %v", out)
	}
	if body := rec.Body.String(); strings.Contains(body, "N-2") || strings.Contains(body, "theirs") {
		t.Errorf("another's request leaked: %s", body)
	}

	t.Run("no amount, no search", func(t *testing.T) {
		store := &fakeRecipient{rows: store.rows}
		rec, out := call(t, similarRouter(author, store), http.MethodGet, "/similar?recipient=x", "")
		if rec.Code != http.StatusOK || len(out["matches"].([]any)) != 0 || store.recipient != "" {
			t.Errorf("%d %v", rec.Code, out)
		}
	})
	t.Run("only a writer asks", func(t *testing.T) {
		rec, _ := call(t, similarRouter(Viewer{EmployeeRef: "me"}, store), http.MethodGet, path, "")
		if rec.Code != http.StatusForbidden {
			t.Errorf("status %d", rec.Code)
		}
	})
	t.Run("store down", func(t *testing.T) {
		rec, _ := call(t, similarRouter(author, &fakeRecipient{err: errors.New("down")}), http.MethodGet, path, "")
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("status %d", rec.Code)
		}
	})
}

func TestAmountKey(t *testing.T) {
	for in, want := range map[string]string{
		"1000": "1000", "1000.00": "1000", "1000.50": "1000.5", " 0012.10 ": "12.1",
		"0": "0", "0.00": "0", "": "", "1 000": "", "1000,00": "", "-5": "", "1.2.3": "",
	} {
		if got := amountKey(in); got != want {
			t.Errorf("amountKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRepoToRecipient(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, q := range []Request{
		{Ref: "new", Recipient: "ТОВ «Ромашка»", Date: now.Add(-time.Hour), Account: "UA00", SyncedAt: now},
		{Ref: "case", Recipient: "тов «ромашка»", Date: now.Add(-2 * time.Hour), SyncedAt: now},
		{Ref: "old", Recipient: "ТОВ «Ромашка»", Date: now.AddDate(0, 0, -61), SyncedAt: now},
		{Ref: "longer", Recipient: "ТОВ «Ромашка» (філія)", Date: now, SyncedAt: now},
		{Ref: "gone", Recipient: "ТОВ «Ромашка»", Date: now, SyncedAt: now},
	} {
		if _, err := r.Upsert(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := r.Retire(ctx, "gone", now); err != nil {
		t.Fatal(err)
	}
	got, err := r.ToRecipient(ctx, " ТОВ «Ромашка» ", now.Add(-similarWindow), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Ref != "new" || got[1].Ref != "case" || got[0].Account != "" {
		t.Errorf("got %+v", got)
	}
	if none, err := r.ToRecipient(ctx, "  ", now.Add(-similarWindow), 10); err != nil || len(none) != 0 {
		t.Errorf("empty recipient: %v, %v", none, err)
	}
}
