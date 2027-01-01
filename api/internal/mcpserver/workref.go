package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// refMaxMatches caps the candidates an ambiguous reference lists in its hint.
const refMaxMatches = 5

// taskRefFromInput strips what an agent may paste around a task reference:
// a link (https://…/task/Tc32d41b2, …/work/board?open=T…) or the bare id.
func taskRefFromInput(in string) string {
	s := strings.TrimSpace(in)
	if !strings.Contains(s, "/") {
		return s
	}
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	if open := u.Query().Get("open"); open != "" {
		return open
	}
	if i := strings.LastIndex(u.Path, "/task/"); i >= 0 {
		ref, _ := url.PathUnescape(strings.Trim(u.Path[i+len("/task/"):], "/"))
		return ref
	}
	return s
}

// resolveTaskID turns what the agent passed as a work task id — the full id,
// the short form from a link ("Tc32d41b2"), a longer prefix, or the link
// itself — into the full id of the one visible task it names. On failure e
// carries the error: not found, or an ambiguous prefix with its candidates.
func (t *Tools) resolveTaskID(ctx context.Context, c *httpx.Claims, e *Envelope, in string) (string, bool) {
	ref := taskRefFromInput(in)
	task, err := t.tasks.GetTask(ctx, c, ref)
	if err == nil {
		return task.ID, true
	}
	if !errors.Is(err, tasks.ErrNotFound) {
		slog.Error("mcp.work_tasks.resolve", "err", err, "ref", ref, "caller", c.Email)
		e.Fail(ErrUnavailable, "task store read failed")
		return "", false
	}
	prefix := tasks.TaskRefPrefix(ref)
	if prefix == "" {
		e.Fail(ErrNotFound, "no visible task with this id; pass the id, its short form (Tc32d41b2) or the task link")
		return "", false
	}
	ts, _, err := t.tasks.ListTasks(ctx, c, tasks.Query{IDPrefix: prefix, Limit: refMaxMatches})
	if err != nil {
		slog.Error("mcp.work_tasks.resolve", "err", err, "ref", ref, "caller", c.Email)
		e.Fail(ErrUnavailable, "task store read failed")
		return "", false
	}
	switch len(ts) {
	case 0:
		e.Fail(ErrNotFound, "no visible task with this id; pass the id, its short form (Tc32d41b2) or the task link")
		return "", false
	case 1:
		return ts[0].ID, true
	}
	cands := make([]string, 0, len(ts))
	for _, x := range ts {
		cands = append(cands, x.ID+" "+x.Title)
	}
	e.Fail(ErrBadInput, "ambiguous task reference "+ref+", pass a longer one: "+strings.Join(cands, "; "))
	return "", false
}

func (t *Tools) dependencyIDs(ctx context.Context, c *httpx.Claims, e *Envelope, refs []string) ([]string, bool) {
	if t.tasks == nil {
		e.Fail(ErrUnavailable, "dependency lookup is not wired")
		return nil, false
	}
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		id, ok := t.resolveTaskID(ctx, c, e, ref)
		if !ok {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

func (t *Tools) splitDependencies(ctx context.Context, c *httpx.Claims, ids []string) (visible, hidden []string, err error) {
	for _, id := range ids {
		_, err := t.tasks.GetTask(ctx, c, id)
		switch {
		case err == nil:
			visible = append(visible, id)
		case errors.Is(err, tasks.ErrNotFound):
			hidden = append(hidden, id)
		default:
			return nil, nil, err
		}
	}
	return visible, hidden, nil
}

func (t *Tools) filterDependencyChanges(ctx context.Context, rows []map[string]any) error {
	var ids []string
	var changes []map[string]any
	for _, row := range rows {
		if row["kind"] != "field" || row["field"] != tasks.FieldDependsOn {
			continue
		}
		if row["from"] == "" && row["to"] == "" {
			// A replayed REST write carries the change without the snapshots.
			delete(row, "from")
			delete(row, "to")
			continue
		}
		changes = append(changes, row)
		for _, side := range []string{"from", "to"} {
			if raw := row[side].(string); raw != "" {
				ids = append(ids, strings.Split(raw, ", ")...)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	c, ok := httpx.FromContext(ctx)
	if !ok || t.tasks == nil {
		return errors.New("missing task reader")
	}
	allowed, err := t.tasks.VisibleTaskIDs(ctx, c, ids)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, id := range allowed {
		seen[id] = true
	}
	for _, row := range changes {
		for _, side := range []string{"from", "to"} {
			raw := row[side].(string)
			var visible []string
			hidden := 0
			for _, id := range strings.Split(raw, ", ") {
				if id == "" {
					continue
				}
				if seen[id] {
					visible = append(visible, id)
				} else {
					hidden++
				}
			}
			row[side] = strings.Join(visible, ", ")
			row[side+"Hidden"] = hidden
		}
	}
	return nil
}
