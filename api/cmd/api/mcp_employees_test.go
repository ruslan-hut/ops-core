package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/mcpserver"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
)

type fakeUserList []auth.User

func (l fakeUserList) List(context.Context) ([]auth.User, error) { return l, nil }

type fakeOrg struct{ tree *orgstructure.Tree }

func (o fakeOrg) Tree() *orgstructure.Tree { return o.tree }

// Every account with a 1C ref is in the register — the no_login and inactive
// ones GET /people leaves out — sorted by surname, with every post it holds;
// hand-made accounts without a ref are not.
func TestMCPEmployeeRegister(t *testing.T) {
	tree := orgstructure.Build(orgstructure.Input{
		Units: []orgstructure.Unit{
			{ID: "d-log", Name: "Логістика", Active: true},
			{ID: "d-wh", ParentID: "d-log", Name: "Складський відділ", Active: true},
			{ID: "p-adm", ParentID: "d-wh", Name: "Адміністратор складу", Active: true},
			{ID: "d-it", Name: "ІТ", Active: true},
			{ID: "p-cto", ParentID: "d-it", Name: "CTO", Active: true, IsChiefPosition: true},
		},
		Assignments: []orgstructure.Assignment{
			{EmployeeRef: "r-har", PositionRef: "p-adm", Actual: true},
			{EmployeeRef: "r-hom", PositionRef: "p-cto", Actual: true},
			{EmployeeRef: "r-hom", PositionRef: "p-adm", Actual: true, PartTime: true},
			{EmployeeRef: "r-left", PositionRef: "p-adm", Actual: false},
		},
	})
	users := fakeUserList{
		{Name: "Роман Хоменко", LastName: "Хоменко", FirstName: "Роман", Email: "ops@example.com", OneCRef: "r-hom", Phone: "+380", Address: "x"},
		{Name: "Олег Харченко", LastName: "Харченко", FirstName: "Олег", OneCRef: "r-har", AccountState: auth.AccountNoLogin},
		{Name: "Admin", Email: "admin@example.com", SystemRole: auth.SysAdmin},
		{Name: "Ірина Звільнена", LastName: "Звільнена", Email: "left@example.com", OneCRef: "r-left", AccountState: auth.AccountInactive},
	}

	got, err := mcpEmployeeRegister{users: users, org: fakeOrg{tree}}.Employees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []mcpserver.Employee{
		{Ref: "r-left", Name: "Ірина Звільнена", Email: "left@example.com", AccountState: auth.AccountInactive},
		{Ref: "r-har", Name: "Олег Харченко", AccountState: auth.AccountNoLogin, Posts: []mcpserver.EmployeePost{
			{Position: "Адміністратор складу", Department: "Складський відділ", DepartmentPath: "Логістика / Складський відділ"},
		}},
		{Ref: "r-hom", Name: "Роман Хоменко", Email: "ops@example.com", AccountState: auth.AccountActive, Posts: []mcpserver.EmployeePost{
			{Position: "CTO", Department: "ІТ"},
			{Position: "Адміністратор складу", Department: "Складський відділ", DepartmentPath: "Логістика / Складський відділ", PartTime: true},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("register =\n%+v\nwant\n%+v", got, want)
	}
}
