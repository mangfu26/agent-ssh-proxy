// Package sshx owns SSH connections, the frame protocol and task execution.
package sshx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
	"agent-ssh-proxy/internal/secret"
	"agent-ssh-proxy/internal/store"
)

// PolicyDecision is the result of evaluating the execution policy.
type PolicyDecision int

const (
	PolicyAllow PolicyDecision = iota
	PolicyDeny
	PolicyPending
)

// PolicyRequest carries the facts available before a command runs.
type PolicyRequest struct {
	TerminalID string
	HostID     string
	Command    string
	Purpose    string
	ActorID    string
	AgentID    string
}

// Policy is the hook used to allow, deny or hold commands. The default policy
// allows everything. Pending decisions are surfaced as awaiting_approval; the
// approval API is reserved for a later version.
type Policy interface {
	Evaluate(ctx context.Context, req PolicyRequest) (PolicyDecision, string, error)
}

// AllowAllPolicy allows every command.
type AllowAllPolicy struct{}

// Evaluate implements Policy.
func (AllowAllPolicy) Evaluate(context.Context, PolicyRequest) (PolicyDecision, string, error) {
	return PolicyAllow, "", nil
}

// Options configures a Manager.
type Options struct {
	DataDir             string
	MaxTerminalsPerHost int
	IdleTimeout         time.Duration
	DialTimeout         time.Duration
	StartupTimeout      time.Duration
	OutputLimit         int64
	Policy              Policy
	// Events is the optional event hub for terminal, task, output and audit
	// events. A nil hub disables event publishing.
	Events *events.Hub
}

// Manager owns all live terminals.
type Manager struct {
	store     *store.Store
	box       *secret.Box
	log       *slog.Logger
	outputDir string

	maxPerHost     int
	idleTimeout    time.Duration
	dialTimeout    time.Duration
	startupTimeout time.Duration
	outputLimit    int64
	policy         Policy
	events         *events.Hub

	// configMu serialises configuration changes against terminal creation.
	// CreateTerminal holds RLock until the new terminal is registered as
	// starting; HTTP configuration writes are wrapped in WithConfigurationLock
	// (write side) so the resolve/register and check/delete sequences cannot
	// interleave. Lock order is configMu -> mu.
	configMu sync.RWMutex

	mu     sync.Mutex
	terms  map[string]*Terminal
	closed bool

	stop     chan struct{}
	stopOnce sync.Once
}

// NewManager builds a Manager and starts its idle reaper.
func NewManager(st *store.Store, box *secret.Box, log *slog.Logger, opts Options) (*Manager, error) {
	if opts.MaxTerminalsPerHost <= 0 {
		opts.MaxTerminalsPerHost = 10
	}
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = 10 * time.Minute
	}
	if opts.DialTimeout <= 0 {
		opts.DialTimeout = 15 * time.Second
	}
	if opts.StartupTimeout <= 0 {
		opts.StartupTimeout = 20 * time.Second
	}
	if opts.OutputLimit <= 0 {
		opts.OutputLimit = 100 << 20
	}
	if opts.Policy == nil {
		opts.Policy = AllowAllPolicy{}
	}
	if log == nil {
		log = slog.Default()
	}
	outputDir := filepath.Join(opts.DataDir, "output")
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return nil, fmt.Errorf("sshx: create output dir: %w", err)
	}
	m := &Manager{
		store:          st,
		box:            box,
		log:            log,
		outputDir:      outputDir,
		maxPerHost:     opts.MaxTerminalsPerHost,
		idleTimeout:    opts.IdleTimeout,
		dialTimeout:    opts.DialTimeout,
		startupTimeout: opts.StartupTimeout,
		outputLimit:    opts.OutputLimit,
		policy:         opts.Policy,
		events:         opts.Events,
		terms:          make(map[string]*Terminal),
		stop:           make(chan struct{}),
	}
	go m.reaper()
	return m, nil
}

// WithConfigurationLock runs action while holding the configuration write
// lock. HTTP handlers wrap host, credential and profile create/update/delete
// requests with it: terminal creation holds the read side from resolving a
// profile until the new terminal is registered as starting, and TestProfile
// holds it while dialling and pinning a host key. Both sides must acquire the
// lock before the manager mutex.
//
// Do not call terminal routes or terminal creation from action: they take the
// read side and would deadlock.
func (m *Manager) WithConfigurationLock(action func()) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	action()
}

// ApplySettings replaces the runtime limits. It takes only the manager mutex
// (never the configuration lock), so callers may invoke it from a
// configuration mutation. The task output limit applies to tasks submitted
// after the change; running tasks keep the limit captured when they started.
func (m *Manager) ApplySettings(s core.RuntimeSettings) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.MaxTerminalsPerHost > 0 {
		m.maxPerHost = s.MaxTerminalsPerHost
	}
	if s.IdleTimeoutMinutes > 0 {
		m.idleTimeout = time.Duration(s.IdleTimeoutMinutes) * time.Minute
	}
	if s.TaskOutputLimitMiB > 0 {
		m.outputLimit = int64(s.TaskOutputLimitMiB) << 20
	}
}

// outputLimitNow reads the current task output limit under the manager mutex.
func (m *Manager) outputLimitNow() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.outputLimit
}

// publish sends an event when an event hub is configured. Publishing is
// non-blocking, so it is safe to call while holding manager or terminal locks.
func (m *Manager) publish(typ string, payload any) {
	if m.events != nil {
		m.events.Publish(typ, payload)
	}
}

// outputEmitter returns the callback that turns buffered task output into
// task.output events, or nil when events are disabled.
func (m *Manager) outputEmitter() func(events.TaskOutputPayload) {
	if m.events == nil {
		return nil
	}
	return func(p events.TaskOutputPayload) {
		m.events.Publish(events.TypeTaskOutput, p)
	}
}

// publishTaskUpdated publishes the stored snapshot of a task after a state
// change. The row is re-read so the payload matches GET /api/tasks/{id}.
func (m *Manager) publishTaskUpdated(taskID string) {
	if m.events == nil {
		return
	}
	task, err := m.store.GetTask(context.Background(), taskID)
	if err != nil {
		m.log.Debug("publish task event", "task", taskID, "error", err)
		return
	}
	m.events.Publish(events.TypeTaskUpdated, task)
}

func (m *Manager) audit(typ, actor, hostID, terminalID, taskID, msg string) {
	e := core.AuditEntry{Type: typ, ActorID: actor, Message: msg}
	if hostID != "" {
		e.HostID = &hostID
	}
	if terminalID != "" {
		e.TerminalID = &terminalID
	}
	if taskID != "" {
		e.TaskID = &taskID
	}
	if err := m.store.AddAudit(context.Background(), &e); err != nil {
		m.log.Error("write audit entry", "type", typ, "error", err)
	}
}

func (m *Manager) resolveProfile(ctx context.Context, profileID string) (core.Profile, core.Host, core.CredentialSecret, error) {
	var out core.CredentialSecret
	p, err := m.store.GetProfile(ctx, profileID)
	if errors.Is(err, core.ErrNotFound) {
		return p, core.Host{}, out, core.Errorf(400, "invalid_profile", "profile %s does not exist", profileID)
	}
	if err != nil {
		return p, core.Host{}, out, err
	}
	h, err := m.store.GetHost(ctx, p.HostID)
	if errors.Is(err, core.ErrNotFound) {
		return p, h, out, core.Errorf(400, "invalid_host", "host %s referenced by the profile does not exist", p.HostID)
	}
	if err != nil {
		return p, h, out, err
	}
	sealed, err := m.store.GetCredentialSecret(ctx, p.CredentialID)
	if errors.Is(err, core.ErrNotFound) {
		return p, h, out, core.Errorf(400, "invalid_credential", "credential %s referenced by the profile does not exist", p.CredentialID)
	}
	if err != nil {
		return p, h, out, err
	}
	plain, err := m.box.Open(sealed)
	if err != nil {
		return p, h, out, core.Errorf(500, "secret_decrypt_failed", "cannot decrypt credential secret")
	}
	if err := json.Unmarshal(plain, &out); err != nil {
		return p, h, out, core.Errorf(500, "secret_invalid", "stored credential secret is malformed")
	}
	return p, h, out, nil
}

// TestProfile dials and authenticates without opening a shell. When
// trustFingerprint is given and matches the handshake key, the host key is
// persisted. The configuration lock is held from reading the profile until the
// fingerprint is stored so a concurrent host edit cannot make the confirmed
// key belong to a different address.
func (m *Manager) TestProfile(ctx context.Context, profileID, trustFingerprint, actor string) (string, error) {
	m.configMu.RLock()
	defer m.configMu.RUnlock()
	p, h, cred, err := m.resolveProfile(ctx, profileID)
	if err != nil {
		return "", err
	}
	res, err := Dial(ctx, DialOptions{
		Address:          dialAddress(h),
		Username:         p.Username,
		Password:         cred.Password,
		PrivateKey:       []byte(cred.PrivateKey),
		Passphrase:       cred.Passphrase,
		KnownFingerprint: h.HostKey,
		TrustFingerprint: trustFingerprint,
		Timeout:          m.dialTimeout,
	})
	if err != nil {
		m.audit("profile.test_failed", actor, h.ID, "", "", "ssh authentication failed: "+err.Error())
		return "", err
	}
	fp := res.Fingerprint
	_ = res.Client.Close()
	if trustFingerprint != "" && fp != h.HostKey {
		if err := m.store.SetHostKey(ctx, h.ID, fp); err != nil {
			return "", err
		}
		h.HostKey = fp
		m.publish(events.TypeHostUpdated, h)
		m.audit("host.trusted", actor, h.ID, "", "", "trusted host key "+fp)
	}
	m.audit("profile.tested", actor, h.ID, "", "", "ssh authentication succeeded for "+p.Username)
	return fp, nil
}

// CreateTerminal connects a new SSH shell for a profile. The connection is
// established synchronously so host key and authentication failures are
// reported directly; only fully initialized terminals are persisted.
func (m *Manager) CreateTerminal(ctx context.Context, profileID, title, actor string) (core.Terminal, error) {
	// Hold the configuration read lock from resolving the profile until the
	// terminal is registered as starting. Configuration writes (wrapped in
	// WithConfigurationLock by the HTTP layer) therefore either complete
	// before this terminal exists or see it through HasActiveTerminals.
	m.configMu.RLock()
	p, h, cred, err := m.resolveProfile(ctx, profileID)
	if err != nil {
		m.configMu.RUnlock()
		return core.Terminal{}, err
	}
	if title == "" {
		title = p.Name
	}
	now := core.Now()
	term := core.Terminal{
		ID:           store.NewID("term"),
		HostID:       h.ID,
		ProfileID:    p.ID,
		Title:        title,
		Status:       core.TerminalStarting,
		CreatedAt:    now,
		LastActivity: now,
	}
	t := &Terminal{
		id:           term.ID,
		hostID:       h.ID,
		profileID:    p.ID,
		title:        title,
		createdAt:    term.CreatedAt,
		mgr:          m,
		status:       core.TerminalStarting,
		lastActivity: time.Now(),
		startupCh:    make(chan struct{}),
		done:         make(chan struct{}),
		pumpDone:     make(chan struct{}),
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		m.configMu.RUnlock()
		return core.Terminal{}, core.Errorf(503, "shutting_down", "server is shutting down")
	}
	active := 0
	for _, other := range m.terms {
		if other.hostID == h.ID {
			active++
		}
	}
	if active >= m.maxPerHost {
		m.mu.Unlock()
		m.configMu.RUnlock()
		return core.Terminal{}, core.Errorf(409, "too_many_terminals",
			"host %s already has %d active terminals (limit %d)", h.Name, active, m.maxPerHost)
	}
	m.terms[t.id] = t
	m.mu.Unlock()
	// The starting terminal is now visible to HasActiveTerminals; the network
	// connection itself must not block configuration changes.
	m.configMu.RUnlock()

	if err := m.connect(ctx, t, h, p, cred); err != nil {
		t.forceClose()
		select {
		case <-t.done:
		case <-time.After(2 * time.Second):
		}
		m.remove(t)
		m.audit("terminal.connection_failed", actor, h.ID, t.id, "", "terminal could not be established: "+err.Error())
		return core.Terminal{}, err
	}

	t.mu.Lock()
	term.Status = t.status
	err = m.store.CreateTerminalIfAttached(ctx, &term)
	t.persisted = err == nil
	t.mu.Unlock()
	if err != nil {
		t.forceClose()
		select {
		case <-t.done:
		case <-time.After(2 * time.Second):
		}
		m.remove(t)
		m.audit("terminal.connection_failed", actor, h.ID, t.id, "", "terminal could not be persisted: "+err.Error())
		return core.Terminal{}, err
	}
	out := t.snapshot(term)
	m.publish(events.TypeTerminalCreated, out)
	m.audit("terminal.opened", actor, h.ID, t.id, "", fmt.Sprintf("terminal opened for profile %s", p.Name))

	if strings.TrimSpace(p.InitScript) != "" {
		script := p.InitScript
		go func() {
			_, _, err := m.StartTask(context.Background(), StartTaskRequest{
				TerminalID: t.id,
				Command:    script,
				Purpose:    "init",
				ActorID:    "system",
				AgentID:    "terminal-init",
			})
			if err != nil {
				m.audit("task.init_failed", "system", h.ID, t.id, "", "init script failed to start: "+err.Error())
			}
		}()
	}
	return out, nil
}

func (m *Manager) remove(t *Terminal) {
	m.mu.Lock()
	if cur, ok := m.terms[t.id]; ok && cur == t {
		delete(m.terms, t.id)
	}
	m.mu.Unlock()
}

// CloseTerminal closes a terminal. Terminals that are only present in the
// database (already disconnected) are marked closed.
func (m *Manager) CloseTerminal(ctx context.Context, id, actor string) error {
	if t := m.lookup(id); t != nil {
		t.mu.Lock()
		if t.closing {
			t.mu.Unlock()
			return nil
		}
		t.closing = true
		t.mu.Unlock()

		_ = t.write([]byte("exit\n"))
		select {
		case <-t.done:
		case <-time.After(3 * time.Second):
			t.forceClose()
			select {
			case <-t.done:
			case <-time.After(3 * time.Second):
			}
		}
		m.audit("terminal.closed", actor, t.hostID, t.id, "", "terminal closed by user")
		return nil
	}
	term, err := m.store.GetTerminal(ctx, id)
	if errors.Is(err, core.ErrNotFound) {
		return core.NotFound("terminal")
	}
	if err != nil {
		return err
	}
	if term.Status == core.TerminalClosed {
		return nil
	}
	if err := m.store.SetTerminalStatus(ctx, id, core.TerminalClosed, ""); err != nil {
		return err
	}
	m.publish(events.TypeTerminalDeleted, events.IDPayload{ID: id})
	m.audit("terminal.closed", actor, term.HostID, id, "", "terminal closed")
	return nil
}

func (m *Manager) lookup(id string) *Terminal {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.terms[id]
}

// HasActiveTerminals reports whether a host has live terminals.
func (m *Manager) HasActiveTerminals(hostID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.terms {
		if t.hostID == hostID {
			return true
		}
	}
	return false
}

// ProfileHasActiveTerminals reports whether a profile has live terminals.
func (m *Manager) ProfileHasActiveTerminals(profileID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.terms {
		if t.profileID == profileID {
			return true
		}
	}
	return false
}

// ListTerminals returns database terminals overlaid with live memory state.
func (m *Manager) ListTerminals(ctx context.Context) ([]core.Terminal, error) {
	terms, err := m.store.ListTerminals(ctx)
	if err != nil {
		return nil, err
	}
	return m.overlayTerminals(terms), nil
}

// ListTerminalsPage returns one filtered, paginated page of terminals with
// live memory state overlaid on the returned rows.
func (m *Manager) ListTerminalsPage(ctx context.Context, f store.TerminalFilter) ([]core.Terminal, error) {
	terms, err := m.store.ListTerminalsFiltered(ctx, f)
	if err != nil {
		return nil, err
	}
	return m.overlayTerminals(terms), nil
}

func (m *Manager) overlayTerminals(terms []core.Terminal) []core.Terminal {
	m.mu.Lock()
	live := make(map[string]*Terminal, len(m.terms))
	for id, t := range m.terms {
		live[id] = t
	}
	m.mu.Unlock()
	for i := range terms {
		if t, ok := live[terms[i].ID]; ok {
			terms[i] = t.snapshot(terms[i])
		}
	}
	return terms
}

// GetTerminal returns one terminal with live state where available.
func (m *Manager) GetTerminal(ctx context.Context, id string) (core.Terminal, error) {
	if t := m.lookup(id); t != nil {
		base, err := m.store.GetTerminal(ctx, id)
		if err != nil {
			base = core.Terminal{ID: t.id, HostID: t.hostID, ProfileID: t.profileID, Title: t.title}
		}
		return t.snapshot(base), nil
	}
	return m.store.GetTerminal(ctx, id)
}

// StartTaskRequest describes a command submission.
type StartTaskRequest struct {
	TerminalID string
	Command    string
	Purpose    string
	ActorID    string
	AgentID    string
	RequestID  string
}

// StartTask creates and starts a task immediately. It returns replayed=true
// when requestID matched an earlier submission with the same payload.
func (m *Manager) StartTask(ctx context.Context, req StartTaskRequest) (*core.Task, bool, error) {
	if strings.TrimSpace(req.Command) == "" {
		return nil, false, core.Errorf(400, "invalid_command", "command must not be empty")
	}
	if req.ActorID == "" {
		req.ActorID = "api"
	}
	hash := payloadHash(req)

	if req.RequestID != "" {
		existing, err := m.store.GetTaskByRequestID(ctx, req.RequestID)
		if err == nil {
			if existing.PayloadHash != hash {
				return nil, false, core.Errorf(409, "request_conflict",
					"request_id %s was already used with a different payload", req.RequestID)
			}
			return &existing, true, nil
		}
		if !errors.Is(err, core.ErrNotFound) {
			return nil, false, err
		}
	}

	t := m.lookup(req.TerminalID)
	if t == nil {
		if term, err := m.store.GetTerminal(ctx, req.TerminalID); err == nil {
			return nil, false, core.Errorf(409, "terminal_not_connected",
				"terminal %s is %s and cannot accept commands", req.TerminalID, term.Status)
		}
		return nil, false, core.NotFound("terminal")
	}

	// Capture the output limit before taking the terminal mutex: a task keeps
	// the limit that was in force when it was submitted, even if the setting
	// changes while it runs.
	outputLimit := m.outputLimitNow()

	t.mu.Lock()
	if t.current != nil || t.status != core.TerminalIdle {
		busy := t.current != nil || t.status == core.TerminalRunning
		t.mu.Unlock()
		if busy {
			return nil, false, core.Errorf(409, "terminal_busy", "terminal %s already has a running task", req.TerminalID)
		}
		return nil, false, core.Errorf(409, "terminal_not_ready",
			"terminal %s is %s and cannot accept commands", req.TerminalID, t.status)
	}

	taskID := store.NewID("task")
	task := core.Task{
		ID:          taskID,
		TerminalID:  req.TerminalID,
		HostID:      t.hostID,
		Command:     req.Command,
		Purpose:     req.Purpose,
		ActorID:     req.ActorID,
		AgentID:     req.AgentID,
		Status:      core.TaskQueued,
		RequestID:   req.RequestID,
		PayloadHash: hash,
		// The path is fixed at creation so every task row points at its own
		// file, including rejected or awaiting_approval rows that never write
		// one. The file itself is only created when the policy allows running.
		OutputPath: m.outputPath(taskID),
	}
	created, existing, err := m.store.CreateTask(ctx, &task)
	if err != nil {
		t.mu.Unlock()
		return nil, false, err
	}
	if !created {
		t.mu.Unlock()
		if existing.PayloadHash != hash {
			return nil, false, core.Errorf(409, "request_conflict",
				"request_id %s was already used with a different payload", req.RequestID)
		}
		// Idempotent replay returns the existing task and publishes nothing:
		// the task's events were emitted when it was really created.
		return existing, true, nil
	}
	m.publish(events.TypeTaskCreated, task)

	decision, reason, err := m.policy.Evaluate(ctx, PolicyRequest{
		TerminalID: t.id,
		HostID:     t.hostID,
		Command:    req.Command,
		Purpose:    req.Purpose,
		ActorID:    req.ActorID,
		AgentID:    req.AgentID,
	})
	if err != nil {
		t.mu.Unlock()
		_ = m.store.FinishTask(ctx, task.ID, core.TaskFailed, nil, "policy evaluation failed: "+err.Error())
		m.publishTaskUpdated(task.ID)
		return nil, false, err
	}
	if decision == PolicyDeny {
		t.mu.Unlock()
		_ = m.store.FinishTask(ctx, task.ID, core.TaskRejected, nil, reason)
		m.publishTaskUpdated(task.ID)
		m.audit("task.rejected", req.ActorID, task.HostID, task.TerminalID, task.ID, "command rejected by policy: "+reason)
		task.Status = core.TaskRejected
		return &task, false, nil
	}
	if decision == PolicyPending {
		t.mu.Unlock()
		_ = m.store.FinishTask(ctx, task.ID, core.TaskAwaitingApproval, nil, "")
		m.publishTaskUpdated(task.ID)
		m.audit("task.awaiting_approval", req.ActorID, task.HostID, task.TerminalID, task.ID,
			"command is awaiting approval (approval API is not implemented yet)")
		task.Status = core.TaskAwaitingApproval
		return &task, false, nil
	}

	path := task.OutputPath
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.mu.Unlock()
		_ = m.store.FinishTask(ctx, task.ID, core.TaskFailed, nil, "cannot create output file: "+err.Error())
		m.publishTaskUpdated(task.ID)
		return nil, false, core.Errorf(500, "output_file_failed", "cannot create task output file: %v", err)
	}

	token := randomToken()
	ex := newTaskExec(task.ID, token, file, outputLimit, m.outputEmitter())
	t.current = ex
	t.status = core.TerminalRunning
	t.lastActivity = time.Now()

	// Keep t.mu until the command is written. onSessionEnd takes t.mu, so a
	// disconnect racing with task start cannot mark this task unknown and then
	// let the start path overwrite the terminal row with "running" again.
	started := core.Now()
	if err := m.store.StartTask(ctx, task.ID); err != nil {
		m.log.Error("start task", "task", task.ID, "error", err)
	}
	if err := m.store.SetTerminalStatus(ctx, t.id, core.TerminalRunning, ""); err != nil {
		m.log.Error("set terminal running", "terminal", t.id, "error", err)
	}
	if err := m.store.SetTerminalTask(ctx, t.id, task.ID); err != nil {
		m.log.Error("set terminal task", "terminal", t.id, "error", err)
	}

	t.parser.SetToken(token, ex)
	writeErr := t.write([]byte(taskCommand(token, req.Command)))
	if writeErr == nil {
		task.Status = core.TaskRunning
		task.StartedAt = &started
		// Publish while still holding t.mu so the running events are ordered
		// before any completion events from the output pump.
		m.publish(events.TypeTaskUpdated, task)
		m.publish(events.TypeTerminalUpdated, t.snapshotLocked(t.baseTerminal()))
	}
	t.mu.Unlock()
	if writeErr != nil {
		t.finishCurrent(core.TaskUnknown, nil, "cannot write command to the remote shell: "+writeErr.Error(), task.ID)
		return nil, false, core.Errorf(409, "terminal_not_connected", "cannot write to the remote shell: %v", writeErr)
	}

	m.audit("task.started", req.ActorID, task.HostID, task.TerminalID, task.ID,
		fmt.Sprintf("command started (purpose %q)", task.Purpose))
	return &task, false, nil
}

// InterruptTask sends Ctrl-C to the task's terminal.
func (m *Manager) InterruptTask(ctx context.Context, taskID, actor string) (*core.Task, error) {
	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	t := m.lookup(task.TerminalID)
	if t == nil {
		return nil, core.Errorf(409, "terminal_not_connected", "terminal %s is not connected", task.TerminalID)
	}
	t.mu.Lock()
	cur := t.current
	t.mu.Unlock()
	if cur == nil || cur.id != taskID {
		return nil, core.Errorf(409, "task_not_running", "task %s is not running", taskID)
	}
	if err := t.interrupt(); err != nil {
		return nil, core.Errorf(409, "interrupt_failed", "cannot send Ctrl-C: %v", err)
	}
	t.touch()
	m.audit("task.interrupted", actor, task.HostID, task.TerminalID, task.ID, "Ctrl-C sent to the terminal")
	return &task, nil
}

// TaskOutput reads a bounded chunk of task output from disk. The read is
// entirely independent from the SSH pump, and a page never ends in the middle
// of a UTF-8 sequence (unless a single rune exceeds the page).
func (m *Manager) TaskOutput(ctx context.Context, taskID string, offset, limit int64) (core.OutputChunk, error) {
	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		return core.OutputChunk{}, err
	}
	if task.OutputPath == "" {
		return core.OutputChunk{Data: "", NextOffset: 0, HasMore: false}, nil
	}
	chunk, err := ReadOutput(task.OutputPath, offset, limit)
	if errors.Is(err, os.ErrNotExist) {
		return core.OutputChunk{Data: "", NextOffset: 0, HasMore: false}, nil
	}
	return chunk, err
}

// ReadOutput reads up to limit bytes at offset from a task output file and
// trims a trailing partial UTF-8 rune so JSON consumers never lose characters.
func ReadOutput(path string, offset, limit int64) (core.OutputChunk, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 65536
	}
	if limit > 1<<20 {
		limit = 1 << 20
	}
	f, err := os.Open(path)
	if err != nil {
		return core.OutputChunk{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return core.OutputChunk{}, err
	}
	size := st.Size()
	if offset > size {
		offset = size
	}
	buf := make([]byte, limit)
	n, err := f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return core.OutputChunk{}, err
	}
	data := buf[:n]
	next := offset + int64(n)
	if next < size && len(data) > 0 {
		trimmed := trimPartialRune(data)
		if len(trimmed) > 0 {
			data = trimmed
			next = offset + int64(len(trimmed))
		}
	}
	return core.OutputChunk{
		Data:       string(data),
		NextOffset: next,
		HasMore:    next < size,
	}, nil
}

// trimPartialRune drops an incomplete trailing UTF-8 sequence.
func trimPartialRune(b []byte) []byte {
	if len(b) == 0 || utf8.Valid(b) {
		return b
	}
	end := len(b)
	// Find the start of the last rune (at most three continuation bytes back).
	start := end - 1
	for i := 0; i < 3 && start > 0 && b[start]&0xC0 == 0x80; i++ {
		start--
	}
	need := 1
	switch {
	case b[start] < 0x80:
		need = 1
	case b[start]&0xE0 == 0xC0:
		need = 2
	case b[start]&0xF0 == 0xE0:
		need = 3
	case b[start]&0xF8 == 0xF0:
		need = 4
	default:
		return b
	}
	if end-start < need {
		return b[:start]
	}
	// Invalid bytes elsewhere in the page: leave them for JSON replacement.
	return b
}

func payloadHash(req StartTaskRequest) string {
	h := sha256.New()
	io.WriteString(h, req.TerminalID)
	h.Write([]byte{0})
	io.WriteString(h, req.Command)
	h.Write([]byte{0})
	io.WriteString(h, req.Purpose)
	h.Write([]byte{0})
	io.WriteString(h, req.ActorID)
	h.Write([]byte{0})
	io.WriteString(h, req.AgentID)
	return hex.EncodeToString(h.Sum(nil))
}

// reaper closes idle terminals and persists activity timestamps.
func (m *Manager) reaper() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			now := time.Now()
			m.mu.Lock()
			idleTimeout := m.idleTimeout
			terms := make([]*Terminal, 0, len(m.terms))
			for _, t := range m.terms {
				terms = append(terms, t)
			}
			m.mu.Unlock()
			for _, t := range terms {
				t.mu.Lock()
				status := t.status
				closing := t.closing
				running := t.current != nil
				idleFor := now.Sub(t.lastActivity)
				t.mu.Unlock()
				if closing {
					continue
				}
				if running {
					if err := m.store.TouchTerminal(context.Background(), t.id); err != nil {
						m.log.Debug("touch terminal", "terminal", t.id, "error", err)
					}
					continue
				}
				if status == core.TerminalIdle && idleFor >= idleTimeout {
					m.audit("terminal.idle_timeout", "system", t.hostID, t.id, "",
						fmt.Sprintf("terminal idle for more than %s; closing", idleTimeout))
					if err := m.CloseTerminal(context.Background(), t.id, "system"); err != nil {
						m.log.Error("close idle terminal", "terminal", t.id, "error", err)
					}
				}
			}
		}
	}
}

// Close shuts down the manager and disconnects every terminal. Terminals are
// recorded as disconnected (not closed) so a restart keeps history.
func (m *Manager) Close() {
	m.stopOnce.Do(func() { close(m.stop) })
	m.mu.Lock()
	closed := m.closed
	m.closed = true
	terms := make([]*Terminal, 0, len(m.terms))
	for _, t := range m.terms {
		terms = append(terms, t)
	}
	m.mu.Unlock()
	if closed {
		return
	}
	var wg sync.WaitGroup
	for _, t := range terms {
		wg.Add(1)
		go func(t *Terminal) {
			defer wg.Done()
			t.forceClose()
			select {
			case <-t.done:
			case <-time.After(3 * time.Second):
			}
		}(t)
	}
	wg.Wait()
}
