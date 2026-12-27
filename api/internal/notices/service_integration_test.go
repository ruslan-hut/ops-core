package notices

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
)

// testRepo needs a disposable MongoDB: set OPSCORE_TEST_MONGO_URI to run. It
// works in a uniquely named database with the production indexes and drops
// it afterwards.
func testRepo(t *testing.T) *Repo {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" || testing.Short() {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("notices_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	if err := mongox.EnsureIndexes(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return NewRepo(db)
}

type fakeUsers map[string]auth.User

func (f fakeUsers) FindByID(_ context.Context, id string) (auth.User, error) {
	u, ok := f[id]
	if !ok {
		return auth.User{}, auth.ErrNotFound
	}
	return u, nil
}

var people = fakeUsers{
	"u1":   {ID: "u1", Email: "inna@x", Name: "Інна"},
	"u2":   {ID: "u2", Email: "mykhailo@x", Name: "Михайло"},
	"gone": {ID: "gone", Email: "left@x", AccountState: auth.AccountInactive},
	"bot":  {ID: "bot", Email: "agent@x", SystemRole: auth.SysAgent},
}

type inboxCall struct {
	typ, key, subject, text, objectKey, link string
	to                                       []string
}

type fakeInbox struct {
	mu    sync.Mutex
	calls []inboxCall
	fail  error
}

func (f *fakeInbox) WriteNotice(_ context.Context, typ, key, subject, text, objectKey, link string, to []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.calls = append(f.calls, inboxCall{typ, key, subject, text, objectKey, link, append([]string(nil), to...)})
	return nil
}

func (f *fakeInbox) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fakeTG struct{ sent chan string }

func (f fakeTG) NotifyNotice(_ context.Context, email, _, _, _, _ string) { f.sent <- email }

type tgCall struct{ email, subject, text, objectKey, link string }

type recTG struct{ sent chan tgCall }

func (f recTG) NotifyNotice(_ context.Context, email, subject, text, objectKey, link string) {
	f.sent <- tgCall{email, subject, text, objectKey, link}
}

// drain takes n Telegram sends and checks nothing more arrives.
func (f recTG) drain(t *testing.T, n int) []tgCall {
	t.Helper()
	var got []tgCall
	for range n {
		select {
		case c := <-f.sent:
			got = append(got, c)
		case <-time.After(2 * time.Second):
			t.Fatalf("telegram: got %d sends, want %d", len(got), n)
		}
	}
	select {
	case c := <-f.sent:
		t.Fatalf("telegram: unexpected send %+v", c)
	case <-time.After(50 * time.Millisecond):
	}
	return got
}

// stocked is a stock event as Normalize leaves it, so the wording under
// test is the one 1C's data produces.
func stocked(typ, sku, warehouse, key, url string) Event {
	e, err := Event{Type: typ, DedupKey: key, URL: url,
		Stock: &Stock{SKU: sku, Name: "Гель " + sku, Warehouse: warehouse,
			Available: num(3), Threshold: num(9.6), Day: "2026-12-04"}}.Normalize()
	if err != nil {
		panic(err)
	}
	return e
}

func ev(typ, key string) Event {
	return stocked(typ, strings.SplitN(key, "|", 2)[0], "Склад UA", key, "")
}

func TestDeliverAndDedup(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	inbox := &fakeInbox{}
	tg := fakeTG{sent: make(chan string, 10)}
	s := NewService(repo, people, inbox, tg)
	clock := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }

	if err := repo.SetRecipients(ctx, TypeStockBackInStock, []string{"u1", "u2", "gone", "bot", "missing"}, "admin@x"); err != nil {
		t.Fatal(err)
	}

	back := ev(TypeStockBackInStock, "SKU1|UA|back")
	out, err := s.Deliver(ctx, []Event{back, ev(TypeStockLow, "SKU1|UA|low"), back}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []Outcome{
		{DedupKey: "SKU1|UA|back", Status: StatusDelivered, Recipients: 2},
		{DedupKey: "SKU1|UA|low", Status: StatusNoRecipients},
		{DedupKey: "SKU1|UA|back", Status: StatusDuplicate},
	}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("outcome %d = %+v, want %+v", i, out[i], want[i])
		}
	}
	if inbox.count() != 1 {
		t.Fatalf("inbox writes = %d, want 1", inbox.count())
	}
	to := inbox.calls[0].to
	sort.Strings(to)
	if len(to) != 2 || to[0] != "inna@x" || to[1] != "mykhailo@x" {
		t.Errorf("recipients = %v: inactive and agent accounts must be left out", to)
	}
	got := []string{<-tg.sent, <-tg.sent}
	sort.Strings(got)
	if got[0] != "inna@x" || got[1] != "mykhailo@x" {
		t.Errorf("telegram = %v", got)
	}

	// Still inside the window: a repeat. Past it: delivered again.
	clock = clock.Add(DedupWindow - time.Minute)
	if out, _ := s.Deliver(ctx, []Event{back}, false); out[0].Status != StatusDuplicate {
		t.Errorf("inside the window: %v", out[0].Status)
	}
	clock = clock.Add(2 * time.Minute)
	if out, _ := s.Deliver(ctx, []Event{back}, false); out[0].Status != StatusDelivered {
		t.Errorf("past the window: %v", out[0].Status)
	}

	// The type that had nobody: once set, the same event goes out — nothing
	// was kept for it while there was no one to tell.
	if err := repo.SetRecipients(ctx, TypeStockLow, []string{"u2"}, "admin@x"); err != nil {
		t.Fatal(err)
	}
	if out, _ := s.Deliver(ctx, []Event{ev(TypeStockLow, "SKU1|UA|low")}, false); out[0].Status != StatusDelivered {
		t.Errorf("after recipients were set: %v", out[0].Status)
	}

	recs, err := repo.Recent(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var trace Record
	for _, r := range recs {
		if r.DedupKey == "SKU1|UA|back" {
			trace = r
		}
	}
	if trace.Delivered != 2 || trace.Repeats != 2 || len(trace.Recipients) != 2 {
		t.Errorf("trace = %+v", trace)
	}
}

func TestDryRunDeliversNothing(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	inbox := &fakeInbox{}
	s := NewService(repo, people, inbox, nil)
	_ = repo.SetRecipients(ctx, TypeStockLow, []string{"u1"}, "")

	out, err := s.Deliver(ctx, []Event{ev(TypeStockLow, "k")}, true)
	if err != nil || out[0].Status != StatusDryRun || out[0].Recipients != 1 {
		t.Fatalf("dry run = %+v, %v", out, err)
	}
	if out, _ := s.Deliver(ctx, []Event{ev(TypeStockLow, "k")}, false); out[0].Status != StatusDelivered {
		t.Errorf("a dry run must not claim the key: %v", out[0].Status)
	}
	if inbox.count() != 1 {
		t.Errorf("inbox writes = %d", inbox.count())
	}
}

// A failed inbox write gives the key back: 1C's retry is delivered, not
// swallowed as a repeat — for a new key and for one delivered before.
func TestFailedDeliveryReleasesKey(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	inbox := &fakeInbox{}
	s := NewService(repo, people, inbox, nil)
	clock := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	_ = repo.SetRecipients(ctx, TypeStockLow, []string{"u1"}, "")

	inbox.fail = errors.New("mongo down")
	if _, err := s.Deliver(ctx, []Event{ev(TypeStockLow, "new")}, false); err == nil {
		t.Fatal("inbox failure not reported")
	}
	inbox.fail = nil
	if out, _ := s.Deliver(ctx, []Event{ev(TypeStockLow, "new")}, false); out[0].Status != StatusDelivered {
		t.Errorf("retry of a new key: %v", out[0].Status)
	}

	clock = clock.Add(DedupWindow + time.Hour)
	inbox.fail = errors.New("mongo down")
	if _, err := s.Deliver(ctx, []Event{ev(TypeStockLow, "new")}, false); err == nil {
		t.Fatal("inbox failure not reported")
	}
	inbox.fail = nil
	if out, _ := s.Deliver(ctx, []Event{ev(TypeStockLow, "new")}, false); out[0].Status != StatusDelivered {
		t.Errorf("retry of a key delivered before: %v", out[0].Status)
	}
	if inbox.count() != 2 {
		t.Errorf("inbox writes = %d, want 2", inbox.count())
	}
}

// Two 1C jobs sending the same event at once deliver it once.
func TestConcurrentSameKey(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	inbox := &fakeInbox{}
	s := NewService(repo, people, inbox, nil)
	_ = repo.SetRecipients(ctx, TypeStockBackInStock, []string{"u1"}, "")

	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Deliver(ctx, []Event{ev(TypeStockBackInStock, "SKU9|PL|back")}, false); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if inbox.count() != 1 {
		t.Errorf("inbox writes = %d, want 1", inbox.count())
	}
}

func (f fakeUsers) FindByEmail(_ context.Context, email string) (auth.User, error) {
	for _, u := range f {
		if u.Email == email {
			return u, nil
		}
	}
	return auth.User{}, auth.ErrNotFound
}

func TestSetRecipientsHandler(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, people)
	put := func(typ, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/admin/notices/"+typ+"/recipients", strings.NewReader(body))
		rc := chi.NewRouteContext()
		rc.URLParams.Add("type", typ)
		r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rc))
		w := httptest.NewRecorder()
		h.SetRecipients(w, r)
		return w
	}
	tests := []struct {
		name, typ, body string
		code            int
		want            []string
	}{
		{"set, case and repeats folded", TypeStockLow, `{"emails":[" Inna@X ","inna@x","mykhailo@x"]}`, 200, []string{"u1", "u2"}},
		{"unknown person", TypeStockLow, `{"emails":["nobody@x"]}`, 422, []string{"u1", "u2"}},
		{"inactive person", TypeStockLow, `{"emails":["left@x"]}`, 422, []string{"u1", "u2"}},
		{"agent account", TypeStockLow, `{"emails":["agent@x"]}`, 422, []string{"u1", "u2"}},
		{"unknown type", "stock_gone", `{"emails":[]}`, 404, []string{"u1", "u2"}},
		{"cleared", TypeStockLow, `{"emails":[]}`, 200, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if w := put(tc.typ, tc.body); w.Code != tc.code {
				t.Fatalf("code = %d, body %s", w.Code, w.Body)
			}
			set, err := repo.Recipients(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			got := set[TypeStockLow]
			if len(got) != len(tc.want) {
				t.Fatalf("stored = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("stored = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func lowEv(sku string) Event {
	return stocked(TypeStockLow, sku, "Склад UA", sku+"|UA|stock_low", "https://b2b.example.com/p/"+sku)
}

// A batch of N events of one type is one inbox notice and one Telegram
// message per person, and an outcome per key.
func TestDeliverGroupsOneType(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	inbox := &fakeInbox{}
	tg := recTG{sent: make(chan tgCall, 20)}
	s := NewService(repo, people, inbox, tg)
	_ = repo.SetRecipients(ctx, TypeStockLow, []string{"u1", "u2"}, "")

	const n = 9
	evs := make([]Event, n)
	for i := range evs {
		evs[i] = lowEv(fmt.Sprintf("SKU%d", i))
	}
	out, err := s.Deliver(ctx, evs, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != n {
		t.Fatalf("outcomes = %d, want %d", len(out), n)
	}
	for i, o := range out {
		want := Outcome{DedupKey: evs[i].DedupKey, Status: StatusDelivered, Recipients: 2}
		if o != want {
			t.Errorf("outcome %d = %+v, want %+v", i, o, want)
		}
	}
	if inbox.count() != 1 {
		t.Fatalf("inbox writes = %d, want 1", inbox.count())
	}
	c := inbox.calls[0]
	if c.subject != "На мінімальних залишках — Склад UA: 9" || c.objectKey != "" || c.link != "" || len(c.to) != 2 {
		t.Errorf("group notice = %+v", c)
	}
	lines := strings.Split(c.text, "\n")
	if len(lines) != n || lines[0] != "Гель SKU0 (SKU0) — 3 шт. (поріг 10)" {
		t.Errorf("group lines = %q", lines)
	}
	sent := tg.drain(t, 2)
	for _, m := range sent {
		if m.subject != c.subject || m.text != c.text {
			t.Errorf("telegram = %+v", m)
		}
	}
	// Every key is marked: the same batch again is all duplicates.
	out, _ = s.Deliver(ctx, evs, false)
	for i, o := range out {
		if o.Status != StatusDuplicate {
			t.Errorf("resend %d = %v", i, o.Status)
		}
	}
	if inbox.count() != 1 {
		t.Errorf("a resend wrote the inbox: %d", inbox.count())
	}
	tg.drain(t, 0)
}

// Two types and a repeat: two groups, the repeat in neither.
func TestDeliverGroupsMixedBatch(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	inbox := &fakeInbox{}
	tg := recTG{sent: make(chan tgCall, 20)}
	s := NewService(repo, people, inbox, tg)
	_ = repo.SetRecipients(ctx, TypeStockLow, []string{"u1"}, "")
	_ = repo.SetRecipients(ctx, TypeStockBackInStock, []string{"u1", "u2"}, "")

	// SKU1 was delivered an hour ago.
	if _, err := s.Deliver(ctx, []Event{lowEv("SKU1")}, false); err != nil {
		t.Fatal(err)
	}
	tg.drain(t, 1)
	inbox.calls = nil

	batch := []Event{
		lowEv("SKU1"), // repeat
		ev(TypeStockBackInStock, "B1"),
		lowEv("SKU2"),
		ev(TypeStockBackInStock, "B2"),
		lowEv("SKU3"),
		lowEv("SKU2"), // repeat within the batch
	}
	out, err := s.Deliver(ctx, batch, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []Outcome{
		{DedupKey: "SKU1|UA|stock_low", Status: StatusDuplicate},
		{DedupKey: "B1", Status: StatusDelivered, Recipients: 2},
		{DedupKey: "SKU2|UA|stock_low", Status: StatusDelivered, Recipients: 1},
		{DedupKey: "B2", Status: StatusDelivered, Recipients: 2},
		{DedupKey: "SKU3|UA|stock_low", Status: StatusDelivered, Recipients: 1},
		{DedupKey: "SKU2|UA|stock_low", Status: StatusDuplicate},
	}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("outcome %d = %+v, want %+v", i, out[i], want[i])
		}
	}
	if inbox.count() != 2 {
		t.Fatalf("inbox writes = %d, want 2", inbox.count())
	}
	low, back := inbox.calls[0], inbox.calls[1]
	if low.typ != TypeStockLow || low.subject != "На мінімальних залишках — Склад UA: 2" ||
		strings.Count(low.text, "\n") != 1 || strings.Contains(low.text, "SKU1") {
		t.Errorf("low group = %+v", low)
	}
	if back.typ != TypeStockBackInStock || back.subject != "Знову в наявності — Склад UA: 2" {
		t.Errorf("back group = %+v", back)
	}
	tg.drain(t, 3)
}

// One event is delivered as it was sent, and a failed group gives back every
// key it claimed.
func TestDeliverSingleAndFailedGroup(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	inbox := &fakeInbox{}
	tg := recTG{sent: make(chan tgCall, 20)}
	s := NewService(repo, people, inbox, tg)
	_ = repo.SetRecipients(ctx, TypeStockLow, []string{"u1"}, "")

	one := lowEv("SKU1")
	if _, err := s.Deliver(ctx, []Event{one}, false); err != nil {
		t.Fatal(err)
	}
	c := inbox.calls[0]
	if c.subject != one.Subject || c.text != one.Text || c.objectKey != one.ObjectKey || c.link != one.URL || c.key != one.DedupKey {
		t.Errorf("single = %+v", c)
	}
	recs, err := repo.Recent(ctx, 10)
	if err != nil || len(recs) != 1 || recs[0].Stock == nil || recs[0].Stock.Name != "Гель SKU1" ||
		recs[0].Subject != "На мінімальних залишках: Гель SKU1 (SKU1)" {
		t.Errorf("trace = %+v, %v", recs, err)
	}
	if m := tg.drain(t, 1)[0]; m.subject != one.Subject || m.text != one.Text || m.objectKey != one.ObjectKey || m.link != one.URL {
		t.Errorf("single telegram = %+v", m)
	}

	batch := []Event{lowEv("SKU2"), lowEv("SKU3")}
	inbox.fail = errors.New("mongo down")
	if _, err := s.Deliver(ctx, batch, false); err == nil {
		t.Fatal("inbox failure not reported")
	}
	inbox.fail = nil
	out, err := s.Deliver(ctx, batch, false)
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range out {
		if o.Status != StatusDelivered {
			t.Errorf("retry %d = %v: the failed group must release every key", i, o.Status)
		}
	}
	tg.drain(t, 1)
}
