package tasks

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCleanSuggestionCheckpoints(t *testing.T) {
	loc := time.UTC
	today := time.Date(2026, 10, 22, 15, 0, 0, 0, loc)
	deadline := time.Date(2026, 11, 10, 18, 0, 0, 0, loc)
	task := Task{Deadline: &deadline}

	in := UnpackSuggestion{
		Why: "  why  ",
		Checkpoints: []SuggestedCheckpoint{
			{Date: "2026-11-05", What: "draft ready"},
			{Date: "2026-10-22", What: "today is not after today"},
			{Date: "2026-11-11", What: "past the deadline"},
			{Date: "not-a-date", What: "garbage"},
			{Date: "2026-10-30", What: "  outline  "},
			{Date: "2026-11-05", What: "draft ready"}, // duplicate
			{Date: "2026-11-10", What: ""},            // empty what
			{Date: "2026-11-10", What: "deadline day is fine"},
		},
	}
	got := cleanSuggestion(in, task, today, loc)
	want := []SuggestedCheckpoint{
		{Date: "2026-10-30", What: "outline"},
		{Date: "2026-11-05", What: "draft ready"},
		{Date: "2026-11-10", What: "deadline day is fine"},
	}
	if !reflect.DeepEqual(got.Checkpoints, want) {
		t.Errorf("checkpoints\n got %+v\nwant %+v", got.Checkpoints, want)
	}
	if got.Why != "why" {
		t.Errorf("text fields must be trimmed, got %q", got.Why)
	}
}

func TestCleanSuggestionCapsCount(t *testing.T) {
	today := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var many []SuggestedCheckpoint
	for d := 2; d <= 20; d++ {
		many = append(many, SuggestedCheckpoint{Date: time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), What: "x"})
	}
	got := cleanSuggestion(UnpackSuggestion{Checkpoints: many}, Task{}, today, time.UTC)
	if len(got.Checkpoints) != maxSuggestedCheckpoints {
		t.Errorf("got %d checkpoints, want %d", len(got.Checkpoints), maxSuggestedCheckpoints)
	}
	if got.Checkpoints == nil {
		t.Error("checkpoints must be an empty list, not null, when none survive")
	}
}

func TestUnpackPromptCarriesTheTask(t *testing.T) {
	created := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	deadline := time.Date(2026, 10, 31, 18, 0, 0, 0, time.UTC)
	task := Task{
		Title:       "Запустити акцію на манікюр",
		Description: "Знижка 15% у листопаді",
		Responsible: []Person{{Email: "olena@x", Name: "Олена"}},
		CreatedBy:   "boss@x",
		CreatedAt:   created,
		Deadline:    &deadline,
		Why:         "Підняти завантаження у слабкий місяць",
		Comments:    []Comment{{Name: "Ігор", Text: "Узгодити з\nбухгалтерією"}},
	}
	p := unpackPrompt(task, "chief@x", time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC), time.UTC)
	for _, want := range []string{
		"Today: 2026-10-22",
		"Title: Запустити акцію на манікюр",
		"Description: Знижка 15% у листопаді",
		"Deadline: 2026-10-31",
		"at least one checkpoint is required",
		"Responsible (does the work): Олена <olena@x>",
		"Chief over the unit: chief@x",
		"why: Підняти завантаження у слабкий місяць",
		"- Ігор: Узгодити з бухгалтерією",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt is missing %q\n---\n%s", want, p)
		}
	}
	if strings.Contains(p, "successCriteria:") {
		t.Error("empty fields must not be listed as already filled")
	}
}
