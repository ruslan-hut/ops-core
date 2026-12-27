package tasks

import (
	"reflect"
	"sort"
	"testing"
)

// changedRecipients encodes the COO notification policy: a "task
// changed" ping goes to responsible[] PLUS the creator PLUS the chief
// accountable for the unit, de-duped, minus whoever made the change.
// Participants are deliberately absent — they only hear via @mentions.
func TestChangedRecipients(t *testing.T) {
	base := Task{
		CreatedBy: "author@x",
		Responsible: []Person{
			{Email: "resp1@x"}, {Email: "resp2@x"},
		},
		Participants: []Person{{Email: "part@x"}},
	}

	sorted := func(in []string) []string { out := append([]string{}, in...); sort.Strings(out); return out }

	t.Run("creator added to responsible set", func(t *testing.T) {
		got := sorted(changedRecipients(base, "someoneelse@x", ""))
		want := []string{"author@x", "resp1@x", "resp2@x"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("actor excluded — responsible actor", func(t *testing.T) {
		got := sorted(changedRecipients(base, "resp1@x", ""))
		want := []string{"author@x", "resp2@x"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("actor excluded — author actor", func(t *testing.T) {
		got := sorted(changedRecipients(base, "author@x", ""))
		want := []string{"resp1@x", "resp2@x"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("creator who is also responsible not duplicated", func(t *testing.T) {
		tt := base
		tt.Responsible = []Person{{Email: "author@x"}, {Email: "resp1@x"}}
		got := sorted(changedRecipients(tt, "other@x", ""))
		want := []string{"author@x", "resp1@x"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("participants never included", func(t *testing.T) {
		for _, r := range changedRecipients(base, "other@x", "") {
			if r == "part@x" {
				t.Error("participant leaked into changed recipients")
			}
		}
	})

	t.Run("chief over the unit is told", func(t *testing.T) {
		got := sorted(changedRecipients(base, "someoneelse@x", "chief@x"))
		want := []string{"author@x", "chief@x", "resp1@x", "resp2@x"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("chief who is already on the task is not duplicated", func(t *testing.T) {
		got := sorted(changedRecipients(base, "someoneelse@x", "resp1@x"))
		want := []string{"author@x", "resp1@x", "resp2@x"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("chief making the change is not pinged", func(t *testing.T) {
		for _, r := range changedRecipients(base, "chief@x", "chief@x") {
			if r == "chief@x" {
				t.Error("the actor must never be their own recipient")
			}
		}
	})

	t.Run("unrouted work has no chief to tell", func(t *testing.T) {
		got := sorted(changedRecipients(base, "someoneelse@x", ""))
		want := []string{"author@x", "resp1@x", "resp2@x"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

// A reassignment pings only the people it added — whoever stays on the
// task, or was removed, already knows about it.
func TestNewEmails(t *testing.T) {
	got := newEmails([]string{"a@x", "B@x"}, []string{"b@x", "c@x", "a@x", "d@x"})
	want := []string{"c@x", "d@x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
