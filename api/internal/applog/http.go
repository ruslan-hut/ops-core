package applog

import (
	"net/http"
	"strconv"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Handler serves the admin Logs screen. Mounted behind RequireSystemAdmin.
type Handler struct{ sink *Sink }

// NewHandler returns the admin logs handler.
func NewHandler(sink *Sink) *Handler { return &Handler{sink: sink} }

type fileInfo struct {
	Enabled bool   `json:"enabled"`
	Path    string `json:"path,omitempty"`
}

type listResponse struct {
	RingID   string   `json:"ringId"`
	Entries  []Entry  `json:"entries"`
	LastSeq  uint64   `json:"lastSeq"`
	Capacity int      `json:"capacity"`
	Stats    Stats    `json:"stats"`
	File     fileInfo `json:"file"`
}

// List is GET /admin/logs.
//
// Query: after, before (seq cursors), level (minimum: debug|info|warn|error),
// q (case-insensitive substring over message + attrs), limit (1..1000,
// default 200), hideHttp (true drops the access-log lines).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	var f Filter
	var err error
	if f.After, err = parseSeq(qv.Get("after")); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_param", "after must be a non-negative integer", nil)
		return
	}
	if f.Before, err = parseSeq(qv.Get("before")); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_param", "before must be a non-negative integer", nil)
		return
	}
	if s := qv.Get("level"); s != "" {
		lvl, ok := ParseLevel(s)
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "bad_param", "level must be one of debug, info, warn, error", nil)
			return
		}
		f.MinLevel = lvl
	} else {
		f.MinLevel = slogLevelMin
	}
	if s := qv.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.Error(w, http.StatusBadRequest, "bad_param", "limit must be a positive integer", nil)
			return
		}
		f.Limit = n
	}
	f.Q = qv.Get("q")
	f.HideHTTP, _ = strconv.ParseBool(qv.Get("hideHttp"))

	entries, last := h.sink.Ring.Query(f)
	resp := listResponse{
		RingID:   h.sink.Ring.id,
		Entries:  entries,
		LastSeq:  last,
		Capacity: h.sink.Ring.Capacity(),
		Stats:    h.sink.Ring.Stats(time.Now()),
	}
	if h.sink.File != nil {
		resp.File = fileInfo{Enabled: true, Path: h.sink.File.CurrentPath()}
	}
	httpx.JSON(w, http.StatusOK, resp)
}

// slogLevelMin lets "no level filter" include every level slog can emit,
// including custom ones below Debug.
const slogLevelMin = -1 << 31

func parseSeq(s string) (uint64, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.ParseUint(s, 10, 64)
}
