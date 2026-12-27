package auth

import (
	"context"
	"errors"
	"testing"
)

func TestGrantCache(t *testing.T) {
	stored := []User{{ID: "ge", GraphEditor: true}, {ID: "me", MatrixEditor: true}, {ID: "plain"}}
	fail := false
	g := NewGrantCache(func(context.Context) ([]User, error) {
		if fail {
			return nil, errors.New("db down")
		}
		return stored, nil
	})

	if _, _, ok := g.CurrentGrants("ge"); ok {
		t.Fatal("an unloaded cache must leave the token in charge")
	}
	if err := g.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if graph, matrix, ok := g.CurrentGrants("ge"); !ok || !graph || matrix {
		t.Fatalf("ge = %v %v %v", graph, matrix, ok)
	}
	if graph, matrix, ok := g.CurrentGrants("me"); !ok || graph || !matrix {
		t.Fatalf("me = %v %v %v", graph, matrix, ok)
	}
	if _, _, ok := g.CurrentGrants("new-person"); ok {
		t.Fatal("unknown person must keep the token's answer")
	}

	// A revoke stored through the API is the next answer.
	g.Put(User{ID: "ge"})
	if graph, _, _ := g.CurrentGrants("ge"); graph {
		t.Fatal("revoked grant still answered")
	}
	// A grant given behind the API's back arrives with the next load.
	stored = []User{{ID: "plain", MatrixEditor: true}}
	if err := g.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, matrix, _ := g.CurrentGrants("plain"); !matrix {
		t.Fatal("reload missed a grant")
	}
	// A failed reload keeps the previous answer.
	fail = true
	if err := g.Load(context.Background()); err == nil {
		t.Fatal("want the load error")
	}
	if _, matrix, ok := g.CurrentGrants("plain"); !ok || !matrix {
		t.Fatal("a failed reload must not strip grants")
	}

	var nilCache *GrantCache
	if _, _, ok := nilCache.CurrentGrants("x"); ok {
		t.Fatal("nil cache knows nobody")
	}
}
