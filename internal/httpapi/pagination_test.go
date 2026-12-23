package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"agent-ssh-proxy/internal/core"
)

func addTestTask(t *testing.T, s *Server, id, hostID, terminalID, status, createdAt string) {
	t.Helper()
	task := core.Task{
		ID:         id,
		HostID:     hostID,
		TerminalID: terminalID,
		Command:    "echo " + id,
		Status:     status,
		CreatedAt:  createdAt,
	}
	if created, _, err := s.store.CreateTask(context.Background(), &task); err != nil || !created {
		t.Fatalf("create task %s: created=%v err=%v", id, created, err)
	}
}

func addTestTerminal(t *testing.T, s *Server, id, status, createdAt string) {
	t.Helper()
	term := core.Terminal{
		ID:           id,
		HostID:       "host_1",
		ProfileID:    "prof_1",
		Title:        id,
		Status:       status,
		CreatedAt:    createdAt,
		LastActivity: createdAt,
	}
	if err := s.store.CreateTerminal(context.Background(), &term); err != nil {
		t.Fatalf("create terminal %s: %v", id, err)
	}
}

func addTestAudit(t *testing.T, s *Server, hostID string) {
	t.Helper()
	var host *string
	if hostID != "" {
		h := hostID
		host = &h
	}
	e := core.AuditEntry{Type: "test.event", ActorID: "tester", HostID: host, Message: "entry"}
	if err := s.store.AddAudit(context.Background(), &e); err != nil {
		t.Fatalf("add audit: %v", err)
	}
}

func decodeTasks(t *testing.T, body []byte) []core.Task {
	t.Helper()
	var tasks []core.Task
	if err := json.Unmarshal(body, &tasks); err != nil {
		t.Fatalf("decode tasks: %v (%s)", err, body)
	}
	return tasks
}

func decodeTerminals(t *testing.T, body []byte) []core.Terminal {
	t.Helper()
	var terms []core.Terminal
	if err := json.Unmarshal(body, &terms); err != nil {
		t.Fatalf("decode terminals: %v (%s)", err, body)
	}
	return terms
}

func idsOfTasks(tasks []core.Task) []string {
	out := make([]string, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, task.ID)
	}
	return out
}

func idsOfTerminals(terms []core.Terminal) []string {
	out := make([]string, 0, len(terms))
	for _, term := range terms {
		out = append(out, term.ID)
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func checkErrCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if body.Code != code {
		t.Fatalf("code = %q, want %q (body %s)", body.Code, code, rec.Body.String())
	}
}

func TestTasksListPaginationAPI(t *testing.T) {
	s := newTestServer(t)
	addTestTask(t, s, "task_a", "host_1", "term_1", core.TaskSucceeded, "2026-01-01T00:00:01Z")
	addTestTask(t, s, "task_b", "host_1", "term_1", core.TaskFailed, "2026-01-01T00:00:02Z")
	addTestTask(t, s, "task_c", "host_2", "term_2", core.TaskSucceeded, "2026-01-01T00:00:03Z")
	addTestTask(t, s, "task_d", "host_1", "term_1", core.TaskSucceeded, "2026-01-01T00:00:04Z")
	addTestTask(t, s, "task_e", "host_2", "term_2", core.TaskFailed, "2026-01-01T00:00:05Z")

	// Walk all pages with limit=2; no duplicates and no gaps.
	var got []string
	path := "/api/tasks?limit=2"
	for i := 0; i < 5; i++ {
		rec := s.do(t, request{method: "GET", path: path})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d: %s", path, rec.Code, rec.Body.String())
		}
		page := decodeTasks(t, rec.Body.Bytes())
		if len(page) == 0 {
			break
		}
		got = append(got, idsOfTasks(page)...)
		last := page[len(page)-1]
		path = "/api/tasks?limit=2&before=" + last.ID
	}
	want := []string{"task_e", "task_d", "task_c", "task_b", "task_a"}
	if !sameStrings(got, want) {
		t.Fatalf("paged tasks = %v, want %v", got, want)
	}

	// Filter combined with a cursor that does not match the filter: the
	// cursor task defines the position only.
	rec := s.do(t, request{method: "GET", path: "/api/tasks?host_id=host_1&before=task_e&limit=2"})
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered page status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := idsOfTasks(decodeTasks(t, rec.Body.Bytes())); !sameStrings(got, []string{"task_d", "task_b"}) {
		t.Fatalf("host-filtered page = %v, want [task_d task_b]", got)
	}
	rec = s.do(t, request{method: "GET", path: "/api/tasks?host_id=host_1&status=succeeded&before=task_d"})
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered status page status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := idsOfTasks(decodeTasks(t, rec.Body.Bytes())); !sameStrings(got, []string{"task_a"}) {
		t.Fatalf("host+status page = %v, want [task_a]", got)
	}

	// Invalid limit.
	for _, limit := range []string{"0", "-1", "abc"} {
		rec = s.do(t, request{method: "GET", path: "/api/tasks?limit=" + limit})
		checkErrCode(t, rec, http.StatusBadRequest, "invalid_limit")
	}

	// Invalid cursor.
	rec = s.do(t, request{method: "GET", path: "/api/tasks?before=task_missing"})
	checkErrCode(t, rec, http.StatusBadRequest, "invalid_cursor")

	// Cursor pointing at an existing task yields an empty page when nothing
	// is older.
	rec = s.do(t, request{method: "GET", path: "/api/tasks?before=task_a"})
	if rec.Code != http.StatusOK || len(decodeTasks(t, rec.Body.Bytes())) != 0 {
		t.Fatalf("before oldest status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestTasksListLimitIsClamped(t *testing.T) {
	s := newTestServer(t)
	const total = 1005
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("task_%04d", i)
		addTestTask(t, s, id, "host_clamp", "term_1", core.TaskSucceeded, "2026-01-01T00:00:00Z")
	}
	rec := s.do(t, request{method: "GET", path: "/api/tasks?host_id=host_clamp&limit=5000"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := len(decodeTasks(t, rec.Body.Bytes())); got != 1000 {
		t.Fatalf("clamped limit returned %d tasks, want 1000", got)
	}
}

func TestTaskSummaryAPI(t *testing.T) {
	s := newTestServer(t)
	now := time.Now().UTC()
	recent := core.FormatTime(now.Add(-1 * time.Hour))
	old := core.FormatTime(now.Add(-25 * time.Hour))

	addTestTask(t, s, "task_q", "h", "t", core.TaskQueued, recent)
	addTestTask(t, s, "task_ev", "h", "t", core.TaskEvaluating, recent)
	addTestTask(t, s, "task_aw", "h", "t", core.TaskAwaitingApproval, recent)
	addTestTask(t, s, "task_run", "h", "t", core.TaskRunning, recent)
	addTestTask(t, s, "task_fail", "h", "t", core.TaskFailed, recent)
	addTestTask(t, s, "task_rej_old", "h", "t", core.TaskRejected, old)
	addTestTask(t, s, "task_unknown", "h", "t", core.TaskUnknown, recent)
	addTestTask(t, s, "task_ok", "h", "t", core.TaskSucceeded, recent)

	rec := s.do(t, request{method: "GET", path: "/api/tasks/summary"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]int
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode summary: %v (%s)", err, rec.Body.String())
	}
	if len(raw) != 3 {
		t.Fatalf("summary keys = %v, want exactly active, awaiting_approval, abnormal_24h", raw)
	}
	var summary core.TaskSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("decode summary struct: %v", err)
	}
	want := core.TaskSummary{Active: 4, AwaitingApproval: 1, Abnormal24h: 2}
	if summary != want {
		t.Fatalf("summary = %+v, want %+v", summary, want)
	}

	// The summary route requires authentication like every /api route.
	rec = s.do(t, request{method: "GET", path: "/api/tasks/summary", token: "-"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated summary status = %d, want 401", rec.Code)
	}
}

func TestAuditPaginationAPI(t *testing.T) {
	s := newTestServer(t)
	for i := 0; i < 5; i++ {
		hostID := "host_1"
		if i == 0 {
			hostID = "host_2"
		}
		addTestAudit(t, s, hostID)
	}

	rec := s.do(t, request{method: "GET", path: "/api/audit?limit=2"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var first []core.AuditEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode audit: %v", err)
	}
	if len(first) != 2 || first[0].ID != 5 || first[1].ID != 4 {
		t.Fatalf("first page = %+v, want ids [5 4]", first)
	}

	rec = s.do(t, request{method: "GET", path: "/api/audit?limit=2&before_id=4"})
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode audit page 2: %v", err)
	}
	if len(first) != 2 || first[0].ID != 3 || first[1].ID != 2 {
		t.Fatalf("second page = %+v, want ids [3 2]", first)
	}

	rec = s.do(t, request{method: "GET", path: "/api/audit?before_id=2"})
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode audit page 3: %v", err)
	}
	if len(first) != 1 || first[0].ID != 1 {
		t.Fatalf("third page = %+v, want id [1]", first)
	}

	// host_id keeps working together with before_id.
	rec = s.do(t, request{method: "GET", path: "/api/audit?host_id=host_1&before_id=4"})
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode filtered audit: %v", err)
	}
	if len(first) != 2 || first[0].ID != 3 || first[1].ID != 2 {
		t.Fatalf("filtered page = %+v, want ids [3 2]", first)
	}

	for _, raw := range []string{"0", "-1", "abc", "1.5"} {
		rec = s.do(t, request{method: "GET", path: "/api/audit?before_id=" + raw})
		checkErrCode(t, rec, http.StatusBadRequest, "invalid_cursor")
	}
}

func TestTerminalsListPaginationAPI(t *testing.T) {
	s := newTestServer(t)
	addTestTerminal(t, s, "term_1", core.TerminalClosed, "2026-01-01T00:00:01Z")
	addTestTerminal(t, s, "term_2", core.TerminalIdle, "2026-01-01T00:00:02Z")
	addTestTerminal(t, s, "term_3", core.TerminalClosed, "2026-01-01T00:00:03Z")
	addTestTerminal(t, s, "term_4", core.TerminalRunning, "2026-01-01T00:00:04Z")

	get := func(path string) []core.Terminal {
		t.Helper()
		rec := s.do(t, request{method: "GET", path: path})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d: %s", path, rec.Code, rec.Body.String())
		}
		return decodeTerminals(t, rec.Body.Bytes())
	}

	if got := idsOfTerminals(get("/api/terminals")); !sameStrings(got, []string{"term_4", "term_3", "term_2", "term_1"}) {
		t.Fatalf("default list = %v, want newest first with all scopes", got)
	}
	if got := idsOfTerminals(get("/api/terminals?scope=all")); !sameStrings(got, []string{"term_4", "term_3", "term_2", "term_1"}) {
		t.Fatalf("scope=all = %v", got)
	}
	if got := idsOfTerminals(get("/api/terminals?scope=open")); !sameStrings(got, []string{"term_4", "term_2"}) {
		t.Fatalf("scope=open = %v, want [term_4 term_2]", got)
	}
	if got := idsOfTerminals(get("/api/terminals?scope=closed")); !sameStrings(got, []string{"term_3", "term_1"}) {
		t.Fatalf("scope=closed = %v, want [term_3 term_1]", got)
	}

	// Limit and cursor pagination.
	if got := idsOfTerminals(get("/api/terminals?limit=2")); !sameStrings(got, []string{"term_4", "term_3"}) {
		t.Fatalf("page 1 = %v, want [term_4 term_3]", got)
	}
	if got := idsOfTerminals(get("/api/terminals?limit=2&before=term_3")); !sameStrings(got, []string{"term_2", "term_1"}) {
		t.Fatalf("page 2 = %v, want [term_2 term_1]", got)
	}
	// A closed cursor still positions an open-scope page.
	if got := idsOfTerminals(get("/api/terminals?scope=open&before=term_3")); !sameStrings(got, []string{"term_2"}) {
		t.Fatalf("open after closed cursor = %v, want [term_2]", got)
	}

	checkErrCode(t, s.do(t, request{method: "GET", path: "/api/terminals?scope=bogus"}), http.StatusBadRequest, "invalid_scope")
	for _, limit := range []string{"0", "-5", "abc"} {
		checkErrCode(t, s.do(t, request{method: "GET", path: "/api/terminals?limit=" + limit}), http.StatusBadRequest, "invalid_limit")
	}
	checkErrCode(t, s.do(t, request{method: "GET", path: "/api/terminals?before=term_missing"}), http.StatusBadRequest, "invalid_cursor")
}

func TestGetTerminalAPI(t *testing.T) {
	s := newTestServer(t)
	addTestTerminal(t, s, "term_1", core.TerminalIdle, "2026-01-01T00:00:01Z")

	rec := s.do(t, request{method: "GET", path: "/api/terminals/term_1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var term core.Terminal
	if err := json.Unmarshal(rec.Body.Bytes(), &term); err != nil {
		t.Fatalf("decode terminal: %v", err)
	}
	if term.ID != "term_1" || term.Status != core.TerminalIdle || term.Title != "term_1" {
		t.Fatalf("terminal = %+v", term)
	}

	rec = s.do(t, request{method: "GET", path: "/api/terminals/term_missing"})
	checkErrCode(t, rec, http.StatusNotFound, "not_found")

	// Same Bearer protection as the rest of the API.
	rec = s.do(t, request{method: "GET", path: "/api/terminals/term_1", token: "-"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated get terminal status = %d, want 401", rec.Code)
	}
}
