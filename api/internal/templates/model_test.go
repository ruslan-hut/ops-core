package templates

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeNeverEmitsNullSteps(t *testing.T) {
	tpl := Template{ID: "tpl1", Name: "x"}
	tpl.normalize()
	b, err := json.Marshal(tpl)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"steps":[]`) {
		t.Fatalf("steps must serialise as [], got %s", b)
	}
}
