package tasks

import (
	"errors"
	"reflect"
	"testing"
)

func TestCleanDepIDs(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"nil", nil, []string{}},
		{"empty", []string{}, []string{}},
		{"trims whitespace", []string{"  a ", "b"}, []string{"a", "b"}},
		{"drops blanks", []string{"a", "", "   ", "b"}, []string{"a", "b"}},
		{"dedupes preserving first-seen order", []string{"b", "a", "b", "a", "c"}, []string{"b", "a", "c"}},
		{"dedupes after trim", []string{"a", " a "}, []string{"a"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := cleanDepIDs(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("cleanDepIDs(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestMapDepError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode string
	}{
		{"self", ErrDepSelf, "self_dependency"},
		{"cycle", ErrDepCycle, "dep_cycle"},
		{"missing", ErrDepMissing, "invalid_dependency"},
		{"wrapped self", errors.New("x: " + ErrDepSelf.Error()), "invalid_dependency"}, // not wrapped via %w → default
		{"generic", errors.New("boom"), "invalid_dependency"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, msg := mapDepError(tc.err)
			if code != tc.wantCode {
				t.Errorf("mapDepError(%v) code = %q, want %q", tc.err, code, tc.wantCode)
			}
			if msg == "" {
				t.Error("message must not be empty")
			}
		})
	}
}

func TestMapDepError_WrappedWithW(t *testing.T) {
	// errors.Is must see through %w wrapping to the sentinel.
	wrapped := errors.Join(errors.New("context"), ErrDepCycle)
	if code, _ := mapDepError(wrapped); code != "dep_cycle" {
		t.Errorf("wrapped cycle code = %q, want dep_cycle", code)
	}
}
