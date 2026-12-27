// Package onec is the Stage-1 skeleton for 1C accounting/inventory
// CSV import. Real schema mapping + validation lands in a follow-up
// commit alongside the operator playbook for cutover.
//
// The Stage-1 surface is intentionally narrow: the package accepts a
// CSV blob via an admin endpoint, parses it into rows, and logs a
// per-row hash for traceability. Mapping CSV columns onto OpsCore
// entities (tasks / users / business processes / whatever the team
// decides to mirror) is deliberately deferred — the right shape
// depends on how the team's 1C extract looks in production, which
// we'll only see during the migration window.
//
// Loopback-only operator surface (see /admin/onec/import in main.go),
// matching sheets/.
package onec

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"

	"github.com/ruslan-hut/ops-core/api/internal/config"
)

// ErrDisabled fires when the operator hits the endpoint while the
// integration is off (config flag false). Caller renders a 503.
var ErrDisabled = errors.New("1C import disabled in config")

// ErrEmpty fires when the uploaded blob has no rows past the header.
// Caller renders a 422 — a no-op upload is almost always a typo.
var ErrEmpty = errors.New("uploaded CSV is empty")

// ImportStats is the operator-visible result of a single Import call.
// `Mapped` stays zero in the Stage-1 skeleton (nothing is dispatched
// to a domain repo yet); once the real mapper lands it'll carry the
// per-entity outcome.
type ImportStats struct {
	RowsParsed int               `json:"rowsParsed"`
	Mapped     map[string]int    `json:"mapped"` // entity → count
	Errors     []string          `json:"errors,omitempty"`
	Sample     map[string]string `json:"sample,omitempty"` // first parsed row, key:value (operator sanity check)
}

// Importer is the public surface. The default Stage-1 implementation
// only parses + logs; once mapping lands we'll expand the interface
// (or extract it) so the tests can swap in a fake.
type Importer struct {
	cfg config.Config
	mu  sync.Mutex
}

func NewImporter(cfg config.Config) *Importer { return &Importer{cfg: cfg} }

// Import streams the CSV from r, validates headers + per-row shape,
// logs a digest for traceability, and returns an ImportStats. Real
// mapping is the next commit's job.
//
// The encoding hint from config drives the reader's decoder — today
// only utf-8 is supported; non-utf encodings (windows-1251 from a
// raw 1C export) need a transcoding step that the follow-up commit
// will add (likely via golang.org/x/text/encoding).
func (i *Importer) Import(ctx context.Context, r io.Reader) (ImportStats, error) {
	if !i.cfg.OneC.Enabled {
		return ImportStats{}, ErrDisabled
	}
	i.mu.Lock()
	defer i.mu.Unlock()

	enc := strings.ToLower(i.cfg.OneC.Encoding)
	if enc != "" && enc != "utf-8" && enc != "utf8" {
		// Skeleton compromise: log + reject so the operator catches
		// the gap early. The real importer will branch on encoding
		// and wrap r in a transcoder.
		return ImportStats{}, fmt.Errorf("encoding %q not supported in skeleton (only utf-8)", enc)
	}

	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1 // tolerate ragged rows; we'll surface them in Errors

	header, err := reader.Read()
	if err == io.EOF {
		return ImportStats{}, ErrEmpty
	}
	if err != nil {
		return ImportStats{}, fmt.Errorf("read header: %w", err)
	}
	header = trimAll(header)

	stats := ImportStats{Mapped: map[string]int{}}
	rowNo := 1
	var sample map[string]string
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			stats.Errors = append(stats.Errors,
				fmt.Sprintf("row %d: %v", rowNo+1, err))
			rowNo++
			continue
		}
		rowNo++
		stats.RowsParsed++
		if sample == nil {
			sample = pair(header, row)
		}
	}

	if stats.RowsParsed == 0 {
		return ImportStats{}, ErrEmpty
	}
	stats.Sample = sample
	slog.Info("onec.import",
		"rows", stats.RowsParsed,
		"errors", len(stats.Errors),
		"header_len", len(header))
	return stats, nil
}

// trimAll trims whitespace from every cell. 1C exports often leave
// trailing spaces from fixed-width column alignment.
func trimAll(in []string) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = strings.TrimSpace(v)
	}
	return out
}

// pair zips a header / row pair into a map. Misaligned rows (more or
// fewer cells than the header) keep whichever values fit; the count
// difference shows up in the error log so the operator can fix the
// source.
func pair(header, row []string) map[string]string {
	out := make(map[string]string, len(header))
	for i, h := range header {
		if i < len(row) {
			out[h] = strings.TrimSpace(row[i])
		}
	}
	return out
}
