package mcpserver

import (
	"context"
	"net/http"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/timereport"
)

type fakeTimeReports struct{ forbid bool }

func (f fakeTimeReports) Person(_ context.Context, c *httpx.Claims, person, from, to string) (timereport.PersonReport, error) {
	if f.forbid {
		return timereport.PersonReport{}, &WriteError{Status: http.StatusForbidden, Code: "forbidden", Message: "not yours"}
	}
	if person == "" {
		person = c.Email
	}
	return timereport.PersonReport{
		Period: timereport.PeriodJSON{From: "2026-11-01", To: "2026-11-24"},
		Person: timereport.PersonRef{Email: person, Name: "Dev"}, TotalMinutes: 150, Entries: 3,
		Projects: []timereport.ProjectLine{{ProjectID: "P1", Name: "Alpha", Minutes: 90, Entries: 2}, {Hidden: true, Minutes: 60, Entries: 1}},
		Tasks:    []timereport.TaskLine{{TaskID: "T1", Title: "Work", ProjectID: "P1", ProjectName: "Alpha", Minutes: 90, Entries: 2, Flagged: 1}, {Hidden: true, Minutes: 60, Entries: 1}},
		Flagged:  1,
		Records: []timereport.Record{
			{ID: "e1", Date: "2026-11-20", TaskID: "T1", TaskTitle: "Work", Minutes: 600, Source: "timer", Flag: timereport.FlagTruncated, MeasuredMinutes: 8781},
			{ID: "e2", Date: "2026-11-21", TaskID: "T1", TaskTitle: "Work", Minutes: 30, Source: "timer"},
		},
	}, nil
}

func (f fakeTimeReports) Team(context.Context, *httpx.Claims, string, string) (timereport.TeamReport, error) {
	if f.forbid {
		return timereport.TeamReport{}, &WriteError{Status: http.StatusForbidden, Code: "forbidden", Message: "no team"}
	}
	return timereport.TeamReport{TotalMinutes: 30, Entries: 1, People: []timereport.PersonLine{{Email: "a@x", Name: "A", Minutes: 30, Entries: 1, Tasks: 1}}}, nil
}

func TestTimeReport(t *testing.T) {
	ctx := httpx.WithClaims(context.Background(), &httpx.Claims{Email: "dev@x"})
	tl := NewTools(fixtureService(), "https://ops.test").WithTimeReports(fakeTimeReports{})

	e := tl.TimeReport(ctx, TimeReportIn{})
	if e.Error != "" {
		t.Fatalf("%s %s", e.Error, e.Hint)
	}
	if e.Numbers["totalMinutes"] != 150 || e.Numbers["flaggedEntries"] != 1 || e.Meta["person"] != "dev@x" || len(e.List) != 5 {
		t.Fatalf("envelope = %+v", e)
	}
	task := e.List[2]
	if task["kind"] != "task" || task["key"] != "T1" || task["url"] != "https://ops.test/task/T1" || task["flagged"] != 1 {
		t.Errorf("task row = %v", task)
	}
	if entry := e.List[4]; entry["kind"] != "entry" || entry["flag"] != "truncated" || entry["measuredMinutes"] != 8781 || entry["key"] != "T1" {
		t.Errorf("entry row = %v", entry)
	}
	if hidden := e.List[3]; hidden["hidden"] != true || hidden["title"] != nil || hidden["key"] != nil {
		t.Errorf("hidden row leaks: %v", hidden)
	}

	if e := tl.TimeReport(ctx, TimeReportIn{Team: true}); e.Error != "" || e.Meta["scope"] != "team" || len(e.List) != 1 {
		t.Errorf("team = %+v", e)
	}

	denied := NewTools(fixtureService(), "").WithTimeReports(fakeTimeReports{forbid: true})
	if e := denied.TimeReport(ctx, TimeReportIn{Person: "boss@x"}); e.Error != ErrForbidden {
		t.Errorf("error = %q, want forbidden", e.Error)
	}
	if e := NewTools(fixtureService(), "").TimeReport(ctx, TimeReportIn{}); e.Error != ErrUnavailable {
		t.Errorf("unwired: %q", e.Error)
	}
}
