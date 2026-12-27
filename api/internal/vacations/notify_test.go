package vacations

import (
	"slices"
	"testing"
)

type sentTo struct{ emails []string }

func (s *sentTo) BroadcastTo(email, _ string, _ any) { s.emails = append(s.emails, email) }

// A request reaches the person and the approver, and nobody else.
func TestNotifyReachesOnlyTheParties(t *testing.T) {
	cases := []struct {
		name string
		req  Request
		want []string
	}{
		{"with approver", Request{UserEmail: "a@x", ApproverEmail: "chief@x"}, []string{"a@x", "chief@x"}},
		{"approver is the person", Request{UserEmail: "a@x", ApproverEmail: "A@x"}, []string{"a@x"}},
		{"admin queue", Request{UserEmail: "a@x"}, []string{"a@x", ""}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bus := &sentTo{}
			(&Handler{bus: bus}).notify(EventVacationCreated, c.req)
			if !slices.Equal(bus.emails, c.want) {
				t.Errorf("sent to %v, want %v", bus.emails, c.want)
			}
		})
	}
}
