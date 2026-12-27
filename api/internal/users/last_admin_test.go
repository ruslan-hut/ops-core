package users

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

func TestIsLastAdmin(t *testing.T) {
	admin := func(id, state string) auth.User {
		return auth.User{ID: id, SystemRole: auth.SysAdmin, AccountState: state}
	}
	plain := auth.User{ID: "p", SystemRole: "user"}
	cases := []struct {
		name string
		all  []auth.User
		id   string
		want bool
	}{
		{"the only admin", []auth.User{admin("a", ""), plain}, "a", true},
		{"another admin remains", []auth.User{admin("a", ""), admin("b", auth.AccountActive)}, "a", false},
		{"the other admin can't sign in", []auth.User{admin("a", ""), admin("b", auth.AccountInactive)}, "a", true},
		{"target is not an admin", []auth.User{admin("a", ""), plain}, "p", false},
		{"target is an inactive admin", []auth.User{admin("a", ""), admin("b", auth.AccountInactive)}, "b", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isLastAdmin(c.all, c.id); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
