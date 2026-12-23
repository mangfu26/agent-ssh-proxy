package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"agent-ssh-proxy/internal/core"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

type seed struct {
	host    core.Host
	cred    core.Credential
	profile core.Profile
}

func seedConfig(t *testing.T, st *Store) seed {
	t.Helper()
	ctx := context.Background()
	h := core.Host{Name: "host", Address: "127.0.0.1", Port: 22}
	if err := st.CreateHost(ctx, &h); err != nil {
		t.Fatalf("create host: %v", err)
	}
	c := core.Credential{Name: "cred", Type: core.CredentialPassword}
	if err := st.CreateCredential(ctx, &c, []byte("sealed")); err != nil {
		t.Fatalf("create credential: %v", err)
	}
	p := core.Profile{Name: "prof", HostID: h.ID, Username: "u", CredentialID: c.ID}
	if err := st.CreateProfile(ctx, &p); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return seed{host: h, cred: c, profile: p}
}

func apiCode(err error) string {
	var apiErr *core.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return ""
}

func boolPtr(v int) *int { return &v }

func TestSetTerminalIdleIfTaskDoesNotClobberNewerTask(t *testing.T) {
	st := newTestStore(t)
	s := seedConfig(t, st)
	ctx := context.Background()

	term := core.Terminal{HostID: s.host.ID, ProfileID: s.profile.ID, Title: "t", Status: core.TerminalIdle}
	if err := st.CreateTerminal(ctx, &term); err != nil {
		t.Fatalf("create terminal: %v", err)
	}
	if err := st.SetTerminalTask(ctx, term.ID, "task_old"); err != nil {
		t.Fatalf("set old task: %v", err)
	}
	// A newer task starts: running status clears the task, then it is set.
	if err := st.SetTerminalStatus(ctx, term.ID, core.TerminalRunning, ""); err != nil {
		t.Fatalf("set running: %v", err)
	}
	if err := st.SetTerminalTask(ctx, term.ID, "task_new"); err != nil {
		t.Fatalf("set new task: %v", err)
	}

	changed, err := st.SetTerminalIdleIfTask(ctx, term.ID, "task_old")
	if err != nil {
		t.Fatalf("idle if old task: %v", err)
	}
	if changed {
		t.Fatalf("stale completion cleared the newer task")
	}
	got, err := st.GetTerminal(ctx, term.ID)
	if err != nil {
		t.Fatalf("get terminal: %v", err)
	}
	if got.Status != core.TerminalRunning || got.CurrentTaskID == nil || *got.CurrentTaskID != "task_new" {
		t.Fatalf("terminal = %+v, want running with task_new", got)
	}

	changed, err = st.SetTerminalIdleIfTask(ctx, term.ID, "task_new")
	if err != nil || !changed {
		t.Fatalf("idle if new task = %v,%v, want true,nil", changed, err)
	}
	got, _ = st.GetTerminal(ctx, term.ID)
	if got.Status != core.TerminalIdle || got.CurrentTaskID != nil {
		t.Fatalf("terminal after completion = %+v, want idle without task", got)
	}
}

func TestSettingsDefaultsRoundTripAndMigrationIdempotency(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.db")
	ctx := context.Background()

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defaults, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get default settings: %v", err)
	}
	want := core.RuntimeSettings{IdleTimeoutMinutes: 10, MaxTerminalsPerHost: 10, TaskOutputLimitMiB: 100}
	if defaults != want {
		t.Fatalf("default settings = %+v, want %+v", defaults, want)
	}

	updated := core.RuntimeSettings{IdleTimeoutMinutes: 60, MaxTerminalsPerHost: 3, TaskOutputLimitMiB: 512}
	if err := st.UpdateSettings(ctx, updated); err != nil {
		t.Fatalf("update settings: %v", err)
	}
	got, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get updated settings: %v", err)
	}
	if got != updated {
		t.Fatalf("updated settings = %+v, want %+v", got, updated)
	}

	// Re-running the migration must not reset the tuned row.
	if err := st.migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	got, err = st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get settings after migrate: %v", err)
	}
	if got != updated {
		t.Fatalf("settings after second migrate = %+v, want %+v", got, updated)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	// Reopening the database keeps the persisted values.
	st2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st2.Close()
	got, err = st2.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get settings after reopen: %v", err)
	}
	if got != updated {
		t.Fatalf("settings after reopen = %+v, want %+v", got, updated)
	}
}

func TestCreateTerminalIfAttachedRejectsDeletedConfiguration(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	s := seedConfig(t, st)

	// A historical terminal does not block configuration deletion.
	old := core.Terminal{HostID: s.host.ID, ProfileID: s.profile.ID, Title: "old", Status: core.TerminalClosed}
	if err := st.CreateTerminal(ctx, &old); err != nil {
		t.Fatalf("create historical terminal: %v", err)
	}
	if err := st.DeleteProfile(ctx, s.profile.ID); err != nil {
		t.Fatalf("delete profile: %v", err)
	}

	term := core.Terminal{HostID: s.host.ID, ProfileID: s.profile.ID, Title: "new", Status: core.TerminalStarting}
	err := st.CreateTerminalIfAttached(ctx, &term)
	if apiCode(err) != "profile_not_found" {
		t.Fatalf("deleted profile => %v (code %q), want profile_not_found", err, apiCode(err))
	}

	// Host deleted (its profiles go with it): creation is refused before insert.
	s2 := seedConfig(t, st)
	if err := st.DeleteHost(ctx, s2.host.ID); err != nil {
		t.Fatalf("delete host: %v", err)
	}
	term2 := core.Terminal{HostID: s2.host.ID, ProfileID: s2.profile.ID, Title: "new", Status: core.TerminalStarting}
	err = st.CreateTerminalIfAttached(ctx, &term2)
	if apiCode(err) != "host_not_found" {
		t.Fatalf("deleted host => %v (code %q), want host_not_found", err, apiCode(err))
	}
}

func TestDeleteRefusesActiveTerminals(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	s := seedConfig(t, st)

	term := core.Terminal{HostID: s.host.ID, ProfileID: s.profile.ID, Title: "live", Status: core.TerminalIdle}
	if err := st.CreateTerminal(ctx, &term); err != nil {
		t.Fatalf("create terminal: %v", err)
	}
	if err := st.DeleteHost(ctx, s.host.ID); apiCode(err) != "host_in_use" {
		t.Fatalf("delete host with active terminal => %v (code %q)", err, apiCode(err))
	}
	if err := st.DeleteProfile(ctx, s.profile.ID); apiCode(err) != "profile_in_use" {
		t.Fatalf("delete profile with active terminal => %v (code %q)", err, apiCode(err))
	}
	if err := st.DeleteCredential(ctx, s.cred.ID); apiCode(err) != "credential_in_use" {
		t.Fatalf("delete referenced credential => %v (code %q)", err, apiCode(err))
	}

	// Closing the terminal releases the guards.
	if err := st.SetTerminalStatus(ctx, term.ID, core.TerminalClosed, ""); err != nil {
		t.Fatalf("close terminal: %v", err)
	}
	if err := st.DeleteProfile(ctx, s.profile.ID); err != nil {
		t.Fatalf("delete profile after close: %v", err)
	}
	if err := st.DeleteCredential(ctx, s.cred.ID); err != nil {
		t.Fatalf("delete credential after profile: %v", err)
	}
	if err := st.DeleteHost(ctx, s.host.ID); err != nil {
		t.Fatalf("delete host after close: %v", err)
	}
}

func TestConfigurationDeletionKeepsHistory(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	s := seedConfig(t, st)

	term := core.Terminal{HostID: s.host.ID, ProfileID: s.profile.ID, Title: "hist", Status: core.TerminalClosed}
	if err := st.CreateTerminal(ctx, &term); err != nil {
		t.Fatalf("create terminal: %v", err)
	}
	outputPath := filepath.Join(t.TempDir(), "out.log")
	if err := os.WriteFile(outputPath, []byte("historical output\n"), 0o600); err != nil {
		t.Fatalf("write output: %v", err)
	}
	task := core.Task{
		TerminalID: term.ID,
		HostID:     s.host.ID,
		Command:    "echo historical output",
		Status:     core.TaskSucceeded,
		OutputPath: outputPath,
	}
	created, _, err := st.CreateTask(ctx, &task)
	if err != nil || !created {
		t.Fatalf("create task: created=%v err=%v", created, err)
	}
	if err := st.FinishTask(ctx, task.ID, core.TaskSucceeded, boolPtr(0), ""); err != nil {
		t.Fatalf("finish task: %v", err)
	}
	if err := st.MarkTaskTruncated(ctx, task.ID); err != nil {
		t.Fatalf("mark truncated: %v", err)
	}
	audit := core.AuditEntry{
		Type: "task.succeeded", ActorID: "tester", Message: "historical",
		HostID: &s.host.ID, TerminalID: &term.ID, TaskID: &task.ID,
	}
	if err := st.AddAudit(ctx, &audit); err != nil {
		t.Fatalf("add audit: %v", err)
	}

	if err := st.DeleteProfile(ctx, s.profile.ID); err != nil {
		t.Fatalf("delete profile: %v", err)
	}
	if err := st.DeleteHost(ctx, s.host.ID); err != nil {
		t.Fatalf("delete host: %v", err)
	}
	if err := st.DeleteCredential(ctx, s.cred.ID); err != nil {
		t.Fatalf("delete credential: %v", err)
	}

	gotTerm, err := st.GetTerminal(ctx, term.ID)
	if err != nil {
		t.Fatalf("terminal vanished with configuration: %v", err)
	}
	if gotTerm.HostID != s.host.ID || gotTerm.ProfileID != s.profile.ID {
		t.Fatalf("terminal lost its origin: %+v", gotTerm)
	}
	gotTask, err := st.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("task vanished with configuration: %v", err)
	}
	if gotTask.HostID != s.host.ID || gotTask.TerminalID != term.ID || gotTask.OutputPath != outputPath {
		t.Fatalf("task lost its origin: %+v", gotTask)
	}
	if !gotTask.Truncated {
		t.Fatalf("truncation flag was lost")
	}
	if _, err := os.Stat(outputPath); err != nil {
		t.Fatalf("task output file vanished: %v", err)
	}
	entries, err := st.ListAudit(ctx, 10, s.host.ID, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(entries) != 1 || entries[0].TaskID == nil || *entries[0].TaskID != task.ID {
		t.Fatalf("audit history lost: %+v", entries)
	}
	if _, err := st.GetHost(ctx, s.host.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("host should be deleted, got %v", err)
	}
	if _, err := st.GetProfile(ctx, s.profile.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("profile should be deleted, got %v", err)
	}
}
