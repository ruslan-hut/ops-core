package main

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// ProjectConflicts replays the conflict report as the MCP caller.
func (a mcpProjectAdapter) ProjectConflicts(ctx context.Context, c *httpx.Claims) ([]map[string]any, string, error) {
	raw, err := replayREST(ctx, a.routes, c, http.MethodGet, "/projects/conflicts", nil)
	if err != nil {
		return nil, "", err
	}
	var report struct {
		Items       []map[string]any `json:"items"`
		GeneratedAt string           `json:"generatedAt"`
	}
	err = json.Unmarshal(raw, &report)
	return report.Items, report.GeneratedAt, err
}
