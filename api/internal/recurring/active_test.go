package recurring

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSetActiveRequiresExplicitBoolean(t *testing.T) {
	for _, body := range []string{`{}`, `{"active":null}`, `{"active":"false"}`} {
		req := httptest.NewRequest(http.MethodPatch, "/recurring/id/active", strings.NewReader(body))
		w := httptest.NewRecorder()
		(&Handler{}).SetActive(w, req)
		if w.Code != http.StatusUnprocessableEntity && w.Code != http.StatusBadRequest {
			t.Errorf("%s returned %d", body, w.Code)
		}
	}
}
