package store

import (
	"context"
	"testing"
	"time"

	"agent-ssh-proxy/internal/core"
)

func mustCreateTask(t *testing.T, st *Store, id, hostID, terminalID, status, createdAt string) {
	t.Helper()
	task := core.Task{
		ID:         id,
		HostID:     hostID,
		TerminalID: terminalID,
		Command:    "echo " + id,
		Status:     status,
		CreatedAt:  createdAt,
	}
	if created, _, err := st.CreateTask(context.Background(), &task); err != nil || !created {
		t.Fatalf("create task %s: created=%v err=%v", id, created, err)
	}
}

func taskIDs(tasks []core.Task) []string {
	out := make([]string, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, t.ID)
	}
	return out
}

func equalStrings(a, b []string) bool {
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

func TestListTasksCursorPagination(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	mustCreateTask(t, st, "task_a", "host_1", "term_1", core.TaskSucceeded, "2026-01-01T00:00:01Z")
	mustCreateTask(t, st, "task_b", "host_1", "term_1", core.TaskSucceeded, "2026-01-01T00:00:02Z")
	mustCreateTask(t, st, "task_c", "host_1", "term_1", core.TaskFailed, "2026-01-01T00:00:03Z")
	mustCreateTask(t, st, "task_d", "host_1", "term_1", core.TaskFailed, "2026-01-01T00:00:03Z")
	mustCreateTask(t, st, "task_e", "host_1", "term_1", core.TaskSucceeded, "2026-01-01T00:00:04Z")

	// Order is created_at DESC, id DESC: e, d, c, b, a.
	var got []string
	cursor := TaskFilter{Limit: 2}
	for {
		page, err := st.ListTasks(ctx, cursor)
		if err != nil {
			t.Fatalf("list tasks: %v", err)
		}
		if len(page) == 0 {
			break
		}
		got = append(got, taskIDs(page)...)
		last := page[len(page)-1]
		cursor.BeforeCreatedAt = last.CreatedAt
		cursor.BeforeID = last.ID
		if len(got) > 10 {
			t.Fatalf("pagination did not terminate: %v", got)
		}
	}
	want := []string{"task_e", "task_d", "task_c", "task_b", "task_a"}
	if !equalStrings(got, want) {
		t.Fatalf("paged tasks = %v, want %v", got, want)
	}

	// Cursor combined with a status filter returns only matching tasks after
	// the cursor position.
	page, err := st.ListTasks(ctx, TaskFilter{
		Status:          core.TaskSucceeded,
		Limit:           10,
		BeforeCreatedAt: "2026-01-01T00:00:04Z",
		BeforeID:        "task_e",
	})
	if err != nil {
		t.Fatalf("filtered list tasks: %v", err)
	}
	if got := taskIDs(page); !equalStrings(got, []string{"task_b", "task_a"}) {
		t.Fatalf("filtered page = %v, want [task_b task_a]", got)
	}
}

func TestListAuditBeforeID(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		hostID := "host_1"
		if i == 0 {
			hostID = "host_2"
		}
		e := core.AuditEntry{Type: "test", ActorID: "tester", HostID: &hostID, Message: "entry"}
		if err := st.AddAudit(ctx, &e); err != nil {
			t.Fatalf("add audit: %v", err)
		}
	}

	first, err := st.ListAudit(ctx, 2, "", 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(first) != 2 || first[0].ID != 5 || first[1].ID != 4 {
		t.Fatalf("first audit page = %+v, want ids [5 4]", first)
	}
	second, err := st.ListAudit(ctx, 2, "", first[1].ID)
	if err != nil {
		t.Fatalf("list audit before id: %v", err)
	}
	if len(second) != 2 || second[0].ID != 3 || second[1].ID != 2 {
		t.Fatalf("second audit page = %+v, want ids [3 2]", second)
	}
	third, err := st.ListAudit(ctx, 10, "", second[1].ID)
	if err != nil {
		t.Fatalf("list audit last: %v", err)
	}
	if len(third) != 1 || third[0].ID != 1 {
		t.Fatalf("third audit page = %+v, want id [1]", third)
	}

	// Host filter still applies with a cursor.
	filtered, err := st.ListAudit(ctx, 10, "host_1", 4)
	if err != nil {
		t.Fatalf("filtered audit: %v", err)
	}
	if len(filtered) != 2 || filtered[0].ID != 3 || filtered[1].ID != 2 {
		t.Fatalf("filtered audit = %+v, want ids [3 2]", filtered)
	}
}

func TestListTerminalsFilteredScopeAndCursor(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	s := seedConfig(t, st)

	type termSpec struct {
		id, status, createdAt string
	}
	specs := []termSpec{
		{"term_1", core.TerminalClosed, "2026-01-01T00:00:01Z"},
		{"term_2", core.TerminalIdle, "2026-01-01T00:00:02Z"},
		{"term_3", core.TerminalClosed, "2026-01-01T00:00:03Z"},
		{"term_4", core.TerminalRunning, "2026-01-01T00:00:04Z"},
	}
	for _, sp := range specs {
		term := core.Terminal{
			ID: sp.id, HostID: s.host.ID, ProfileID: s.profile.ID, Title: sp.id,
			Status: sp.status, CreatedAt: sp.createdAt, LastActivity: sp.createdAt,
		}
		if err := st.CreateTerminal(ctx, &term); err != nil {
			t.Fatalf("create terminal %s: %v", sp.id, err)
		}
	}

	termIDs := func(terms []core.Terminal) []string {
		out := make([]string, 0, len(terms))
		for _, term := range terms {
			out = append(out, term.ID)
		}
		return out
	}

	all, err := st.ListTerminalsFiltered(ctx, TerminalFilter{})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if got := termIDs(all); !equalStrings(got, []string{"term_4", "term_3", "term_2", "term_1"}) {
		t.Fatalf("all terminals = %v, want newest first", got)
	}

	// ListTerminals keeps the same newest-first ordering.
	full, err := st.ListTerminals(ctx)
	if err != nil {
		t.Fatalf("list terminals: %v", err)
	}
	if got := termIDs(full); !equalStrings(got, []string{"term_4", "term_3", "term_2", "term_1"}) {
		t.Fatalf("ListTerminals = %v, want newest first", got)
	}

	open, err := st.ListTerminalsFiltered(ctx, TerminalFilter{Scope: TerminalScopeOpen})
	if err != nil {
		t.Fatalf("list open: %v", err)
	}
	if got := termIDs(open); !equalStrings(got, []string{"term_4", "term_2"}) {
		t.Fatalf("open terminals = %v, want [term_4 term_2]", got)
	}

	closed, err := st.ListTerminalsFiltered(ctx, TerminalFilter{Scope: TerminalScopeClosed})
	if err != nil {
		t.Fatalf("list closed: %v", err)
	}
	if got := termIDs(closed); !equalStrings(got, []string{"term_3", "term_1"}) {
		t.Fatalf("closed terminals = %v, want [term_3 term_1]", got)
	}

	// Pagination with limit and cursor.
	page1, err := st.ListTerminalsFiltered(ctx, TerminalFilter{Scope: TerminalScopeAll, Limit: 2})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if got := termIDs(page1); !equalStrings(got, []string{"term_4", "term_3"}) {
		t.Fatalf("page 1 = %v", got)
	}
	page2, err := st.ListTerminalsFiltered(ctx, TerminalFilter{
		Scope:           TerminalScopeAll,
		Limit:           2,
		BeforeCreatedAt: "2026-01-01T00:00:03Z",
		BeforeID:        "term_3",
	})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if got := termIDs(page2); !equalStrings(got, []string{"term_2", "term_1"}) {
		t.Fatalf("page 2 = %v", got)
	}

	// A closed cursor still positions an open-scope page.
	openAfter, err := st.ListTerminalsFiltered(ctx, TerminalFilter{
		Scope:           TerminalScopeOpen,
		BeforeCreatedAt: "2026-01-01T00:00:03Z",
		BeforeID:        "term_3",
	})
	if err != nil {
		t.Fatalf("open after cursor: %v", err)
	}
	if got := termIDs(openAfter); !equalStrings(got, []string{"term_2"}) {
		t.Fatalf("open after closed cursor = %v, want [term_2]", got)
	}
}

func TestSummarizeTasks(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	since := core.FormatTime(now.Add(-24 * time.Hour))

	// Active states: queued, evaluating, awaiting_approval, running.
	mustCreateTask(t, st, "task_active1", "h", "t", core.TaskQueued, since)
	mustCreateTask(t, st, "task_active2", "h", "t", core.TaskEvaluating, since)
	mustCreateTask(t, st, "task_active3", "h", "t", core.TaskAwaitingApproval, since)
	mustCreateTask(t, st, "task_active4", "h", "t", core.TaskRunning, since)
	// Abnormal within 24h: failed, rejected, unknown. Boundary is inclusive.
	mustCreateTask(t, st, "task_fail_recent", "h", "t", core.TaskFailed, since)
	mustCreateTask(t, st, "task_reject_recent", "h", "t", core.TaskRejected, "2026-01-01T12:00:00Z")
	mustCreateTask(t, st, "task_unknown_recent", "h", "t", core.TaskUnknown, "2026-01-02T00:00:00Z")
	// Abnormal but older than 24h: excluded.
	mustCreateTask(t, st, "task_fail_old", "h", "t", core.TaskFailed, "2025-12-31T23:59:59Z")
	mustCreateTask(t, st, "task_unknown_old", "h", "t", core.TaskUnknown, "2025-12-30T00:00:00Z")
	// Terminal states that are not abnormal: excluded from abnormal_24h.
	mustCreateTask(t, st, "task_succeeded", "h", "t", core.TaskSucceeded, "2026-01-01T12:00:00Z")

	got, err := st.SummarizeTasks(ctx, now)
	if err != nil {
		t.Fatalf("summarize tasks: %v", err)
	}
	want := core.TaskSummary{Active: 4, AwaitingApproval: 1, Abnormal24h: 3}
	if got != want {
		t.Fatalf("summary = %+v, want %+v", got, want)
	}

	// Empty store counts zero.
	empty := newTestStore(t)
	got, err = empty.SummarizeTasks(ctx, now)
	if err != nil {
		t.Fatalf("summarize empty tasks: %v", err)
	}
	if got != (core.TaskSummary{}) {
		t.Fatalf("empty summary = %+v, want zero", got)
	}
}
