package tasks

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestElapsedMinutes(t *testing.T) {
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		to   time.Time
		want int
	}{
		// The floor is the point of the function: a short span that rounds
		// to zero would look like the stopwatch never ran.
		{"forty seconds floors to one", base.Add(40 * time.Second), 1},
		{"exactly one minute", base.Add(time.Minute), 1},
		{"rounds down below the half", base.Add(90*time.Second - time.Second), 1},
		{"rounds up at the half", base.Add(90 * time.Second), 2},
		{"whole hour", base.Add(time.Hour), 60},
		{"long span is recorded as measured", base.Add(30 * time.Hour), 1800},
		// Clock skew between the machine that started the timer and the one
		// that stopped it must not push a negative number into the running
		// total via $inc.
		{"negative span floors to one", base.Add(-5 * time.Minute), 1},
		{"zero span floors to one", base, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := elapsedMinutes(base, c.to); got != c.want {
				t.Errorf("elapsedMinutes(%v) = %d, want %d", c.to.Sub(base), got, c.want)
			}
		})
	}
}

func TestCanAmendTimeEntry(t *testing.T) {
	const unit = "u-marketing"
	zone := auth.TaskZone{
		CreatedBy:   "chief@example.com",
		Responsible: []string{"worker@example.com", "colleague@example.com"},
		UnitID:      unit,
	}
	entry := TimeEntry{Author: "worker@example.com", Minutes: 30}

	claims := func(email, sys string, scope ...string) *httpx.Claims {
		return &httpx.Claims{Email: email, SystemRole: sys, UnitID: unit, Scope: scope}
	}

	cases := []struct {
		name   string
		c      *httpx.Claims
		e      TimeEntry
		want   bool
		reason string
	}{
		{
			name: "author amends their own entry",
			c:    claims("worker@example.com", auth.SysUser), e: entry, want: true,
		},
		{
			name: "author match ignores case",
			c:    claims("Worker@Example.com", auth.SysUser), e: entry, want: true,
		},
		{
			name: "colleague responsible for the same task can correct the record",
			c:    claims("colleague@example.com", auth.SysUser), e: entry, want: true,
		},
		{
			name: "an author who isn't responsible cannot",
			c:    claims("chief@example.com", auth.SysUser), e: entry, want: false,
		},
		{
			name: "chief over the owning unit can correct the record",
			c:    claims("head@example.com", auth.SysUser, unit), e: entry, want: true,
		},
		{
			name: "chief of another unit cannot",
			c:    claims("other@example.com", auth.SysUser, "u-sales"), e: entry, want: false,
		},
		{
			name: "system admin can",
			c:    claims("admin@example.com", auth.SysAdmin), e: entry, want: true,
		},
		{
			name: "no claims, no amendment",
			c:    nil, e: entry, want: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := canAmendTimeEntry(c.c, zone, c.e); got != c.want {
				t.Errorf("canAmendTimeEntry = %v, want %v (%s)", got, c.want, c.reason)
			}
		})
	}
}
