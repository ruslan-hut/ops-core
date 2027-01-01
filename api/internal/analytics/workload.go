package analytics

import (
	"context"
	"slices"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// WorkloadEmails returns the workload audience after the route and person checks.
func (h *Handler) WorkloadEmails(ctx context.Context, c *httpx.Claims) (map[string]bool, error) {
	if !c.IsSystemAdminOrChief() {
		return nil, nil
	}
	users, err := h.users.List(ctx)
	if err != nil {
		return nil, err
	}
	return h.svc.visibleTaskEmails(c, users), nil
}

// WorkloadAssignees returns each person counted for an open, unrestricted task once.
func WorkloadAssignees(t *tasks.Task) []string {
	if t.Closed() || t.Status == tasks.StatusClosed || t.Status == tasks.StatusArchived {
		return nil
	}
	emails := make([]string, 0, len(t.Responsible)+1)
	add := func(email string) {
		e := strings.ToLower(email)
		if e != "" && !slices.Contains(emails, e) {
			emails = append(emails, e)
		}
	}
	for _, p := range t.Responsible {
		add(p.Email)
	}
	add(t.OwnerEmail)
	return emails
}
