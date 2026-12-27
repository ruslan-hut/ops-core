package influence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2/google"
)

// «Є зразок для контенту» — the product team's own column, read from their
// Google Sheet and matched onto 1C's products.
//
// Why a sheet at all: the flag is the product team's working knowledge, kept
// where they already work, and 1C has no field for it (Z13). OpsCore reads it
// read-only through a service account the sheet is shared with, and never
// writes back — the sheet stays theirs.
//
// The flag is the one thing taken from the row. Matching is by article, then
// by code, then by name; a row that matches nothing is reported rather than
// guessed at, because a wrong match would mark the wrong product ready for
// content.

// ErrSamplesNotConfigured means no spreadsheet or no credentials were set.
var ErrSamplesNotConfigured = errors.New("the sample sheet is not configured")

// sampleScope is read-only: the sheet is the product team's, and nothing here
// may write to it.
const sampleScope = "https://www.googleapis.com/auth/spreadsheets.readonly"

// SampleReport is what one run did, as the screen and the log show it.
type SampleReport struct {
	// At is a pointer so "never run" is an absent field rather than year 1.
	At   *time.Time `bson:"at,omitempty" json:"at,omitempty"`
	Rows int        `bson:"rows"         json:"rows"`
	// Marked is how many products now carry the flag; Cleared is how many
	// lost it because the sheet no longer says so.
	Marked  int `bson:"marked"  json:"marked"`
	Cleared int `bson:"cleared" json:"cleared"`
	// Unmatched are the sheet's rows that no product answered to, capped —
	// the count is the signal, the names are where to start looking.
	Unmatched      []string `bson:"unmatched,omitempty" json:"unmatched,omitempty"`
	UnmatchedTotal int      `bson:"unmatched_total"     json:"unmatchedTotal"`
	Error          string   `bson:"error,omitempty"     json:"error,omitempty"`
}

// unmatchedCap bounds the sample of unmatched rows kept in the report.
const unmatchedCap = 25

// sheetsAPI is the Sheets v4 values endpoint; a test points it elsewhere.
const sheetsAPI = "https://sheets.googleapis.com/v4/spreadsheets"

// SampleSheet reads one range of the product team's spreadsheet.
type SampleSheet struct {
	id    string
	title string
	creds string

	// base and client are the seams the tests use: with a client already set
	// no credentials are read, so the request and decoding can be exercised
	// without Google.
	base   string
	client *http.Client
}

// NewSampleSheet wires the reader. Credentials are read on the first call, so
// a wrong path surfaces as a run error an operator can see rather than as a
// boot failure of the whole API.
func NewSampleSheet(spreadsheetID, sheetTitle, credentialsFile string) *SampleSheet {
	return &SampleSheet{id: spreadsheetID, title: sheetTitle, creds: credentialsFile}
}

// Configured reports whether there is a sheet to read.
func (s *SampleSheet) Configured() bool {
	return s != nil && s.id != "" && s.creds != ""
}

func (s *SampleSheet) httpClient(ctx context.Context) (*http.Client, error) {
	if s.client != nil {
		return s.client, nil
	}
	raw, err := os.ReadFile(s.creds)
	if err != nil {
		return nil, fmt.Errorf("sheet credentials: %w", err)
	}
	cfg, err := google.JWTConfigFromJSON(raw, sampleScope)
	if err != nil {
		return nil, fmt.Errorf("sheet credentials: %w", err)
	}
	s.client = cfg.Client(ctx)
	s.client.Timeout = 60 * time.Second
	return s.client, nil
}

// Rows returns the range's cells as strings, the header row included.
func (s *SampleSheet) Rows(ctx context.Context) ([][]string, error) {
	if !s.Configured() {
		return nil, ErrSamplesNotConfigured
	}
	client, err := s.httpClient(ctx)
	if err != nil {
		return nil, err
	}
	rng := s.title
	if rng == "" {
		rng = "A:Z"
	}
	base := s.base
	if base == "" {
		base = sheetsAPI
	}
	endpoint := fmt.Sprintf("%s/%s/values/%s?%s",
		base, url.PathEscape(s.id), url.PathEscape(rng),
		url.Values{"majorDimension": {"ROWS"}, "valueRenderOption": {"UNFORMATTED_VALUE"}}.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sheet read: %s", resp.Status)
	}
	var body struct {
		Values [][]any `json:"values"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("sheet read: %w", err)
	}
	out := make([][]string, 0, len(body.Values))
	for _, row := range body.Values {
		cells := make([]string, 0, len(row))
		for _, cell := range row {
			cells = append(cells, cellText(cell))
		}
		out = append(out, cells)
	}
	return out, nil
}

// cellText renders a cell the way a person reads it: a number without the
// float noise, everything else as it came.
func cellText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case bool:
		if x {
			return "TRUE"
		}
		return "FALSE"
	case float64:
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", x), "0"), ".")
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

// sampleColumns are the header texts the reader looks for, lower-cased. The
// sheet is the product team's, so the match is loose on purpose: a renamed
// column should be an "unknown column" error, not a silent zero result.
var (
	sampleFlagHeaders    = []string{"є зразок", "есть образец", "зразок для контенту", "sample"}
	sampleArticleHeaders = []string{"артикул", "article", "sku"}
	sampleCodeHeaders    = []string{"код", "code"}
	sampleNameHeaders    = []string{"назва", "наименование", "название", "товар", "name"}
)

// sampleLayout is which column holds what, found in the header row.
type sampleLayout struct {
	flag, article, code, name int
}

// findLayout reads the header row. The flag column is required — without it
// there is nothing to sync, and guessing would clear every product's flag.
func findLayout(header []string) (sampleLayout, error) {
	out := sampleLayout{flag: -1, article: -1, code: -1, name: -1}
	for i, cell := range header {
		h := strings.ToLower(strings.TrimSpace(cell))
		switch {
		case out.flag < 0 && matchesAny(h, sampleFlagHeaders):
			out.flag = i
		case out.article < 0 && matchesAny(h, sampleArticleHeaders):
			out.article = i
		case out.code < 0 && matchesAny(h, sampleCodeHeaders):
			out.code = i
		case out.name < 0 && matchesAny(h, sampleNameHeaders):
			out.name = i
		}
	}
	if out.flag < 0 {
		return out, errors.New("the sheet has no «Є зразок для контенту» column")
	}
	if out.article < 0 && out.code < 0 && out.name < 0 {
		return out, errors.New("the sheet has no column to match products by (article, code or name)")
	}
	return out, nil
}

func matchesAny(h string, options []string) bool {
	for _, o := range options {
		if strings.Contains(h, o) {
			return true
		}
	}
	return false
}

// truthy reads the flag cell the way the team fills it in: a tick, a word, a
// plus or a one. Anything else is "no sample", which is also what an empty
// cell means.
func truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "+", "v", "x", "так", "да", "есть", "є", "yes", "y", "true", "✓", "✔":
		return true
	}
	return false
}

// normKey is how a sheet cell and a product field are compared: case and
// spacing in a hand-kept sheet mean nothing.
func normKey(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// SampleSyncer applies the sheet onto the catalogue.
type SampleSyncer struct {
	sheet *SampleSheet
	repo  *Repo
}

// NewSampleSyncer wires the syncer.
func NewSampleSyncer(sheet *SampleSheet, repo *Repo) *SampleSyncer {
	return &SampleSyncer{sheet: sheet, repo: repo}
}

// Configured reports whether a run is possible at all.
func (s *SampleSyncer) Configured() bool { return s != nil && s.sheet.Configured() }

// Run reads the sheet and writes the flag onto the products it matches. The
// sheet is the whole truth for that one field: a product the sheet no longer
// marks loses the flag, so removing a line there is how the team says "the
// sample is gone".
func (s *SampleSyncer) Run(ctx context.Context) (SampleReport, error) {
	started := time.Now().UTC()
	rep := SampleReport{At: &started}
	if !s.Configured() {
		return rep, ErrSamplesNotConfigured
	}
	rows, err := s.sheet.Rows(ctx)
	if err != nil {
		return rep, err
	}
	if len(rows) < 2 {
		return rep, errors.New("the sheet has no rows under its header")
	}
	layout, err := findLayout(rows[0])
	if err != nil {
		return rep, err
	}

	products, err := s.repo.ListProducts(ctx, Query{IncludeRetired: true, Limit: 100000})
	if err != nil {
		return rep, err
	}
	byArticle, byCode, byName := index(products)
	byRef := make(map[string]Product, len(products))
	for _, p := range products {
		byRef[p.Ref] = p
	}

	// Decide per product, then write: the sheet's "yes" wins over a stale
	// flag, and a product the sheet doesn't mention keeps whatever it has —
	// only the ones it lists are the sheet's to decide.
	want := map[string]bool{}
	for _, row := range rows[1:] {
		rep.Rows++
		p, ok := matchRow(row, layout, byArticle, byCode, byName)
		if !ok {
			rep.UnmatchedTotal++
			if len(rep.Unmatched) < unmatchedCap {
				rep.Unmatched = append(rep.Unmatched, rowLabel(row, layout))
			}
			continue
		}
		want[p.Ref] = want[p.Ref] || truthy(cell(row, layout.flag))
	}

	for ref, has := range want {
		if byRef[ref].HasSample == has {
			continue
		}
		if _, err := s.repo.SetSample(ctx, ref, has); err != nil {
			return rep, err
		}
		if has {
			rep.Marked++
		} else {
			rep.Cleared++
		}
	}

	slog.Info("influence.samples_synced", "rows", rep.Rows, "marked", rep.Marked,
		"cleared", rep.Cleared, "unmatched", rep.UnmatchedTotal)
	return rep, nil
}

func index(products []Product) (byArticle, byCode, byName map[string]Product) {
	byArticle, byCode, byName = map[string]Product{}, map[string]Product{}, map[string]Product{}
	for _, p := range products {
		if k := normKey(p.Article); k != "" {
			byArticle[k] = p
		}
		if k := normKey(p.Code); k != "" {
			byCode[k] = p
		}
		if k := normKey(p.Name); k != "" {
			byName[k] = p
		}
	}
	return
}

// matchRow finds the product a sheet row is about: article first (the team's
// own key), then code, then name.
func matchRow(row []string, l sampleLayout, byArticle, byCode, byName map[string]Product) (Product, bool) {
	if l.article >= 0 {
		if p, ok := byArticle[normKey(cell(row, l.article))]; ok {
			return p, true
		}
	}
	if l.code >= 0 {
		if p, ok := byCode[normKey(cell(row, l.code))]; ok {
			return p, true
		}
	}
	if l.name >= 0 {
		if p, ok := byName[normKey(cell(row, l.name))]; ok {
			return p, true
		}
	}
	return Product{}, false
}

// rowLabel names an unmatched row for the report.
func rowLabel(row []string, l sampleLayout) string {
	for _, i := range []int{l.name, l.article, l.code} {
		if v := cell(row, i); v != "" {
			return v
		}
	}
	return "(empty row)"
}

func cell(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

// ---------- worker ----------

// SampleWorker re-reads the sheet on a schedule. The flag is a working note
// in someone else's spreadsheet: nothing tells us when it changes, so the
// only honest options are polling and a button, and the module has both
// (Z14a — the frequency was never named, so this is a day by default).
type SampleWorker struct {
	sync     *SampleSyncer
	repo     *Repo
	interval time.Duration
}

// NewSampleWorker wires the worker. An interval of zero means once a day.
func NewSampleWorker(sync *SampleSyncer, repo *Repo, interval time.Duration) *SampleWorker {
	if interval <= 0 {
		interval = 24 * time.Hour
	}
	return &SampleWorker{sync: sync, repo: repo, interval: interval}
}

// Run blocks until ctx is cancelled; start it as `go w.Run(ctx)`. With no
// sheet configured it says so once and returns rather than ticking forever.
func (w *SampleWorker) Run(ctx context.Context) {
	if !w.sync.Configured() {
		slog.Info("influence.samples_disabled", "reason", "no spreadsheet or credentials configured")
		return
	}
	slog.Info("influence.samples_worker_started", "interval", w.interval.String())
	w.once(ctx)

	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			slog.Info("influence.samples_worker_stopped")
			return
		case <-t.C:
			w.once(ctx)
		}
	}
}

// Once runs the sync and records the result, failures included: a run that
// could not read the sheet is exactly what the screen has to show.
func (w *SampleWorker) Once(ctx context.Context) (SampleReport, error) {
	rep, err := w.sync.Run(ctx)
	if err != nil {
		if rep.At == nil {
			now := time.Now().UTC()
			rep.At = &now
		}
		rep.Error = err.Error()
	}
	if putErr := w.repo.PutSampleReport(ctx, rep); putErr != nil {
		slog.Warn("influence.samples_report_write_failed", "err", putErr)
	}
	return rep, err
}

func (w *SampleWorker) once(ctx context.Context) {
	if _, err := w.Once(ctx); err != nil {
		slog.Warn("influence.samples_sync_failed", "err", err)
	}
}
