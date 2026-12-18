package sshx

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/secret"
	"agent-ssh-proxy/internal/store"
)

type testEnv struct {
	t       *testing.T
	st      *store.Store
	box     *secret.Box
	mgr     *Manager
	srv     *testSSHServer
	host    core.Host
	profile core.Profile
	term    core.Terminal
}

func newTestEnv(t *testing.T, modifiers ...func(*Options)) *testEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	key := make([]byte, secret.KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("random key: %v", err)
	}
	box, err := secret.NewBox(key)
	if err != nil {
		t.Fatalf("box: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := Options{
		DataDir:        dir,
		DialTimeout:    5 * time.Second,
		StartupTimeout: 10 * time.Second,
		IdleTimeout:    time.Hour,
	}
	for _, mod := range modifiers {
		mod(&opts)
	}
	mgr, err := NewManager(st, box, log, opts)
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	t.Cleanup(func() {
		mgr.Close()
		st.Close()
	})

	srv := newTestSSHServer(t)
	ctx := context.Background()
	plain, _ := json.Marshal(core.CredentialSecret{Password: "s3cret"})
	sealed, err := box.Seal(plain)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	cred := core.Credential{Name: "password cred", Type: core.CredentialPassword}
	if err := st.CreateCredential(ctx, &cred, sealed); err != nil {
		t.Fatalf("credential: %v", err)
	}
	host := core.Host{Name: "test-host", Address: "127.0.0.1", Port: srv.Port()}
	if err := st.CreateHost(ctx, &host); err != nil {
		t.Fatalf("host: %v", err)
	}
	profile := core.Profile{Name: "test-profile", HostID: host.ID, Username: "tester", CredentialID: cred.ID}
	if err := st.CreateProfile(ctx, &profile); err != nil {
		t.Fatalf("profile: %v", err)
	}
	return &testEnv{t: t, st: st, box: box, mgr: mgr, srv: srv, host: host, profile: profile}
}

func (e *testEnv) trust() {
	e.t.Helper()
	if _, err := e.mgr.TestProfile(context.Background(), e.profile.ID, e.srv.Fingerprint(), "test"); err != nil {
		e.t.Fatalf("trust host: %v", err)
	}
}

func (e *testEnv) open() {
	e.t.Helper()
	term, err := e.mgr.CreateTerminal(context.Background(), e.profile.ID, "term", "test")
	if err != nil {
		e.t.Fatalf("create terminal: %v", err)
	}
	e.term = term
}

func (e *testEnv) run(command string) *core.Task {
	e.t.Helper()
	task, _, err := e.mgr.StartTask(context.Background(), StartTaskRequest{
		TerminalID: e.term.ID,
		Command:    command,
		Purpose:    "test",
		ActorID:    "tester",
		AgentID:    "go-test",
	})
	if err != nil {
		e.t.Fatalf("start task %q: %v", command, err)
	}
	return task
}

func (e *testEnv) wait(taskID string) core.Task {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		task, err := e.st.GetTask(context.Background(), taskID)
		if err != nil {
			e.t.Fatalf("get task: %v", err)
		}
		switch task.Status {
		case core.TaskSucceeded, core.TaskFailed, core.TaskRejected, core.TaskCancelled, core.TaskExpired, core.TaskUnknown:
			return task
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("task %s stuck in status %s", taskID, task.Status)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (e *testEnv) output(taskID string) string {
	e.t.Helper()
	var b strings.Builder
	var offset int64
	for {
		chunk, err := e.mgr.TaskOutput(context.Background(), taskID, offset, 4096)
		if err != nil {
			e.t.Fatalf("task output: %v", err)
		}
		b.WriteString(chunk.Data)
		if chunk.NextOffset < offset {
			e.t.Fatalf("output offset moved backwards: %d -> %d", offset, chunk.NextOffset)
		}
		offset = chunk.NextOffset
		if !chunk.HasMore {
			return b.String()
		}
	}
}

func (e *testEnv) runAndWait(command string) (core.Task, string) {
	e.t.Helper()
	task := e.run(command)
	done := e.wait(task.ID)
	return done, e.output(task.ID)
}

func apiCode(err error) string {
	var apiErr *core.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return ""
}

func TestTerminalPersistsShellStateAndReportsExitCodes(t *testing.T) {
	env := newTestEnv(t)
	env.trust()
	env.open()

	if _, out := env.runAndWait("cd /tmp && pwd"); !strings.Contains(out, "/tmp") {
		t.Fatalf("expected pwd output to contain /tmp, got %q", out)
	}
	if _, out := env.runAndWait("pwd"); !strings.Contains(out, "/tmp") {
		t.Fatalf("cd did not persist in the shell, got %q", out)
	}
	env.runAndWait("export AGENT_SSH_PROXY_TEST_VAR=persisted")
	if _, out := env.runAndWait(`echo "$AGENT_SSH_PROXY_TEST_VAR"`); !strings.Contains(out, "persisted") {
		t.Fatalf("export did not persist in the shell, got %q", out)
	}

	task, _ := env.runAndWait("false")
	if task.Status != core.TaskFailed || task.ExitCode == nil || *task.ExitCode != 1 {
		t.Fatalf("false => status=%s exit=%v, want failed/1", task.Status, task.ExitCode)
	}
	task, _ = env.runAndWait("(exit 7)")
	if task.Status != core.TaskFailed || task.ExitCode == nil || *task.ExitCode != 7 {
		t.Fatalf("(exit 7) => status=%s exit=%v, want failed/7", task.Status, task.ExitCode)
	}
	task, out := env.runAndWait("echo -n done")
	if task.Status != core.TaskSucceeded || strings.TrimSpace(out) != "done" {
		t.Fatalf("echo => status=%s out=%q", task.Status, out)
	}
	if term, err := env.mgr.GetTerminal(context.Background(), env.term.ID); err != nil || term.Status != core.TerminalIdle {
		t.Fatalf("terminal after tasks: %+v err=%v", term, err)
	}
}

func TestConcurrentTaskRejectedAndIdempotentRequest(t *testing.T) {
	env := newTestEnv(t)
	env.trust()
	env.open()

	first, replayed, err := env.mgr.StartTask(context.Background(), StartTaskRequest{
		TerminalID: env.term.ID,
		Command:    "sleep 2",
		ActorID:    "tester",
		RequestID:  "req-1",
	})
	if err != nil || replayed {
		t.Fatalf("first task: err=%v replayed=%v", err, replayed)
	}

	again, replayed, err := env.mgr.StartTask(context.Background(), StartTaskRequest{
		TerminalID: env.term.ID,
		Command:    "sleep 2",
		ActorID:    "tester",
		RequestID:  "req-1",
	})
	if err != nil {
		t.Fatalf("idempotent replay failed: %v", err)
	}
	if !replayed || again.ID != first.ID {
		t.Fatalf("replay => replayed=%v id=%s, want true/%s", replayed, again.ID, first.ID)
	}

	_, _, err = env.mgr.StartTask(context.Background(), StartTaskRequest{
		TerminalID: env.term.ID,
		Command:    "echo other",
		ActorID:    "tester",
		RequestID:  "req-1",
	})
	if apiCode(err) != "request_conflict" {
		t.Fatalf("payload conflict => %v (code %q), want request_conflict", err, apiCode(err))
	}

	_, _, err = env.mgr.StartTask(context.Background(), StartTaskRequest{
		TerminalID: env.term.ID,
		Command:    "echo busy",
		ActorID:    "tester",
	})
	if apiCode(err) != "terminal_busy" {
		t.Fatalf("busy terminal => %v (code %q), want terminal_busy", err, apiCode(err))
	}

	if task := env.wait(first.ID); task.Status != core.TaskSucceeded {
		t.Fatalf("sleep task status = %s", task.Status)
	}
	if _, out := env.runAndWait("echo after"); !strings.Contains(out, "after") {
		t.Fatalf("terminal unusable after busy rejection: %q", out)
	}
}

type denyAllPolicy struct{}

func (denyAllPolicy) Evaluate(context.Context, PolicyRequest) (PolicyDecision, string, error) {
	return PolicyDeny, "denied by the test policy", nil
}

func TestRejectedTaskStillGetsItsOwnOutputPath(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.Policy = denyAllPolicy{} })
	env.trust()
	env.open()

	task := env.run("echo nope")
	done := env.wait(task.ID)
	if done.Status != core.TaskRejected {
		t.Fatalf("status = %s, want rejected", done.Status)
	}
	if want := env.mgr.outputPath(done.ID); done.OutputPath != want {
		t.Fatalf("output path = %q, want %q", done.OutputPath, want)
	}
	// The path is assigned at creation, but the file only appears once the
	// policy allows the command to run.
	if _, err := os.Stat(env.mgr.outputPath(done.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected task created its output file: err=%v", err)
	}
}

func TestDisconnectMarksTaskUnknown(t *testing.T) {
	env := newTestEnv(t)
	env.trust()
	env.open()

	task := env.run("sleep 10")
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := env.st.GetTask(context.Background(), task.ID)
		if err != nil {
			t.Fatalf("get task: %v", err)
		}
		if got.Status == core.TaskRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("task never became running: %s", got.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}

	env.srv.CloseConnections()

	done := env.wait(task.ID)
	if done.Status != core.TaskUnknown {
		t.Fatalf("disconnected task status = %s, want unknown", done.Status)
	}
	if done.Error == nil || !strings.Contains(*done.Error, "connection") && !strings.Contains(*done.Error, "shell") {
		t.Fatalf("unknown task error = %v", done.Error)
	}
	term, err := env.mgr.GetTerminal(context.Background(), env.term.ID)
	if err != nil {
		t.Fatalf("get terminal: %v", err)
	}
	if term.Status != core.TerminalDisconnected {
		t.Fatalf("terminal status = %s, want disconnected", term.Status)
	}
}

func TestTerminalLimitPerHost(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.MaxTerminalsPerHost = 3 })
	env.trust()

	var terms []core.Terminal
	for i := 0; i < 3; i++ {
		term, err := env.mgr.CreateTerminal(context.Background(), env.profile.ID, "term", "test")
		if err != nil {
			t.Fatalf("create terminal %d: %v", i, err)
		}
		terms = append(terms, term)
	}
	_, err := env.mgr.CreateTerminal(context.Background(), env.profile.ID, "term", "test")
	if apiCode(err) != "too_many_terminals" {
		t.Fatalf("4th terminal => %v (code %q), want too_many_terminals", err, apiCode(err))
	}
	// Closing one terminal frees a slot.
	if err := env.mgr.CloseTerminal(context.Background(), terms[0].ID, "test"); err != nil {
		t.Fatalf("close terminal: %v", err)
	}
	if _, err := env.mgr.CreateTerminal(context.Background(), env.profile.ID, "term", "test"); err != nil {
		t.Fatalf("create terminal after close: %v", err)
	}
}

func TestApplySettingsUpdatesRuntimeLimits(t *testing.T) {
	env := newTestEnv(t, func(o *Options) { o.MaxTerminalsPerHost = 3 })
	env.trust()

	env.mgr.ApplySettings(core.RuntimeSettings{
		IdleTimeoutMinutes:  5,
		MaxTerminalsPerHost: 1,
		TaskOutputLimitMiB:  2,
	})

	env.mgr.mu.Lock()
	maxPerHost, idleTimeout, outputLimit := env.mgr.maxPerHost, env.mgr.idleTimeout, env.mgr.outputLimit
	env.mgr.mu.Unlock()
	if maxPerHost != 1 {
		t.Fatalf("maxPerHost = %d, want 1", maxPerHost)
	}
	if idleTimeout != 5*time.Minute {
		t.Fatalf("idleTimeout = %s, want 5m", idleTimeout)
	}
	if outputLimit != 2<<20 {
		t.Fatalf("outputLimit = %d, want %d", outputLimit, int64(2)<<20)
	}

	// The lowered per-host limit applies to the next terminal immediately.
	if _, err := env.mgr.CreateTerminal(context.Background(), env.profile.ID, "term", "test"); err != nil {
		t.Fatalf("first terminal: %v", err)
	}
	_, err := env.mgr.CreateTerminal(context.Background(), env.profile.ID, "term", "test")
	if apiCode(err) != "too_many_terminals" {
		t.Fatalf("second terminal => %v (code %q), want too_many_terminals", err, apiCode(err))
	}
}

func TestHostKeyTrustFlow(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	_, err := env.mgr.TestProfile(ctx, env.profile.ID, "", "test")
	var apiErr *core.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "host_key_untrusted" {
		t.Fatalf("untrusted test => %v (%+v)", err, err)
	}
	if apiErr.Fingerprint != env.srv.Fingerprint() {
		t.Fatalf("untrusted fingerprint = %q, want %q", apiErr.Fingerprint, env.srv.Fingerprint())
	}

	_, err = env.mgr.CreateTerminal(ctx, env.profile.ID, "term", "test")
	if apiCode(err) != "host_key_untrusted" {
		t.Fatalf("terminal creation must not bypass trust: %v (code %q)", err, apiCode(err))
	}

	_, err = env.mgr.TestProfile(ctx, env.profile.ID, "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "test")
	if apiCode(err) != "host_key_mismatch" {
		t.Fatalf("wrong trust fingerprint => %v (code %q), want host_key_mismatch", err, apiCode(err))
	}

	if _, err := env.mgr.TestProfile(ctx, env.profile.ID, env.srv.Fingerprint(), "test"); err != nil {
		t.Fatalf("trust with correct fingerprint: %v", err)
	}
	host, err := env.st.GetHost(ctx, env.host.ID)
	if err != nil {
		t.Fatalf("get host: %v", err)
	}
	if host.HostKey != env.srv.Fingerprint() {
		t.Fatalf("stored host key = %q, want %q", host.HostKey, env.srv.Fingerprint())
	}

	// A different server key must not be silently accepted or overwritten.
	second := newTestSSHServer(t)
	host.Address = "127.0.0.1"
	host.Port = second.Port()
	if err := env.st.UpdateHost(ctx, host); err != nil {
		t.Fatalf("update host: %v", err)
	}
	_, err = env.mgr.TestProfile(ctx, env.profile.ID, "", "test")
	if !errors.As(err, &apiErr) || apiErr.Code != "host_key_changed" {
		t.Fatalf("changed host key => %v (code %q), want host_key_changed", err, apiCode(err))
	}
	if apiErr.Fingerprint != second.Fingerprint() {
		t.Fatalf("changed fingerprint = %q, want %q", apiErr.Fingerprint, second.Fingerprint())
	}
	host, _ = env.st.GetHost(ctx, env.host.ID)
	if host.HostKey != env.srv.Fingerprint() {
		t.Fatalf("host key was overwritten without confirmation: %q", host.HostKey)
	}

	if _, err := env.mgr.TestProfile(ctx, env.profile.ID, second.Fingerprint(), "test"); err != nil {
		t.Fatalf("confirm changed key: %v", err)
	}
	host, _ = env.st.GetHost(ctx, env.host.ID)
	if host.HostKey != second.Fingerprint() {
		t.Fatalf("host key after confirmation = %q, want %q", host.HostKey, second.Fingerprint())
	}
}

func TestTaskStdinCannotConsumeProtocol(t *testing.T) {
	env := newTestEnv(t)
	env.trust()
	env.open()

	// read gets EOF from /dev/null instead of blocking or consuming the
	// rc/END commands queued after the eval line.
	task, out := env.runAndWait(`read line; echo "value=${line:-unset}"`)
	if task.Status != core.TaskSucceeded {
		t.Fatalf("read task status = %s (%v)", task.Status, task.Error)
	}
	if got := strings.TrimSpace(out); got != "value=unset" {
		t.Fatalf("read task output = %q, want value=unset", got)
	}
	if _, out := env.runAndWait("echo after-read"); !strings.Contains(out, "after-read") {
		t.Fatalf("terminal unusable after read: %q", out)
	}
}

func TestMultilineCommandKeepsShellState(t *testing.T) {
	env := newTestEnv(t)
	env.trust()
	env.open()

	if _, out := env.runAndWait("cd /tmp\npwd"); !strings.Contains(out, "/tmp") {
		t.Fatalf("multiline eval output = %q, want /tmp", out)
	}
	if _, out := env.runAndWait("for i in 1 2; do\n  echo \"item $i\"\ndone"); !strings.Contains(out, "item 1") || !strings.Contains(out, "item 2") {
		t.Fatalf("multiline loop output = %q", out)
	}
}

func TestTaskSetupHonorsContextCancellation(t *testing.T) {
	env := newTestEnv(t)
	env.trust()
	env.srv.stallSetup.Store(true)

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := env.mgr.CreateTerminal(ctx, env.profile.ID, "term", "test")
	if err == nil {
		t.Fatalf("CreateTerminal succeeded against a stalling server")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("cancellation took %s, want it to abort promptly", elapsed)
	}
	if apiCode(err) != "ssh_session_failed" {
		t.Fatalf("cancelled setup => %v (code %q)", err, apiCode(err))
	}
	if env.mgr.HasActiveTerminals(env.host.ID) {
		t.Fatalf("failed terminal is still registered")
	}

	env.srv.stallSetup.Store(false)
	env.open()
	if _, out := env.runAndWait("echo recovered"); !strings.Contains(out, "recovered") {
		t.Fatalf("terminal creation did not recover: %q", out)
	}
}

func TestConfigurationLockSerializesTerminalCreation(t *testing.T) {
	env := newTestEnv(t)
	env.trust()

	acquired := make(chan struct{})
	release := make(chan struct{})
	held := make(chan struct{})
	go func() {
		env.mgr.WithConfigurationLock(func() {
			close(acquired)
			<-release
		})
		close(held)
	}()
	<-acquired

	created := make(chan error, 1)
	go func() {
		_, err := env.mgr.CreateTerminal(context.Background(), env.profile.ID, "term", "test")
		created <- err
	}()
	select {
	case err := <-created:
		t.Fatalf("CreateTerminal did not wait for the configuration lock: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-created:
		if err != nil {
			t.Fatalf("CreateTerminal after lock release: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("CreateTerminal did not finish after the configuration lock was released")
	}
	<-held
}

func TestStartupMarkerRequiresShellIdentity(t *testing.T) {
	env := newTestEnv(t)

	newTerm := func() *Terminal {
		return &Terminal{
			id:        "term_test",
			mgr:       env.mgr,
			startupCh: make(chan struct{}),
			done:      make(chan struct{}),
			pumpDone:  make(chan struct{}),
		}
	}

	bad := newTerm()
	bad.handleEvents([]frameEvent{{kind: frameEnd, rc: 0, pid: "42"}})
	bad.mu.Lock()
	errMsg, pid := bad.startupErr, bad.pid
	bad.mu.Unlock()
	if errMsg == "" || pid != "" {
		t.Fatalf("missing shell variable accepted: err=%q pid=%q", errMsg, pid)
	}

	good := newTerm()
	good.handleEvents([]frameEvent{{kind: frameEnd, rc: 0, pid: "42", shellPID: "42"}})
	good.mu.Lock()
	errMsg, pid = good.startupErr, good.pid
	good.mu.Unlock()
	if errMsg != "" || pid != "42" {
		t.Fatalf("valid identity rejected: err=%q pid=%q", errMsg, pid)
	}
}

func TestDialAddressFormatsIPv6(t *testing.T) {
	cases := []struct {
		host core.Host
		want string
	}{
		{core.Host{Address: "127.0.0.1", Port: 22}, "127.0.0.1:22"},
		{core.Host{Address: "example.com", Port: 2222}, "example.com:2222"},
		{core.Host{Address: "::1", Port: 22}, "[::1]:22"},
		{core.Host{Address: "2001:db8::1", Port: 2222}, "[2001:db8::1]:2222"},
		{core.Host{Address: "[::1]", Port: 22}, "[::1]:22"},
	}
	for _, c := range cases {
		if got := dialAddress(c.host); got != c.want {
			t.Fatalf("dialAddress(%+v) = %q, want %q", c.host, got, c.want)
		}
	}
}

func TestTaskExecFlagsOnlyRealTruncation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ex := newTaskExec("task", "token", f, 5, nil)
	if err := ex.WriteOutput([]byte("abcde")); err != nil {
		t.Fatalf("exact fit rejected: %v", err)
	}
	ex.mu.Lock()
	truncated := ex.truncated
	ex.mu.Unlock()
	if truncated {
		t.Fatalf("output that exactly fits the limit was marked truncated")
	}
	if err := ex.WriteOutput([]byte("f")); !errors.Is(err, errOutputLimit) {
		t.Fatalf("overflow error = %v, want errOutputLimit", err)
	}
	ex.mu.Lock()
	truncated = ex.truncated
	ex.mu.Unlock()
	if !truncated {
		t.Fatalf("overflow was not marked truncated")
	}
	ex.close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != "abcde" {
		t.Fatalf("file = %q, want abcde", data)
	}
}

func TestReadOutputUTF8Boundary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.log")
	content := "a中b文c"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	var got strings.Builder
	var offset int64
	for i := 0; i < 10; i++ {
		chunk, err := ReadOutput(path, offset, 4)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		got.WriteString(chunk.Data)
		offset = chunk.NextOffset
		if !chunk.HasMore {
			break
		}
	}
	if got.String() != content {
		t.Fatalf("paged output = %q, want %q", got.String(), content)
	}
}
