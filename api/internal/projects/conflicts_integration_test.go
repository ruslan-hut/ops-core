package projects_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestConflictsFollowAccess(t *testing.T) {
	e := newPlanEnv(t)
	due := time.Now()
	e.task(tasks.Task{ID: "private", Restricted: true, CreatedBy: lead.Email, Deadline: &due})
	a := e.create(lead, "/projects/A/milestones", `{"title":"Alpha","date":"2020-01-01","taskIds":["private"]}`)
	b := e.create(lead, "/projects/B/milestones", `{"title":"Beta","date":"2020-01-02"}`)
	rel := e.create(lead, "/projects/relations", `{"from":"A","to":"B","type":"depends_on","note":"order","fromMilestoneId":"`+a+`","toMilestoneId":"`+b+`"}`)
	dec := e.create(lead, "/projects/decisions", `{"title":"Both","date":"2020-01-01","projectIds":["A","B"],"taskIds":["Topen","private"]}`)
	secret := e.create(lead, "/projects/decisions", `{"title":"One","date":"2020-01-01","projectIds":["A"],"taskIds":["private"]}`)
	read := func(c *httpx.Claims) string { return e.want(c, "GET", "/projects/conflicts", "", 200, "") }
	before := read(outsider)
	if !strings.Contains(before, rel) || !strings.Contains(before, dec) || strings.Contains(before, secret) || strings.Contains(before, "private") {
		t.Fatal(before)
	}
	e.want(lead, "PATCH", "/projects/B", `{"restricted":true,"responsible":[{"email":"lead@x"}]}`, 200, "")
	e.bus.take()
	out, inside := read(outsider), read(lead)
	for _, key := range []string{b, rel, dec, secret, "private", `"B"`, `"S"`} {
		if strings.Contains(out, key) || !strings.Contains(inside, key) {
			t.Errorf("key %s outside %s inside %s", key, out, inside)
		}
	}
	if len(e.bus.take()) != 0 {
		t.Error("read broadcast an event")
	}
}

func TestOverloadAudience(t *testing.T) {
	e := newPlanEnv(t)
	for _, c := range []*httpx.Claims{lead, outsider} {
		if err := e.users.Insert(context.Background(), auth.User{ID: c.Email, Email: c.Email}); err != nil {
			t.Fatal(err)
		}
	}
	due := time.Now().UTC().AddDate(0, 0, 9)
	for i := range 18 {
		e.task(tasks.Task{ID: fmt.Sprintf("work%d", i), Deadline: &due, Visibility: auth.VisibilityAll, Responsible: []tasks.Person{{Email: lead.Email}, {Email: outsider.Email}}, Restricted: i == 16, ProjectRestricted: i == 17})
	}
	chief := &httpx.Claims{Email: lead.Email, Scope: []string{"unit"}}
	for _, tc := range []struct {
		c    *httpx.Claims
		want int
	}{{lead, 0}, {chief, 1}, {admin, 2}} {
		raw := e.want(tc.c, "GET", "/projects/conflicts", "", 200, "")
		if strings.Count(raw, `"kind":"overload"`) != tc.want || strings.Count(raw, `"count":16`) != tc.want || tc.c == chief && strings.Contains(raw, outsider.Email) {
			t.Errorf("%s: %s", tc.c.Email, raw)
		}
	}
}
