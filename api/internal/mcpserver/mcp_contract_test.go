package mcpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"
)

type listedTool struct {
	Name        string `json:"name"`
	InputSchema struct {
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	} `json:"inputSchema"`
}

// listTools asks the /mcp stack for tools/list, as a connector does.
func listTools(t *testing.T, tl *Tools) map[string]listedTool {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewReader(body))
	req = req.WithContext(callerCtx("ops@example.com", "Ops"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	NewMCPHandler(tl).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/list: %d %.300s", rec.Code, rec.Body.String())
	}
	raw := rec.Body.String()
	// Streamable HTTP may answer as an SSE event.
	if i := strings.Index(raw, "data: "); i >= 0 {
		raw = strings.TrimSpace(strings.SplitN(raw[i+len("data: "):], "\n", 2)[0])
	}
	var resp struct {
		Result struct {
			Tools []listedTool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("tools/list answer: %v: %.300s", err, raw)
	}
	out := map[string]listedTool{}
	for _, tool := range resp.Result.Tools {
		out[tool.Name] = tool
	}
	return out
}

func snake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// The work-task tools a connector sees, in full. A tool implemented on Tools
// but never registered with def(...) is invisible to every agent — that
// shipped once (escalate_work_task, resolve_escalation_work_task, 04.12), with
// unit tests green because they call the methods directly.
func TestWorkTaskToolsContract(t *testing.T) {
	tools := listTools(t, fixtureTools().WithTasks(workFixture()).WithTaskWriter(newFakeWriter(), nil).WithProjects(projectFixture()).WithProjectWriter(&fakeProjectWriter{}))

	want := []string{
		"list_work_tasks", "get_work_task",
		"create_work_task", "update_work_task", "move_work_task", "snooze_work_task", "respond_work_task",
		"comment_work_task", "checkin_work_task",
		"escalate_work_task", "resolve_escalation_work_task",
		"add_step_work_task", "update_step_work_task",
		"edit_comment_work_task", "delete_comment_work_task",
		"start_timer_work_task", "stop_timer_work_task", "log_time_work_task", "delete_time_entry_work_task",
	}
	if _, ok := tools["get_running_timer"]; !ok {
		t.Error("get_running_timer is not offered")
	}
	var got []string
	for name := range tools {
		if strings.HasSuffix(name, "_work_task") || strings.HasSuffix(name, "_work_tasks") {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("work-task tools offered:\n got %v\nwant %v", got, want)
	}

	// Every *WorkTask / *WorkTasks method of Tools is a tool of that name.
	typ := reflect.TypeOf(&Tools{})
	for i := 0; i < typ.NumMethod(); i++ {
		m := typ.Method(i).Name
		if !strings.HasSuffix(m, "WorkTask") && !strings.HasSuffix(m, "WorkTasks") {
			continue
		}
		if _, ok := tools[snake(m)]; !ok {
			t.Errorf("Tools.%s is not registered as %s", m, snake(m))
		}
	}

	// The arguments the tools are documented with reach the schema.
	for tool, props := range map[string][]string{
		"list_work_tasks":              {"lens", "status", "due", "tag", "search", "project", "escalated", "offset"},
		"get_work_task":                {"id"},
		"get_project":                  {"project"},
		"update_project":               {"project", "name", "description", "why", "successCriteria", "startDate", "endDate", "product", "links", "tags"},
		"create_work_task":             {"dependsOn"},
		"update_work_task":             {"dependsOn"},
		"escalate_work_task":           {"id", "level", "reason"},
		"resolve_escalation_work_task": {"id", "escalationId", "resolution", "deadline"},
		"stop_timer_work_task":         {"id", "comment", "discard"},
		"log_time_work_task":           {"id", "minutes", "startedAt", "comment"},
		"delete_time_entry_work_task":  {"id", "entryId"},
	} {
		for _, p := range props {
			if _, ok := tools[tool].InputSchema.Properties[p]; !ok {
				t.Errorf("%s: no %q in the input schema", tool, p)
			}
		}
	}
	for tool, req := range map[string][]string{
		"escalate_work_task":           {"id", "level", "reason"},
		"resolve_escalation_work_task": {"id", "resolution"},
		"log_time_work_task":           {"id", "minutes"},
		"delete_time_entry_work_task":  {"id", "entryId"},
	} {
		got := slices.Clone(tools[tool].InputSchema.Required)
		slices.Sort(got)
		slices.Sort(req)
		if !slices.Equal(got, req) {
			t.Errorf("%s required = %v, want %v", tool, got, req)
		}
	}
}
