package guide

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// SuiteTest is one test of the bot-guide's acceptance suite (guide_tests,
// keyed by the test id). The suite is the architect's file, imported here:
// an import upserts by id and never deletes, so a test the new edition
// retires stays with its verdict and is marked Retired instead.
type SuiteTest struct {
	ID        string    `bson:"_id" json:"id"`
	Criterion string    `bson:"criterion,omitempty" json:"criterion,omitempty"`
	Form      string    `bson:"form,omitempty" json:"form,omitempty"`
	Question  string    `bson:"question" json:"question"`
	Expected  string    `bson:"expected,omitempty" json:"expected,omitempty"`
	Check     string    `bson:"check,omitempty" json:"check,omitempty"`
	Source    string    `bson:"source,omitempty" json:"source,omitempty"`
	Scenario  string    `bson:"scenario,omitempty" json:"scenario,omitempty"`
	Origin    string    `bson:"origin,omitempty" json:"origin,omitempty"`
	Reconcile string    `bson:"reconcile,omitempty" json:"reconcile,omitempty"`
	Retired   bool      `bson:"retired,omitempty" json:"retired,omitempty"`
	Version   string    `bson:"version,omitempty" json:"version,omitempty"`
	By        string    `bson:"by,omitempty" json:"by,omitempty"`
	At        time.Time `bson:"at,omitempty" json:"at,omitempty"`
}

// sameContent reports whether two tests say the same thing — what an
// import counts as "unchanged" (who imported it and when don't count).
func (t SuiteTest) sameContent(o SuiteTest) bool {
	return t.Criterion == o.Criterion && t.Form == o.Form && t.Question == o.Question &&
		t.Expected == o.Expected && t.Check == o.Check && t.Source == o.Source &&
		t.Scenario == o.Scenario && t.Origin == o.Origin && t.Reconcile == o.Reconcile &&
		t.Retired == o.Retired
}

// SuiteMeta is the passport of the last import (guide_test_suite, single
// doc "current").
type SuiteMeta struct {
	ID        string    `bson:"_id" json:"-"`
	Version   string    `bson:"version,omitempty" json:"version,omitempty"`
	File      string    `bson:"file,omitempty" json:"file,omitempty"`
	Created   int       `bson:"created" json:"created"`
	Updated   int       `bson:"updated" json:"updated"`
	Unchanged int       `bson:"unchanged" json:"unchanged"`
	By        string    `bson:"by,omitempty" json:"by,omitempty"`
	At        time.Time `bson:"at,omitempty" json:"at,omitempty"`
}

var (
	ErrSuiteFormat   = errors.New("guide: unsupported test-suite file")
	ErrSuiteNoHeader = errors.New("guide: no header row with an id and a question column")
	ErrSuiteEmpty    = errors.New("guide: the file holds no tests")
)

// suiteColumns maps a header cell onto a field. Matching is on the
// lower-cased cell's prefix, so the architect's long headers ("Форма\n(Мозок
// v1.5)", "Звірка з графом 03.11.2026 …") and our own export's English keys
// both land. Order matters: the first match wins.
var suiteColumns = []struct {
	field    string
	prefixes []string
}{
	{"id", []string{"id", "тест", "test"}},
	{"criterion", []string{"критерій", "criterion"}},
	{"form", []string{"форма", "form"}},
	{"question", []string{"запит", "питання", "question"}},
	{"expected", []string{"очікуван", "expected"}},
	{"check", []string{"на що дивимось", "умова", "check"}},
	{"source", []string{"звідки", "джерело", "source"}},
	{"scenario", []string{"сценарій", "scenario"}},
	{"retired", []string{"retired"}},
	{"origin", []string{"походження", "origin"}},
	{"reconcile", []string{"звірка", "reconcile"}},
}

func columnOf(cell string) string {
	c := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(cell, "\uFEFF")))
	if c == "" {
		return ""
	}
	for _, col := range suiteColumns {
		for _, p := range col.prefixes {
			if c == p || strings.HasPrefix(c, p+" ") || strings.HasPrefix(c, p+"\n") ||
				(len([]rune(p)) > 4 && strings.HasPrefix(c, p)) {
				return col.field
			}
		}
	}
	return ""
}

var (
	versionRe    = regexp.MustCompile(`(?i)v\d+(?:[._]\d+)*`)
	suiteIDValid = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
)

// versionOf finds an edition ("v1.10") in a sheet title or a file name.
func versionOf(names ...string) string {
	for _, n := range names {
		if m := versionRe.FindString(n); m != "" {
			return "v" + strings.ReplaceAll(m[1:], "_", ".")
		}
	}
	return ""
}

// ParseSuite reads a test-suite file: the architect's workbook (the first
// sheet with an id + question header), a CSV of the same columns (our own
// export included) or the JSON shape the suite asset used to have. Rows
// without an id are skipped; an id seen twice keeps the last row.
func ParseSuite(data []byte, filename string) ([]SuiteTest, string, error) {
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	ext := strings.ToLower(path.Ext(filename))
	switch {
	case ext == ".json" || (ext == "" && json.Valid(data)):
		return parseSuiteJSON(data, filename)
	case ext == ".csv" || ext == ".tsv" || ext == ".txt":
		grid, err := csvGrid(data)
		if err != nil {
			return nil, "", ErrSuiteFormat
		}
		tests, err := suiteFromGrid(grid)
		return tests, versionOf(filename), err
	default:
		return parseSuiteXLSX(data, filename)
	}
}

func parseSuiteXLSX(data []byte, filename string) ([]SuiteTest, string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, "", ErrSuiteFormat
	}
	defer f.Close()
	for _, sheet := range f.GetSheetList() {
		rows, err := f.GetRows(sheet)
		if err != nil {
			continue
		}
		tests, err := suiteFromGrid(rows)
		if errors.Is(err, ErrSuiteNoHeader) {
			continue
		}
		return tests, versionOf(sheet, filename), err
	}
	return nil, "", ErrSuiteNoHeader
}

func csvGrid(data []byte) ([][]string, error) {
	first, _, _ := bytes.Cut(data, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	switch {
	case bytes.Count(first, []byte("\t")) > bytes.Count(first, []byte(",")):
		r.Comma = '\t'
	case bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")):
		r.Comma = ';'
	}
	return r.ReadAll()
}

// suiteFromGrid finds the header in the first ten rows and reads the rows
// under it.
func suiteFromGrid(rows [][]string) ([]SuiteTest, error) {
	head, cols := -1, map[string]int{}
	for i := 0; i < len(rows) && i < 10; i++ {
		c := map[string]int{}
		for j, cell := range rows[i] {
			if f := columnOf(cell); f != "" {
				if _, seen := c[f]; !seen {
					c[f] = j
				}
			}
		}
		if _, ok := c["id"]; ok {
			if _, ok := c["question"]; ok {
				head, cols = i, c
				break
			}
		}
	}
	if head < 0 {
		return nil, ErrSuiteNoHeader
	}
	get := func(row []string, f string) string {
		j, ok := cols[f]
		if !ok || j >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[j])
	}
	var out []SuiteTest
	for _, row := range rows[head+1:] {
		t := SuiteTest{
			ID: get(row, "id"), Criterion: get(row, "criterion"), Form: get(row, "form"),
			Question: get(row, "question"), Expected: get(row, "expected"), Check: get(row, "check"),
			Source: get(row, "source"), Scenario: get(row, "scenario"), Origin: get(row, "origin"),
			Reconcile: get(row, "reconcile"), Retired: strings.EqualFold(get(row, "retired"), "yes"),
		}
		if t.ID == "" || t.Question == "" {
			continue
		}
		out = append(out, t)
	}
	return finishSuite(out)
}

type suiteJSON struct {
	Version string      `json:"version"`
	Tests   []SuiteTest `json:"tests"`
}

func parseSuiteJSON(data []byte, filename string) ([]SuiteTest, string, error) {
	var s suiteJSON
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, "", ErrSuiteFormat
	}
	var out []SuiteTest
	for _, t := range s.Tests {
		t.ID, t.Question = strings.TrimSpace(t.ID), strings.TrimSpace(t.Question)
		if t.ID == "" || t.Question == "" {
			continue
		}
		t.Version, t.By, t.At = "", "", time.Time{}
		out = append(out, t)
	}
	tests, err := finishSuite(out)
	return tests, versionOf(s.Version, filename), err
}

// finishSuite validates ids, marks retired tests, folds repeated ids onto
// the last row and sorts the result by key.
func finishSuite(in []SuiteTest) ([]SuiteTest, error) {
	byID := map[string]int{}
	var out []SuiteTest
	for _, t := range in {
		if !suiteIDValid.MatchString(t.ID) {
			continue
		}
		// The architect retires a test in its origin column ("…, знято —
		// замінений T-42"); "позначку «частково» знято" removes a mark
		// from a live test and must not retire it.
		o := strings.ToLower(t.Origin)
		t.Retired = t.Retired || (strings.Contains(o, "знято") && !strings.Contains(o, "позначку"))
		if i, ok := byID[t.ID]; ok {
			out[i] = t
			continue
		}
		byID[t.ID] = len(out)
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, ErrSuiteEmpty
	}
	SortTests(out)
	return out, nil
}

var keyRe = regexp.MustCompile(`^(.*?)(\d+)$`)

// TestKeyLess orders test ids by key: the prefix as text, the trailing
// number as a number — T-2 before T-10, CLOSED-* before T-*.
func TestKeyLess(a, b string) bool {
	pa, na, oka := splitKey(a)
	pb, nb, okb := splitKey(b)
	if pa != pb {
		return pa < pb
	}
	if oka && okb && na != nb {
		return na < nb
	}
	return a < b
}

func splitKey(s string) (string, int, bool) {
	m := keyRe.FindStringSubmatch(strings.ToUpper(s))
	if m == nil {
		return strings.ToUpper(s), 0, false
	}
	n, err := strconv.Atoi(m[2])
	return m[1], n, err == nil
}

func SortTests(ts []SuiteTest) {
	sort.SliceStable(ts, func(i, j int) bool { return TestKeyLess(ts[i].ID, ts[j].ID) })
}
