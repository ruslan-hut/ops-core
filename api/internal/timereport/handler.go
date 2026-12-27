package timereport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// TaskSource reads the tasks a report sums (tasks.Repo): those carrying
// logged time in a window, and those in progress during it for the automatic
// count.
type TaskSource interface {
	WithTimeIn(ctx context.Context, authors []string, from, to time.Time) ([]tasks.Task, error)
	InProgressDuring(ctx context.Context, responsible []string, from, to time.Time) ([]tasks.Task, error)
}

// People is the reporting line, from users.Handler: who the caller answers
// for, by the rule the team screens use.
type People interface {
	TeamMembers(ctx context.Context, c *httpx.Claims) ([]auth.User, error)
	Manages(ctx context.Context, c *httpx.Claims, email string) (auth.User, bool, error)
}

// UserFinder looks a person up by address (auth.Repo), for an admin, who may
// open anyone's report.
type UserFinder interface {
	FindByEmail(ctx context.Context, email string) (auth.User, error)
}

// ProjectNames resolves project ids to names.
type ProjectNames func(ctx context.Context, ids []string) (map[string]string, error)

// Handler serves GET /time-report, /time-report/team and /time-report/export.
type Handler struct {
	tasks    TaskSource
	people   People
	users    UserFinder
	projects ProjectNames
	loc      *time.Location
	workDay  WorkDay
	now      func() time.Time
}

// NewHandler wires the report. loc is the OpsCore time zone the days are
// counted in; nil means UTC.
func NewHandler(ts TaskSource, people People, users UserFinder, projects ProjectNames, loc *time.Location) *Handler {
	if loc == nil {
		loc = time.UTC
	}
	return &Handler{tasks: ts, people: people, users: users, projects: projects, loc: loc, workDay: defaultWorkDay(), now: time.Now}
}

// WithWorkDay sets the working hours the automatic count runs in.
func (h *Handler) WithWorkDay(w WorkDay) *Handler {
	h.workDay = w
	return h
}

// PersonRef names whose report it is.
type PersonRef struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// PersonReport is GET /time-report.
type PersonReport struct {
	Period       PeriodJSON `json:"period"`
	Person       PersonRef  `json:"person"`
	Project      string     `json:"project,omitempty"`
	TotalMinutes int        `json:"totalMinutes"`
	Entries      int        `json:"entries"`
	AutoMinutes  int        `json:"autoMinutes"`
	// Flagged counts the entries of the period entryFlag marks.
	Flagged  int           `json:"flagged,omitempty"`
	Projects []ProjectLine `json:"projects"`
	Tasks    []TaskLine    `json:"tasks"`
	Records  []Record      `json:"records"`
}

// PersonLine is one person's row of the team report.
type PersonLine struct {
	Email       string `json:"email"`
	Name        string `json:"name"`
	Minutes     int    `json:"minutes"`
	Entries     int    `json:"entries"`
	AutoMinutes int    `json:"autoMinutes"`
	Tasks       int    `json:"tasks"`
	// Flagged counts the person's entries entryFlag marks.
	Flagged int `json:"flagged,omitempty"`
}

// TeamReport is GET /time-report/team.
type TeamReport struct {
	Period       PeriodJSON   `json:"period"`
	TotalMinutes int          `json:"totalMinutes"`
	Entries      int          `json:"entries"`
	AutoMinutes  int          `json:"autoMinutes"`
	Flagged      int          `json:"flagged,omitempty"`
	People       []PersonLine `json:"people"`
}

// errForbidden — the caller may not read this person's report.
var errForbidden = errors.New("forbidden")

// canSee reports whether the caller may read a person's report: their own,
// as an admin, or as the one the person answers to (managed, from People).
func canSee(c *httpx.Claims, email string, managed bool) bool {
	if c == nil {
		return false
	}
	return strings.EqualFold(c.Email, email) || auth.IsSystemAdmin(c) || managed
}

// resolvePerson is the person a person-scoped request is about: ?person= or
// the caller. A person the caller may not read is errForbidden whether or not
// they exist, so the answer doesn't tell who has an account.
func (h *Handler) resolvePerson(ctx context.Context, c *httpx.Claims, email string) (PersonRef, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || strings.EqualFold(email, c.Email) {
		return PersonRef{Email: strings.ToLower(c.Email), Name: c.Name}, nil
	}
	u, managed, err := h.people.Manages(ctx, c, email)
	if err != nil {
		return PersonRef{}, err
	}
	if !canSee(c, email, managed) {
		return PersonRef{}, errForbidden
	}
	if !managed {
		if u, err = h.users.FindByEmail(ctx, email); err != nil {
			return PersonRef{}, err
		}
	}
	return PersonRef{Email: email, Name: u.Name}, nil
}

func (h *Handler) period(w http.ResponseWriter, r *http.Request) (Period, bool) {
	q := r.URL.Query()
	p, err := parsePeriod(q.Get("from"), q.Get("to"), h.now(), h.loc)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_period",
			fmt.Sprintf("from and to are YYYY-MM-DD, from not after to, at most %d days", maxPeriodDays), nil)
		return Period{}, false
	}
	return p, true
}

// rows reads the period's entries of the given authors, as the caller sees
// them.
func (h *Handler) rows(ctx context.Context, c *httpx.Claims, authors []string, p Period) ([]Row, error) {
	if len(authors) == 0 {
		return nil, nil
	}
	set := make(map[string]bool, len(authors))
	for _, a := range authors {
		set[strings.ToLower(a)] = true
	}
	// A day starts at local midnight, and an entry's day is by StartedAt
	// when it has one — so the window read from the store is the period
	// itself; Collect makes the exact cut per entry.
	ts, err := h.tasks.WithTimeIn(ctx, authors, p.From, p.To)
	if err != nil {
		return nil, err
	}
	return collect(ts, set, p, h.loc, func(t tasks.Task) bool { return tasks.CanView(c, t) }), nil
}

// autos is the period's automatic count for the given people, as the caller
// sees the tasks.
func (h *Handler) autos(ctx context.Context, c *httpx.Claims, people []string, p Period) ([]autoShare, error) {
	if len(people) == 0 {
		return nil, nil
	}
	set := make(map[string]bool, len(people))
	for _, e := range people {
		set[strings.ToLower(e)] = true
	}
	ts, err := h.tasks.InProgressDuring(ctx, people, p.From, p.To)
	if err != nil {
		return nil, err
	}
	return autoTime(ts, set, p, h.workDay, h.loc, h.now(), func(t tasks.Task) bool { return tasks.CanView(c, t) }), nil
}

// gather reads both counts for the given people.
func (h *Handler) gather(ctx context.Context, c *httpx.Claims, people []string, p Period) ([]Row, []autoShare, error) {
	rows, err := h.rows(ctx, c, people, p)
	if err != nil {
		return nil, nil, err
	}
	autos, err := h.autos(ctx, c, people, p)
	if err != nil {
		return nil, nil, err
	}
	return rows, autos, nil
}

func (h *Handler) names(ctx context.Context, ps []piece) (map[string]string, error) {
	ids := projectIDs(ps)
	if len(ids) == 0 || h.projects == nil {
		return map[string]string{}, nil
	}
	return h.projects(ctx, ids)
}

func (h *Handler) personReport(ctx context.Context, c *httpx.Claims, who PersonRef, p Period, project string) (PersonReport, error) {
	rows, autos, err := h.gather(ctx, c, []string{who.Email}, p)
	if err != nil {
		return PersonReport{}, err
	}
	ps := pieces(rows, autos)
	names, err := h.names(ctx, ps)
	if err != nil {
		return PersonReport{}, err
	}
	total, entries := totals(rows)
	return PersonReport{
		Period: p.JSON(), Person: who, Project: project,
		TotalMinutes: total, Entries: entries, AutoMinutes: autoTotal(autos), Flagged: flaggedCount(rows),
		Projects: nonNil(byProject(ps, names)),
		Tasks:    nonNil(byTask(filterPieces(ps, project), names)),
		Records:  records(filterProject(rows, project), names),
	}, nil
}

func (h *Handler) team(ctx context.Context, c *httpx.Claims) ([]auth.User, error) {
	if !auth.LeadsPeople(c) && !auth.IsSystemAdmin(c) {
		return nil, errForbidden
	}
	return h.people.TeamMembers(ctx, c)
}

func (h *Handler) teamReport(ctx context.Context, c *httpx.Claims, members []auth.User, p Period) (TeamReport, []Row, []autoShare, error) {
	emails := make([]string, 0, len(members))
	for _, u := range members {
		emails = append(emails, strings.ToLower(u.Email))
	}
	rows, autos, err := h.gather(ctx, c, emails, p)
	if err != nil {
		return TeamReport{}, nil, nil, err
	}
	total, entries := totals(rows)
	return TeamReport{
		Period: p.JSON(), TotalMinutes: total, Entries: entries, AutoMinutes: autoTotal(autos),
		Flagged: flaggedCount(rows), People: byPerson(pieces(rows, autos), members),
	}, rows, autos, nil
}

// byPerson is a row per member, nobody left out for logging nothing; most
// time first. Tasks counts every task with either kind of time.
func byPerson(ps []piece, members []auth.User) []PersonLine {
	out := make([]PersonLine, 0, len(members))
	idx := make(map[string]int, len(members))
	for _, u := range members {
		e := strings.ToLower(u.Email)
		if _, dup := idx[e]; dup || e == "" {
			continue
		}
		idx[e] = len(out)
		out = append(out, PersonLine{Email: e, Name: u.Name})
	}
	tasksOf := make([]map[string]bool, len(out))
	for _, p := range ps {
		i, ok := idx[p.author]
		if !ok {
			continue
		}
		out[i].Minutes += p.minutes
		out[i].Entries += p.entries
		out[i].AutoMinutes += p.auto
		out[i].Flagged += p.flagged
		if tasksOf[i] == nil {
			tasksOf[i] = map[string]bool{}
		}
		tasksOf[i][p.taskKey()] = true
	}
	for i := range out {
		out[i].Tasks = len(tasksOf[i])
	}
	sort.SliceStable(out, func(a, b int) bool {
		return lessLine(most(out[a].Minutes, out[a].AutoMinutes), most(out[b].Minutes, out[b].AutoMinutes), out[a].Name, out[b].Name)
	})
	return out
}

// Person serves GET /time-report?person=&from=&to=&project=.
func (h *Handler) Person(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok || c.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	p, ok := h.period(w, r)
	if !ok {
		return
	}
	who, ok := h.person(w, r, c)
	if !ok {
		return
	}
	rep, err := h.personReport(r.Context(), c, who, p, r.URL.Query().Get("project"))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "time report failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, rep)
}

func (h *Handler) person(w http.ResponseWriter, r *http.Request, c *httpx.Claims) (PersonRef, bool) {
	who, err := h.resolvePerson(r.Context(), c, r.URL.Query().Get("person"))
	switch {
	case errors.Is(err, errForbidden):
		httpx.Error(w, http.StatusForbidden, "forbidden", "this person's time report is open to them, their chief and admins", nil)
		return PersonRef{}, false
	case errors.Is(err, auth.ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "person not found", nil)
		return PersonRef{}, false
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "time report failed", nil)
		return PersonRef{}, false
	}
	return who, true
}

// Team serves GET /time-report/team?from=&to=.
func (h *Handler) Team(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok || c.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	p, ok := h.period(w, r)
	if !ok {
		return
	}
	members, ok := h.members(w, r, c)
	if !ok {
		return
	}
	rep, _, _, err := h.teamReport(r.Context(), c, members, p)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "time report failed", nil)
		return
	}
	httpx.JSON(w, http.StatusOK, rep)
}

func (h *Handler) members(w http.ResponseWriter, r *http.Request, c *httpx.Claims) ([]auth.User, bool) {
	members, err := h.team(r.Context(), c)
	switch {
	case errors.Is(err, errForbidden):
		httpx.Error(w, http.StatusForbidden, "forbidden", "the team report is for chiefs and team leads", nil)
		return nil, false
	case err != nil:
		httpx.Error(w, http.StatusInternalServerError, "db_error", "time report failed", nil)
		return nil, false
	}
	return members, true
}

// Export serves GET /time-report/export?scope=person|team&list=summary|tasks|entries
// &person=&from=&to=&project=&lang=uk|en — the list on screen as an .xlsx.
func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	c, ok := httpx.FromContext(r.Context())
	if !ok || c.Email == "" {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized", "no claims", nil)
		return
	}
	q := r.URL.Query()
	list := q.Get("list")
	if list != "summary" && list != "tasks" && list != "entries" {
		httpx.Error(w, http.StatusBadRequest, "bad_list", "list is summary, tasks or entries", nil)
		return
	}
	p, ok := h.period(w, r)
	if !ok {
		return
	}
	l := labelsFor(q.Get("lang"))

	var sheet Sheet
	var who string
	switch q.Get("scope") {
	case "team":
		members, ok := h.members(w, r, c)
		if !ok {
			return
		}
		rep, rows, autos, err := h.teamReport(r.Context(), c, members, p)
		if err == nil {
			ps := pieces(rows, autos)
			var names map[string]string
			if names, err = h.names(r.Context(), ps); err == nil {
				sheet = teamSheet(l, list, p, rep, rows, ps, members, names)
			}
		}
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "time report failed", nil)
			return
		}
		who = "team"
	case "", "person":
		person, ok := h.person(w, r, c)
		if !ok {
			return
		}
		rep, err := h.personReport(r.Context(), c, person, p, q.Get("project"))
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "db_error", "time report failed", nil)
			return
		}
		sheet = personSheet(l, list, p, rep)
		who = person.Email
		if i := strings.IndexByte(who, '@'); i > 0 {
			who = who[:i]
		}
	default:
		httpx.Error(w, http.StatusBadRequest, "bad_scope", "scope is person or team", nil)
		return
	}

	body, err := workbook(sheet)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "export_failed", "workbook failed", nil)
		return
	}
	name := fileName(who, p, list)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

var unsafeName = regexp.MustCompile(`[^a-z0-9._-]+`)

// fileName is the export's file name: whose, which days, which list.
func fileName(who string, p Period, list string) string {
	who = strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(who), "-"), "-")
	if who == "" {
		who = "person"
	}
	return fmt.Sprintf("time_%s_%s_%s_%s.xlsx", who, p.FromDay(), p.ToDay(), list)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
