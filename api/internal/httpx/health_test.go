package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		code int
	}{"db up": {nil, http.StatusOK}, "db down": {errors.New("no"), http.StatusServiceUnavailable}} {
		rec := httptest.NewRecorder()
		Health(func(context.Context) error { return c.err })(rec, httptest.NewRequest("GET", "/api/v1/health", nil))
		if rec.Code != c.code {
			t.Errorf("%s: %d, want %d", name, rec.Code, c.code)
		}
	}
}
