package auth

import (
	"testing"
	"time"
)

func newTestLockout(now *time.Time) *Lockout {
	l := NewLockout()
	l.now = func() time.Time { return *now }
	return l
}

func TestLockout_NoLockUnderThreshold(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	l := newTestLockout(&now)

	for i := 0; i < 2; i++ {
		l.RecordFail("a@example.com")
		if locked, _ := l.Check("a@example.com"); locked {
			t.Fatalf("should not lock after %d fails", i+1)
		}
	}
}

func TestLockout_LocksAtThirdFail(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	l := newTestLockout(&now)

	l.RecordFail("a@example.com")
	l.RecordFail("a@example.com")
	dur := l.RecordFail("a@example.com")
	if dur != 30*time.Second {
		t.Fatalf("3rd fail should lock for 30s, got %s", dur)
	}
	locked, retry := l.Check("a@example.com")
	if !locked || retry <= 0 {
		t.Fatalf("expected lock, got locked=%v retry=%s", locked, retry)
	}
}

func TestLockout_ExponentialEscalation(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	l := newTestLockout(&now)

	want := []time.Duration{
		0, 0,
		30 * time.Second,
		1 * time.Minute,
		5 * time.Minute,
		15 * time.Minute,
		60 * time.Minute,
		60 * time.Minute, // capped
	}
	for i, exp := range want {
		got := l.RecordFail("a@example.com")
		if got != exp {
			t.Fatalf("fail #%d: want %s, got %s", i+1, exp, got)
		}
		// advance past any active lock so the next RecordFail isn't itself
		// rate-limited (Check is what guards the handler, not RecordFail).
		now = now.Add(2 * time.Hour)
	}
}

func TestLockout_ResetClearsCount(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	l := newTestLockout(&now)

	for i := 0; i < 4; i++ {
		l.RecordFail("a@example.com")
	}
	l.Reset("a@example.com")
	if locked, _ := l.Check("a@example.com"); locked {
		t.Fatalf("Reset should clear lock")
	}
	// next failure should be back at fail #1 → no lock
	if dur := l.RecordFail("a@example.com"); dur != 0 {
		t.Fatalf("post-reset fail should not lock, got %s", dur)
	}
}

func TestLockout_ExpiresAfterDuration(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	l := newTestLockout(&now)

	l.RecordFail("a@example.com")
	l.RecordFail("a@example.com")
	l.RecordFail("a@example.com") // 30s lock
	now = now.Add(31 * time.Second)
	if locked, _ := l.Check("a@example.com"); locked {
		t.Fatalf("lock should expire after 30s")
	}
}

func TestLockout_NormalizesEmail(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	l := newTestLockout(&now)

	l.RecordFail("A@Example.com")
	l.RecordFail("a@example.COM")
	l.RecordFail(" a@example.com ")
	if locked, _ := l.Check("a@example.com"); !locked {
		t.Fatalf("normalized email should accumulate fails into a single bucket")
	}
}

func TestLockout_EmptyEmailIsNoop(t *testing.T) {
	now := time.Date(2026, 4, 25, 12, 0, 0, 0, time.UTC)
	l := newTestLockout(&now)
	if dur := l.RecordFail(""); dur != 0 {
		t.Fatalf("empty email should be a no-op")
	}
	if locked, _ := l.Check(""); locked {
		t.Fatalf("empty email should never be locked")
	}
}
