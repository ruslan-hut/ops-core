package mcpserver

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type addMilestoneIn struct {
	Project string   `json:"project" jsonschema:"project slug or name"`
	Title   string   `json:"title"`
	Date    string   `json:"date" jsonschema:"YYYY-MM-DD"`
	DoneAt  string   `json:"doneAt,omitempty"`
	TaskIDs []string `json:"taskIds,omitempty"`
}
type updateMilestoneIn struct {
	Project string   `json:"project"`
	ID      string   `json:"id"`
	Title   *string  `json:"title,omitempty"`
	Date    *string  `json:"date,omitempty"`
	DoneAt  *string  `json:"doneAt,omitempty"`
	TaskIDs []string `json:"taskIds,omitempty"`
}
type deleteMilestoneIn struct {
	Project string `json:"project"`
	ID      string `json:"id"`
}
type linkProjectsIn struct {
	From            string `json:"from"`
	To              string `json:"to"`
	Type            string `json:"type" jsonschema:"depends_on, affects or replaces"`
	Note            string `json:"note"`
	FromMilestoneID string `json:"fromMilestoneId,omitempty"`
	ToMilestoneID   string `json:"toMilestoneId,omitempty"`
}
type updateProjectLinkIn struct {
	ID              string  `json:"id"`
	Type            *string `json:"type,omitempty"`
	Note            *string `json:"note,omitempty"`
	FromMilestoneID *string `json:"fromMilestoneId,omitempty"`
	ToMilestoneID   *string `json:"toMilestoneId,omitempty"`
}
type addDecisionIn struct {
	Projects []string `json:"projects"`
	Title    string   `json:"title"`
	Date     string   `json:"date" jsonschema:"YYYY-MM-DD"`
	Text     string   `json:"text,omitempty"`
	TaskIDs  []string `json:"taskIds,omitempty"`
}
type updateDecisionIn struct {
	ID           string   `json:"id"`
	Projects     []string `json:"projects,omitempty"`
	Title        *string  `json:"title,omitempty"`
	Date         *string  `json:"date,omitempty"`
	Text         *string  `json:"text,omitempty"`
	TaskIDs      []string `json:"taskIds,omitempty"`
	Reviewed     *bool    `json:"reviewed,omitempty"`
	SupersededBy *string  `json:"supersededBy,omitempty"`
}
type mapIDIn struct {
	ID string `json:"id" jsonschema:"record id from project_map"`
}

type planWrite struct {
	method, resource, id, project string
	projects, tasks               []string
	body                          map[string]any
}

func (t *Tools) projectMapWriteDefs() []ToolDef {
	const refs = " Use project slugs or names. taskIds accepts full ids, short forms or links. On update [] clears visible tasks only."
	const patch = " Omitted fields stay. Use the id from project_map."
	return []ToolDef{
		def("add_milestone", "Add a dated milestone. doneAt marks completion."+refs, func(ctx context.Context, in addMilestoneIn) Envelope {
			return t.writePlan(ctx, planWrite{method: http.MethodPost, resource: "milestones", project: in.Project, tasks: in.TaskIDs, body: map[string]any{"title": in.Title, "date": in.Date, "doneAt": in.DoneAt}})
		}),
		def("update_milestone", "Edit a milestone. Empty doneAt reopens it."+patch+refs, func(ctx context.Context, in updateMilestoneIn) Envelope {
			return t.writePlan(ctx, planWrite{method: http.MethodPatch, resource: "milestones", project: in.Project, id: in.ID, tasks: in.TaskIDs, body: planFields(map[string]*string{"title": in.Title, "date": in.Date, "doneAt": in.DoneAt})})
		}),
		def("delete_milestone", "Delete a milestone by project slug or name and milestone id.", func(ctx context.Context, in deleteMilestoneIn) Envelope {
			return t.writePlan(ctx, planWrite{method: http.MethodDelete, resource: "milestones", project: in.Project, id: in.ID})
		}),
		def("link_projects", "Link from and to by project slug or name. Explain the relation in note.", func(ctx context.Context, in linkProjectsIn) Envelope {
			return t.writePlan(ctx, planWrite{method: http.MethodPost, resource: "relations", projects: []string{in.From, in.To}, body: map[string]any{"type": in.Type, "note": in.Note, "fromMilestoneId": in.FromMilestoneID, "toMilestoneId": in.ToMilestoneID}})
		}),
		def("update_project_link", "Edit a relation. Empty milestone ids detach them."+patch, func(ctx context.Context, in updateProjectLinkIn) Envelope {
			return t.writePlan(ctx, planWrite{method: http.MethodPatch, resource: "relations", id: in.ID, body: planFields(map[string]*string{"type": in.Type, "note": in.Note, "fromMilestoneId": in.FromMilestoneID, "toMilestoneId": in.ToMilestoneID})})
		}),
		def("unlink_projects", "Delete a relation by id.", func(ctx context.Context, in mapIDIn) Envelope {
			return t.writePlan(ctx, planWrite{method: http.MethodDelete, resource: "relations", id: in.ID})
		}),
		def("add_decision", "Record a dated decision across projects."+refs, func(ctx context.Context, in addDecisionIn) Envelope {
			return t.writePlan(ctx, planWrite{method: http.MethodPost, resource: "decisions", projects: in.Projects, tasks: in.TaskIDs, body: map[string]any{"title": in.Title, "date": in.Date, "text": in.Text}})
		}),
		def("update_decision", "Edit a decision. reviewed stamps or clears task review. supersededBy names a replacement decision id, empty restores the original."+patch+refs, func(ctx context.Context, in updateDecisionIn) Envelope {
			body := planFields(map[string]*string{"title": in.Title, "date": in.Date, "text": in.Text, "supersededBy": in.SupersededBy})
			if in.Reviewed != nil {
				body["reviewed"] = *in.Reviewed
			}
			return t.writePlan(ctx, planWrite{method: http.MethodPatch, resource: "decisions", id: in.ID, projects: in.Projects, tasks: in.TaskIDs, body: body})
		}),
		def("delete_decision", "Delete a decision by id.", func(ctx context.Context, in mapIDIn) Envelope {
			return t.writePlan(ctx, planWrite{method: http.MethodDelete, resource: "decisions", id: in.ID})
		}),
	}
}

func planFields(fields map[string]*string) map[string]any {
	body := map[string]any{}
	for k, v := range fields {
		if v != nil {
			body[k] = *v
		}
	}
	return body
}

func (t *Tools) writePlan(ctx context.Context, w planWrite) Envelope {
	e := liveEnvelope(w.id, w.resource)
	c, ok := httpx.FromContext(ctx)
	if !ok || c.Email == "" {
		e.Fail(ErrUnavailable, "missing caller")
		return e
	}
	path := "/projects/"
	if w.resource == "milestones" || w.projects != nil {
		ps, err := t.projects.ListProjects(ctx)
		if err != nil {
			e.Fail(ErrUnavailable, "project store read failed")
			return e
		}
		if w.resource == "milestones" {
			id, err := projectID(ps, strings.TrimSpace(w.project))
			if err != nil {
				e.Fail(ErrBadInput, err.Error())
				return e
			}
			path += url.PathEscape(id) + "/"
		} else {
			ids := make([]string, len(w.projects))
			for i, name := range w.projects {
				id, err := projectID(ps, strings.TrimSpace(name))
				if err != nil {
					e.Fail(ErrBadInput, err.Error())
					return e
				}
				ids[i] = id
			}
			if w.resource == "relations" {
				w.body["from"], w.body["to"] = ids[0], ids[1]
			} else {
				w.body["projectIds"] = ids
			}
		}
	}
	path += w.resource
	if w.method != http.MethodPost {
		path += "/" + url.PathEscape(w.id)
	}
	if w.tasks != nil {
		ids, ok := t.dependencyIDs(ctx, c, &e, w.tasks)
		if !ok {
			return e
		}
		w.body["taskIds"] = ids
	}
	if w.method == http.MethodDelete {
		t.planRequest(ctx, c, &e, w.method, path, nil, nil)
		return e
	}
	var result struct{ ID string }
	if t.planRequest(ctx, c, &e, w.method, path, w.body, &result) {
		e.Key = result.ID
	}
	return e
}
