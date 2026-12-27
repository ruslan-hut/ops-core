package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// The Work filter fields as GET /tasks runs them against Mongo: any value
// within a field, every field at once, addresses in whatever case they were
// stored.
func TestWorkFilterListsAgainstMongo(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, task := range []Task{
		{ID: "T1", OwnerEmail: "Anna@x", Tags: []string{"ads"}, UnitID: "u1", LinkedProjectID: "P1"},
		{ID: "T2", Responsible: []Person{{Email: "bob@x"}}, Tags: []string{"q4"}, UnitID: "u2"},
		{ID: "T3", Responsible: []Person{{Email: "carl@x"}}, Tags: []string{"ads"}, UnitID: "u1"},
		{ID: "T4", Responsible: []Person{{Email: "bob@x"}}, UnitID: "u3", LinkedProjectID: "P2"},
	} {
		task.Title, task.Status = task.ID, StatusInProgress
		task.CreatedAt, task.UpdatedAt = now, now
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name string
		q    Query
		want []string
	}{
		{"people, any case", Query{DoneByAny: []string{"anna@x", "BOB@x"}}, []string{"T1", "T2", "T4"}},
		{"tags", Query{Tags: []string{"ads", "q4"}}, []string{"T1", "T2", "T3"}},
		{"units", Query{UnitIDs: []string{"u1", "u3"}}, []string{"T1", "T3", "T4"}},
		{"project or none", Query{LinkedProjectIDs: []string{"P2"}, NoProject: true}, []string{"T2", "T3", "T4"}},
		{"fields together", Query{DoneByAny: []string{"bob@x"}, NoProject: true, Search: "T"}, []string{"T2"}},
		{"search is literal, not a pattern", Query{Search: "("}, []string{}},
		{"search metacharacters match themselves", Query{Search: "T[1]"}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.List(ctx, tc.q)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(got))
			for _, task := range got {
				ids = append(ids, task.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.want) {
				t.Fatalf("got %v, want %v", ids, tc.want)
			}
		})
	}
}

// A search that may be part of an id finds the task wherever the fragment
// sits in the id, from four hex digits; the title is still searched.
func TestSearchIDFragmentAgainstMongo(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, task := range []Task{
		{ID: "T50646a35-f825-4eea-975a-ff898220b9f9", Title: "first"},
		{ID: "Tc32d41b2-f27b-456c-ab5a-35e066b66012", Title: "roast beef"},
	} {
		task.Status, task.CreatedAt, task.UpdatedAt = StatusInProgress, now, now
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name string
		q    Query
		want []string
	}{
		{"fragment in no id", Query{Search: "eb39"}, []string{}},
		{"fragment from the middle", Query{Search: "4EEA"}, []string{"T50646a35-f825-4eea-975a-ff898220b9f9"}},
		{"fragment with a dash", Query{Search: "f825-4e"}, []string{"T50646a35-f825-4eea-975a-ff898220b9f9"}},
		{"fragment at the end", Query{Search: "b66012", SearchWide: true}, []string{"Tc32d41b2-f27b-456c-ab5a-35e066b66012"}},
		{"leading T optional", Query{Search: "Tff89"}, []string{"T50646a35-f825-4eea-975a-ff898220b9f9"}},
		{"three hex is not a fragment", Query{Search: "4ee"}, []string{}},
		{"hex word still in the title", Query{Search: "beef"}, []string{"Tc32d41b2-f27b-456c-ab5a-35e066b66012"}},
		{"reference still the start", Query{Search: "T50646a"}, []string{"T50646a35-f825-4eea-975a-ff898220b9f9"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.List(ctx, tc.q)
			if err != nil {
				t.Fatal(err)
			}
			n, err := repo.Count(ctx, tc.q)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(got))
			for _, task := range got {
				ids = append(ids, task.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.want) || int(n) != len(tc.want) {
				t.Fatalf("got %v (count %d), want %v", ids, n, tc.want)
			}
		})
	}
}

// The filters a Work view sends once its newest-first window is cut short:
// each one alone, and all of them under a caller's Visibility.
func TestWorkViewFiltersAgainstMongo(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	day := func(n int) *time.Time { d := now.AddDate(0, 0, n); return &d }
	for _, task := range []Task{
		{ID: "A1", Status: StatusInProgress, Priority: PriorityHigh, UnitID: "dev", Deadline: day(3), Responsible: []Person{{Email: "Ann@x", Name: "Ann Lee"}}, LinkedProjectID: "P1"},
		{ID: "A2", Status: StatusBlocked, Priority: PriorityLow, UnitID: "ops", Deadline: day(20), StartDate: day(1), OwnerEmail: "bob@x"},
		{ID: "A3", Status: StatusClosed, Priority: PriorityHigh, UnitID: "dev", Deadline: day(-5), ProcessName: "Payroll run"},
		{ID: "A4", Status: StatusArchived, Priority: PriorityCritical, UnitID: "mkt"},
		{ID: "A5", Status: StatusDraft, Priority: PriorityMedium, UnitID: "mkt", Responsible: []Person{{Email: "carl@x"}}, LinkedProjectID: ""},
	} {
		task.Title, task.CreatedAt, task.UpdatedAt = "task "+task.ID, now, now
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name string
		q    Query
		want []string
	}{
		{"status list", Query{Statuses: []string{StatusBlocked, StatusDraft}}, []string{"A2", "A5"}},
		{"open", Query{Open: true}, []string{"A1", "A2", "A5"}},
		{"priority list", Query{Priorities: []string{PriorityHigh, PriorityCritical}}, []string{"A1", "A3", "A4"}},
		{"team: units", Query{TeamUnits: []string{"ops"}}, []string{"A2"}},
		{"team: people, any case", Query{TeamUnits: []string{}, TeamEmails: []string{"ann@x", "carl@x"}}, []string{"A1", "A5"}},
		{"team: units or people", Query{TeamUnits: []string{"ops"}, TeamEmails: []string{"carl@x"}}, []string{"A2", "A5"}},
		{"team: nobody keeps nothing", Query{TeamUnits: []string{}}, []string{}},
		{"deadline window, no deadline out", Query{DeadlineFrom: day(0), DeadlineTo: day(7)}, []string{"A1", "A2"}},
		{"window before a start date", Query{DeadlineFrom: day(-1), DeadlineTo: day(0)}, []string{}},
		{"window after a start date", Query{DeadlineTo: day(2)}, []string{"A2", "A3"}},
		{"from only", Query{DeadlineFrom: day(10)}, []string{"A2"}},
		{"any project", Query{AnyProject: true}, []string{"A1"}},
		{"any project or none", Query{AnyProject: true, NoProject: true}, []string{"A1", "A2", "A3", "A4", "A5"}},
		{"search: title only by default", Query{Search: "payroll"}, []string{}},
		{"search: process", Query{Search: "payroll", SearchWide: true}, []string{"A3"}},
		{"search: responsible name", Query{Search: "ann lee", SearchWide: true}, []string{"A1"}},
		{"search: responsible address", Query{Search: "carl@", SearchWide: true}, []string{"A5"}},
		{"search: owner", Query{Search: "BOB", SearchWide: true}, []string{"A2"}},
		{"search: unit name", Query{Search: "marketing", SearchWide: true, SearchUnitIDs: []string{"mkt"}}, []string{"A4", "A5"}},
		{"search: id prefix", Query{Search: "A1", SearchWide: true}, []string{"A1"}},
		{"search: literal", Query{Search: "task A.", SearchWide: true}, []string{}},
		{"all together under visibility", Query{
			Visibility: &Visibility{Email: "zed@x", Dept: []string{"dev", "ops"}},
			Open:       true, Priorities: []string{PriorityHigh, PriorityLow},
			TeamUnits: []string{"dev"}, TeamEmails: []string{"bob@x"},
			DeadlineFrom: day(0), DeadlineTo: day(30),
			Search: "task", SearchWide: true,
		}, []string{"A1", "A2"}},
		{"visibility still bounds the lens", Query{
			Visibility: &Visibility{Email: "zed@x", Dept: []string{"dev"}},
			TeamEmails: []string{"bob@x", "carl@x"},
		}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.List(ctx, tc.q)
			if err != nil {
				t.Fatal(err)
			}
			n, err := repo.Count(ctx, tc.q)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(got))
			for _, task := range got {
				ids = append(ids, task.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.want) {
				t.Fatalf("got %v, want %v", ids, tc.want)
			}
			if n != int64(len(ids)) {
				t.Fatalf("count %d, listed %d", n, len(ids))
			}
		})
	}
}

// searchOrg is a populated tree that finds units by name.
type searchOrg struct{ populatedOrg }

func (searchOrg) UnitsNamed(term string) []string {
	if strings.Contains("marketing", strings.ToLower(term)) {
		return []string{"mkt"}
	}
	return nil
}

// GET /tasks reads the new params off the query string, refuses what it can't
// read, and keeps X-Total-Count to the filtered set.
func TestListParamsThroughHandler(t *testing.T) {
	repo := testRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	in := func(n int) *time.Time { d := now.AddDate(0, 0, n); return &d }
	for _, task := range []Task{
		{ID: "H1", Status: StatusInProgress, UnitID: "mkt", Deadline: in(2), Responsible: []Person{{Email: "me@x"}}},
		{ID: "H2", Status: StatusClosed, UnitID: "mkt", Deadline: in(2), LinkedProjectID: "P1"},
		{ID: "H3", Status: StatusBlocked, UnitID: "dev", OwnerEmail: "mate@x"},
		{ID: "H4", Status: StatusInProgress, UnitID: "dev"},
	} {
		task.Title, task.CreatedAt, task.UpdatedAt = "t "+task.ID, now, now
		if err := repo.Insert(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	h := NewHandler(repo, nil, nil, nil, nil).WithOrgTree(searchOrg{}).
		WithTeam(func(context.Context, *httpx.Claims) ([]string, error) { return []string{"mate@x"}, nil })
	me := &httpx.Claims{Email: "me@x", UnitID: "mkt", Dept: []string{"mkt", "dev"}}

	from := url.QueryEscape(now.Format(time.RFC3339))
	to := url.QueryEscape(now.AddDate(0, 0, 7).Format(time.RFC3339))
	cases := []struct {
		query string
		code  int
		want  []string
	}{
		{"status=in_progress,blocked", 200, []string{"H1", "H3", "H4"}},
		{"status=in_progress", 200, []string{"H1", "H4"}},
		{"status=nope", 400, nil},
		{"priority=urgent", 400, nil},
		{"open=1", 200, []string{"H1", "H3", "H4"}},
		{"lens=team", 200, []string{"H1", "H2", "H3"}},
		{"deadline_from=" + from + "&deadline_to=" + to, 200, []string{"H1", "H2"}},
		{"deadline_to=tomorrow", 400, nil},
		{"project=any", 200, []string{"H2"}},
		{"search=market", 200, []string{"H1", "H2"}},
		{"search=me@&open=1&lens=team", 200, []string{"H1"}},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/tasks?"+tc.query, nil)
			req = req.WithContext(httpx.WithClaims(req.Context(), me))
			rec := httptest.NewRecorder()
			h.List(rec, req)
			if rec.Code != tc.code {
				t.Fatalf("code %d, want %d: %s", rec.Code, tc.code, rec.Body)
			}
			if tc.code != 200 {
				return
			}
			var got []Task
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(got))
			for _, task := range got {
				ids = append(ids, task.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.want) {
				t.Fatalf("got %v, want %v", ids, tc.want)
			}
			if total := rec.Header().Get("X-Total-Count"); total != strconv.Itoa(len(ids)) {
				t.Fatalf("X-Total-Count %s, listed %d", total, len(ids))
			}
		})
	}
}
