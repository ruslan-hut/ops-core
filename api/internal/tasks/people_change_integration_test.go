package tasks

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// Who edits a task, in each status, through each kind of field: everyone on
// it but the watchers — author, doer, reviewer — and the chief or a team lead
// over its unit or over the doer's unit, up to and including review; a
// closed task only an admin. Each
// change lands in its log with the task's status and the editor's role.
func TestEditMatrix(t *testing.T) {
	repo := testRepo(t)
	org := orgWithHeads{
		// The doer sits in u2; the task is filed under u1.
		units: map[string]string{"a@x": "u2", "c@x": "u1", "qa@x": "u1", "w@x": "u1"},
		heads: map[string]string{"chief@x": "u1", "dchief@x": "u2"},
		known: map[string]bool{"u1": true, "u2": true},
	}
	UseOrg(org)
	t.Cleanup(func() { UseOrg(nil) })
	h := NewHandler(repo, nil, nil, nil, nil).WithOrgTree(fakeOrgTree{org})
	ctx := context.Background()
	now := time.Now().UTC()

	roles := map[string]struct {
		c    *httpx.Claims
		role string // logged as; "" = refused everywhere
	}{
		"author":    {&httpx.Claims{Email: "boss@x"}, auth.EditRoleAuthor},
		"doer":      {&httpx.Claims{Email: "a@x", UnitID: "u2"}, auth.EditRoleResponsible},
		"reviewer":  {&httpx.Claims{Email: "qa@x", UnitID: "u1"}, auth.EditRoleReviewer},
		"chief":     {&httpx.Claims{Email: "chief@x", Scope: []string{"u1"}}, auth.EditRoleChief},
		"lead":      {&httpx.Claims{Email: "lead@x", Lead: []string{"u1"}}, auth.EditRoleTeamLead},
		"doerChief": {&httpx.Claims{Email: "dchief@x", Scope: []string{"u2"}, Dept: []string{"u1", "u2"}}, auth.EditRoleChief},
		"doerLead":  {&httpx.Claims{Email: "dlead@x", Lead: []string{"u2"}, Dept: []string{"u1", "u2"}}, auth.EditRoleTeamLead},
		"admin":     {&httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}, auth.EditRoleAdmin},
		"watcher":   {&httpx.Claims{Email: "w@x", UnitID: "u1"}, ""},
		"stranger":  {&httpx.Claims{Email: "s@x", Scope: []string{"u9"}}, ""},
	}
	newDeadline := now.Add(96 * time.Hour).Truncate(time.Second)
	fields := map[string]string{
		"title":       `{"title":"renamed"}`,
		"deadline":    `{"deadline":"` + newDeadline.Format(time.RFC3339) + `"}`,
		"responsible": `{"responsible":[{"email":"c@x","name":"C"}]}`,
	}
	statuses := []string{StatusDraft, StatusAwaitingStart, StatusInProgress, StatusBlocked, StatusAwaitingReview, StatusClosed}

	for name, r := range roles {
		for _, status := range statuses {
			for field, body := range fields {
				id := "PC" + time.Now().Format("150405.000000000")
				deadline := now.Add(48 * time.Hour).Truncate(time.Second)
				task := Task{
					ID: id, Title: id, Status: status, CreatedBy: "boss@x", Deadline: &deadline,
					Responsible: []Person{{Email: "a@x"}}, Reviewer: &Person{Email: "qa@x"},
					Participants: []Person{{Email: "w@x"}}, UnitID: "u1",
					CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
				}
				if status == StatusBlocked {
					task.BlockedReason = "waiting"
				}
				if err := repo.Insert(ctx, task); err != nil {
					t.Fatal(err)
				}
				allowed := r.role != "" && (status != StatusClosed || name == "admin")
				want := http.StatusForbidden
				if allowed {
					want = http.StatusOK
				}
				if got := call(t, h.Patch, r.c, "PATCH", id, body); got != want {
					t.Errorf("%s / %s / %s: %d, want %d", name, status, field, got, want)
					continue
				}
				after, err := repo.Get(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				logged := len(after.FieldChanges) + len(after.DeadlineChanges) + len(after.PeopleChanges)
				if !allowed {
					if logged != 0 {
						t.Errorf("%s / %s / %s: refused, yet logged", name, status, field)
					}
					continue
				}
				if logged != 1 {
					t.Fatalf("%s / %s / %s: %d log rows", name, status, field, logged)
				}
				var gotStatus, gotRole, by string
				switch field {
				case "title":
					ch := after.FieldChanges[0]
					if ch.Field != FieldTitle || ch.From != id || ch.To != "renamed" {
						t.Errorf("%s / %s: field row %+v", name, status, ch)
					}
					gotStatus, gotRole, by = ch.Status, ch.Role, ch.By
				case "deadline":
					ch := after.DeadlineChanges[0]
					if !ch.To.Equal(newDeadline) || ch.From == nil || !ch.From.Equal(deadline) {
						t.Errorf("%s / %s: deadline row %+v", name, status, ch)
					}
					gotStatus, gotRole, by = ch.Status, ch.Role, ch.By
				case "responsible":
					ch := after.PeopleChanges[0]
					if ch.Field != PeopleResponsible || len(ch.Added) != 1 || len(ch.Removed) != 1 {
						t.Errorf("%s / %s: people row %+v", name, status, ch)
					}
					gotStatus, gotRole, by = ch.Status, ch.Role, ch.By
				}
				if gotStatus != status || gotRole != r.role || by != r.c.Email {
					t.Errorf("%s / %s / %s: stamped %q / %q by %q", name, status, field, gotStatus, gotRole, by)
				}
			}
		}
	}

	// The same list saved again is no change and no row; neither is a field
	// sent back as it was.
	id := "PCsame"
	if err := repo.Insert(ctx, Task{
		ID: id, Title: id, Status: StatusInProgress, CreatedBy: "boss@x", Responsible: []Person{{Email: "a@x"}},
		Participants: []Person{}, UnitID: "u1", CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
	}); err != nil {
		t.Fatal(err)
	}
	if got := call(t, h.Patch, roles["doer"].c, "PATCH", id, `{"responsible":[{"email":"a@x"}],"title":"PCsame","priority":"high"}`); got != http.StatusOK {
		t.Fatalf("saving the form unchanged: %d", got)
	}
	after, _ := repo.Get(ctx, id)
	if len(after.PeopleChanges) != 0 {
		t.Errorf("an unchanged list was logged: %+v", after.PeopleChanges)
	}
	if len(after.FieldChanges) != 1 || after.FieldChanges[0].Field != FieldPriority || after.FieldChanges[0].To != "high" {
		t.Errorf("only the priority moved: %+v", after.FieldChanges)
	}
}

// Every logged field is written with its before and after; the long texts are
// cut at FieldTextMax.
func TestFieldChangesEveryField(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	id := "FCall"
	if err := repo.Insert(ctx, Task{
		ID: id, Title: "t", Status: StatusInProgress, CreatedBy: "boss@x", Responsible: []Person{{Email: "a@x"}},
		Participants: []Person{}, Priority: "medium", Tags: []string{"a"},
		CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
	}); err != nil {
		t.Fatal(err)
	}
	long := ""
	for len([]rune(long)) < 700 {
		long += "довгий текст "
	}
	admin := &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}
	body := `{"title":"t2","description":"` + long + `","why":"w","successCriteria":"s","priority":"high",` +
		`"startDate":"2026-12-01T09:00:00Z","tags":["b","a"],"linkedBpId":"BP1","unitId":"u1","linkedProjectId":""}`
	if got := call(t, h.Patch, admin, "PATCH", id, body); got != http.StatusOK {
		t.Fatalf("patch: %d", got)
	}
	after, _ := repo.Get(ctx, id)
	got := map[string]FieldChange{}
	for _, ch := range after.FieldChanges {
		got[ch.Field] = ch
	}
	for field, to := range map[string]string{
		FieldTitle: "t2", FieldWhy: "w", FieldSuccessCriteria: "s", FieldPriority: "high",
		FieldStartDate: "2026-12-01T09:00:00Z", FieldTags: "b, a", FieldBP: "BP1", FieldUnit: "u1",
	} {
		if got[field].To != to || got[field].Role != auth.EditRoleAdmin || got[field].Status != StatusInProgress {
			t.Errorf("%s: %+v", field, got[field])
		}
	}
	if d := got[FieldDescription]; len([]rune(d.To)) != FieldTextMax {
		t.Errorf("description cut to %d runes", len([]rune(d.To)))
	}
	if _, ok := got[FieldProject]; ok {
		t.Error("no project before or after: no row")
	}
	if len(after.FieldChanges) != 9 {
		t.Errorf("%d rows", len(after.FieldChanges))
	}
}

// A bulk priority change is logged like a PATCH; a task already at that
// priority is neither changed nor logged.
func TestBulkPriorityLogs(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, id := range []string{"BPa", "BPb"} {
		pr := "medium"
		if id == "BPb" {
			pr = "high"
		}
		if err := repo.Insert(ctx, Task{
			ID: id, Title: id, Status: StatusInProgress, CreatedBy: "boss@x", Responsible: []Person{{Email: "a@x"}},
			Priority: pr, Participants: []Person{}, CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
		}); err != nil {
			t.Fatal(err)
		}
	}
	doer := &httpx.Claims{Email: "a@x"}
	if got := call(t, h.BulkPriority, doer, "POST", "", `{"ids":["BPa","BPb"],"priority":"high"}`); got != http.StatusOK {
		t.Fatalf("bulk: %d", got)
	}
	a, _ := repo.Get(ctx, "BPa")
	if a.Priority != "high" || len(a.FieldChanges) != 1 || a.FieldChanges[0].From != "medium" ||
		a.FieldChanges[0].Role != auth.EditRoleResponsible || a.FieldChanges[0].Status != StatusInProgress {
		t.Errorf("BPa: %s %+v", a.Priority, a.FieldChanges)
	}
	if b, _ := repo.Get(ctx, "BPb"); len(b.FieldChanges) != 0 {
		t.Errorf("BPb unchanged, yet logged: %+v", b.FieldChanges)
	}
}

// Taking a task off its job drops the job holders' rights on it: the author
// and the reviewer edit the task, but that takes whoever manages it.
func TestLeavingAJobTakesManage(t *testing.T) {
	repo := testRepo(t)
	h := NewHandler(repo, nil, nil, nil, nil)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := repo.Insert(ctx, Task{
		ID: "LJ1", Title: "part", Status: StatusInProgress, CreatedBy: "boss@x", Responsible: []Person{{Email: "a@x"}},
		Reviewer: &Person{Email: "qa@x"}, ParentID: "JOB", ParentLeads: []string{"holder@x"},
		Participants: []Person{}, CreatedAt: now, UpdatedAt: now, History: born(now), Comments: []Comment{},
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*httpx.Claims{{Email: "boss@x"}, {Email: "qa@x"}} {
		if got := call(t, h.Patch, c, "PATCH", "LJ1", `{"parentId":""}`); got != http.StatusForbidden {
			t.Errorf("%s re-rooted the part: %d", c.Email, got)
		}
		if got := call(t, h.Patch, c, "PATCH", "LJ1", `{"title":"renamed"}`); got != http.StatusOK {
			t.Errorf("%s edits the title: %d", c.Email, got)
		}
	}
	if got := call(t, h.Patch, &httpx.Claims{Email: "a@x"}, "PATCH", "LJ1", `{"parentId":""}`); got != http.StatusOK {
		t.Errorf("the doer manages the task and re-roots it: %d", got)
	}
}
