package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type projectMapReplay func(context.Context, *httpx.Claims, string, string, any) ([]byte, error)

// WithProjectMap wires the project map routes for the work-task tools.
func (t *Tools) WithProjectMap(replay projectMapReplay) *Tools {
	t.projectMap = replay
	return t
}

type projectMapIn struct {
	Direction string  `json:"direction,omitempty" jsonschema:"effective direction, including the product default"`
	Mode      *string `json:"mode,omitempty" jsonschema:"focus, paused, retiring or empty string for ordinary"`
}

func (t *Tools) projectMapReadDef() ToolDef {
	return def("project_map", "Active projects with summary and milestones in list (after 50 in sections.moreProjects), relations and decisions in sections. Filters keep links and decisions touching a matching project. Projects use slugs or names. Use record ids for edits. hiddenTasks counts unreadable tasks. For project briefs use get_project.", t.readProjectMap)
}

func (t *Tools) planRequest(ctx context.Context, c *httpx.Claims, e *Envelope, method, path string, body, out any) bool {
	raw, err := t.projectMap(ctx, c, method, path, body)
	var we *WriteError
	switch {
	case errors.As(err, &we) && we.Status == 403:
		e.Fail(ErrForbidden, we.Code+": "+we.Message)
	case errors.As(err, &we) && we.Status < 500:
		e.Fail(ErrRejected, we.Code+": "+we.Message)
	case err != nil || (out != nil && json.Unmarshal(raw, out) != nil):
		e.Fail(ErrUnavailable, "project map request failed")
	default:
		return true
	}
	return false
}

func (t *Tools) readProjectMap(ctx context.Context, in projectMapIn) Envelope {
	e := liveEnvelope("project_map", "project_map")
	c, ok := httpx.FromContext(ctx)
	if !ok || c.Email == "" {
		e.Fail(ErrUnavailable, "missing caller")
		return e
	}
	var data struct {
		Projects []struct {
			Project
			Mode, RetireOn, StartDate, EndDate, Priority string
			Summary                                      map[string]any
			Milestones                                   []map[string]any
		}
		Relations, Decisions []map[string]any
	}
	if !t.planRequest(ctx, c, &e, http.MethodGet, "/projects/map", nil, &data) {
		return e
	}
	// The REST map also includes links and decisions of inactive projects.
	ps, err := t.projects.ListProjects(ctx)
	if err != nil {
		e.Fail(ErrUnavailable, "project store read failed")
		return e
	}
	names := projectNames(ps)
	directions := map[string]string{}
	for _, p := range ps {
		directions[p.ID] = p.Direction
	}
	selected := map[string]bool{}
	var rows []map[string]any
	direction := strings.TrimSpace(in.Direction)
	for _, p := range data.Projects {
		if names[p.ID] == "" {
			continue
		}
		d := p.Direction
		if d == "" {
			d = directions[p.ParentID]
		}
		if direction != "" && !strings.EqualFold(direction, d) || in.Mode != nil && *in.Mode != p.Mode {
			continue
		}
		selected[p.ID] = true
		row := map[string]any{"slug": names[p.ID], "name": p.Name, "kind": p.Kind, "summary": p.Summary}
		for k, v := range map[string]string{"product": names[p.ParentID], "direction": d, "mode": p.Mode, "retireOn": p.RetireOn, "startDate": p.StartDate, "endDate": p.EndDate, "priority": p.Priority} {
			if v != "" {
				row[k] = v
			}
		}
		if len(p.Milestones) > 0 {
			row["milestones"] = p.Milestones
		}
		rows = append(rows, row)
	}
	e.SetList(rows, len(rows))
	e.Sections = map[string][]map[string]any{}
	if len(rows) > MaxListRows {
		e.Sections["moreProjects"] = rows[MaxListRows:]
	}
	filtered := direction != "" || in.Mode != nil
	for section, records := range map[string][]map[string]any{"relations": data.Relations, "decisions": data.Decisions} {
		e.Sections[section] = []map[string]any{}
		for _, row := range records {
			if mapProjectRefs(row, names, selected, filtered) {
				e.Sections[section] = append(e.Sections[section], row)
			}
		}
	}
	return e
}

func mapProjectRefs(row map[string]any, names map[string]string, selected map[string]bool, filtered bool) bool {
	match := !filtered
	if ids, ok := row["projectIds"].([]any); ok {
		projects := make([]string, 0, len(ids))
		for _, v := range ids {
			id, _ := v.(string)
			if names[id] == "" {
				return false
			}
			match = match || selected[id]
			projects = append(projects, names[id])
		}
		delete(row, "projectIds")
		row["projects"] = projects
	} else {
		for _, side := range []string{"from", "to"} {
			id, _ := row[side].(string)
			if names[id] == "" {
				return false
			}
			match = match || selected[id]
			row[side] = names[id]
		}
	}
	return match
}
