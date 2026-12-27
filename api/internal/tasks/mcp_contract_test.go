package tasks

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The MCP write tools (mcpserver/worktasks_write.go) replay calls through
// these handlers with exactly these JSON keys. The handlers decode with
// DisallowUnknownFields, so renaming a request field here without updating
// mcpserver would turn every agent write into 400 invalid_json.
func TestMCPWriteKeysDecode(t *testing.T) {
	for _, tc := range []struct {
		name string
		into any
		body string
	}{
		{"create", &createReq{}, `{"title":"t","responsible":[{"email":"a@x","name":"A"}],"tags":["ops"],
			"deadline":"2026-10-23T15:00:00Z","startDate":"2026-10-23T06:00:00Z","priority":"high",
			"why":"w","successCriteria":"s","parentId":"T1","description":"<p>d</p>","steps":["s1"],"restricted":true}`},
		{"patch", &patchReq{}, `{"title":"t","description":"<p>d</p>","why":"w","successCriteria":"s","priority":"low","deadline":"2026-10-23T15:00:00Z",
			"startDate":"2026-10-23T06:00:00Z","tags":[],"responsible":[{"email":"a@x","name":"A"}],"restricted":false}`},
		{"move", &moveReq{}, `{"status":"closed","reason":"r","learningNote":"n"}`},
		{"comment", &commentReq{}, `{"text":"x"}`},
		{"comment edit", &commentEditReq{}, `{"text":"x"}`},
		{"checkin", &checkinReq{}, `{"progress":"p","nextStep":"n","metric":"m","blockers":"b"}`},
		{"snooze", &snoozeReq{}, `{"until":"2026-10-23T06:00:00Z","reason":"r"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dec := json.NewDecoder(bytes.NewReader([]byte(tc.body)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(tc.into); err != nil {
				t.Fatalf("decode: %v", err)
			}
		})
	}
}
