package signedcms

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

// The fixtures were signed with openssl cms by a throwaway certificate:
// DER, BER streamed (indefinite lengths, chunked content), PEM of a
// container inside a container, and a detached signature.
func TestUnwrap(t *testing.T) {
	want := []byte("%PDF-1.4 test document\n")
	cases := []struct {
		file string
		err  error
	}{
		{"doc.p7s", nil},
		{"stream.p7s", nil},
		{"twice.pem", nil},
		{"detached.p7s", ErrNotContainer},
	}
	for _, c := range cases {
		data, err := os.ReadFile("testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Unwrap(data)
		if !errors.Is(err, c.err) {
			t.Fatalf("%s: err %v, want %v", c.file, err, c.err)
		}
		if c.err == nil && !bytes.Equal(got, want) {
			t.Fatalf("%s: got %q", c.file, got)
		}
		if IsContainer(data) != (c.err == nil) {
			t.Fatalf("%s: IsContainer disagrees", c.file)
		}
	}
}

func TestUnwrapRejectsOther(t *testing.T) {
	for _, b := range [][]byte{nil, []byte("%PDF-1.7"), {0x30, 0x03, 0x02, 0x01, 0x00}, {0x30, 0x84, 0xff, 0xff, 0xff, 0xff}, {0x30, 0x80, 0x30, 0x80}} {
		if _, err := Unwrap(b); !errors.Is(err, ErrNotContainer) {
			t.Fatalf("%x: %v", b, err)
		}
	}
}

func TestUnwrapDeepNesting(t *testing.T) {
	b := bytes.Repeat([]byte{0x30, 0x80}, 100000)
	if _, err := Unwrap(b); !errors.Is(err, ErrNotContainer) {
		t.Fatal(err)
	}
}

func TestUnwrapNestedChunks(t *testing.T) {
	// Definite-length chunked OCTET STRINGs nested far beyond any signing
	// tool: refused, not walked (a deep walk once overflowed the stack).
	inner := []byte{0x04, 0x01, 'x'}
	for i := 0; i < 20; i++ {
		inner = append([]byte{0x24, 0x84, byte(len(inner) >> 24), byte(len(inner) >> 16), byte(len(inner) >> 8), byte(len(inner))}, inner...)
	}
	if _, err := octetString(mustNext(t, inner), 0, new(int)); !errors.Is(err, ErrNotContainer) {
		t.Fatal(err)
	}
}

func mustNext(t *testing.T, b []byte) tlv {
	t.Helper()
	v, _, err := next(b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
