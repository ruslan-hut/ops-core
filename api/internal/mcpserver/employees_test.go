package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

type fakeRegister struct {
	rows []Employee
	err  error
}

func (r fakeRegister) Employees(context.Context) ([]Employee, error) { return r.rows, r.err }

func registerFixture() fakeRegister {
	return fakeRegister{rows: []Employee{
		{Ref: "ref-harchenko", Name: "Олег Харченко", AccountState: "no_login",
			Posts: []EmployeePost{{Position: "Адміністратор складу", Department: "Складський відділ"}}},
		{Ref: "ref-homenko", Name: "Роман Хоменко", Email: "ops@example.com", AccountState: "active",
			Posts: []EmployeePost{
				{Position: "CTO", Department: "ІТ"},
				{Position: "Комірник", Department: "Складський відділ", PartTime: true},
			}},
		{Ref: "ref-left", Name: "Ірина Звільнена", Email: "left@example.com", AccountState: "inactive"},
		{Ref: "ref-sokil", Name: "Ігор Сокіл", Email: "sokil@example.com", AccountState: "active",
			Posts: []EmployeePost{{Position: "Комірник", Department: "Складський відділ", DepartmentPath: "Логістика / Складський відділ"}}},
		{Ref: "ref-unplaced", Name: "Марта Безпосадова", AccountState: "no_login"},
	}}
}

func adminCtx() context.Context {
	return httpx.WithClaims(context.Background(), &httpx.Claims{Email: "ops@example.com", Name: "Роман Хоменко", SystemRole: "admin"})
}

func TestListEmployees(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithEmployees(registerFixture())
	ctx := adminCtx()

	cases := []struct {
		name string
		in   EmployeeFilter
		want []string
	}{
		{"default is everyone 1C still lists", EmployeeFilter{}, []string{"ref-harchenko", "ref-homenko", "ref-sokil", "ref-unplaced"}},
		{"all adds inactive", EmployeeFilter{State: "all"}, []string{"ref-harchenko", "ref-homenko", "ref-left", "ref-sokil", "ref-unplaced"}},
		{"one exact state", EmployeeFilter{State: "No_Login"}, []string{"ref-harchenko", "ref-unplaced"}},
		{"inactive only", EmployeeFilter{State: "inactive"}, []string{"ref-left"}},
		{"department, part-timer included", EmployeeFilter{Department: "  СКЛАДСЬКИЙ   відділ "}, []string{"ref-harchenko", "ref-homenko", "ref-sokil"}},
		{"department by parent path", EmployeeFilter{Department: "логістика"}, []string{"ref-sokil"}},
		{"department and query", EmployeeFilter{Department: "склад", Query: "харченко"}, []string{"ref-harchenko"}},
		{"query by email", EmployeeFilter{Query: "sokil@"}, []string{"ref-sokil"}},
		{"query by ref", EmployeeFilter{Query: "ref-homenko"}, []string{"ref-homenko"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := tl.ListEmployees(ctx, c.in)
			if e.Error != "" {
				t.Fatalf("%s %s", e.Error, e.Hint)
			}
			var got []string
			for _, row := range e.List {
				got = append(got, row["ref"].(string))
			}
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Errorf("refs = %v, want %v", got, c.want)
			}
			if e.Numbers["total"] != len(c.want) {
				t.Errorf("total = %d, want %d", e.Numbers["total"], len(c.want))
			}
		})
	}
}

func TestListEmployeesRows(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithEmployees(registerFixture())
	e := tl.ListEmployees(adminCtx(), EmployeeFilter{State: "all"})
	rows := map[string]map[string]any{}
	for _, row := range e.List {
		rows[row["ref"].(string)] = row
	}

	h := rows["ref-harchenko"]
	if h["name"] != "Олег Харченко" || h["accountState"] != "no_login" || h["department"] != "Складський відділ" || h["position"] != "Адміністратор складу" {
		t.Errorf("no_login row = %v", h)
	}
	if _, ok := h["email"]; ok {
		t.Errorf("no_login row carries an email: %v", h)
	}
	if _, ok := h["posts"]; ok {
		t.Errorf("single post listed as posts: %v", h)
	}

	r := rows["ref-homenko"]
	if r["department"] != "ІТ" || r["email"] != "ops@example.com" {
		t.Errorf("main post row = %v", r)
	}
	posts, _ := r["posts"].([]map[string]any)
	if len(posts) != 2 || posts[0]["main"] != true || posts[1]["main"] != false || posts[1]["partTime"] != true || posts[1]["department"] != "Складський відділ" {
		t.Errorf("posts = %v", r["posts"])
	}

	if s := rows["ref-sokil"]; s["departmentPath"] != "Логістика / Складський відділ" {
		t.Errorf("departmentPath = %v", s["departmentPath"])
	}
	if u := rows["ref-unplaced"]; u["department"] != nil || u["position"] != nil {
		t.Errorf("unplaced row = %v", u)
	}
	for ref, row := range rows {
		for _, banned := range []string{"phone", "address", "birthDate", "contractType"} {
			if _, ok := row[banned]; ok {
				t.Errorf("%s carries %s", ref, banned)
			}
		}
	}
}

func TestListEmployeesPaging(t *testing.T) {
	var reg fakeRegister
	for i := range 120 {
		reg.rows = append(reg.rows, Employee{Ref: fmt.Sprintf("ref-%03d", i), Name: "Комірник", AccountState: "no_login",
			Posts: []EmployeePost{{Position: "Комірник", Department: "Складський відділ"}}})
	}
	tl := NewTools(fixtureService(), "https://ops.test").WithEmployees(reg)

	cases := []struct {
		offset          int
		shown, firstRef int
	}{
		{0, 50, 0},
		{50, 50, 50},
		{100, 20, 100},
		{-5, 50, 0},
	}
	for _, c := range cases {
		e := tl.ListEmployees(adminCtx(), EmployeeFilter{Department: "склад", Offset: c.offset})
		if e.Error != "" {
			t.Fatalf("offset %d: %s", c.offset, e.Error)
		}
		if len(e.List) != c.shown || e.Numbers["total"] != 120 || e.Completeness.Total != 120 {
			t.Errorf("offset %d: shown %d of %d, want %d of 120", c.offset, len(e.List), e.Numbers["total"], c.shown)
		}
		if got := e.List[0]["ref"]; got != fmt.Sprintf("ref-%03d", c.firstRef) {
			t.Errorf("offset %d: first = %v", c.offset, got)
		}
	}
	if e := tl.ListEmployees(adminCtx(), EmployeeFilter{Offset: 500}); e.Error != "" || len(e.List) != 0 || e.Numbers["total"] != 120 {
		t.Errorf("past the end = %s, %d rows, total %d", e.Error, len(e.List), e.Numbers["total"])
	}
}

func TestListEmployeesRefusals(t *testing.T) {
	ctx := adminCtx()
	tl := NewTools(fixtureService(), "https://ops.test").WithEmployees(registerFixture())

	cases := []struct {
		name string
		tl   *Tools
		ctx  context.Context
		in   EmployeeFilter
		want string
	}{
		{"no match", tl, ctx, EmployeeFilter{Department: "бухгалтерія"}, ErrNotFound},
		{"inactive filtered out by default", tl, ctx, EmployeeFilter{Query: "звільнена"}, ErrNotFound},
		{"bad state", tl, ctx, EmployeeFilter{State: "fired"}, ErrBadInput},
		{"not an admin", tl, callerCtx("user@example.com", "Хтось"), EmployeeFilter{}, ErrForbidden},
		{"chief is not enough", tl, httpx.WithClaims(context.Background(), &httpx.Claims{Email: "chief@example.com", Scope: []string{"u1"}}), EmployeeFilter{}, ErrForbidden},
		{"no claims", tl, context.Background(), EmployeeFilter{}, ErrUnavailable},
		{"not wired", NewTools(fixtureService(), "https://ops.test"), ctx, EmployeeFilter{}, ErrUnavailable},
		{"read fails", NewTools(fixtureService(), "https://ops.test").WithEmployees(fakeRegister{err: errors.New("boom")}), ctx, EmployeeFilter{}, ErrUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := c.tl.ListEmployees(c.ctx, c.in)
			if e.Error != c.want {
				t.Errorf("error = %q (%s), want %s", e.Error, e.Hint, c.want)
			}
			if e.List == nil || e.Defects == nil {
				t.Errorf("envelope invariants broken: %+v", e)
			}
			if c.want == ErrForbidden && len(e.List) != 0 {
				t.Errorf("forbidden reply leaks rows: %v", e.List)
			}
		})
	}
}

// list_employees rides with the other people tools: registered only on the
// work-task surface and only with a register wired.
func TestListEmployeesOptIn(t *testing.T) {
	ctx := context.Background()
	registered := func(tl *Tools) bool {
		serverT, clientT := mcp.NewInMemoryTransports()
		if _, err := newMCPServer(ctx, tl).Connect(ctx, serverT, nil); err != nil {
			t.Fatal(err)
		}
		session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		tools, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools.Tools {
			if tool.Name == "list_employees" {
				return true
			}
		}
		return false
	}
	cases := []struct {
		name string
		tl   *Tools
		want bool
	}{
		{"tasks and register", NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()).WithEmployees(registerFixture()), true},
		{"tasks without register", NewTools(fixtureService(), "https://ops.test").WithTasks(workFixture()), false},
		{"register on the graph-only surface", NewTools(fixtureService(), "https://ops.test").WithEmployees(registerFixture()), false},
	}
	for _, c := range cases {
		if got := registered(c.tl); got != c.want {
			t.Errorf("%s: registered = %v, want %v", c.name, got, c.want)
		}
	}
}
