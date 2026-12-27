package guide

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// SuiteStore keeps the imported acceptance suite.
type SuiteStore interface {
	ListTests(ctx context.Context) ([]SuiteTest, error)
	SuiteMeta(ctx context.Context) (SuiteMeta, error)
	UpsertTests(ctx context.Context, tests []SuiteTest, meta SuiteMeta) error
}

// SuiteHandler serves the test suite behind the /guide screen: the list
// everyone in the section runs, and the import (graph editors) that
// upserts the architect's file by test id.
type SuiteHandler struct {
	store SuiteStore
	now   func() time.Time
}

func NewSuiteHandler(store SuiteStore) *SuiteHandler {
	return &SuiteHandler{store: store, now: time.Now}
}

// maxSuiteBytes caps a suite upload — the v1.10 workbook is ~30 KB.
const maxSuiteBytes = 8 << 20

// Tests — GET /guide/tests → {suite, tests}, tests ordered by key.
func (h *SuiteHandler) Tests(w http.ResponseWriter, r *http.Request) {
	tests, err := h.store.ListTests(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not list tests", nil)
		return
	}
	meta, err := h.store.SuiteMeta(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not read the suite", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"suite": meta, "tests": tests})
}

// Import — POST /guide/tests/import (multipart `file`, optional
// `version`): xlsx / csv / json. Each test is upserted by id; tests absent
// from the file stay as they are, verdicts are never touched. A test whose
// content didn't change keeps its edition and import stamp.
func (h *SuiteHandler) Import(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSuiteBytes)
	if err := r.ParseMultipartForm(maxSuiteBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.Error(w, http.StatusRequestEntityTooLarge, "too_large", "file exceeds 8 MiB", nil)
			return
		}
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "multipart form expected", nil)
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "missing_file", "form field `file` required", nil)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_form", "reading upload failed", nil)
		return
	}
	tests, version, err := ParseSuite(data, hdr.Filename)
	switch {
	case errors.Is(err, ErrSuiteNoHeader):
		httpx.Error(w, http.StatusUnprocessableEntity, "suite_no_header", "no header row with an id and a question column", nil)
		return
	case errors.Is(err, ErrSuiteEmpty):
		httpx.Error(w, http.StatusUnprocessableEntity, "suite_empty", "the file holds no tests", nil)
		return
	case err != nil:
		httpx.Error(w, http.StatusUnprocessableEntity, "suite_format", "unsupported test-suite file", nil)
		return
	}
	if v := strings.TrimSpace(r.FormValue("version")); v != "" {
		version = v
	}

	existing, err := h.store.ListTests(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not list tests", nil)
		return
	}
	prev := make(map[string]SuiteTest, len(existing))
	for _, t := range existing {
		prev[t.ID] = t
	}
	now := h.now()
	meta := SuiteMeta{Version: version, File: hdr.Filename, By: c.Email, At: now}
	for i, t := range tests {
		old, seen := prev[t.ID]
		switch {
		case !seen:
			meta.Created++
		case t.sameContent(old):
			meta.Unchanged++
			tests[i] = old
			continue
		default:
			meta.Updated++
		}
		tests[i].Version, tests[i].By, tests[i].At = version, c.Email, now
	}
	if err := h.store.UpsertTests(r.Context(), tests, meta); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "could not save the tests", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, meta)
}
