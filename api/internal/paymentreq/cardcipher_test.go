package paymentreq

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// testCardKey is base64 of 32 zero bytes: fixed and useless outside tests.
var testCardKey = base64.StdEncoding.EncodeToString(make([]byte, cardKeyLen))

func testCipher(t *testing.T) *CardCipher {
	t.Helper()
	c, err := NewCardCipher(testCardKey)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewCardCipher(t *testing.T) {
	c, err := NewCardCipher("  ")
	if err != nil || c != nil {
		t.Errorf("empty key: %v, %v; want no cipher and no error", c, err)
	}
	if _, err := NewCardCipher("not base64!"); err == nil {
		t.Error("bad base64 accepted")
	}
	if _, err := NewCardCipher(base64.StdEncoding.EncodeToString(make([]byte, 16))); err == nil {
		t.Error("short key accepted")
	}
}

func TestCardCipherRoundTrip(t *testing.T) {
	c := testCipher(t)
	const card = "4111111111111111"

	one, err := c.encrypt(card, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(one, card) || !strings.HasPrefix(one, cardCipherV1) {
		t.Errorf("stored form %q", one)
	}
	two, err := c.encrypt(card, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if one == two {
		t.Error("same number must not encrypt to the same value")
	}
	got, err := c.decrypt(one, "r1")
	if err != nil || got != card {
		t.Fatalf("decrypt = %q, %v", got, err)
	}
}

func TestCardCipherRefusesWhatItCannotTrust(t *testing.T) {
	c := testCipher(t)
	const card = "4111111111111111"
	stored, err := c.encrypt(card, "r1")
	if err != nil {
		t.Fatal(err)
	}

	other, err := NewCardCipher(base64.StdEncoding.EncodeToString(append(make([]byte, cardKeyLen-1), 1)))
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		got  func() (string, error)
	}{
		{"copied onto another request", func() (string, error) { return c.decrypt(stored, "r2") }},
		{"another key", func() (string, error) { return other.decrypt(stored, "r1") }},
		{"altered value", func() (string, error) { return c.decrypt(stored[:len(stored)-4]+"AAAA", "r1") }},
		{"plain text in the field", func() (string, error) { return c.decrypt(card, "r1") }},
		{"too short", func() (string, error) { return c.decrypt(cardCipherV1+"AAAA", "r1") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.got()
			if !errors.Is(err, ErrCardUnreadable) || got != "" {
				t.Errorf("got %q, %v", got, err)
			}
			if err != nil && strings.Contains(err.Error(), card) {
				t.Errorf("error leaks the number: %v", err)
			}
		})
	}
}
