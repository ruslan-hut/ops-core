package mongox

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestNameSets(t *testing.T) {
	names := map[string]string{
		"ksenia@x.com": "Ксенія Артеменко",
		"olena@x.com":  "Олена Тимченко",
	}
	doc, err := bson.Marshal(bson.M{
		"_id": "T1",
		"responsible": bson.A{
			bson.M{"email": "Ksenia@X.com", "name": "Артеменко Ксенія Андріївна"},
			bson.M{"email": "olena@x.com", "name": "Олена Тимченко"}, // already current
			bson.M{"email": "gone@x.com", "name": "Hand Typed"},      // resolves to nobody
		},
		"reviewer": bson.M{"email": "olena@x.com", "name": "olena@x.com"},
		"history": bson.A{
			bson.M{"by": "system", "by_name": ""},
			bson.M{"by": "ksenia@x.com"},
		},
		"steps": bson.A{
			bson.M{"title": "a", "default_responsible": bson.M{"email": "ksenia@x.com", "name": "old"}},
			bson.M{"title": "b"},
		},
		"user_email": "olena@x.com", "user_name": "Тимченко Олена Іванівна",
	})
	if err != nil {
		t.Fatal(err)
	}
	slots := []nameSlot{
		{Array: "responsible", Email: "email", Name: "name"},
		{Doc: "reviewer", Email: "email", Name: "name"},
		{Array: "history", Email: "by", Name: "by_name"},
		{Array: "steps", Doc: "default_responsible", Email: "email", Name: "name"},
		{Email: "user_email", Name: "user_name"},
		{Array: "missing", Email: "email", Name: "name"},
	}
	got, guard := nameSets(doc, slots, names)
	wantGuard := bson.M{
		"responsible.0.email":               "Ksenia@X.com",
		"reviewer.email":                    "olena@x.com",
		"history.1.by":                      "ksenia@x.com",
		"steps.0.default_responsible.email": "ksenia@x.com",
		"user_email":                        "olena@x.com",
	}
	if len(guard) != len(wantGuard) {
		t.Fatalf("guard %v, want %v", guard, wantGuard)
	}
	for k, v := range wantGuard {
		if guard[k] != v {
			t.Errorf("guard %s = %v, want %v", k, guard[k], v)
		}
	}
	want := bson.M{
		"responsible.0.name":               "Ксенія Артеменко",
		"reviewer.name":                    "Олена Тимченко",
		"history.1.by_name":                "Ксенія Артеменко",
		"steps.0.default_responsible.name": "Ксенія Артеменко",
		"user_name":                        "Олена Тимченко",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d sets %v, want %d %v", len(got), got, len(want), want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestNameSets_NullReviewerAndCurrentNames(t *testing.T) {
	doc, _ := bson.Marshal(bson.M{"reviewer": nil, "responsible": bson.A{bson.M{"email": "a@x", "name": "A"}}})
	got, _ := nameSets(doc, []nameSlot{
		{Doc: "reviewer", Email: "email", Name: "name"},
		{Array: "responsible", Email: "email", Name: "name"},
	}, map[string]string{"a@x": "A"})
	if len(got) != 0 {
		t.Fatalf("want no writes, got %v", got)
	}
}

// Triggers during a run collapse into exactly one more pass; none are lost
// and two passes never overlap.
func TestPersonNameRewriter_Coalesces(t *testing.T) {
	var r *PersonNameRewriter
	runs := 0
	r = &PersonNameRewriter{run: func(ctx context.Context) (int64, error) {
		runs++
		if runs == 1 {
			// Three pushes land while the first pass is running.
			r.Trigger(ctx)
			r.Trigger(ctx)
			r.Trigger(ctx)
		}
		return 0, nil
	}}
	r.Trigger(context.Background())
	if runs != 2 {
		t.Fatalf("runs = %d, want 2 (the first, plus one for everything during it)", runs)
	}
	r.Trigger(context.Background())
	if runs != 3 {
		t.Fatalf("an idle trigger must run: runs = %d, want 3", runs)
	}
}
