// Package applog owns the process log: the slog handler every package writes
// through, a daily-rotated JSONL file on disk and an in-memory ring of recent
// records served to the admin Logs screen.
//
// The file is for SSH and forensics; the ring is what the UI reads. Both are
// best-effort — a log destination that fails degrades to stdout, it never
// takes the API down.
package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const dayLayout = "2006-01-02"

// DailyFile is an io.Writer that appends to `<stem>-YYYY-MM-DD<ext>` next to
// the configured base path, switching to a new file when the date (in loc)
// changes and pruning files older than retention days.
//
// Rotation is by date rather than size on purpose: "what happened on Tuesday"
// is the question people ask of a log, and one file per day answers it with
// ls.
type DailyFile struct {
	dir, stem, ext string
	loc            *time.Location
	retentionDays  int
	now            func() time.Time

	mu        sync.Mutex
	f         *os.File
	day       string
	failedDay string
}

// NewDailyFile prepares the writer for base path p (e.g.
// /var/log/opscore/api.log → /var/log/opscore/api-2026-09-30.log). The file
// is opened lazily on the first Write. retentionDays <= 0 keeps files forever.
func NewDailyFile(p string, loc *time.Location, retentionDays int) *DailyFile {
	if loc == nil {
		loc = time.UTC
	}
	ext := filepath.Ext(p)
	if ext == "" {
		ext = ".log"
	}
	return &DailyFile{
		dir:           filepath.Dir(p),
		stem:          strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)),
		ext:           ext,
		loc:           loc,
		retentionDays: retentionDays,
		now:           time.Now,
	}
}

// Write implements io.Writer. It rotates on a date change. When the file
// can't be opened the record is dropped (stdout still has it) and the
// failure is reported to stderr once per day, not once per record.
func (d *DailyFile) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	day := d.now().In(d.loc).Format(dayLayout)
	if d.f == nil || day != d.day {
		if err := d.rotate(day); err != nil {
			if d.failedDay != day {
				d.failedDay = day
				fmt.Fprintf(os.Stderr, "applog: open log file: %v (continuing on stdout only)\n", err)
			}
			return 0, err
		}
	}
	return d.f.Write(p)
}

// CurrentPath is the file the next record lands in.
func (d *DailyFile) CurrentPath() string {
	return d.pathFor(d.now().In(d.loc).Format(dayLayout))
}

// Close closes the open file, if any.
func (d *DailyFile) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f == nil {
		return nil
	}
	err := d.f.Close()
	d.f = nil
	return err
}

func (d *DailyFile) pathFor(day string) string {
	return filepath.Join(d.dir, d.stem+"-"+day+d.ext)
}

// rotate must be called with mu held.
func (d *DailyFile) rotate(day string) error {
	if err := os.MkdirAll(d.dir, 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(d.pathFor(day), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	if d.f != nil {
		_ = d.f.Close()
	}
	d.f, d.day = f, day
	d.prune(day)
	return nil
}

// prune deletes `<stem>-YYYY-MM-DD<ext>` files older than the retention
// window. Anything that doesn't parse as that exact pattern is left alone —
// the directory may hold files that aren't ours.
func (d *DailyFile) prune(today string) {
	if d.retentionDays <= 0 {
		return
	}
	t, err := time.ParseInLocation(dayLayout, today, d.loc)
	if err != nil {
		return
	}
	cutoff := t.AddDate(0, 0, -d.retentionDays)
	matches, err := filepath.Glob(filepath.Join(d.dir, d.stem+"-*"+d.ext))
	if err != nil {
		return
	}
	prefix := d.stem + "-"
	for _, m := range matches {
		name := filepath.Base(m)
		stamp := strings.TrimSuffix(strings.TrimPrefix(name, prefix), d.ext)
		fileDay, err := time.ParseInLocation(dayLayout, stamp, d.loc)
		if err != nil || !fileDay.Before(cutoff) {
			continue
		}
		_ = os.Remove(m)
	}
}
