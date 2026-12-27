package tg

import (
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestDeadlineMovedText(t *testing.T) {
	kyiv := time.FixedZone("EET", 2*3600)
	from := time.Date(2026, 11, 8, 16, 0, 0, 0, time.UTC)
	ch := tasks.DeadlineChange{From: &from, To: from.AddDate(0, 0, 3), Reason: "a <b>"}
	got := deadlineMovedText("Stories", ch, 2, "@bohdana", kyiv)
	for _, want := range []string{"<b>Stories</b>", "08.11.2026 18:00 → <b>11.11.2026 18:00</b>", "@bohdana", "Переносів: 2", "Причина: a &lt;b&gt;"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	ch.From, ch.Reason = nil, ""
	if got := deadlineMovedText("S", ch, 1, "x", kyiv); !strings.Contains(got, "— → ") || strings.Contains(got, "Причина") {
		t.Errorf("undated / no reason: %q", got)
	}
}
