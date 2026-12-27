package httpx

import (
	"net/http/httptest"
	"testing"
)

func TestCORSAllow(t *testing.T) {
	allow := corsAllow([]string{"https://ops.example.com"})

	cases := []struct {
		path, origin string
		want         bool
	}{
		// App API: only the configured frontend origin.
		{"/api/v1/tasks", "https://ops.example.com", true},
		{"/api/v1/tasks", "https://evil.example.com", false},
		// OAuth + discovery: any origin (browser MCP clients).
		{"/api/v1/oauth/token", "https://evil.example.com", true},
		{"/api/v1/oauth/register", "http://localhost:6274", true},
		{"/.well-known/oauth-protected-resource", "http://localhost:6274", true},
		{"/.well-known/oauth-authorization-server", "https://anything.example", true},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", c.path, nil)
		if got := allow(req, c.origin); got != c.want {
			t.Errorf("corsAllow(%q, %q) = %v, want %v", c.path, c.origin, got, c.want)
		}
	}
}

func TestCORSWildcard(t *testing.T) {
	allow := corsAllow([]string{"*"})
	req := httptest.NewRequest("GET", "/api/v1/tasks", nil)
	if !allow(req, "https://anything.example") {
		t.Error("wildcard origin config should allow any origin on app routes")
	}
}
