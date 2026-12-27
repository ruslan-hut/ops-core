package bp

import (
	"slices"
	"testing"
)

func TestCandidateVisibleTo(t *testing.T) {
	c := Candidate{SampleTaskIDs: []string{"a", "b", "c", "d"}, SampleTitles: []string{"A", "B", "C"}}
	got := c.VisibleTo(func(id string) bool { return id == "b" || id == "d" })
	if !slices.Equal(got.SampleTaskIDs, []string{"b", "d"}) || !slices.Equal(got.SampleTitles, []string{"B"}) {
		t.Errorf("visible = %v %v", got.SampleTaskIDs, got.SampleTitles)
	}
	if len(c.SampleTitles) != 3 {
		t.Error("the stored candidate changed")
	}
	none := c.VisibleTo(func(string) bool { return false })
	if len(none.SampleTaskIDs) != 0 || len(none.SampleTitles) != 0 {
		t.Errorf("hidden samples leaked: %v", none.SampleTitles)
	}
}
