package admin

import (
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/audit"
	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

func TestHistory(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 9, 10, m, 0, 0, time.UTC) }
	entries := []audit.Entry{
		// As Mongo hands them back: bson.M bodies, bson.A lists.
		{At: at(1), Actor: "root@x", Route: routeUserPatch, Body: bson.M{"graphEditor": true, "phone": "123"}},
		{At: at(2), Actor: "root@x", Route: routeUserPatch, Body: bson.M{"phone": "456"}},
		{At: at(3), Actor: "root@x", Route: routeUserPatch, Body: bson.M{"systemRole": "admin", "extraUnits": bson.A{"U1"}}},
		{At: at(4), Actor: "root@x", Route: routeWikiEditor, Body: bson.M{"granted": false}},
		{At: at(5), Actor: "root@x", Route: routePaymentAccess, Body: bson.M{"viewAll": true}},
		{At: at(6), Actor: "root@x", Route: routeUserPatch, Body: nil},
	}
	changes := []sections.Change{
		{At: at(7), Actor: "ann@x", Section: sections.Review, AddedUsers: []string{"u1"}},
		{At: at(8), Actor: "ann@x", Section: sections.Influence, RemovedUsers: []string{"u1"}, AddedUsers: []string{"u2"}},
		{At: at(9), Actor: "ann@x", Section: sections.OneCAudit, AddedUnits: []string{"IT"}},
	}
	on, off := true, false
	want := []HistoryRow{
		{At: at(8), Actor: "ann@x", What: sections.Influence, On: &off, Source: "section"},
		{At: at(7), Actor: "ann@x", What: sections.Review, On: &on, Source: "section"},
		{At: at(5), Actor: "root@x", What: HistPaymentViewAll, On: &on, Source: "audit"},
		{At: at(4), Actor: "root@x", What: ColWikiEditor, On: &off, Source: "audit"},
		{At: at(3), Actor: "root@x", What: ColAdmin, Role: "admin", Source: "audit"},
		{At: at(3), Actor: "root@x", What: HistExtraUnits, Units: []string{"U1"}, Source: "audit"},
		{At: at(1), Actor: "root@x", What: ColGraphEditor, On: &on, Source: "audit"},
	}
	got := history("u1", entries, changes)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("history =\n%+v\nwant\n%+v", got, want)
	}
}

func TestHistoryEmptyIsAList(t *testing.T) {
	if got := history("u1", nil, nil); got == nil || len(got) != 0 {
		t.Fatalf("history = %#v, want an empty list", got)
	}
}

type fakePosts struct{}

func (fakePosts) HeadedUnits(ref string) []string {
	if ref == "ref-chief" {
		return []string{"Finance"}
	}
	return nil
}
func (fakePosts) LedUnits(ref string) []string {
	if ref == "ref-lead" {
		return []string{"SMM"}
	}
	return nil
}

func TestAutoOf(t *testing.T) {
	cases := []struct {
		name string
		u    auth.User
		want *Auto
	}{
		{"nothing", auth.User{ID: "p", SystemRole: auth.SysUser}, nil},
		{"admin", auth.User{ID: "a", SystemRole: auth.SysAdmin}, &Auto{Admin: true}},
		{"chief", auth.User{ID: "c", SystemRole: auth.SysUser, OneCRef: "ref-chief"}, &Auto{Heads: []string{"Finance"}}},
		{"lead with extra units", auth.User{ID: "l", SystemRole: auth.SysUser, OneCRef: "ref-lead", ExtraUnits: []string{"Sales"}}, &Auto{Leads: []string{"SMM"}, ExtraUnits: []string{"Sales"}}},
	}
	for _, tc := range cases {
		if got := autoOf(tc.u, fakePosts{}); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: auto = %+v, want %+v", tc.name, got, tc.want)
		}
	}
	// Without posts the role and extra units still show.
	if got := autoOf(auth.User{SystemRole: auth.SysUser, OneCRef: "ref-chief", ExtraUnits: []string{"X"}}, nil); !reflect.DeepEqual(got, &Auto{ExtraUnits: []string{"X"}}) {
		t.Errorf("no posts: %+v", got)
	}
}
