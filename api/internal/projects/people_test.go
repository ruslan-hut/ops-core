package projects

import "testing"

func TestSamePeople(t *testing.T) {
	a, b := Person{Email: "a@x", Name: "A"}, Person{Email: "b@x"}
	for name, c := range map[string]struct {
		x, y []Person
		want bool
	}{
		"same":            {[]Person{a, b}, []Person{a, b}, true},
		"other order":     {[]Person{b, a}, []Person{a, b}, true},
		"casing and name": {[]Person{{Email: " A@X "}}, []Person{a}, true},
		"added":           {[]Person{a, b}, []Person{a}, false},
		"replaced":        {[]Person{b}, []Person{a}, false},
		"both empty":      {nil, []Person{}, true},
		"emptied":         {nil, []Person{a}, false},
	} {
		if got := samePeople(c.x, c.y); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
