package tasks

import (
	"reflect"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestNewDeadlineChange(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	from := time.Date(2026, 11, 8, 16, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 3)
	c := &httpx.Claims{Email: "b@x", Name: "B"}

	ch, ok := newDeadlineChange(&from, to, DeadlineViaRequest, "  waiting for the supplier ", c, now)
	if !ok || ch.From == nil || !ch.From.Equal(from) || !ch.To.Equal(to) || ch.By != "b@x" || ch.ByName != "B" ||
		ch.Via != DeadlineViaRequest || ch.Reason != "waiting for the supplier" || !ch.At.Equal(now) {
		t.Fatalf("got %+v ok=%v", ch, ok)
	}
	if _, ok := newDeadlineChange(&from, from.In(time.FixedZone("x", 3600)), DeadlineViaEdit, "", c, now); ok {
		t.Fatal("the same instant in another zone is not a move")
	}
	if ch, ok := newDeadlineChange(nil, to, DeadlineViaEdit, "", c, now); !ok || ch.From != nil {
		t.Fatalf("a first deadline on an undated task is logged without a from: %+v", ch)
	}
}

func TestDeadlineChiefs(t *testing.T) {
	cases := []struct {
		unit, doers, actor string
		want               []string
	}{
		{"chief@x", "lead@x", "dev@x", []string{"chief@x", "lead@x"}},
		{"chief@x", "Chief@X", "dev@x", []string{"chief@x"}},
		{"chief@x", "lead@x", "lead@x", []string{"chief@x"}},
		{"", "", "dev@x", nil},
	}
	for _, tc := range cases {
		if got := deadlineChiefs(tc.unit, tc.doers, tc.actor); !reflect.DeepEqual(got, tc.want) && !(len(got) == 0 && len(tc.want) == 0) {
			t.Errorf("deadlineChiefs(%q,%q,%q) = %v, want %v", tc.unit, tc.doers, tc.actor, got, tc.want)
		}
	}
}
