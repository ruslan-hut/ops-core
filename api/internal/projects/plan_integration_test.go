package projects_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/analytics"
	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// event is one broadcast as the hub would send it.
type event struct {
	typ, body string
	allow     func(*httpx.Claims) bool
}

type busSpy struct {
	mu     sync.Mutex
	events []event
}

func (b *busSpy) Broadcast(typ string, payload any) {
	b.BroadcastWhere(typ, payload, func(*httpx.Claims) bool { return true })
}

func (b *busSpy) BroadcastWhere(typ string, payload any, allow func(*httpx.Claims) bool) {
	raw, _ := json.Marshal(payload)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, event{typ, string(raw), allow})
}

func (b *busSpy) take() []event {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.events
	b.events = nil
	return out
}

type planEnv struct {
	t      *testing.T
	repo   *projects.Repo
	tasks  *tasks.Repo
	users  *auth.Repo
	bus    *busSpy
	routes http.Handler
}

// lead edits A, B and the closed S; outsider edits A and B and is outside S.
var (
	lead     = &httpx.Claims{Email: "lead@x"}
	outsider = &httpx.Claims{Email: "out@x"}
	reader   = &httpx.Claims{Email: "reader@x"}
	admin    = &httpx.Claims{Email: "root@x", SystemRole: auth.SysAdmin}
)

func newPlanEnv(t *testing.T) *planEnv {
	t.Helper()
	uri := os.Getenv("OPSCORE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("OPSCORE_TEST_MONGO_URI is not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db := client.Database(fmt.Sprintf("opscore_test_plan_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	if err := mongox.EnsureIndexes(ctx, db); err != nil {
		t.Fatal(err)
	}
	e := &planEnv{t: t, repo: projects.NewRepo(db), tasks: tasks.NewRepo(db), bus: &busSpy{}}
	e.users = auth.NewRepo(db)
	workload := analytics.NewHandler(analytics.NewService(e.tasks, nil), e.users)
	h := projects.NewHandler(e.repo, e.tasks, e.bus).WithWorkload(workload.WorkloadEmails, time.UTC)
	r := chi.NewRouter()
	h.RoutePlan(r)
	r.Get("/projects", h.List)
	r.Post("/projects", h.Create)
	r.Get("/projects/{id}", h.Get)
	r.Patch("/projects/{id}", h.Patch)
	r.Delete("/projects/{id}", h.Delete)
	e.routes = r

	both := []projects.Person{{Email: "lead@x"}, {Email: "out@x"}}
	e.project(projects.Project{ID: "A", Name: "Alpha", Responsible: both})
	e.project(projects.Project{ID: "B", Name: "Beta", Responsible: both})
	e.project(projects.Project{ID: "C", Name: "Gamma", Responsible: both})
	e.project(projects.Project{ID: "S", Name: "Hush", Responsible: both[:1], Restricted: true})
	e.task(tasks.Task{ID: "Topen", Visibility: auth.VisibilityAll, LinkedProjectID: ""})
	e.task(tasks.Task{ID: "Topen2", Visibility: auth.VisibilityAll})
	e.task(tasks.Task{ID: "Tshut", Restricted: true, CreatedBy: "lead@x"})
	return e
}

func (e *planEnv) project(p projects.Project) {
	e.t.Helper()
	p.Kind, p.Status, p.CreatedBy = projects.KindInitiative, projects.StatusActive, "author@x"
	p.CreatedAt, p.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	if err := e.repo.Insert(context.Background(), p); err != nil {
		e.t.Fatal(err)
	}
}

func (e *planEnv) task(x tasks.Task) {
	e.t.Helper()
	x.Title = x.ID
	if x.Status == "" {
		x.Status = tasks.StatusInProgress
	}
	x.CreatedAt, x.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	if err := e.tasks.Insert(context.Background(), x); err != nil {
		e.t.Fatal(err)
	}
}

func (e *planEnv) call(c *httpx.Claims, method, path, body string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(httpx.WithClaims(req.Context(), c))
	rec := httptest.NewRecorder()
	e.routes.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// want calls and checks the status and, for an error, its code.
func (e *planEnv) want(c *httpx.Claims, method, path, body string, code int, errCode string) string {
	e.t.Helper()
	got, out := e.call(c, method, path, body)
	if got != code || (errCode != "" && !strings.Contains(out, `"`+errCode+`"`)) {
		e.t.Fatalf("%s %s %s as %s = %d %s, want %d %s", method, path, body, c.Email, got, out, code, errCode)
	}
	return out
}

func decode[T any](t *testing.T, raw string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("%v in %s", err, raw)
	}
	return v
}

// create posts and returns the new record's id.
func (e *planEnv) create(c *httpx.Claims, path, body string) string {
	e.t.Helper()
	return decode[struct{ ID string }](e.t, e.want(c, "POST", path, body, 201, "")).ID
}

type mapView struct {
	Projects []struct {
		ID         string
		Milestones []struct {
			ID, Title   string
			TaskIDs     []string
			HiddenTasks int
		}
		Summary struct {
			Total, Done, Overdue, Blocked int
			CompletionPct                 float64
			NearestDeadline               *time.Time
		}
	}
	Relations []struct{ ID, From, To, FromMilestoneID, ToMilestoneID string }
	Decisions []struct {
		ID, Title, Status, SupersededBy, ReviewedBy string
		ProjectIDs, TaskIDs                         []string
		HiddenTasks                                 int
		ReviewedAt                                  *time.Time
	}
}

func (e *planEnv) readMap(c *httpx.Claims) (mapView, string) {
	e.t.Helper()
	raw := e.want(c, "GET", "/projects/map", "", 200, "")
	return decode[mapView](e.t, raw), raw
}

func TestProjectPlanFields(t *testing.T) {
	e := newPlanEnv(t)
	e.want(lead, "PATCH", "/projects/A", `{"mode":"sleeping"}`, 400, "invalid_mode")
	e.want(lead, "PATCH", "/projects/A", `{"retireOn":"2027-03-01"}`, 422, "retire_date_without_mode")
	e.want(lead, "PATCH", "/projects/A", `{"mode":"focus","retireOn":"2027-03-01"}`, 422, "retire_date_without_mode")
	e.want(lead, "PATCH", "/projects/A", `{"direction":"`+strings.Repeat("ї", 61)+`"}`, 422, "direction_too_long")
	e.want(lead, "PATCH", "/projects/A", `{"milestones":[]}`, 400, "invalid_json")
	e.want(reader, "PATCH", "/projects/A", `{"mode":"focus"}`, 403, "forbidden")

	e.want(lead, "PATCH", "/projects/A", `{"direction":"`+strings.Repeat("ї", 60)+`","mode":"retiring","retireOn":"2027-03-01"}`, 200, "")
	if out := e.want(lead, "PATCH", "/projects/A", `{"name":"Alpha 2"}`, 200, ""); !strings.Contains(out, `"retireOn":"2027-03-01`) {
		t.Errorf("an unrelated patch lost the date: %s", out)
	}
	if out := e.want(lead, "PATCH", "/projects/A", `{"mode":"paused","direction":""}`, 200, ""); strings.Contains(out, "retireOn") || strings.Contains(out, "direction") {
		t.Errorf("leaving the mode kept the date, or the direction stayed: %s", out)
	}
	out := e.want(lead, "POST", "/projects", `{"name":"New","slug":"new","direction":"Sales","mode":"retiring","retireOn":"2027-04-01"}`, 201, "")
	if !strings.Contains(out, `"direction":"Sales"`) || !strings.Contains(out, `"retireOn":"2027-04-01`) {
		t.Errorf("create: %s", out)
	}
}

func TestMilestoneTasks(t *testing.T) {
	e := newPlanEnv(t)
	const at = `"title":"Beta out","date":"2027-02-01"`
	e.want(outsider, "POST", "/projects/S/milestones", `{`+at+`}`, 404, "not_found")
	e.want(reader, "POST", "/projects/A/milestones", `{`+at+`}`, 403, "forbidden")
	e.want(lead, "POST", "/projects/A/milestones", `{"title":" ","date":"2027-02-01"}`, 422, "missing_title")
	e.want(lead, "POST", "/projects/A/milestones", `{"title":"x"}`, 422, "invalid_date")
	missing := e.want(outsider, "POST", "/projects/A/milestones", `{`+at+`,"taskIds":["Tnone"]}`, 422, "invalid_task")
	if hidden := e.want(outsider, "POST", "/projects/A/milestones", `{`+at+`,"taskIds":["Tshut"]}`, 422, "invalid_task"); hidden != missing {
		t.Errorf("a hidden task answers %s, a missing one %s", hidden, missing)
	}
	e.bus.take()
	id := e.create(lead, "/projects/A/milestones", `{`+at+`,"taskIds":["Topen","Tshut"]}`)
	for _, ev := range e.bus.take() {
		if strings.Contains(ev.body, "Tshut") || strings.Contains(ev.body, "Topen") || strings.Contains(ev.body, "hiddenTasks") {
			t.Errorf("event %s carries tasks: %s", ev.typ, ev.body)
		}
	}

	// Every read of the project is cut to the caller.
	for _, path := range []string{"/projects", "/projects/A", "/projects/map"} {
		out := e.want(outsider, "GET", path, "", 200, "")
		if strings.Contains(out, "Tshut") || !strings.Contains(out, `"hiddenTasks":1`) || !strings.Contains(out, `"taskIds":["Topen"]`) {
			t.Errorf("%s to someone outside the task: %s", path, out)
		}
	}
	if out := e.want(outsider, "PATCH", "/projects/A", `{"name":"Alpha"}`, 200, ""); strings.Contains(out, "Tshut") || !strings.Contains(out, `"hiddenTasks":1`) {
		t.Errorf("patch answer: %s", out)
	}

	// Replacing the list keeps what its editor can't see.
	path := "/projects/A/milestones/" + id
	e.want(outsider, "PATCH", path, `{"taskIds":["Topen2"]}`, 200, "")
	if out := e.want(lead, "GET", "/projects/A", "", 200, ""); !strings.Contains(out, `"taskIds":["Topen2","Tshut"]`) {
		t.Errorf("after the outsider's edit: %s", out)
	}
	// A purged task leaves no trace.
	if _, err := e.tasks.Purge(context.Background(), []string{"Tshut"}); err != nil {
		t.Fatal(err)
	}
	if out := e.want(outsider, "PATCH", path, `{"doneAt":"2027-02-02"}`, 200, ""); strings.Contains(out, "hiddenTasks") || !strings.Contains(out, `"doneAt":"2027-02-02`) {
		t.Errorf("with a purged task: %s", out)
	}
	if out := e.want(lead, "PATCH", path, `{"doneAt":"","taskIds":[]}`, 200, ""); strings.Contains(out, "doneAt") || strings.Contains(out, "taskIds") {
		t.Errorf("reopened and emptied: %s", out)
	}
	e.want(lead, "PATCH", "/projects/B/milestones/"+id, `{"title":"x"}`, 404, "not_found")
	e.want(lead, "PATCH", path, `{}`, 400, "empty_patch")
	e.want(lead, "DELETE", path, "", 204, "")
	e.want(lead, "DELETE", path, "", 404, "not_found")
}

func TestMilestonesInParallel(t *testing.T) {
	e := newPlanEnv(t)
	first := e.create(lead, "/projects/A/milestones", `{"title":"one","date":"2027-02-01"}`)
	second := e.create(lead, "/projects/A/milestones", `{"title":"two","date":"2027-02-02"}`)

	var wg sync.WaitGroup
	codes := make([]int, 40)
	for i := range codes {
		wg.Go(func() {
			codes[i], _ = e.call(lead, "POST", "/projects/A/milestones", fmt.Sprintf(`{"title":"m%d","date":"2027-03-01"}`, i))
		})
	}
	for _, x := range [][2]string{{first, "one!"}, {second, "two!"}} {
		wg.Go(func() { e.call(lead, "PATCH", "/projects/A/milestones/"+x[0], `{"title":"`+x[1]+`"}`) })
	}
	wg.Wait()

	added := 0
	for _, code := range codes {
		switch code {
		case 201:
			added++
		case 422:
		default:
			t.Errorf("add answered %d", code)
		}
	}
	p, err := e.repo.Get(context.Background(), "A")
	if err != nil {
		t.Fatal(err)
	}
	if added != 28 || len(p.Milestones) != 30 {
		t.Errorf("added %d, stored %d; want 28 and 30", added, len(p.Milestones))
	}
	var titles []string
	for _, m := range p.Milestones {
		titles = append(titles, m.Title)
	}
	if !slices.Contains(titles, "one!") || !slices.Contains(titles, "two!") {
		t.Errorf("parallel edits overwrote each other: %v", titles)
	}
	e.want(lead, "POST", "/projects/A/milestones", `{"title":"x","date":"2027-03-01"}`, 422, "too_many_milestones")
}

func TestRelations(t *testing.T) {
	e := newPlanEnv(t)
	rel := func(from, to, typ string) string {
		return fmt.Sprintf(`{"from":%q,"to":%q,"type":%q,"note":"because"}`, from, to, typ)
	}
	const path = "/projects/relations"
	missing := e.want(outsider, "POST", path, rel("A", "none", "affects"), 422, "invalid_project")
	for _, body := range []string{rel("A", "S", "affects"), rel("S", "A", "affects"), rel("S", "S", "affects")} {
		if got := e.want(outsider, "POST", path, body, 422, "invalid_project"); got != missing {
			t.Errorf("a closed project answers %s, a missing one %s", got, missing)
		}
	}
	e.want(reader, "POST", path, rel("A", "B", "affects"), 403, "forbidden")
	e.want(lead, "POST", path, rel("A", "A", "affects"), 422, "relation_self")
	e.want(lead, "POST", path, rel("A", "B", "likes"), 400, "invalid_relation_type")
	e.want(lead, "POST", path, `{"from":"A","to":"B","type":"affects","note":" "}`, 422, "missing_note")

	e.bus.take()
	ab := e.create(lead, path, rel("A", "B", "depends_on"))
	if evs := e.bus.take(); len(evs) != 1 || evs[0].typ != projects.EventProjectMap || evs[0].body != "null" {
		t.Errorf("events = %+v", evs)
	}
	e.want(lead, "POST", path, rel("A", "B", "depends_on"), 409, "relation_exists")
	e.want(lead, "POST", path, rel("B", "A", "depends_on"), 422, "relation_cycle")
	ba := e.create(lead, path, rel("B", "A", "affects"))
	e.want(lead, "PATCH", path+"/"+ba, `{"type":"depends_on"}`, 422, "relation_cycle")
	e.want(reader, "PATCH", path+"/"+ba, `{"note":"x"}`, 403, "forbidden")

	// B → S → C: the outsider closes a loop through a project they can't see.
	bs := e.create(lead, path, rel("B", "S", "depends_on"))
	sc := e.create(lead, path, rel("S", "C", "depends_on"))
	out := e.want(outsider, "POST", path, rel("C", "A", "depends_on"), 422, "relation_cycle")
	if strings.Contains(out, "Hush") || strings.Contains(out, `"S"`) {
		t.Errorf("the cycle names the closed project: %s", out)
	}
	for _, id := range []string{bs, sc} {
		e.want(outsider, "PATCH", path+"/"+id, `{"note":"x"}`, 404, "not_found")
		e.want(outsider, "DELETE", path+"/"+id, "", 404, "not_found")
	}

	// Milestones belong to their own side and come off with the milestone.
	ms := e.create(lead, "/projects/A/milestones", `{"title":"m","date":"2027-02-01"}`)
	e.want(lead, "PATCH", path+"/"+ab, `{"toMilestoneId":"`+ms+`"}`, 422, "invalid_milestone")
	e.want(lead, "PATCH", path+"/"+ab, `{"fromMilestoneId":"`+ms+`"}`, 200, "")
	e.want(lead, "DELETE", "/projects/A/milestones/"+ms, "", 204, "")
	m, raw := e.readMap(outsider)
	if len(m.Relations) != 2 || strings.Contains(raw, ms) {
		t.Errorf("relations after the milestone went: %s", raw)
	}
	e.want(lead, "DELETE", path+"/"+ab, "", 204, "")
	e.want(lead, "DELETE", path+"/"+ab, "", 404, "not_found")
}

func TestDecisions(t *testing.T) {
	e := newPlanEnv(t)
	const path = "/projects/decisions"
	body := func(ids string) string {
		return `{"title":"One API","date":"2027-01-10","projectIds":[` + ids + `]}`
	}
	missing := e.want(outsider, "POST", path, body(`"A","none"`), 422, "invalid_project")
	if got := e.want(outsider, "POST", path, body(`"A","S"`), 422, "invalid_project"); got != missing {
		t.Errorf("a closed project answers %s, a missing one %s", got, missing)
	}
	e.want(reader, "POST", path, body(`"A"`), 403, "forbidden")
	e.want(lead, "POST", path, body(``), 422, "missing_projects")
	e.want(lead, "POST", path, `{"projectIds":["A"],"date":"2027-01-10"}`, 422, "missing_title")
	e.want(lead, "POST", path, `{"projectIds":["A"],"title":"x"}`, 422, "invalid_date")

	d1 := e.create(lead, path, `{"title":"One API","date":"2027-01-10","projectIds":["A","B"],"taskIds":["Topen","Tshut"]}`)
	e.want(reader, "PATCH", path+"/"+d1, `{"title":"x"}`, 403, "forbidden")

	reviewed := func(c *httpx.Claims, patch string, want bool) {
		t.Helper()
		out := e.want(c, "PATCH", path+"/"+d1, patch, 200, "")
		if strings.Contains(out, "reviewedAt") != want {
			t.Errorf("after %s: %s", patch, out)
		}
	}
	reviewed(outsider, `{"reviewed":true}`, true)
	reviewed(outsider, `{"taskIds":["Topen"],"projectIds":["B","A"],"date":"2027-01-11"}`, true) // nothing it covers moved
	reviewed(outsider, `{"taskIds":["Topen2"]}`, false)
	if out := e.want(lead, "GET", "/projects/map", "", 200, ""); !strings.Contains(out, `"taskIds":["Topen2","Tshut"]`) {
		t.Errorf("the hidden task is gone: %s", out)
	}
	reviewed(lead, `{"text":"why","reviewed":true}`, true)
	reviewed(lead, `{"text":"why not"}`, false)
	reviewed(lead, `{"reviewed":true}`, true)
	reviewed(lead, `{"projectIds":["A"]}`, false)

	// Superseding: no self, no loop, no hidden successor.
	d2 := e.create(lead, path, body(`"A"`))
	closed := e.create(lead, path, body(`"A","S"`))
	e.want(lead, "PATCH", path+"/"+d1, `{"supersededBy":"`+d1+`"}`, 422, "decision_self")
	gone := e.want(outsider, "PATCH", path+"/"+d1, `{"supersededBy":"none"}`, 422, "invalid_decision")
	if got := e.want(outsider, "PATCH", path+"/"+d1, `{"supersededBy":"`+closed+`"}`, 422, "invalid_decision"); got != gone {
		t.Errorf("a hidden decision answers %s, a missing one %s", got, gone)
	}
	if out := e.want(lead, "PATCH", path+"/"+d1, `{"supersededBy":"`+d2+`"}`, 200, ""); !strings.Contains(out, `"status":"superseded"`) {
		t.Errorf("superseded: %s", out)
	}
	e.want(lead, "PATCH", path+"/"+d2, `{"supersededBy":"`+d1+`"}`, 422, "decision_cycle")
	e.want(lead, "PATCH", path+"/"+d2, `{"supersededBy":"`+closed+`"}`, 200, "")
	m, raw := e.readMap(outsider)
	if strings.Contains(raw, closed) || len(m.Decisions) != 2 {
		t.Errorf("the outsider's map: %s", raw)
	}
	e.want(outsider, "PATCH", path+"/"+closed, `{"title":"x"}`, 404, "not_found")
	e.want(outsider, "DELETE", path+"/"+closed, "", 404, "not_found")
	e.want(lead, "DELETE", path+"/"+closed, "", 204, "")
	m, _ = e.readMap(lead)
	for _, d := range m.Decisions {
		if d.ID == d2 && d.Status != "active" {
			t.Errorf("the successor is deleted and the decision is still %s", d.Status)
		}
	}
}

// Closing an open project takes its part of the map away from everyone outside
// at once, and opening it gives it back.
func TestMapFollowsAccess(t *testing.T) {
	e := newPlanEnv(t)
	ms := e.create(lead, "/projects/B/milestones", `{"title":"Launch-B","date":"2027-02-01"}`)
	rel := e.create(lead, "/projects/relations", `{"from":"A","to":"B","type":"affects","note":"reason-AB","toMilestoneId":"`+ms+`"}`)
	dec := e.create(lead, "/projects/decisions", `{"title":"decision-AB","date":"2027-01-10","projectIds":["A","B"]}`)
	traces := []string{"Beta", "Launch-B", "reason-AB", "decision-AB", ms, rel, dec}

	if _, raw := e.readMap(reader); !strings.Contains(raw, rel) || !strings.Contains(raw, dec) || strings.Contains(raw, "Hush") {
		t.Fatalf("before closing: %s", raw)
	}
	e.want(lead, "PATCH", "/projects/B", `{"restricted":true,"responsible":[{"email":"lead@x"}]}`, 200, "")
	for _, c := range []*httpx.Claims{reader, outsider} {
		_, raw := e.readMap(c)
		list := e.want(c, "GET", "/projects", "", 200, "")
		for _, s := range traces {
			if strings.Contains(raw, s) || strings.Contains(list, s) {
				t.Errorf("%s still reads %q after closing", c.Email, s)
			}
		}
		e.want(c, "PATCH", "/projects/relations/"+rel, `{"note":"x"}`, 404, "not_found")
		e.want(c, "PATCH", "/projects/decisions/"+dec, `{"title":"x"}`, 404, "not_found")
		e.want(c, "PATCH", "/projects/B/milestones/"+ms, `{"title":"x"}`, 404, "not_found")
	}
	for _, c := range []*httpx.Claims{lead, admin} {
		if _, raw := e.readMap(c); !strings.Contains(raw, rel) || !strings.Contains(raw, dec) {
			t.Errorf("%s lost the map: %s", c.Email, raw)
		}
	}
	e.want(lead, "PATCH", "/projects/B", `{"restricted":false}`, 200, "")
	if _, raw := e.readMap(reader); !strings.Contains(raw, rel) || !strings.Contains(raw, dec) {
		t.Errorf("after opening again: %s", raw)
	}
}

func TestDeleteProjectCleansMap(t *testing.T) {
	e := newPlanEnv(t)
	e.create(lead, "/projects/relations", `{"from":"A","to":"B","type":"affects","note":"n"}`)
	e.create(lead, "/projects/relations", `{"from":"B","to":"C","type":"affects","note":"n"}`)
	ac := e.create(lead, "/projects/relations", `{"from":"A","to":"C","type":"affects","note":"n"}`)
	dec := func(title, ids string) string {
		return e.create(lead, "/projects/decisions", `{"title":"`+title+`","date":"2027-01-10","projectIds":[`+ids+`]}`)
	}
	only, both, secret := dec("only", `"B"`), dec("both", `"A","B"`), dec("secret", `"A","S"`)
	old, shared := dec("old", `"A"`), dec("shared", `"A","B"`)
	for _, id := range []string{old, shared} {
		e.want(lead, "PATCH", "/projects/decisions/"+id, `{"supersededBy":"`+only+`"}`, 200, "")
	}

	e.want(lead, "DELETE", "/projects/B", "", 204, "")
	m, raw := e.readMap(lead)
	if len(m.Relations) != 1 || m.Relations[0].ID != ac {
		t.Errorf("relations left: %+v", m.Relations)
	}
	if strings.Contains(raw, only) || strings.Contains(raw, `"B"`) || !strings.Contains(raw, both) {
		t.Errorf("decisions left: %s", raw)
	}
	for _, d := range m.Decisions {
		if (d.ID == old || d.ID == shared) && d.Status != "active" {
			t.Errorf("superseded by a decision that went with its project: %+v", d)
		}
	}

	// Deleting a closed project doesn't open what was decided about it.
	e.want(lead, "DELETE", "/projects/S", "", 204, "")
	if _, raw := e.readMap(outsider); strings.Contains(raw, secret) || !strings.Contains(raw, both) {
		t.Errorf("the outsider's map: %s", raw)
	}
	if _, raw := e.readMap(lead); !strings.Contains(raw, secret) {
		t.Errorf("its circle lost the decision: %s", raw)
	}
}

func TestMapSummary(t *testing.T) {
	e := newPlanEnv(t)
	past, future := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond), time.Now().UTC().Add(time.Hour)
	for i, x := range []tasks.Task{
		{Status: tasks.StatusClosed}, {Status: tasks.StatusBlocked, Deadline: &future}, {Deadline: &past},
		{Status: tasks.StatusAwaitingReview, Deadline: &past}, {Restricted: true, CreatedBy: "other@x"},
	} {
		x.ID, x.LinkedProjectID = fmt.Sprintf("Ta%d", i), "A"
		x.ProjectVisibility = auth.VisibilityAll
		e.task(x)
	}
	e.want(lead, "PATCH", "/projects/C", `{"status":"archived"}`, 200, "")
	m, _ := e.readMap(reader)
	var ids []string
	for _, p := range m.Projects {
		ids = append(ids, p.ID)
		if s := p.Summary; p.ID == "A" && (s.Total != 4 || s.Done != 1 || s.Blocked != 1 || s.Overdue != 1 ||
			s.CompletionPct != 0.25 || s.NearestDeadline == nil || !s.NearestDeadline.Equal(past)) {
			t.Errorf("summary = %+v", s)
		}
	}
	if !slices.Equal(ids, []string{"A", "B"}) {
		t.Errorf("projects = %v", ids)
	}
	one := decode[struct {
		Summary struct{ Total, Overdue int }
	}](t, e.want(reader, "GET", "/projects/A", "", 200, ""))
	if one.Summary.Total != 4 || one.Summary.Overdue != 1 {
		t.Errorf("the card counts otherwise: %+v", one)
	}
}
