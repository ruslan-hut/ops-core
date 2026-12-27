package onecaudit

import (
	"testing"
)

func TestParseRef(t *testing.T) {
	r, ok := ParseRef(" User:8F1C2D3E-0000-4000-8000-000000000001 ")
	if !ok || r != (Ref{"User", "8f1c2d3e-0000-4000-8000-000000000001"}) {
		t.Errorf("ParseRef = %v %v", r, ok)
	}
	for _, s := range []string{"", "User:x", "Catalog.Склады:8f1c2d3e-0000-4000-8000-000000000001 extra", "Enum.X:8f1c2d3e-0000-4000-8000-000000000001"} {
		if _, ok := ParseRef(s); ok {
			t.Errorf("ParseRef(%q) accepted", s)
		}
	}
}
