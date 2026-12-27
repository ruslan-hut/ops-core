package vacations

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestCanDecide(t *testing.T) {
	assigned := Request{UserEmail: "e@x", ApproverEmail: "boss@x"}
	unassigned := Request{UserEmail: "e@x"}
	admin := &httpx.Claims{Email: "r@x", SystemRole: auth.SysAdmin}
	boss := &httpx.Claims{Email: "Boss@x", Scope: []string{"u1"}}
	otherChief := &httpx.Claims{Email: "c@x", Scope: []string{"u9"}}
	employee := &httpx.Claims{Email: "boss@x"}
	for _, c := range []struct {
		name   string
		claims *httpx.Claims
		req    Request
		want   bool
	}{
		{"admin, assigned", admin, assigned, true},
		{"admin, no approver", admin, unassigned, true},
		{"the approver", boss, assigned, true},
		{"another chief", otherChief, assigned, false},
		{"a chief, no approver", otherChief, unassigned, false},
		{"approver's email without headship", employee, assigned, false},
	} {
		if got := canDecide(c.claims, c.req); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
