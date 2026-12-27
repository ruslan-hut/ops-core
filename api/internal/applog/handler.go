package applog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"
)

// TeeHandler is the process-wide slog.Handler: every record goes to stdout
// (journald), to the daily JSONL file when one is configured, and into the
// ring the admin Logs screen reads. Shape borrowed from DarkBot's
// TelegramHandler — wrap the destinations, keep WithAttrs/WithGroup
// derivatives pointed at the same shared sinks, never block a log call.
type TeeHandler struct {
	level  slog.Leveler
	stdout slog.Handler
	file   slog.Handler // nil when file logging is off
	ring   *Ring

	// Ring-side view of what WithAttrs/WithGroup bound: attrs already
	// flattened to dotted keys, and the group prefix for later attrs.
	attrs  map[string]any
	prefix string
}

// NewTeeHandler builds the handler. file may be nil.
func NewTeeHandler(level slog.Leveler, stdout, file slog.Handler, ring *Ring) *TeeHandler {
	return &TeeHandler{level: level, stdout: stdout, file: file, ring: ring}
}

// Enabled implements slog.Handler.
func (h *TeeHandler) Enabled(_ context.Context, l slog.Level) bool {
	return l >= h.level.Level()
}

// Handle implements slog.Handler. A failing destination doesn't stop the
// others — the first error is returned after every sink has had its go.
func (h *TeeHandler) Handle(ctx context.Context, rec slog.Record) error {
	var errs []error
	if err := h.stdout.Handle(ctx, rec); err != nil {
		errs = append(errs, err)
	}
	if h.file != nil {
		if err := h.file.Handle(ctx, rec.Clone()); err != nil {
			errs = append(errs, err)
		}
	}
	h.capture(rec)
	return errors.Join(errs...)
}

func (h *TeeHandler) capture(rec slog.Record) {
	attrs := make(map[string]any, len(h.attrs)+rec.NumAttrs())
	for k, v := range h.attrs {
		attrs[k] = v
	}
	rec.Attrs(func(a slog.Attr) bool {
		flatten(attrs, h.prefix, a)
		return true
	})

	var sb strings.Builder
	sb.WriteString(strings.ToLower(rec.Message))
	for k, v := range attrs {
		fmt.Fprintf(&sb, " %s=%v", strings.ToLower(k), strings.ToLower(fmt.Sprint(v)))
	}

	t := rec.Time
	if t.IsZero() {
		t = time.Now()
	}
	e := Entry{
		Time:   t,
		Level:  LevelName(rec.Level),
		Msg:    rec.Message,
		level:  rec.Level,
		search: sb.String(),
	}
	if len(attrs) > 0 {
		e.Attrs = attrs
	}
	h.ring.add(e)
}

// WithAttrs implements slog.Handler.
func (h *TeeHandler) WithAttrs(as []slog.Attr) slog.Handler {
	if len(as) == 0 {
		return h
	}
	c := h.clone()
	c.stdout = h.stdout.WithAttrs(as)
	if h.file != nil {
		c.file = h.file.WithAttrs(as)
	}
	c.attrs = make(map[string]any, len(h.attrs)+len(as))
	for k, v := range h.attrs {
		c.attrs[k] = v
	}
	for _, a := range as {
		flatten(c.attrs, h.prefix, a)
	}
	return c
}

// WithGroup implements slog.Handler.
func (h *TeeHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	c := h.clone()
	c.stdout = h.stdout.WithGroup(name)
	if h.file != nil {
		c.file = h.file.WithGroup(name)
	}
	c.prefix = h.prefix + name + "."
	return c
}

func (h *TeeHandler) clone() *TeeHandler {
	c := *h
	return &c
}

// flatten writes a into dst under prefix, expanding groups into dotted keys.
func flatten(dst map[string]any, prefix string, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		p := prefix
		if a.Key != "" { // an unnamed group inlines its attrs
			p += a.Key + "."
		}
		for _, g := range v.Group() {
			flatten(dst, p, g)
		}
		return
	}
	if a.Key == "" {
		return
	}
	dst[prefix+a.Key] = plain(v)
}

// plain turns a slog value into something encoding/json renders usefully.
// errors marshal to {} by default, which is exactly the attr an admin opens
// the log screen to read.
func plain(v slog.Value) any {
	switch v.Kind() {
	case slog.KindString:
		return v.String()
	case slog.KindInt64:
		return v.Int64()
	case slog.KindUint64:
		return v.Uint64()
	case slog.KindFloat64:
		return v.Float64()
	case slog.KindBool:
		return v.Bool()
	case slog.KindDuration:
		return v.Duration().String()
	case slog.KindTime:
		return v.Time().Format(time.RFC3339Nano)
	}
	switch x := v.Any().(type) {
	case nil:
		return nil
	case error:
		return x.Error()
	case fmt.Stringer:
		return x.String()
	case json.Marshaler:
		return x
	default:
		if _, err := json.Marshal(x); err != nil {
			return fmt.Sprintf("%+v", x)
		}
		return x
	}
}

// Options configures Setup.
type Options struct {
	Env           string // "prod" → JSON on stdout at Info; anything else → text at Debug
	Path          string // base file path; "" or "stdout" disables the file
	Location      *time.Location
	RetentionDays int
	BufferSize    int
}

// Sink is what Setup hands back to main: the ring for the admin endpoint and
// the file (nil when disabled) for its path and for Close on shutdown.
type Sink struct {
	Ring *Ring
	File *DailyFile
}

// Close flushes and closes the file, if any.
func (s *Sink) Close() error {
	if s.File == nil {
		return nil
	}
	return s.File.Close()
}

// Setup builds the tee handler, installs it as slog's default and returns
// the sink. It never fails: a bad file path shows up on stderr on the first
// write and logging carries on to stdout and the ring.
func Setup(o Options) *Sink {
	return setup(o, os.Stdout)
}

func setup(o Options, stdout io.Writer) *Sink {
	level := slog.LevelDebug
	var out slog.Handler
	if o.Env == "prod" {
		level = slog.LevelInfo
		out = slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: level})
	} else {
		out = slog.NewTextHandler(stdout, &slog.HandlerOptions{Level: level})
	}

	sink := &Sink{Ring: NewRing(o.BufferSize)}
	var file slog.Handler
	if p := strings.TrimSpace(o.Path); p != "" && p != "stdout" {
		sink.File = NewDailyFile(p, o.Location, o.RetentionDays)
		file = slog.NewJSONHandler(sink.File, &slog.HandlerOptions{Level: level})
	}
	slog.SetDefault(slog.New(NewTeeHandler(level, out, file, sink.Ring)))
	return sink
}
