package tasks

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestDependencyFieldChanges(t *testing.T) {
	task := Task{DependsOn: []string{"T2", "T1"}, Status: StatusDraft}
	c := &httpx.Claims{Email: "owner@example.com"}
	// Fixed: at 10:00–19:59 the time itself reads "T1" in the payload.
	at := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		ids  []string
		want string
	}{
		{"same", []string{"T2", "T1"}, "unchanged"},
		{"reordered", []string{"T1", "T2"}, "unchanged"},
		{"replace", []string{"T3", "T1"}, "T1, T3"},
		{"clear", []string{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := fieldChanges(task, map[string]any{"depends_on": tc.ids}, c, at)
			if tc.want == "unchanged" {
				if len(rows) != 0 {
					t.Fatal(rows)
				}
				return
			}
			if len(rows) != 1 || rows[0].Field != FieldDependsOn || rows[0].From != "T1, T2" || rows[0].To != tc.want || rows[0].By != c.Email || rows[0].Status != StatusDraft {
				t.Fatal(rows)
			}
			b, err := json.Marshal(rows)
			if err != nil || strings.Contains(string(b), "T1") || strings.Contains(string(b), "T3") || !strings.Contains(string(b), "dependsOn") {
				t.Fatalf("shared payload: %s %v", b, err)
			}
		})
	}
}
