package influence

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFindLayout(t *testing.T) {
	l, err := findLayout([]string{"Код", "Артикул", "Назва", "Є зразок для контенту", "Нотатки"})
	if err != nil {
		t.Fatal(err)
	}
	if l.code != 0 || l.article != 1 || l.name != 2 || l.flag != 3 {
		t.Fatalf("got %+v", l)
	}
}

// Without the flag column there is nothing to sync, and guessing would clear
// every product's flag — so it is an error, not an empty run.
func TestFindLayoutNeedsTheFlagColumn(t *testing.T) {
	if _, err := findLayout([]string{"Код", "Артикул", "Назва"}); err == nil {
		t.Fatal("a sheet without the sample column should be refused")
	}
}

// With no way to say which product a row is about, the run would match
// nothing; say so instead.
func TestFindLayoutNeedsAKey(t *testing.T) {
	if _, err := findLayout([]string{"Є зразок", "Коментар"}); err == nil {
		t.Fatal("a sheet with no article, code or name should be refused")
	}
}

func TestTruthy(t *testing.T) {
	for _, yes := range []string{"1", "+", "так", "Так ", "ТАК", "да", "є", "yes", "TRUE", "✓", "v", "x"} {
		if !truthy(yes) {
			t.Errorf("%q should read as a sample", yes)
		}
	}
	for _, no := range []string{"", " ", "0", "-", "ні", "нет", "no", "false", "скоро"} {
		if truthy(no) {
			t.Errorf("%q should not read as a sample", no)
		}
	}
}

func TestNormKey(t *testing.T) {
	if normKey("  ART  1 ") != "art 1" || normKey("Гель-лак  Rouge") != "гель-лак rouge" {
		t.Error("a key ignores case and runs of spaces")
	}
}

func TestMatchRowPrefersArticleThenCodeThenName(t *testing.T) {
	byArticle := map[string]Product{"art-1": {Ref: "P1"}}
	byCode := map[string]Product{"000123": {Ref: "P2"}}
	byName := map[string]Product{"гель-лак": {Ref: "P3"}}
	l := sampleLayout{article: 0, code: 1, name: 2, flag: 3}

	cases := []struct {
		row  []string
		want string
	}{
		{[]string{"ART-1", "000123", "Гель-лак"}, "P1"},
		{[]string{"", "000123", "Гель-лак"}, "P2"},
		{[]string{"", "", "Гель-лак"}, "P3"},
	}
	for _, c := range cases {
		p, ok := matchRow(c.row, l, byArticle, byCode, byName)
		if !ok || p.Ref != c.want {
			t.Errorf("row %v matched %q (%v), want %q", c.row, p.Ref, ok, c.want)
		}
	}
	if _, ok := matchRow([]string{"nope", "nope", "nope"}, l, byArticle, byCode, byName); ok {
		t.Error("a row that matches nothing must be reported, not guessed at")
	}
}

func TestCellText(t *testing.T) {
	cases := map[any]string{
		nil:          "",
		" x ":        "x",
		true:         "TRUE",
		float64(12):  "12",
		float64(1.5): "1.5",
	}
	for in, want := range cases {
		if got := cellText(in); got != want {
			t.Errorf("cellText(%v) = %q, want %q", in, got, want)
		}
	}
}

// The two questions a manager asks of a novelty: can we shoot it, can we ship
// it. A sample answers the first, free stock the second — they are separate on
// purpose, because a sample arrives long before the pallet.
func TestReadiness(t *testing.T) {
	content, ads := readiness(Product{HasSample: true}, nil)
	if !content || ads {
		t.Errorf("sample only: content=%v ads=%v", content, ads)
	}
	content, ads = readiness(Product{}, []Stock{{Free: 0}, {Free: 3}})
	if content || !ads {
		t.Errorf("stock only: content=%v ads=%v", content, ads)
	}
	if _, ads := readiness(Product{}, []Stock{{Free: 0, ThreeWeeks: 10}}); ads {
		t.Error("nothing free is not ready for ads")
	}
}

func TestSheetNotConfigured(t *testing.T) {
	if (&SampleSheet{}).Configured() {
		t.Error("an empty sheet is not configured")
	}
	if !(&SampleSheet{id: "x", creds: "/tmp/creds.json"}).Configured() {
		t.Error("an id and credentials are enough to try")
	}
	if _, err := (&SampleSheet{}).Rows(nil); err != ErrSamplesNotConfigured {
		t.Errorf("err = %v", err)
	}
}

// The request and the decoding, without Google: a preset client means no
// credentials are read, so this exercises the path a real run takes.
func TestSheetRows(t *testing.T) {
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"values":[["Артикул","Є зразок"],["ART-1",true],["ART-2",12]]}`))
	}))
	defer srv.Close()

	sheet := &SampleSheet{id: "sheet-id", title: "Товари!A:Z", creds: "unused", base: srv.URL, client: srv.Client()}
	rows, err := sheet.Rows(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][0] != "ART-1" || rows[1][1] != "TRUE" || rows[2][1] != "12" {
		t.Fatalf("got %v", rows)
	}
	// The tab name is escaped on the way out; the server sees it decoded.
	if gotPath != "/sheet-id/values/Товари!A:Z" {
		t.Errorf("path = %q", gotPath)
	}
	if !strings.Contains(gotQuery, "majorDimension=ROWS") {
		t.Errorf("query = %q", gotQuery)
	}
}

func TestSheetRowsReportsHTTPFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	sheet := &SampleSheet{id: "x", creds: "unused", base: srv.URL, client: srv.Client()}
	if _, err := sheet.Rows(context.Background()); err == nil {
		t.Fatal("a sheet the account cannot open must fail loudly")
	}
}
