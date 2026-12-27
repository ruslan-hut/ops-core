package calendar

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/vacations"
)

// The notes on a sick record are its author's: a chief's team calendar shows the
// absence without them.
func TestSickEventNotesStayWithAuthor(t *testing.T) {
	rec := vacations.SickRecord{UserEmail: "a@x", UserName: "A", Notes: "private"}
	day := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	if got := sickEvent(rec, day, day, "A@x").Subtitle; got != "private" {
		t.Errorf("author lost their notes: %q", got)
	}
	e := sickEvent(rec, day, day, "chief@x")
	if e.Subtitle != "" {
		t.Errorf("notes shown to someone else: %q", e.Subtitle)
	}
	if e.UserName != "A" || e.Date != "2026-11-05" {
		t.Errorf("absence itself must still show: %+v", e)
	}
}
