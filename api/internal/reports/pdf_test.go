package reports

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// TestRenderProtocolSmoke checks that the PDF renders without error, produces
// non-trivial bytes, and starts with the PDF magic — enough to catch a
// regression where Cyrillic glyphs or the embedded font silently fail.
func TestRenderProtocolSmoke(t *testing.T) {
	from := time.Date(2026, 4, 19, 0, 0, 0, 0, time.UTC)
	to := from.Add(7 * 24 * time.Hour)
	due := from.Add(36 * time.Hour)
	doneAt := from.Add(48 * time.Hour)

	p := Protocol{
		From: from, To: to,
		Done: []TaskRow{
			{Title: "Закрити клієнтський договір", Responsible: "Олена", DoneAt: &doneAt},
		},
		InProgress: []TaskRow{
			{Title: "Перевірити складський облік", Priority: "high", Deadline: &due, Responsible: "Микола"},
		},
		NotDone: []TaskRow{
			{Title: "Скласти план тренінгу", Status: "blocked", BlockedReason: "Немає бюджету", Responsible: "Іван"},
		},
		NewTasks: []TaskRow{
			{Title: "Запустити рекламну кампанію", CreatedAt: from.Add(time.Hour), Priority: "medium"},
		},
		TopBlockers: []BlockerRow{
			{Title: "Перевірити складський облік", BlockedSeconds: 3 * 86400},
		},
		OpenEscalations: []EscalationRow{
			{TaskTitle: "Скласти план тренінгу", Level: 2, Reason: "Прострочено вдруге", CreatedAt: from.Add(2 * time.Hour)},
		},
		BPsNeedingRev: []BPReviewRow{
			{Title: "Щотижневий аудит складу", DaysOverdue: 5},
		},
	}

	var buf bytes.Buffer
	if err := RenderProtocol(&buf, p, time.UTC); err != nil {
		t.Fatalf("render: %v", err)
	}
	if buf.Len() < 1000 {
		t.Fatalf("PDF suspiciously small: %d bytes", buf.Len())
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF-")) {
		t.Fatalf("output missing PDF magic; got %q", string(buf.Bytes()[:8]))
	}
	// gofpdf compresses streams so we can't grep the raw bytes for Cyrillic
	// strings; the size check + magic header are the cheap regression net.
	// A render error would have surfaced above. The font descriptor is not
	// compressed, though, so the brand font's presence is checkable: fpdf
	// writes the family lower-cased under /BaseFont.
	if !bytes.Contains(buf.Bytes(), []byte("utf8montserrat")) {
		t.Errorf("PDF does not embed Montserrat; the protocol must carry the brand font")
	}

	// Empty buckets render as section headers + em-dash placeholder.
	emptyP := Protocol{From: from, To: to}
	var emptyBuf bytes.Buffer
	if err := RenderProtocol(&emptyBuf, emptyP, time.UTC); err != nil {
		t.Fatalf("empty render: %v", err)
	}
	if emptyBuf.Len() < 800 {
		t.Fatalf("empty PDF suspiciously small: %d bytes", emptyBuf.Len())
	}
}

func TestParseRange(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Kyiv")

	t.Run("date in tz", func(t *testing.T) {
		got, err := parseRange("2026-04-26", loc, false)
		if err != nil {
			t.Fatal(err)
		}
		want := time.Date(2026, 4, 26, 0, 0, 0, 0, loc)
		if !got.Equal(want) {
			t.Fatalf("from: got %v want %v", got, want)
		}
	})

	t.Run("date end-of-day", func(t *testing.T) {
		got, err := parseRange("2026-04-26", loc, true)
		if err != nil {
			t.Fatal(err)
		}
		want := time.Date(2026, 4, 27, 0, 0, 0, 0, loc)
		if !got.Equal(want) {
			t.Fatalf("to: got %v want %v", got, want)
		}
	})

	t.Run("rfc3339 untouched by endOfDay", func(t *testing.T) {
		got, err := parseRange("2026-04-26T13:00:00Z", loc, true)
		if err != nil {
			t.Fatal(err)
		}
		want := time.Date(2026, 4, 26, 13, 0, 0, 0, time.UTC)
		if !got.Equal(want) {
			t.Fatalf("rfc3339: got %v want %v", got, want)
		}
	})

	t.Run("garbage rejected", func(t *testing.T) {
		_, err := parseRange("nope", loc, false)
		if err == nil || !strings.Contains(err.Error(), "expected") {
			t.Fatalf("want parse error, got %v", err)
		}
	})
}
