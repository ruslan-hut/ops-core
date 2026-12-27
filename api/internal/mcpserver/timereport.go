package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/timereport"
)

// TimeReports reads the time report as the caller, through the REST handlers
// behind the profile and team screens — the same rights, the same numbers.
// A refusal is a *WriteError.
type TimeReports interface {
	Person(ctx context.Context, c *httpx.Claims, person, from, to string) (timereport.PersonReport, error)
	Team(ctx context.Context, c *httpx.Claims, from, to string) (timereport.TeamReport, error)
}

// WithTimeReports enables time_report. Nil leaves it off.
func (t *Tools) WithTimeReports(r TimeReports) *Tools {
	t.timeReports = r
	return t
}

// TimeReportIn is the time_report input.
type TimeReportIn struct {
	Person string `json:"person,omitempty" jsonschema:"whose report, by email; default the caller. Readable for oneself, for the people one answers for (chief, team lead) and by system admins — anyone else is E-FORBIDDEN"`
	Team   bool   `json:"team,omitempty" jsonschema:"true: the caller's whole team instead, a row per person (chiefs, team leads, admins); person is ignored"`
	From   string `json:"from,omitempty" jsonschema:"first day, YYYY-MM-DD; default the 1st of the current month"`
	To     string `json:"to,omitempty" jsonschema:"last day, inclusive, YYYY-MM-DD; default today; at most 366 days"`
}

// TimeReport is time_report.
func (t *Tools) TimeReport(ctx context.Context, in TimeReportIn) Envelope {
	e := liveEnvelope("time_report", "time_report")
	c, ok := httpx.FromContext(ctx)
	if t.timeReports == nil || !ok {
		e.Fail(ErrUnavailable, "the time report is not available on this connection")
		return e
	}
	from, to := strings.TrimSpace(in.From), strings.TrimSpace(in.To)
	if in.Team {
		rep, err := t.timeReports.Team(ctx, c, from, to)
		if failTimeReport(&e, err, c) {
			return e
		}
		e.Meta = map[string]string{"scope": "team", "from": rep.Period.From, "to": rep.Period.To}
		e.Numbers["totalMinutes"] = rep.TotalMinutes
		e.Numbers["entries"] = rep.Entries
		e.Numbers["autoMinutes"] = rep.AutoMinutes
		e.Numbers["flaggedEntries"] = rep.Flagged
		rows := make([]map[string]any, 0, len(rep.People))
		for _, p := range rep.People {
			row := map[string]any{
				"kind": "person", "email": p.Email, "name": p.Name,
				"minutes": p.Minutes, "entries": p.Entries, "autoMinutes": p.AutoMinutes, "tasks": p.Tasks,
			}
			if p.Flagged > 0 {
				row["flagged"] = p.Flagged
			}
			rows = append(rows, row)
		}
		e.SetList(rows, len(rows))
		return e
	}

	rep, err := t.timeReports.Person(ctx, c, strings.TrimSpace(in.Person), from, to)
	if failTimeReport(&e, err, c) {
		return e
	}
	e.Meta = map[string]string{
		"scope": "person", "from": rep.Period.From, "to": rep.Period.To,
		"person": rep.Person.Email, "name": rep.Person.Name,
	}
	e.Numbers["totalMinutes"] = rep.TotalMinutes
	e.Numbers["entries"] = rep.Entries
	e.Numbers["autoMinutes"] = rep.AutoMinutes
	e.Numbers["flaggedEntries"] = rep.Flagged
	rows := make([]map[string]any, 0, len(rep.Projects)+len(rep.Tasks))
	for _, p := range rep.Projects {
		row := map[string]any{"kind": "project", "minutes": p.Minutes, "entries": p.Entries, "autoMinutes": p.AutoMinutes}
		switch {
		case p.Hidden:
			row["hidden"] = true
		case p.ProjectID == "":
			row["project"] = "none"
		default:
			row["project"], row["projectId"] = p.Name, p.ProjectID
		}
		rows = append(rows, row)
	}
	for _, tl := range rep.Tasks {
		row := map[string]any{"kind": "task", "minutes": tl.Minutes, "entries": tl.Entries, "autoMinutes": tl.AutoMinutes}
		if tl.Flagged > 0 {
			row["flagged"] = tl.Flagged
		}
		if tl.Hidden {
			row["hidden"] = true
		} else {
			row["key"], row["title"], row["status"] = tl.TaskID, tl.Title, tl.Status
			if tl.ProjectID != "" {
				row["project"] = tl.ProjectName
			}
			if t.baseURL != "" {
				row["url"] = strings.TrimRight(t.baseURL, "/") + "/task/" + tl.TaskID
			}
		}
		rows = append(rows, row)
	}
	// The entries worth a second look, one row each: cut to the cap, stopped
	// at the end of the day, or a timer entry longer than 10 hours.
	for _, r := range rep.Records {
		if r.Flag == "" {
			continue
		}
		row := map[string]any{"kind": "entry", "flag": r.Flag, "date": r.Date, "minutes": r.Minutes, "source": r.Source}
		if r.MeasuredMinutes > 0 {
			row["measuredMinutes"] = r.MeasuredMinutes
		}
		if r.Hidden {
			row["hidden"] = true
		} else {
			row["key"], row["title"] = r.TaskID, r.TaskTitle
		}
		rows = append(rows, row)
	}
	e.SetList(rows, len(rows))
	return e
}

func failTimeReport(e *Envelope, err error, c *httpx.Claims) bool {
	if err == nil {
		return false
	}
	var we *WriteError
	switch {
	case errors.As(err, &we) && we.Status == http.StatusForbidden:
		e.Fail(ErrForbidden, we.Message)
	case errors.As(err, &we) && we.Status == http.StatusNotFound:
		e.Fail(ErrNotFound, we.Message)
	case errors.As(err, &we) && we.Status < http.StatusInternalServerError:
		e.Fail(ErrBadInput, we.Code+": "+we.Message)
	default:
		slog.Error("mcp.time_report", "err", err, "caller", c.Email)
		e.Fail(ErrUnavailable, "time report read failed")
	}
	return true
}
