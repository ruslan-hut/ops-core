package files

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestCanAttachToComment(t *testing.T) {
	task := tasks.Task{
		CreatedBy: "author@x", UnitID: "it", Visibility: "all",
		Responsible: []tasks.Person{{Email: "doer@x"}},
		Comments: []tasks.Comment{
			{ID: "mine", Author: "CFO@x"},
			{ID: "other", Author: "doer@x"},
		},
	}
	chief := &httpx.Claims{Email: "cfo@x", UnitID: "finance", Scope: []string{"finance"}}
	staff := &httpx.Claims{Email: "s@x", UnitID: "sales"}
	doer := &httpx.Claims{Email: "doer@x", UnitID: "it"}

	for _, tc := range []struct {
		name    string
		c       *httpx.Claims
		comment string
		want    bool
	}{
		{"a reading chief, own comment", chief, "mine", true},
		{"a reading chief, someone else's", chief, "other", false},
		{"a reading non-chief", staff, "other", false},
		{"the doer, any comment", doer, "mine", true},
		{"nobody", nil, "mine", false},
	} {
		if got := canAttachToComment(tc.c, task, tc.comment); got != tc.want {
			t.Errorf("%s: canAttachToComment = %v, want %v", tc.name, got, tc.want)
		}
	}
	task.Restricted = true
	if canAttachToComment(chief, task, "mine") {
		t.Error("a closed task stays closed to a chief")
	}
}
