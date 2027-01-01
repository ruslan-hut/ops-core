package calendar

import (
	"testing"
	"time"
)

func TestCalendarWindowIncludesLastDay(t *testing.T) {
	now := time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ from, to, next string }{
		{"2027-02-01", "2027-03-14", "2027-03-15"},
		{"2027-02-01", "2027-02-01", "2027-02-02"},
		{"", "", "2027-03-01"},
	} {
		from, to, err := parseWindow(tc.from, tc.to, now)
		if err != nil {
			t.Fatal(err)
		}
		if !from.Equal(now.Truncate(24*time.Hour)) || to.Add(time.Nanosecond).Format(time.RFC3339Nano) != tc.next+"T00:00:00Z" {
			t.Errorf("window %q to %q yielded [%s, %s]", tc.from, tc.to, from, to)
		}
	}
}
