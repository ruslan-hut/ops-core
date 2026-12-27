package mcpserver

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Person is one row of the staff directory (GET /people) as the caller sees
// it: Assignable says whether they may put a task on this person.
type Person struct {
	Email          string `json:"email"`
	Name           string `json:"name"`
	PositionName   string `json:"positionName,omitempty"`
	DepartmentName string `json:"departmentName,omitempty"`
	Assignable     bool   `json:"assignable"`
}

// PeopleDirectory reads the staff directory as the caller, through the REST
// handler the web pickers use, so both sides list the same people.
type PeopleDirectory interface {
	People(ctx context.Context, c *httpx.Claims) ([]Person, error)
}

// WithPeople enables find_people and lets responsible / reviewer take a name
// instead of an email. Nil leaves both off.
func (t *Tools) WithPeople(d PeopleDirectory) *Tools {
	t.directory = d
	return t
}

// FindPeople lists the people whose name or email matches every word of
// query, in the directory's order (by surname).
func (t *Tools) FindPeople(ctx context.Context, query string) Envelope {
	e := liveEnvelope("people", "person")
	c, ok := httpx.FromContext(ctx)
	if t.directory == nil || !ok {
		e.Fail(ErrUnavailable, "the staff directory is not available on this connection")
		return e
	}
	if len(searchTokens(query)) == 0 {
		e.Fail(ErrBadInput, "query needs a name, part of a name or an email")
		return e
	}
	found, err := t.matchPeople(ctx, c, query)
	if err != nil {
		slog.Error("mcp.people.find", "err", err)
		e.Fail(ErrUnavailable, "staff directory read failed")
		return e
	}
	if len(found) == 0 {
		e.Fail(ErrNotFound, "no one in the staff directory matches "+strings.TrimSpace(query))
		return e
	}
	rows := make([]map[string]any, 0, len(found))
	for _, p := range found {
		row := map[string]any{"email": p.Email, "name": p.Name, "assignable": p.Assignable}
		if p.PositionName != "" {
			row["position"] = p.PositionName
		}
		if p.DepartmentName != "" {
			row["department"] = p.DepartmentName
		}
		rows = append(rows, row)
	}
	e.Numbers["total"] = len(rows)
	e.SetList(rows, len(rows))
	return e
}

func (t *Tools) matchPeople(ctx context.Context, c *httpx.Claims, query string) ([]Person, error) {
	all, err := t.directory.People(ctx, c)
	if err != nil {
		return nil, err
	}
	var out []Person
	for _, p := range all {
		if matchesQuery(query, p.Name, p.Email) {
			out = append(out, p)
		}
	}
	return out, nil
}

// emailForName turns a person field that is not an email into one: exactly
// one match in the directory, or an error that tells the agent what to do.
func (t *Tools) emailForName(ctx context.Context, name string) (string, error) {
	c, ok := httpx.FromContext(ctx)
	if t.directory == nil || !ok {
		return "", fmt.Errorf("%q is not an email; pass the person's email", name)
	}
	found, err := t.matchPeople(ctx, c, name)
	if err != nil {
		return "", err
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no one in the staff directory matches %q; check with find_people", name)
	case 1:
		return found[0].Email, nil
	}
	shown := found
	if len(shown) > 5 {
		shown = shown[:5]
	}
	names := make([]string, 0, len(shown))
	for _, p := range shown {
		names = append(names, p.Name+" <"+p.Email+">")
	}
	return "", fmt.Errorf("%q matches %d people (%s); pass the email of the one meant", name, len(found), strings.Join(names, ", "))
}

// The search rule of the web pickers (web/src/ui/search.ts): every word of the
// query occurs somewhere in the name or email, in any order. Keep the two in
// step — an agent and a person typing the same text must find the same people.

func normSearch(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("’", "'", "ʼ", "'", "`", "'", "´", "'").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func searchTokens(query string) []string {
	return strings.Fields(normSearch(query))
}

func matchesQuery(query string, fields ...string) bool {
	tokens := searchTokens(query)
	if len(tokens) == 0 {
		return true
	}
	norm := make([]string, len(fields))
	for i, f := range fields {
		norm[i] = normSearch(f)
	}
	hay := strings.Join(norm, " ")
	for _, tok := range tokens {
		if !strings.Contains(hay, tok) {
			return false
		}
	}
	return true
}
