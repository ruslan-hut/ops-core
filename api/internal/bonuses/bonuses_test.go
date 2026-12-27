package bonuses

import (
	"testing"
	"time"
)

func TestMultiplier(t *testing.T) {
	// Cross-functional bonus policy: spanning more zones pays a higher
	// multiplier. 0/1 zone = base, 2 = 1.25x, 3+ = 1.5x (capped).
	tests := []struct {
		zones int
		want  float64
	}{
		{0, 1.0},
		{1, 1.0},
		{2, 1.25},
		{3, 1.5},
		{4, 1.5},
		{10, 1.5},
	}
	for _, tc := range tests {
		if got := Multiplier(tc.zones); got != tc.want {
			t.Errorf("Multiplier(%d) = %v, want %v", tc.zones, got, tc.want)
		}
	}
}

func TestPeriodOf(t *testing.T) {
	// Period is the UTC YYYY-MM bucket; a late-month timestamp in a
	// positive TZ must still bucket by its UTC month.
	got := PeriodOf(time.Date(2026, 5, 29, 23, 30, 0, 0, time.UTC))
	if got != "2026-05" {
		t.Errorf("PeriodOf = %q, want 2026-05", got)
	}
	// 1 Jan 00:30 +02:00 is still 31 Dec 22:30 UTC → previous month.
	loc := time.FixedZone("EET", 2*3600)
	got = PeriodOf(time.Date(2027, 1, 1, 0, 30, 0, 0, loc))
	if got != "2026-12" {
		t.Errorf("PeriodOf(+02:00 new year) = %q, want 2026-12 (UTC bucket)", got)
	}
}

func TestRound2(t *testing.T) {
	// Truncates toward zero at cent precision — never rounds up, so the
	// company can't overpay by sub-cent fractions across many records.
	tests := []struct {
		in   float64
		want float64
	}{
		{123.4567, 123.45},
		{123.459, 123.45},
		{100, 100},
		{0.999, 0.99},
		{0, 0},
	}
	for _, tc := range tests {
		if got := round2(tc.in); got != tc.want {
			t.Errorf("round2(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
