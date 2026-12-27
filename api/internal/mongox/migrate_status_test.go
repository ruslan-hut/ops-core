package mongox

import (
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The status migration runs unconditionally on every boot, so its remap
// table must always target statuses the current model still recognises.
// If a future rename changes tasks.Transitions without updating
// statusRemap, this test fails before the migration can write an
// orphaned status into the DB.
func TestStatusRemap_TargetsAreValidStatuses(t *testing.T) {
	for from, to := range statusRemap {
		if _, ok := tasks.Transitions[to]; !ok {
			t.Errorf("statusRemap[%q] = %q, which is not a key of tasks.Transitions (not a valid current status)", from, to)
		}
	}
}

func TestStatusRemap_LegacyKeysAreNotCurrentStatuses(t *testing.T) {
	// A legacy key that is also a current status would mean the filter
	// re-touches already-migrated docs forever (breaking idempotency in
	// spirit). The four legacy names must be retired from the model.
	for from := range statusRemap {
		if _, ok := tasks.Transitions[from]; ok {
			t.Errorf("legacy status %q is still a valid current status — remap source must be retired", from)
		}
	}
}

func TestStatusRemap_CoversKnownLegacyNames(t *testing.T) {
	want := []string{"backlog", "ready", "review", "done"}
	for _, k := range want {
		if _, ok := statusRemap[k]; !ok {
			t.Errorf("statusRemap missing legacy status %q", k)
		}
	}
	if len(statusRemap) != len(want) {
		t.Errorf("statusRemap has %d entries, want %d", len(statusRemap), len(want))
	}
}
