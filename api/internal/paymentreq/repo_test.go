package paymentreq

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// testRepo needs a disposable MongoDB: set OPSCORE_TEST_MONGO_URI to run. It
// works in a uniquely named database and drops it afterwards.
func testRepo(t *testing.T) (*Repo, *mongo.Database) {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("paymentreq_test_" + uuid.NewString()[:8])
	t.Cleanup(func() {
		ctx := context.Background()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	cards, err := NewCardCipher(testCardKey)
	if err != nil {
		t.Fatal(err)
	}
	return NewRepo(db, cards), db
}

func TestRepoUpsertLifecycle(t *testing.T) {
	r, db := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	q := Request{
		Ref: "r1", Number: "42", Date: now, Status: "Подготовка", StatusComment: "first",
		ApplicantRef: "e1", UnitRef: "u1", Amount: "1234.50",
		Account: "UA00", CardNumber: "4111", SyncedAt: now,
	}

	first, err := r.Upsert(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Created || first.Change != nil {
		t.Fatalf("first push: %+v", first)
	}

	again, err := r.Upsert(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.Change != nil {
		t.Fatalf("same push again: %+v", again)
	}

	q.Status, q.StatusComment, q.CardNumber = "Утверждено", "", ""
	moved, err := r.Upsert(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Change == nil || moved.Change.From != "Подготовка" || moved.Change.To != "Утверждено" {
		t.Fatalf("status change: %+v", moved)
	}

	var stored Request
	if err := db.Collection("payment_requests").FindOne(ctx, bson.M{"_id": "r1"}).Decode(&stored); err != nil {
		t.Fatal(err)
	}
	if stored.StatusComment != "" || stored.CardEnc != "" {
		t.Errorf("empty values must clear stored ones: %+v", stored)
	}
	if stored.Account != "UA00" || stored.Amount != "1234.50" || !stored.Active {
		t.Errorf("stored: %+v", stored)
	}
	if n, _ := db.Collection("payment_requests").CountDocuments(ctx, bson.M{}); n != 1 {
		t.Errorf("documents = %d, repeated pushes must not duplicate", n)
	}

	found, change, err := r.Retire(ctx, "r1", now)
	if err != nil || !found {
		t.Fatalf("retire: %v, %v", found, err)
	}
	if change == nil || !change.Deleted || change.Number != "42" || change.ApplicantRef != "e1" || change.UnitRef != "u1" {
		t.Errorf("retiring a live request must tell its author: %+v", change)
	}
	if found, again, _ := r.Retire(ctx, "r1", now.Add(time.Hour)); !found || again != nil {
		t.Errorf("a repeated mark: %v, %+v", found, again)
	}
	if found, _, _ := r.Retire(ctx, "unknown", now); found {
		t.Error("retiring an unknown ref reported found")
	}
	marked, err := r.Get(ctx, "r1")
	if err != nil || marked.Active || marked.DeletedAt == nil || !marked.DeletedAt.Equal(now) {
		t.Fatalf("a deleted request stays readable with its first mark's date: %+v, %v", marked, err)
	}

	q.Status = "Отказано"
	back, err := r.Upsert(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if back.Created || back.Change != nil {
		t.Errorf("a retired record coming back must be silent: %+v", back)
	}

	rows, err := r.ListForSync(ctx)
	if err != nil || len(rows) != 1 || rows[0].Ref != "r1" || !rows[0].Active || rows[0].Status != "Отказано" {
		t.Errorf("read-back: %+v, %v", rows, err)
	}
}

func TestRepoSetOneCAccessReplaces(t *testing.T) {
	r, db := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()

	for _, list := range [][]string{{"a", "b"}, {"b"}} {
		if err := r.SetOneCAccess(ctx, list, now); err != nil {
			t.Fatal(err)
		}
	}
	var doc struct {
		Employees []string `bson:"employees"`
	}
	if err := db.Collection("payment_request_access").FindOne(ctx, bson.M{"_id": accessDocID}).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(doc.Employees, []string{"b"}) {
		t.Errorf("employees = %v, the list must replace the previous one", doc.Employees)
	}
	for ref, want := range map[string]bool{"a": false, "b": true, "": false} {
		if got, err := r.HasOneCAccess(ctx, ref); err != nil || got != want {
			t.Errorf("HasOneCAccess(%q) = %v, %v", ref, got, err)
		}
	}
}

func TestRepoCardIsEncryptedAtRest(t *testing.T) {
	r, db := testRepo(t)
	ctx := context.Background()
	const card = "4111111111111111"

	if _, err := r.Upsert(ctx, Request{Ref: "r1", Status: "Подготовка", CardNumber: card}); err != nil {
		t.Fatal(err)
	}

	raw, err := db.Collection("payment_requests").FindOne(ctx, bson.M{"_id": "r1"}).Raw()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw.String(), card) {
		t.Fatalf("plain card number in the database: %s", raw)
	}

	got, err := r.CardNumber(ctx, "r1")
	if err != nil || got != card {
		t.Fatalf("CardNumber = %q, %v", got, err)
	}

	noKey := NewRepo(db, nil)
	if _, err := noKey.CardNumber(ctx, "r1"); !errors.Is(err, ErrCardUnreadable) {
		t.Errorf("no key: err = %v", err)
	}
	out, err := noKey.Upsert(ctx, Request{Ref: "r2", Status: "Подготовка", CardNumber: card})
	if err != nil || !out.CardDropped {
		t.Fatalf("no key: outcome %+v, err %v", out, err)
	}
	raw, err = db.Collection("payment_requests").FindOne(ctx, bson.M{"_id": "r2"}).Raw()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw.String(), card) {
		t.Fatalf("no key must not store the number: %s", raw)
	}
}

// The query and CanView are two statements of one rule, and a drift between them
// would show someone a row whose card then refuses them.
func TestRepoListVisibleAgreesWithCanView(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	seed := []Request{
		{Ref: "own", ApplicantRef: "author", UnitRef: "u1", ApproverRef: "deputy", Status: "s", Date: now},
		{Ref: "unit", ApplicantRef: "colleague", UnitRef: "u1", Status: "s", Date: now.Add(-time.Hour)},
		{Ref: "other", ApplicantRef: "stranger", UnitRef: "u2", Status: "s", Date: now.Add(-2 * time.Hour)},
		{Ref: "named", ApplicantRef: "stranger", UnitRef: "u2", ApproverRef: "deputy", Status: "s", Date: now.Add(-3 * time.Hour)},
		{Ref: "nounit", ApplicantRef: "stranger", Status: "s", Date: now.Add(-4 * time.Hour)},
		{Ref: "retired", ApplicantRef: "author", UnitRef: "u1", ApproverRef: "deputy", Status: "s", Date: now.Add(-5 * time.Hour)},
	}
	for _, q := range seed {
		q.SyncedAt = now
		if _, err := r.Upsert(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := r.Retire(ctx, "retired", now); err != nil {
		t.Fatal(err)
	}

	viewers := map[string]Viewer{
		"author with right":     {EmployeeRef: "author", Granted: true},
		"author without right":  {EmployeeRef: "author"},
		"named approver":        {EmployeeRef: "deputy"},
		"chief":                 {EmployeeRef: "boss", Scope: []string{"u1"}},
		"chief with empty unit": {EmployeeRef: "boss", Scope: []string{""}},
		"another chief":         {EmployeeRef: "boss2", Scope: []string{"u2"}},
		"unlinked with a right": {Granted: true},
		"nobody":                {EmployeeRef: "nobody"},
		"nothing at all":        {},
		"view all":              {ViewAll: true},
	}
	for name, v := range viewers {
		t.Run(name, func(t *testing.T) {
			got, total, err := r.ListVisible(ctx, v, ListFilter{}, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			gotRefs := make([]string, 0, len(got))
			for _, q := range got {
				gotRefs = append(gotRefs, q.Ref)
			}
			wantRefs := []string{}
			for _, q := range seed {
				if q.Ref != "retired" && v.CanView(q) {
					wantRefs = append(wantRefs, q.Ref)
				}
			}
			if !slices.Equal(gotRefs, wantRefs) || total != int64(len(wantRefs)) {
				t.Errorf("got %v (total %d), want %v", gotRefs, total, wantRefs)
			}

			got, _, err = r.ListVisible(ctx, v, ListFilter{WithDeleted: true}, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			gotRefs = gotRefs[:0]
			for _, q := range got {
				gotRefs = append(gotRefs, q.Ref)
			}
			wantRefs = wantRefs[:0]
			for _, q := range seed {
				if v.CanView(q) {
					wantRefs = append(wantRefs, q.Ref)
				}
			}
			if !slices.Equal(gotRefs, wantRefs) {
				t.Errorf("with deleted: got %v, want %v", gotRefs, wantRefs)
			}
		})
	}

	t.Run("paging keeps the total", func(t *testing.T) {
		v := Viewer{Scope: []string{"u1", "u2"}}
		page, total, err := r.ListVisible(ctx, v, ListFilter{}, 2, 1)
		if err != nil {
			t.Fatal(err)
		}
		if total != 4 || len(page) != 2 || page[0].Ref != "unit" || page[1].Ref != "other" {
			t.Errorf("total %d, page %v", total, page)
		}
	})
}

func TestRepoListFilterWithinAccess(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)

	seed := []Request{
		{Ref: "a1", ApplicantRef: "ann", UnitRef: "u1", Recipient: "ТОВ «Ромашка»", Date: day.Add(9 * time.Hour)},
		{Ref: "a2", ApplicantRef: "ann", UnitRef: "u1", Recipient: "ФОП Сидоренко", Date: day.AddDate(0, 0, -1).Add(23 * time.Hour)},
		{Ref: "b1", ApplicantRef: "bob", UnitRef: "u1", Recipient: "тов ромашка (філія)", Date: day.AddDate(0, 0, 1)},
		{Ref: "c1", ApplicantRef: "carl", UnitRef: "u2", Recipient: "ТОВ Ромашка", Date: day.Add(time.Hour)},
		{Ref: "x1", ApplicantRef: "ann", UnitRef: "u1", Recipient: "a.b*c", Date: day, Number: "0000000879", Amount: "1200.00"},
	}
	for _, q := range seed {
		q.Status, q.SyncedAt = "s", day
		if _, err := r.Upsert(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	chief := Viewer{Scope: []string{"u1"}}
	cases := []struct {
		name string
		f    ListFilter
		want []string
	}{
		{"one day, both ends", ListFilter{From: day, To: day.AddDate(0, 0, 1)}, []string{"a1", "x1"}},
		{"applicant", ListFilter{ApplicantRef: "ann"}, []string{"a1", "x1", "a2"}},
		{"recipient ignores case and stays in access", ListFilter{Recipient: "РОМАШКА"}, []string{"b1", "a1"}},
		{"recipient is literal text", ListFilter{Recipient: "b*"}, []string{"x1"}},
		{"together", ListFilter{From: day, ApplicantRef: "bob", Recipient: "ромаш"}, []string{"b1"}},
		{"query by number", ListFilter{Query: "879"}, []string{"x1"}},
		{"query by recipient", ListFilter{Query: "сидоренко"}, []string{"a2"}},
		{"query by amount", ListFilter{Query: "1 200,00"}, []string{"x1"}},
		{"query by whole amount", ListFilter{Query: "1200"}, []string{"x1"}},
		{"query stays in access", ListFilter{Query: "ромашка"}, []string{"b1", "a1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, total, err := r.ListVisible(ctx, chief, tc.f, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			refs := []string{}
			for _, q := range got {
				refs = append(refs, q.Ref)
			}
			if !slices.Equal(refs, tc.want) || total != int64(len(tc.want)) {
				t.Errorf("got %v (total %d), want %v", refs, total, tc.want)
			}
		})
	}

	t.Run("paging counts the filtered rows", func(t *testing.T) {
		page, total, err := r.ListVisible(ctx, chief, ListFilter{ApplicantRef: "ann"}, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		if total != 3 || len(page) != 1 || page[0].Ref != "x1" {
			t.Errorf("total %d, page %v", total, page)
		}
	})

	t.Run("applicants are the visible ones", func(t *testing.T) {
		got, err := r.VisibleApplicants(ctx, chief)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
		if !slices.Equal(got, []string{"ann", "bob"}) {
			t.Errorf("got %v", got)
		}
	})
}

func TestRepoListCarriesNoDetailsAndGetDoes(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	q := Request{
		Ref: "r1", ApplicantRef: "author", UnitRef: "u1", Status: "s", SyncedAt: time.Now().UTC(),
		Account: "UA00", BankName: "bank", CardNumber: "4000000000000002",
	}
	if _, err := r.Upsert(ctx, q); err != nil {
		t.Fatal(err)
	}
	rows, _, err := r.ListVisible(ctx, Viewer{Scope: []string{"u1"}}, ListFilter{}, 50, 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v %v", rows, err)
	}
	if rows[0].Account != "" || rows[0].BankName != "" || rows[0].CardEnc != "" {
		t.Errorf("list row carries details: %+v", rows[0])
	}
	full, err := r.Get(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if full.Account != "UA00" || full.BankName != "bank" || full.CardEnc == "" {
		t.Errorf("card row lost details: %+v", full)
	}
}

func TestRepoRetiredStaysReadableButOpensNoSection(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := r.Upsert(ctx, Request{Ref: "r1", ApplicantRef: "a", ApproverRef: "deputy", Status: "s", SyncedAt: now}); err != nil {
		t.Fatal(err)
	}
	named, err := r.IsNamedApprover(ctx, "deputy")
	if err != nil || !named {
		t.Fatalf("named: %v %v", named, err)
	}
	if named, _ := r.IsNamedApprover(ctx, ""); named {
		t.Error("an empty ref must not match requests with no approver")
	}
	if _, _, err := r.Retire(ctx, "r1", now); err != nil {
		t.Fatal(err)
	}
	if named, _ := r.IsNamedApprover(ctx, "deputy"); named {
		t.Error("a retired request still opens the section")
	}
	if q, err := r.Get(ctx, "r1"); err != nil || q.Active {
		t.Errorf("a retired request must stay readable: %+v, %v", q, err)
	}
	if _, err := r.Get(ctx, "unknown"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown request: %v", err)
	}
}

func TestRepoRemoveOneCAccessAndJournal(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	if err := r.RemoveOneCAccess(ctx, "e1", now); err != nil {
		t.Fatalf("no list yet must be fine: %v", err)
	}
	if err := r.SetOneCAccess(ctx, []string{"e1", "e2"}, now); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveOneCAccess(ctx, "e1", now); err != nil {
		t.Fatal(err)
	}
	if has, _ := r.HasOneCAccess(ctx, "e1"); has {
		t.Error("e1 must be off the list")
	}
	if has, _ := r.HasOneCAccess(ctx, "e2"); !has {
		t.Error("e2 must stay on the list")
	}

	on := true
	for i, actor := range []string{"first@x", "second@x"} {
		if err := r.RecordAccessChange(ctx, AccessChange{At: now.Add(time.Duration(i) * time.Minute), Actor: actor, UserID: "u1", ViewAll: &on}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.RecordAccessChange(ctx, AccessChange{At: now, Actor: "other@x", UserID: "u2", Granted: &on}); err != nil {
		t.Fatal(err)
	}
	rows, err := r.AccessChanges(ctx, "u1", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Actor != "second@x" || rows[1].Actor != "first@x" || rows[0].ViewAll == nil || rows[0].Granted != nil {
		t.Fatalf("rows: %+v", rows)
	}
}

func TestRepoProvisionalRowGivesWayToThePush(t *testing.T) {
	r, db := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	coll := db.Collection("payment_requests")

	prov := Request{Ref: "R1", Number: "000123", Date: now, Status: "Подготовка", Amount: "12500.00",
		ApplicantRef: "author", UnitRef: "u1", Recipient: "Rent", SyncedAt: now}
	ok, err := r.InsertProvisional(ctx, prov)
	if err != nil || !ok {
		t.Fatalf("insert: %v, %v", ok, err)
	}

	got, err := r.Get(ctx, "R1")
	if err != nil || !got.Provisional || got.Number != "000123" {
		t.Fatalf("get: %+v, %v", got, err)
	}
	viewers := []struct {
		name string
		v    Viewer
		sees bool
	}{
		{"author with the right", Viewer{EmployeeRef: "author", Granted: true}, true},
		{"chief of the unit", Viewer{EmployeeRef: "chief", Scope: []string{"u1"}}, true},
		{"stranger", Viewer{EmployeeRef: "stranger", Granted: true, Scope: []string{"u2"}}, false},
	}
	for _, vt := range viewers {
		rows, total, err := r.ListVisible(ctx, vt.v, ListFilter{}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		if (total == 1) != vt.sees || vt.v.CanView(got) != vt.sees || len(rows) != int(total) {
			t.Errorf("%s: total %d, CanView %v, want sees %v", vt.name, total, vt.v.CanView(got), vt.sees)
		}
	}
	sync, err := r.ListForSync(ctx)
	if err != nil || len(sync) != 0 {
		t.Fatalf("read-back must not offer a provisional row to 1C: %+v, %v", sync, err)
	}

	push := Request{Ref: "R1", Number: "000123", Date: now.Add(-time.Minute), Status: "Утверждено", Amount: "12500.00",
		Currency: "UAH", ApplicantRef: "author", UnitRef: "u1", ApproverRef: "boss", Recipient: "Rent",
		RecipientKind: "СтатьиЗатрат", ChangedAt: now, SyncedAt: now.Add(time.Second)}
	out, err := r.Upsert(ctx, push)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Created || out.Change != nil {
		t.Fatalf("push over a provisional row: %+v", out)
	}
	if ok, err := r.InsertProvisional(ctx, prov); err != nil || ok {
		t.Fatalf("provisional over a pushed row: %v, %v", ok, err)
	}
	got, err = r.Get(ctx, "R1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Provisional || got.Status != "Утверждено" || got.Currency != "UAH" || got.ApproverRef != "boss" {
		t.Fatalf("after the push: %+v", got)
	}
	if n, err := coll.CountDocuments(ctx, bson.M{}); err != nil || n != 1 {
		t.Fatalf("documents %d, %v", n, err)
	}
	if n, err := coll.CountDocuments(ctx, bson.M{"provisional": bson.M{"$exists": true}}); err != nil || n != 0 {
		t.Fatalf("mark left behind: %d, %v", n, err)
	}
	if sync, err := r.ListForSync(ctx); err != nil || len(sync) != 1 {
		t.Fatalf("read-back after the push: %+v, %v", sync, err)
	}
}

func TestRepoApplicantsSkipDeleted(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, q := range []Request{
		{Ref: "live", ApplicantRef: "ann", UnitRef: "u1", Status: "s", SyncedAt: now},
		{Ref: "gone", ApplicantRef: "bob", UnitRef: "u1", Status: "s", SyncedAt: now},
	} {
		if _, err := r.Upsert(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := r.Retire(ctx, "gone", now); err != nil {
		t.Fatal(err)
	}
	got, err := r.VisibleApplicants(ctx, Viewer{Scope: []string{"u1"}})
	if err != nil || !slices.Equal(got, []string{"ann"}) {
		t.Errorf("applicants %v, %v: the filter offers no one the default list hides", got, err)
	}
}

func TestRepoDeletionMark(t *testing.T) {
	r, db := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	coll := db.Collection("payment_requests")

	for _, ref := range []string{"live", "gone", "legacy"} {
		if _, err := r.Upsert(ctx, Request{Ref: ref, Number: ref, ApplicantRef: "a", Status: "Подготовка", SyncedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := r.Retire(ctx, "gone", now); err != nil {
		t.Fatal(err)
	}
	// Retired before deleted_at existed: only active and synced_at were set.
	legacyAt := now.Add(-time.Hour)
	if _, err := coll.UpdateOne(ctx, bson.M{"_id": "legacy"}, bson.M{"$set": bson.M{"active": false, "synced_at": legacyAt}}); err != nil {
		t.Fatal(err)
	}

	if found, change, err := r.Retire(ctx, "legacy", now); err != nil || !found || change != nil {
		t.Fatalf("legacy repeat: %v, %+v, %v", found, change, err)
	}
	legacy, err := r.Get(ctx, "legacy")
	if err != nil || legacy.DeletedAt == nil || !legacy.DeletedAt.Equal(legacyAt) {
		t.Errorf("a legacy mark keeps its time from synced_at: %+v, %v", legacy.DeletedAt, err)
	}

	out, err := r.Upsert(ctx, Request{Ref: "gone", Number: "gone", ApplicantRef: "a", Status: "Утверждено", SyncedAt: now})
	if err != nil || out.Change != nil || out.Created {
		t.Fatalf("restore must be silent: %+v, %v", out, err)
	}
	back, err := r.Get(ctx, "gone")
	if err != nil || !back.Active || back.DeletedAt != nil {
		t.Errorf("1C took the mark off: %+v, %v", back, err)
	}
	sync, err := r.ListForSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	active := map[string]bool{}
	for _, row := range sync {
		active[row.Ref] = row.Active
	}
	if !active["live"] || !active["gone"] || active["legacy"] || len(active) != 3 {
		t.Errorf("read-back keeps active=false for a deleted request: %v", active)
	}
}

// A push that 1C changed before the stored one (a late retry, a reordered
// batch) leaves the row as it is; one without ДатаИзменения still lands.
func TestRepoUpsertSkipsOlderPush(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Millisecond)

	prov := Request{Ref: "R9", Number: "9", Date: t0, Status: "Подготовка", Amount: "1.00", SyncedAt: t0, ChangedAt: t0.Add(time.Hour)}
	if ok, err := r.InsertProvisional(ctx, prov); err != nil || !ok {
		t.Fatalf("provisional: %v %v", ok, err)
	}
	newer := Request{Ref: "R9", Number: "9", Date: t0, Status: "Утверждено", Amount: "1.00", SyncedAt: t0, ChangedAt: t0}
	if out, err := r.Upsert(ctx, newer); err != nil || out.Stale {
		t.Fatalf("push over a provisional row: %+v %v", out, err)
	}

	older := newer
	older.Status, older.ChangedAt = "Подготовка", t0.Add(-time.Minute)
	out, err := r.Upsert(ctx, older)
	if err != nil || !out.Stale || out.Change != nil {
		t.Fatalf("older push: %+v %v", out, err)
	}
	if got, _ := r.Get(ctx, "R9"); got.Status != "Утверждено" {
		t.Errorf("older push overwrote the row: %s", got.Status)
	}

	same := newer
	same.StatusComment = "re-sent"
	if out, err := r.Upsert(ctx, same); err != nil || out.Stale {
		t.Fatalf("same ДатаИзменения: %+v %v", out, err)
	}

	undated := newer
	undated.Status, undated.ChangedAt = "Оплачено", time.Time{}
	if out, err := r.Upsert(ctx, undated); err != nil || out.Stale {
		t.Fatalf("undated push: %+v %v", out, err)
	}
	if got, _ := r.Get(ctx, "R9"); got.Status != "Оплачено" {
		t.Errorf("undated push did not land: %s", got.Status)
	}
}

func TestRepoCashAndStatusFilter(t *testing.T) {
	r, _ := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	for i, q := range []Request{
		{Ref: "new", UnitRef: "u1", Status: "ready", CashRef: "c1", Cash: "Renamed"},
		{Ref: "old", UnitRef: "u1", Status: "draft", CashRef: "c1", Cash: "Before"},
		{Ref: "two", UnitRef: "u1", Status: "ready", CashRef: "c2", Cash: "Second"},
		{Ref: "none", UnitRef: "u1", Status: "ready"},
		{Ref: "gone", UnitRef: "u1", Status: "refused", CashRef: "c3", Cash: "Gone"},
		{Ref: "alien", UnitRef: "u2", Status: "alien", CashRef: "c4", Cash: "Alien"},
	} {
		q.Date, q.SyncedAt = now.AddDate(0, 0, -i), now
		if _, err := r.Upsert(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := r.Retire(ctx, "gone", now); err != nil {
		t.Fatal(err)
	}
	chief := Viewer{Scope: []string{"u1"}}

	for _, tc := range []struct {
		name string
		f    ListFilter
		want []string
	}{
		{"cash desk", ListFilter{CashRef: "c1"}, []string{"new", "old"}},
		{"status", ListFilter{Status: "ready"}, []string{"new", "two", "none"}},
		{"both", ListFilter{CashRef: "c1", Status: "ready"}, []string{"new"}},
		{"with the search", ListFilter{Status: "ready", Query: "zzz"}, []string{}},
		{"stays in access", ListFilter{CashRef: "c4"}, []string{}},
		{"deleted on request", ListFilter{Status: "refused", WithDeleted: true}, []string{"gone"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, total, err := r.ListVisible(ctx, chief, tc.f, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			refs := []string{}
			for _, q := range got {
				refs = append(refs, q.Ref)
			}
			if !slices.Equal(refs, tc.want) || total != int64(len(tc.want)) {
				t.Errorf("got %v (total %d), want %v", refs, total, tc.want)
			}
		})
	}

	statuses, err := r.VisibleStatuses(ctx, chief)
	slices.Sort(statuses)
	if err != nil || !slices.Equal(statuses, []string{"draft", "ready"}) {
		t.Errorf("statuses %v, %v", statuses, err)
	}
	cash, err := r.VisibleCashDesks(ctx, chief)
	slices.SortFunc(cash, func(a, b CashDesk) int { return strings.Compare(a.Ref, b.Ref) })
	if err != nil || !slices.Equal(cash, []CashDesk{{Ref: "c1", Name: "Renamed"}, {Ref: "c2", Name: "Second"}}) {
		t.Errorf("cash desks %v, %v", cash, err)
	}
	if cash, err = r.VisibleCashDesks(ctx, Viewer{}); err != nil || len(cash) != 0 {
		t.Errorf("no access: %v, %v", cash, err)
	}
}
