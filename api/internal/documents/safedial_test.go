package documents

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCheckPublicAddress(t *testing.T) {
	for addr, ok := range map[string]bool{
		"8.8.8.8:443":                 true,
		"8.8.8.8:80":                  true,
		"[2606:4700:4700::1111]:443":  true,
		"8.8.8.8:22":                  false,
		"8.8.8.8:8081":                false,
		"127.0.0.1:80":                false,
		"127.8.8.8:443":               false,
		"[::1]:443":                   false,
		"0.0.0.0:80":                  false,
		"[::]:80":                     false,
		"10.0.0.1:443":                false,
		"172.16.0.1:443":              false,
		"192.168.1.1:443":             false,
		"169.254.169.254:80":          false,
		"100.64.0.1:443":              false,
		"192.0.2.1:443":               false,
		"198.18.0.1:443":              false,
		"224.0.0.1:443":               false,
		"240.0.0.1:443":               false,
		"[fe80::1]:443":               false,
		"[fd00::1]:443":               false,
		"[::ffff:127.0.0.1]:443":      false,
		"[::ffff:169.254.169.254]:80": false,
		"[64:ff9b::7f00:1]:443":       false,
		"[2002:7f00:1::]:443":         false,
		"nonsense":                    false,
	} {
		if got := checkPublicAddress(addr) == nil; got != ok {
			t.Errorf("%s: allowed=%v, want %v", addr, got, ok)
		}
	}
}

// The check runs on the dial, so neither a direct URL nor a name nor a redirect
// reaches the local network.
func TestGuardedClientStopsLocalRequests(t *testing.T) {
	hits := 0
	inner := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer inner.Close()
	outer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inner.URL, http.StatusFound)
	}))
	defer outer.Close()
	outerAddr := strings.TrimPrefix(outer.URL, "http://")

	strict := guardedClient(5*time.Second, checkPublicAddress)
	for _, u := range []string{inner.URL, strings.Replace(inner.URL, "127.0.0.1", "localhost", 1)} {
		if _, _, err := loadImage(context.Background(), strict, u); err == nil {
			t.Errorf("%s reached", u)
		}
	}
	// Stands for a public site: allowed itself, it redirects inward.
	viaRedirect := guardedClient(5*time.Second, func(address string) error {
		if address == outerAddr {
			return nil
		}
		return checkPublicAddress(address)
	})
	if _, _, err := loadImage(context.Background(), viaRedirect, outer.URL); err == nil {
		t.Error("redirect to the local network followed")
	}
	if hits != 0 {
		t.Errorf("local server hit %d times", hits)
	}
}

func docxWith(t *testing.T, entries map[string]int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, size := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A small upload must not unpack into an unbounded amount of memory.
func TestParseDOCXBounds(t *testing.T) {
	const doc = `word/document.xml`
	many := map[string]int{doc: 10}
	for i := 0; i <= maxDocxEntries; i++ {
		many[fmt.Sprintf("word/media/%d.png", i)] = 1
	}
	if _, _, err := ParseDOCX(docxWith(t, many)); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Errorf("too many entries: %v", err)
	}
	big := map[string]int{doc: 10}
	for i := 0; i < maxDocxUnpacked/(20<<20)+1; i++ {
		big[fmt.Sprintf("word/media/%d.png", i)] = 20 << 20
	}
	if _, _, err := ParseDOCX(docxWith(t, big)); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("unpacks too large: %v", err)
	}
}
