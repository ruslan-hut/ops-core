package users

import (
	"net/http"
	"sort"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// personRow is one entry of the staff directory every signed-in user may read.
//
// Deliberately narrow: who someone is and where they sit, nothing from the HR
// side of auth.User (phone, address, birth and hire dates, emergency contact)
// and nothing about their access. GET /users stays the full record, and stays
// chief/admin-only.
type personRow struct {
	Email          string `json:"email"`
	Name           string `json:"name"`
	PositionName   string `json:"positionName,omitempty"`
	DepartmentName string `json:"departmentName,omitempty"`
	// Assignable — whether the caller may make this person a project's
	// responsible or a routine's doer (tasks.Assignable). Pickers use it to
	// offer only the people a submit would accept; the server still checks.
	Assignable bool `json:"assignable"`
	// TaskAssignable — whether the caller may put a task on this person
	// (tasks.AssignableTask): anyone the org structure places. Project
	// circles widen it per task, client-side.
	TaskAssignable bool `json:"taskAssignable"`
	// ChiefEmail — who this person answers to in the 1C tree
	// (orgstructure.Tree.ChiefOf: the head of their unit, or the nearest head
	// above when they head it themselves). The reviewer picker puts the
	// assignee's chief first. Empty when the tree places nobody above them or
	// that chief has no account.
	ChiefEmail string `json:"chiefEmail,omitempty"`
}

// emailUnits answers tasks.UnitLookup (and tasks.HeadLookup) from a list
// already in hand, so the directory checks assignability without a resolver
// lookup per row.
type emailUnits struct {
	units map[string]string // email → unit of their post
	heads map[string]string // email → unit they head, chiefs only
}

func (m emailUnits) UnitOfEmail(email string) string { return m.units[strings.ToLower(email)] }

func (m emailUnits) HeadedUnitOfEmail(email string) string { return m.heads[strings.ToLower(email)] }

// People is the staff directory behind every person picker: each account that
// can sign in and hold work, sorted by surname.
//
// Open to every authenticated user. Reviewers, participants and @mentions may
// be any colleague, and the pickers for them used to make do with whatever
// names happened to sit in the caller's cached tasks — which, for someone new,
// was nobody.
func (h *Handler) People(w http.ResponseWriter, r *http.Request) {
	claims, _ := httpx.FromContext(r.Context())
	us, err := h.repo.List(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "db_error", "failed to list people", nil)
		return
	}
	rows := make([]userRow, 0, len(us))
	emailOfRef := map[string]string{}
	refOf := map[string]string{}
	for _, u := range us {
		if u.Email != "" && u.OneCRef != "" {
			emailOfRef[u.OneCRef] = u.Email
			refOf[strings.ToLower(u.Email)] = u.OneCRef
		}
	}
	units := emailUnits{units: map[string]string{}, heads: map[string]string{}}
	var tree *orgstructure.Tree
	if h.org != nil {
		tree = h.org.Tree()
	}
	for _, u := range us {
		if u.Email == "" || !u.Assignable() {
			continue
		}
		row := h.row(u)
		rows = append(rows, row)
		email := strings.ToLower(u.Email)
		if row.DepartmentID != "" {
			units.units[email] = row.DepartmentID
		}
		if tree != nil && u.OneCRef != "" {
			if headed := tree.HeadedBy(u.OneCRef); len(headed) > 0 {
				units.heads[email] = headed[0]
			}
		}
	}
	// No tree means nobody is placed, which is exactly what tasks.Assignable
	// treats as "only admins may assign others" — pass nil, not an empty map.
	var org tasks.UnitLookup
	if h.org != nil && h.org.Tree() != nil {
		org = units
	}
	// Surname first, as a staff list reads, even though the name shows the
	// first name first; people without parts sort by the name they have.
	sort.SliceStable(rows, func(i, j int) bool { return sortKey(rows[i]) < sortKey(rows[j]) })
	out := make([]personRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, personRow{
			Email:          row.Email,
			Name:           row.Name,
			PositionName:   row.PositionName,
			DepartmentName: row.DepartmentName,
			Assignable:     tasks.Assignable(claims, org, []tasks.Person{{Email: row.Email}}, nil),
			TaskAssignable: tasks.AssignableTask(claims, org, []tasks.Person{{Email: row.Email}}, nil, nil),
			ChiefEmail:     chiefEmail(tree, emailOfRef, refOf[strings.ToLower(row.Email)]),
		})
	}
	httpx.JSON(w, http.StatusOK, out)
}

// chiefEmail is the account of the person ref answers to, or "".
func chiefEmail(tree *orgstructure.Tree, emailOfRef map[string]string, ref string) string {
	if tree == nil || ref == "" {
		return ""
	}
	return emailOfRef[tree.ChiefOf(ref)]
}

func sortKey(u userRow) string {
	if u.LastName != "" {
		return strings.ToLower(u.LastName + " " + u.FirstName)
	}
	return strings.ToLower(u.Name)
}
