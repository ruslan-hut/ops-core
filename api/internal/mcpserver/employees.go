package mcpserver

import (
	"context"
	"log/slog"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Employee is one person of the 1C employee register (Справочник.Сотрудники)
// as OpsCore holds it: every account carrying a 1C ref, whether or not it can
// sign in. Deliberately no phone, address or contract data — the same narrow
// shape as GET /integrations/onec/employees.
type Employee struct {
	Ref          string
	Name         string
	Email        string
	AccountState string // active | no_login | inactive
	// Posts are the positions actually held (actual ДолжностиСотрудников
	// rows), primary first; empty when the person sits outside the tree.
	Posts []EmployeePost
}

// EmployeePost is one position an employee holds.
type EmployeePost struct {
	Position   string
	Department string
	// DepartmentPath is "Parent / Department" when the department is nested,
	// "" for a top-level one.
	DepartmentPath string
	PartTime       bool // Совместитель
}

// EmployeeRegister reads the 1C employee register, sorted by surname.
type EmployeeRegister interface {
	Employees(ctx context.Context) ([]Employee, error)
}

// WithEmployees enables list_employees. Nil leaves it off.
func (t *Tools) WithEmployees(r EmployeeRegister) *Tools {
	t.employees = r
	return t
}

// EmployeeFilter is the input of list_employees.
type EmployeeFilter struct {
	Department string
	Query      string
	State      string
	Offset     int
}

// Employee account states as the register reports them; stateCurrent is the
// default filter — everyone 1C still lists, signed-in or not.
const (
	stateActive   = "active"
	stateNoLogin  = "no_login"
	stateInactive = "inactive"
	stateCurrent  = "current"
	stateAll      = "all"
)

// ListEmployees is list_employees: the 1C employee register filtered by
// department, name/email/ref words and account state, 50 per page.
//
// System admins only. The register reaches people the staff directory hides
// on purpose (no_login, inactive) and carries their 1C identity; the HTTP
// equivalents are the machine-only 1C read-back and the admin-only 1C screens.
func (t *Tools) ListEmployees(ctx context.Context, f EmployeeFilter) Envelope {
	e := liveEnvelope("employees", "employee")
	claims, ok := httpx.FromContext(ctx)
	if t.employees == nil || !ok {
		e.Fail(ErrUnavailable, "the 1C employee register is not available on this connection")
		return e
	}
	if !claims.IsSystemAdmin() {
		e.Fail(ErrForbidden, "the 1C employee register is personal data: system admins only; find_people lists the staff directory")
		return e
	}
	state := strings.ToLower(strings.TrimSpace(f.State))
	if state == "" {
		state = stateCurrent
	}
	switch state {
	case stateCurrent, stateAll, stateActive, stateNoLogin, stateInactive:
	default:
		e.Fail(ErrBadInput, "state is current, all, active, no_login or inactive")
		return e
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	all, err := t.employees.Employees(ctx)
	if err != nil {
		slog.Error("mcp.employees.list", "err", err, "caller", claims.Email)
		e.Fail(ErrUnavailable, "employee register read failed")
		return e
	}
	dept := normSearch(f.Department)
	var found []Employee
	for _, emp := range all {
		if inState(emp.AccountState, state) && inDepartment(emp, dept) &&
			matchesQuery(f.Query, emp.Name, emp.Email, emp.Ref) {
			found = append(found, emp)
		}
	}

	e.Meta = map[string]string{"state": state}
	if d := strings.TrimSpace(f.Department); d != "" {
		e.Meta["department"] = d
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		e.Meta["query"] = q
	}
	if len(found) == 0 {
		e.Fail(ErrNotFound, "no employee in the 1C register matches these filters")
		return e
	}
	page := found[min(f.Offset, len(found)):]
	if len(page) > MaxListRows {
		page = page[:MaxListRows]
	}
	rows := make([]map[string]any, 0, len(page))
	for _, emp := range page {
		rows = append(rows, employeeRow(emp))
	}
	e.Numbers["total"] = len(found)
	e.Numbers["offset"] = f.Offset
	e.SetList(rows, len(found))
	return e
}

func inState(accountState, want string) bool {
	switch want {
	case stateAll:
		return true
	case stateCurrent:
		return accountState != stateInactive
	}
	return accountState == want
}

// inDepartment: any post's department, or its parent path, contains dept as
// one phrase — a part-timer in the department belongs to it too.
func inDepartment(emp Employee, dept string) bool {
	if dept == "" {
		return true
	}
	for _, p := range emp.Posts {
		where := p.Department
		if p.DepartmentPath != "" {
			where = p.DepartmentPath
		}
		if strings.Contains(normSearch(where), dept) {
			return true
		}
	}
	return false
}

func employeeRow(emp Employee) map[string]any {
	row := map[string]any{"ref": emp.Ref, "name": emp.Name, "accountState": emp.AccountState}
	if emp.Email != "" {
		row["email"] = emp.Email
	}
	if len(emp.Posts) == 0 {
		return row
	}
	primary := emp.Posts[0]
	row["position"] = primary.Position
	row["department"] = primary.Department
	if primary.DepartmentPath != "" {
		row["departmentPath"] = primary.DepartmentPath
	}
	if primary.PartTime {
		row["partTime"] = true
	}
	if len(emp.Posts) > 1 {
		posts := make([]map[string]any, 0, len(emp.Posts))
		for i, p := range emp.Posts {
			post := map[string]any{"position": p.Position, "department": p.Department, "main": i == 0, "partTime": p.PartTime}
			if p.DepartmentPath != "" {
				post["departmentPath"] = p.DepartmentPath
			}
			posts = append(posts, post)
		}
		row["posts"] = posts
	}
	return row
}
