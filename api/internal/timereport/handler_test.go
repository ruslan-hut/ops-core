package timereport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type fakeTasks []tasks.Task

func (f fakeTasks) WithTimeIn(context.Context, []string, time.Time, time.Time) ([]tasks.Task, error) {
	return f, nil
}

func (f fakeTasks) InProgressDuring(context.Context, []string, time.Time, time.Time) ([]tasks.Task, error) {
	return f, nil
}

// fakePeople: lines maps a lead's address to the people they answer for.
type fakePeople struct{ lines map[string][]auth.User }

func (f fakePeople) TeamMembers(_ context.Context, c *httpx.Claims) ([]auth.User, error) {
	return f.lines[c.Email], nil
}

func (f fakePeople) Manages(_ context.Context, c *httpx.Claims, email string) (auth.User, bool, error) {
	for _, u := range f.lines[c.Email] {
		if strings.EqualFold(u.Email, email) {
			return u, true, nil
		}
	}
	return auth.User{}, false, nil
}

type fakeUsers map[string]auth.User

func (f fakeUsers) FindByEmail(_ context.Context, email string) (auth.User, error) {
	if u, ok := f[email]; ok {
		return u, nil
	}
	return auth.User{}, auth.ErrNotFound
}

var (
	dev   = auth.User{Email: "dev@x", Name: "Dev"}
	smm   = auth.User{Email: "smm@x", Name: "Smm"}
	other = auth.User{Email: "other@x", Name: "Other"}

	chief    = &httpx.Claims{Email: "chief@x", Name: "Chief", UnitID: "U1", Scope: []string{"U1"}}
	lead     = &httpx.Claims{Email: "lead@x", Name: "Lead", UnitID: "U1", Lead: []string{"U2"}, Dept: []string{"U1", "U2"}}
	devC     = &httpx.Claims{Email: "dev@x", Name: "Dev", UnitID: "U1"}
	otherC   = &httpx.Claims{Email: "other@x", Name: "Other", UnitID: "U9"}
	adminC   = &httpx.Claims{Email: "admin@x", Name: "Admin", SystemRole: auth.SysAdmin}
	stranger = &httpx.Claims{Email: "stranger@x", Name: "Stranger", UnitID: "U9", Scope: []string{"U9"}}
)

func testHandler() *Handler {
	at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	ts := fakeTasks{
		{ID: "T1", Title: "Dev work", UnitID: "U1", Status: tasks.StatusClosed, Responsible: []tasks.Person{{Email: "dev@x"}},
			LinkedProjectID: "P1", TimeEntries: []tasks.TimeEntry{entry("a", "dev@x", 120, at), entry("b", "dev@x", 30, at.Add(time.Hour))},
			// In progress Tuesday 10:00–12:00 UTC, the handler's zone here.
			History: []tasks.HistoryItem{
				{To: tasks.StatusInProgress, At: time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)},
				{To: tasks.StatusClosed, At: time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)},
			}},
		{ID: "T2", Title: "SMM work", UnitID: "U2", Responsible: []tasks.Person{{Email: "smm@x"}},
			TimeEntries: []tasks.TimeEntry{entry("c", "smm@x", 45, at)}},
		{ID: "T3", Title: "Other work", UnitID: "U9", Responsible: []tasks.Person{{Email: "other@x"}},
			TimeEntries: []tasks.TimeEntry{entry("d", "other@x", 10, at)}},
	}
	people := fakePeople{lines: map[string][]auth.User{
		"chief@x": {dev, smm},
		"lead@x":  {smm},
	}}
	users := fakeUsers{"dev@x": dev, "smm@x": smm, "other@x": other}
	names := func(context.Context, []string) (map[string]string, error) {
		return map[string]string{"P1": "Alpha"}, nil
	}
	h := NewHandler(ts, people, users, names, time.UTC)
	h.now = func() time.Time { return time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC) }
	return h
}

func call(h http.HandlerFunc, c *httpx.Claims, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req = req.WithContext(httpx.WithClaims(req.Context(), c))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestPersonReportAccess(t *testing.T) {
	h := testHandler()
	tests := []struct {
		name   string
		caller *httpx.Claims
		person string
		want   int
	}{
		{"own report", devC, "", http.StatusOK},
		{"own report by address", devC, "DEV@x", http.StatusOK},
		{"chief of the person", chief, "dev@x", http.StatusOK},
		{"team lead of the person", lead, "smm@x", http.StatusOK},
		{"team lead, not their person", lead, "dev@x", http.StatusForbidden},
		{"colleague", devC, "smm@x", http.StatusForbidden},
		{"another unit's chief", stranger, "dev@x", http.StatusForbidden},
		{"employee asking about the chief", devC, "chief@x", http.StatusForbidden},
		{"unknown person, not admin", otherC, "ghost@x", http.StatusForbidden},
		{"admin, anyone", adminC, "other@x", http.StatusOK},
		{"admin, unknown person", adminC, "ghost@x", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := call(h.Person, tt.caller, "/time-report?person="+tt.person)
			if rec.Code != tt.want {
				t.Fatalf("code = %d, want %d: %s", rec.Code, tt.want, rec.Body)
			}
		})
	}
}

func TestPersonReportBody(t *testing.T) {
	rec := call(testHandler().Person, chief, "/time-report?person=dev@x&from=2026-11-01&to=2026-11-30")
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d: %s", rec.Code, rec.Body)
	}
	var rep PersonReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.TotalMinutes != 150 || rep.Entries != 2 || rep.Person.Name != "Dev" {
		t.Errorf("rep = %+v", rep)
	}
	if rep.Period.From != "2026-11-01" || rep.Period.To != "2026-11-30" {
		t.Errorf("period = %+v", rep.Period)
	}
	if rep.AutoMinutes != 120 || rep.Projects[0].AutoMinutes != 120 {
		t.Errorf("auto = %d, project auto = %d, want 120", rep.AutoMinutes, rep.Projects[0].AutoMinutes)
	}
	if len(rep.Tasks) != 1 || rep.Tasks[0].Title != "Dev work" || rep.Tasks[0].ProjectName != "Alpha" || rep.Tasks[0].Entries != 2 || rep.Tasks[0].AutoMinutes != 120 {
		t.Errorf("tasks = %+v", rep.Tasks)
	}
	if len(rep.Records) != 2 || rep.Records[0].Date != "2026-11-03" {
		t.Errorf("records = %+v", rep.Records)
	}
}

func TestPersonReportBadPeriod(t *testing.T) {
	rec := call(testHandler().Person, devC, "/time-report?from=2026-11-10&to=2026-11-01")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad_period") {
		t.Errorf("code %d: %s", rec.Code, rec.Body)
	}
}

func TestTeamReport(t *testing.T) {
	h := testHandler()
	if rec := call(h.Team, devC, "/time-report/team"); rec.Code != http.StatusForbidden {
		t.Errorf("employee: code %d", rec.Code)
	}
	rec := call(h.Team, chief, "/time-report/team")
	if rec.Code != http.StatusOK {
		t.Fatalf("chief: code %d: %s", rec.Code, rec.Body)
	}
	var rep TeamReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.TotalMinutes != 195 || rep.AutoMinutes != 120 || len(rep.People) != 2 || rep.People[0].Email != "dev@x" || rep.People[0].Tasks != 1 || rep.People[0].AutoMinutes != 120 {
		t.Errorf("rep = %+v", rep)
	}
	// Admin with nobody under them: an empty team, not an error.
	if rec := call(h.Team, adminC, "/time-report/team"); rec.Code != http.StatusOK {
		t.Errorf("admin: code %d", rec.Code)
	}
}

func TestExport(t *testing.T) {
	h := testHandler()
	if rec := call(h.Export, devC, "/time-report/export?scope=team&list=summary"); rec.Code != http.StatusForbidden {
		t.Errorf("employee team export: code %d", rec.Code)
	}
	if rec := call(h.Export, devC, "/time-report/export?person=smm@x&list=tasks"); rec.Code != http.StatusForbidden {
		t.Errorf("colleague export: code %d", rec.Code)
	}
	if rec := call(h.Export, devC, "/time-report/export?list=nope"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad list: code %d", rec.Code)
	}

	for _, tc := range []struct{ target, file string }{
		{"/time-report/export?list=entries&from=2026-11-01&to=2026-11-24", "time_dev_2026-11-01_2026-11-24_entries.xlsx"},
		{"/time-report/export?list=tasks", "time_dev_2026-11-01_2026-11-24_tasks.xlsx"},
		{"/time-report/export?list=summary&lang=en", "time_dev_2026-11-01_2026-11-24_summary.xlsx"},
	} {
		rec := call(h.Export, devC, tc.target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: code %d: %s", tc.target, rec.Code, rec.Body)
		}
		if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, tc.file) {
			t.Errorf("%s: disposition %q", tc.target, cd)
		}
	}

	rec := call(h.Export, chief, "/time-report/export?scope=team&list=entries&from=2026-11-01&to=2026-11-24")
	if rec.Code != http.StatusOK {
		t.Fatalf("team entries: code %d", rec.Code)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "time_team_2026-11-01_2026-11-24_entries.xlsx") {
		t.Errorf("team disposition %q", cd)
	}
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	sheet := f.GetSheetList()[0]
	// Header on row 3, first data row on 4: date, person, task, project, minutes, hours.
	if v, _ := f.GetCellValue(sheet, "B3"); v != "Людина" {
		t.Errorf("header B3 = %q", v)
	}
	typ, _ := f.GetCellType(sheet, "E4")
	if typ != excelize.CellTypeNumber && typ != excelize.CellTypeUnset {
		t.Errorf("minutes cell type = %v", typ)
	}
	raw, _ := f.GetCellValue(sheet, "E4", excelize.Options{RawCellValue: true})
	if raw != "120" && raw != "45" && raw != "30" {
		t.Errorf("minutes raw = %q", raw)
	}
	if v, _ := f.GetCellValue(sheet, "A4"); v != "03.11.2026" {
		t.Errorf("date cell = %q", v)
	}
	if raw, _ := f.GetCellValue(sheet, "A4", excelize.Options{RawCellValue: true}); raw != "46329" {
		t.Errorf("date raw = %q, want the serial of 2026-11-03", raw)
	}
	if raw, _ := f.GetCellValue(sheet, "F4", excelize.Options{RawCellValue: true}); raw == "" || strings.ContainsAny(raw, ",") {
		t.Errorf("hours raw = %q", raw)
	}
}
