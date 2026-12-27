package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

type fakeDirectory []Person

func (d fakeDirectory) People(context.Context, *httpx.Claims) ([]Person, error) { return d, nil }

func directoryFixture() fakeDirectory {
	return fakeDirectory{
		{Email: "ksenia.artemenko@example.com", Name: "Ксенія Артеменко", PositionName: "Маркетолог", Assignable: false},
		{Email: "ops@example.com", Name: "Роман Хоменко", PositionName: "CTO", Assignable: true},
		{Email: "dev@example.com", Name: "Роман Коваль", Assignable: true},
		{Email: "maryana@example.com", Name: "Мар'яна Поліщук", Assignable: true},
	}
}

func TestFindPeople(t *testing.T) {
	tl := NewTools(fixtureService(), "https://ops.test").WithPeople(directoryFixture())
	ctx := callerCtx("ops@example.com", "Роман Хоменко")

	cases := []struct {
		query string
		want  []string
	}{
		{"Роман", []string{"ops@example.com", "dev@example.com"}},
		{"хоменко", []string{"ops@example.com"}},
		{"хоменко роман", []string{"ops@example.com"}},
		{"  РОМАН   хоменко ", []string{"ops@example.com"}},
		{"artemenko", []string{"ksenia.artemenko@example.com"}},
		{"марʼяна", []string{"maryana@example.com"}}, // typed with ʼ, stored with '
	}
	for _, c := range cases {
		e := tl.FindPeople(ctx, c.query)
		if e.Error != "" {
			t.Fatalf("%q: %s %s", c.query, e.Error, e.Hint)
		}
		var got []string
		for _, row := range e.List {
			got = append(got, row["email"].(string))
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%q found %v, want %v", c.query, got, c.want)
		}
	}

	if e := tl.FindPeople(ctx, "nobody"); e.Error != ErrNotFound {
		t.Errorf("no match = %q, want %s", e.Error, ErrNotFound)
	}
	if e := tl.FindPeople(ctx, "  "); e.Error != ErrBadInput {
		t.Errorf("blank query = %q, want %s", e.Error, ErrBadInput)
	}
	if e := NewTools(fixtureService(), "https://ops.test").FindPeople(ctx, "Роман"); e.Error != ErrUnavailable {
		t.Errorf("no directory = %q, want %s", e.Error, ErrUnavailable)
	}
}

// A name in responsible / reviewer stands for the one person it matches;
// several matches are refused with the candidates, not guessed.
func TestWorkTaskPeopleByName(t *testing.T) {
	ctx := callerCtx("ops@example.com", "Роман Хоменко")
	w := newFakeWriter()
	tl := writeTools(w).WithPeople(directoryFixture())

	e := tl.CreateWorkTask(ctx, CreateWorkTaskIn{Title: "x", Tags: []string{"ops"}, Responsible: []string{"Хоменко"}, Reviewer: "коваль"})
	if e.Error != "" {
		t.Fatalf("create by name: %s %s", e.Error, e.Hint)
	}
	if p := w.body["responsible"].([]tasks.Person); len(p) != 1 || p[0].Email != "ops@example.com" {
		t.Errorf("responsible = %+v, want ops@example.com", p)
	}
	if p, ok := w.body["reviewer"].(tasks.Person); !ok || p.Email != "dev@example.com" {
		t.Errorf("reviewer = %+v, want dev@example.com", w.body["reviewer"])
	}

	e = tl.CreateWorkTask(ctx, CreateWorkTaskIn{Title: "x", Tags: []string{"ops"}, Responsible: []string{"Роман"}})
	if e.Error != ErrBadInput || !strings.Contains(e.Hint, "matches 2 people") || !strings.Contains(e.Hint, "dev@example.com") {
		t.Errorf("ambiguous name = %s %q", e.Error, e.Hint)
	}

	e = writeTools(newFakeWriter()).CreateWorkTask(ctx, CreateWorkTaskIn{Title: "x", Tags: []string{"ops"}, Responsible: []string{"Хоменко"}})
	if e.Error != ErrBadInput || !strings.Contains(e.Hint, "not an email") {
		t.Errorf("name without a directory = %s %q", e.Error, e.Hint)
	}
}
