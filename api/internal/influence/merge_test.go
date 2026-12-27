package influence

import (
	"errors"
	"slices"
	"testing"
)

// The pult's merge rule per field: changed in this edit → the change; else
// the other card's value when it has one; else this card's.
func TestMergeBloggersFieldRule(t *testing.T) {
	stored := Blogger{ID: "BLsrc", Handle: "olena_old", Name: "Олена", Country: "PL", Followers: 5000,
		AvgViews: 7000, Contact: "tg @olena", Notes: "src notes", Source: []string{"sheet"}}
	edited := stored
	if code, _ := (bloggerReq{Handle: "olena", Name: "Олена К.", Country: "PL", Followers: 5000, AvgViews: 7000,
		Contact: "tg @olena", Notes: "src notes"}).apply(&edited); code != "" {
		t.Fatal(code)
	}
	dst := Blogger{ID: "BLdst", Handle: "olena", Name: "Olena", Country: "UA", Followers: 4800, Notes: "",
		OldHandles: []string{"olena.k"}}

	got, err := MergeBloggers(stored, edited, dst)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		field string
		got   any
		want  any
	}{
		{"id stays the target's", got.ID, "BLdst"},
		{"handle stays the target's", got.Handle, "olena"},
		{"name edited here wins", got.Name, "Олена К."},
		{"country kept from the target", got.Country, "UA"},
		{"followers kept from the target", got.Followers, int64(4800)},
		{"views fill the target's gap", got.AvgViews, float64(7000)},
		{"contact fills the target's gap", got.Contact, "tg @olena"},
		{"notes fill the target's gap", got.Notes, "src notes"},
		{"source list fills the target's gap", got.Source, []string{"sheet"}},
	}
	for _, c := range cases {
		if !equal(c.got, c.want) {
			t.Errorf("%s: got %v, want %v", c.field, c.got, c.want)
		}
	}
	if !slices.Equal(got.OldHandles, []string{"olena.k", "olena_old"}) {
		t.Errorf("old handles = %v", got.OldHandles)
	}
	if !slices.Equal(got.MergedFrom, []string{"BLsrc"}) {
		t.Errorf("merged from = %v", got.MergedFrom)
	}
}

func equal(a, b any) bool {
	if as, ok := a.([]string); ok {
		bs, _ := b.([]string)
		return slices.Equal(as, bs)
	}
	return a == b
}

// One permanent code per blogger (C9): two different codes refuse the merge
// rather than drop either; one code, from whichever side, is kept.
func TestMergePromos(t *testing.T) {
	cases := []struct {
		name                   string
		stored, edited, target string
		want                   string
		conflict               bool
	}{
		{"none anywhere", "", "", "", "", false},
		{"source only", "OLENA10", "OLENA10", "", "OLENA10", false},
		{"target only", "", "", "OLENA10", "OLENA10", false},
		{"same on both", "OLENA10", "OLENA10", "OLENA10", "OLENA10", false},
		{"typed in this edit", "", "NEW5", "", "NEW5", false},
		{"two different codes", "OLENA10", "OLENA10", "OLENA15", "", true},
		{"cleared here, target has another", "OLENA10", "", "OLENA15", "", true},
		{"edit sets a third code", "", "NEW5", "OLENA15", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := mergePromos(c.stored, c.edited, c.target)
			if c.conflict {
				if !errors.Is(err, ErrPromoConflict) {
					t.Fatalf("err = %v, want promo conflict", err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}
