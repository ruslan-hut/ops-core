package tasks

import (
	"encoding/json"
	"testing"
	"time"
)

func TestPatchStartDate(t *testing.T) {
	current := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	next := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)

	cases := []struct {
		name, body string
		sent       bool
		want       *time.Time
	}{
		{"omitted keeps it", `{}`, false, &current},
		{"null clears it", `{"startDate":null}`, true, nil},
		{"a value sets it", `{"startDate":"2026-11-03T10:00:00Z"}`, true, &next},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var req patchReq
			if err := json.Unmarshal([]byte(c.body), &req); err != nil {
				t.Fatal(err)
			}
			if req.StartDate.sent != c.sent {
				t.Errorf("sent = %v, want %v", req.StartDate.sent, c.sent)
			}
			got := req.StartDate.after(&current)
			if (got == nil) != (c.want == nil) || (got != nil && !got.Equal(*c.want)) {
				t.Errorf("after = %v, want %v", got, c.want)
			}
		})
	}

	var req patchReq
	if err := json.Unmarshal([]byte(`{"startDate":"tomorrow"}`), &req); err == nil {
		t.Error("a malformed date must fail the request")
	}
}
