package mcpserver

import (
	"context"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type conflictSource interface {
	ProjectConflicts(context.Context, *httpx.Claims) ([]map[string]any, string, error)
}

type conflictsIn struct {
	Offset int `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

func conflictTool(src conflictSource) ToolDef {
	return def("project_conflicts", "Read visible project conflicts in severity and date order: milestone_order, milestone_late_task, retiring_work, plan_gap, decision_not_reviewed and weekly overload. Each row gives the affected IDs. meta.generatedAt dates the report.", func(ctx context.Context, in conflictsIn) Envelope {
		e := liveEnvelope("project_conflicts", "project_conflicts")
		c, ok := httpx.FromContext(ctx)
		if !ok || c.Email == "" {
			e.Fail(ErrUnavailable, "caller unavailable")
			return e
		}
		rows, at, err := src.ProjectConflicts(ctx, c)
		if err != nil {
			e.Fail(ErrUnavailable, "project conflicts unavailable")
			return e
		}
		e.Meta["generatedAt"] = at
		offset := min(max(in.Offset, 0), len(rows))
		e.SetPage(rows[offset:], offset, len(rows))
		return e
	})
}
