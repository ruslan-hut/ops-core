package recurring

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type capture struct{ allow func(*httpx.Claims) bool }

func (*capture) Broadcast(string, any) {}
func (c *capture) BroadcastWhere(_ string, _ any, allow func(*httpx.Claims) bool) {
	c.allow = allow
}

// The push reaches who the list would show the routine to.
func TestPushRoutineFollowsTheList(t *testing.T) {
	rec := Recurring{CreatedBy: "author@x", Responsible: []tasks.Person{{Email: "doer@x"}}}
	bus := &capture{}
	(&Handler{bus: bus}).pushRoutine("recurring.updated", rec)
	if bus.allow == nil {
		t.Fatal("routine pushed to everyone, or not at all")
	}
	for _, c := range []struct {
		name   string
		claims httpx.Claims
		want   bool
	}{
		{"author", httpx.Claims{Email: "author@x"}, true},
		{"doer", httpx.Claims{Email: "doer@x"}, true},
		{"admin", httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}, true},
		{"chief", httpx.Claims{Email: "chief@x", Scope: []string{"U1"}}, true},
		{"colleague", httpx.Claims{Email: "other@x"}, false},
	} {
		if got := bus.allow(&c.claims); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
