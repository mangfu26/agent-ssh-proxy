package sshx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

// errOutputLimit marks that a task's output file reached its size limit.
var errOutputLimit = errors.New("task output limit reached")

// task.output events are coalesced: buffered bytes are flushed at most every
// outputEventInterval (and on task completion), and one event carries at most
// maxOutputEventBytes raw bytes. Both only affect live event delivery; the
// output file bytes, size limit and truncation semantics are unchanged.
const (
	outputEventInterval = 75 * time.Millisecond
	maxOutputEventBytes = 32 << 10
)

// taskExec owns the output file and completion state of one running task.
type taskExec struct {
	id    string
	token string

	mu        sync.Mutex
	file      *os.File
	written   int64
	limit     int64
	closed    bool
	truncated bool
	finished  bool

	// emit is the optional task.output event callback. pending holds written
	// bytes not yet delivered as events; pendingOffset is the file byte offset
	// of pending[0]. Pending bytes are trimmed to a complete UTF-8 boundary on
	// non-final flushes, leaving any partial rune for the next flush.
	emit          func(events.TaskOutputPayload)
	pending       []byte
	pendingOffset int64
	flushStop     chan struct{}
}

func newTaskExec(id, token string, file *os.File, limit int64, emit func(events.TaskOutputPayload)) *taskExec {
	e := &taskExec{id: id, token: token, file: file, limit: limit, emit: emit}
	if emit != nil {
		e.flushStop = make(chan struct{})
		go e.flushLoop()
	}
	return e
}

// flushLoop periodically delivers buffered output while a task is running.
func (e *taskExec) flushLoop() {
	ticker := time.NewTicker(outputEventInterval)
	defer ticker.Stop()
	for {
		select {
		case <-e.flushStop:
			return
		case <-ticker.C:
			e.mu.Lock()
			if e.closed {
				e.mu.Unlock()
				return
			}
			e.flushOutputLocked(false)
			e.mu.Unlock()
		}
	}
}

// WriteOutput appends command output, enforcing the size limit. It never
// blocks the SSH output pump on the size limit: once full, data is dropped.
// Event delivery only appends to an in-memory buffer (and at most publishes a
// non-blocking event), so it never changes the file bytes or their order.
func (e *taskExec) WriteOutput(p []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.truncated {
		return nil
	}
	if e.limit > 0 && e.written+int64(len(p)) > e.limit {
		remain := e.limit - e.written
		if remain > 0 {
			start := e.written
			n, _ := e.file.Write(p[:remain])
			e.written += int64(n)
			e.observeOutputLocked(start, p[:n])
		}
		e.truncated = true
		return errOutputLimit
	}
	start := e.written
	n, err := e.file.Write(p)
	e.written += int64(n)
	e.observeOutputLocked(start, p[:n])
	return err
}

// observeOutputLocked buffers successfully written bytes for task.output
// events. e.mu must be held.
func (e *taskExec) observeOutputLocked(start int64, data []byte) {
	if e.emit == nil || len(data) == 0 {
		return
	}
	if len(e.pending) == 0 {
		e.pendingOffset = start
	}
	e.pending = append(e.pending, data...)
	if len(e.pending) >= maxOutputEventBytes {
		e.flushOutputLocked(false)
	}
}

// flushOutputLocked emits buffered output as task.output events. When final is
// false, a trailing incomplete UTF-8 sequence is kept for the next flush so
// emitted offsets stay contiguous and no event contains half a rune; when
// final is true the remaining bytes are emitted as-is (matching ReadOutput at
// end of file). e.mu must be held.
func (e *taskExec) flushOutputLocked(final bool) {
	if e.emit == nil || len(e.pending) == 0 {
		return
	}
	for len(e.pending) > 0 {
		n := len(e.pending)
		if n > maxOutputEventBytes {
			n = maxOutputEventBytes
		}
		chunk := e.pending[:n]
		if !(final && n == len(e.pending)) {
			if trimmed := trimPartialRune(chunk); len(trimmed) != len(chunk) {
				chunk = trimmed
			}
		}
		if len(chunk) == 0 {
			// The pending tail is shorter than one rune; wait for more bytes.
			return
		}
		e.emit(events.TaskOutputPayload{
			TaskID:     e.id,
			Offset:     e.pendingOffset,
			Data:       string(chunk),
			NextOffset: e.pendingOffset + int64(len(chunk)),
		})
		e.pendingOffset += int64(len(chunk))
		rest := e.pending[len(chunk):]
		if len(rest) == 0 {
			e.pending = nil
			return
		}
		e.pending = append([]byte(nil), rest...)
	}
}

// finish returns true exactly once so task completion is recorded once.
func (e *taskExec) finish() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.finished {
		return false
	}
	e.finished = true
	return true
}

func (e *taskExec) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.flushOutputLocked(true)
	e.closed = true
	if e.flushStop != nil {
		close(e.flushStop)
	}
	if e.file != nil {
		_ = e.file.Close()
	}
}

// Terminal is one live SSH shell.
type Terminal struct {
	id        string
	hostID    string
	profileID string
	title     string
	createdAt string

	mgr *Manager

	mu           sync.Mutex
	status       string
	lastActivity time.Time
	lastErr      string
	current      *taskExec
	pid          string
	closing      bool
	startupDone  bool
	startupErr   string
	persisted    bool

	parser frameParser

	client  *ssh.Client
	session *ssh.Session
	stdin   io.WriteCloser

	writeMu sync.Mutex

	startupCh chan struct{}
	endOnce   sync.Once
	done      chan struct{}
	pumpDone  chan struct{}

	keepaliveCancel context.CancelFunc
}

func randomToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// startupCommand disables echo and prompts inside the remote shell, records
// the shell PID and prints a single startup frame. The frame tells us the
// shell is usable and that our line protocol works.
//
// The shell PID is recorded twice: $$ at marker time proves the process that
// answered is the one we started, and __agentx_shell_pid is a shell variable
// that a replacement shell (for example an `exec bash` that keeps the PID)
// loses. The same two values are checked for every task end marker.
func startupCommand(token string) string {
	var b strings.Builder
	b.WriteString("stty -echo 2>/dev/null; PS1=''; PS2=''; PROMPT_COMMAND=''; ")
	b.WriteString("unset PROMPT_COMMAND 2>/dev/null; PROMPT=''; RPROMPT=''; ")
	b.WriteString("__agentx_shell_pid=$$; ")
	b.WriteString(beginMarker(token) + "; ")
	fmt.Fprintf(&b, "printf '\\035\\n\\036AGENTX %s END 0 %%s %%s\\n' \"$$\" \"$__agentx_shell_pid\"", token)
	b.WriteString("\n")
	return b.String()
}

// beginMarker formats the shell command that prints one protocol marker
// preceded by the frame sentinel. See frameSentinel for why the sentinel is
// part of the protocol.
func beginMarker(token string) string {
	return fmt.Sprintf("printf '\\035\\n\\036AGENTX %s BEGIN\\n'", token)
}

// taskCommand runs command inside the persistent shell with eval (so cd and
// exports persist), then prints an end frame containing $?, the current shell
// PID and the startup PID variable.
//
// Everything is one shell syntax unit on a single physical line. The shell
// reads and parses the whole line before it executes anything, so a command
// that reads stdin cannot consume the rc/END commands that follow it. eval
// itself reads stdin from /dev/null: tasks are not interactive, so `read` or
// `cat` get EOF instead of blocking forever (or stealing protocol input).
func taskCommand(token, command string) string {
	return beginMarker(token) + "; " +
		"eval " + shellQuote(command) + " </dev/null; " +
		"__agentx_rc=$?; " +
		fmt.Sprintf("printf '\\035\\n\\036AGENTX %s END %%s %%s %%s\\n' \"$__agentx_rc\" \"$$\" \"$__agentx_shell_pid\"", token) +
		"\n"
}

// dialAddress formats a host address and port for net.Dial. net.JoinHostPort
// brackets IPv6 literals; an address that already carries brackets is
// accepted as-is.
func dialAddress(h core.Host) string {
	host := strings.TrimSpace(h.Address)
	if len(host) > 1 && host[0] == '[' && host[len(host)-1] == ']' {
		host = host[1 : len(host)-1]
	}
	return net.JoinHostPort(host, strconv.Itoa(h.Port))
}

// connect establishes the SSH shell for a terminal and completes the startup
// handshake.
func (m *Manager) connect(ctx context.Context, t *Terminal, h core.Host, p core.Profile, secret core.CredentialSecret) error {
	dialRes, err := Dial(ctx, DialOptions{
		Address:          dialAddress(h),
		Username:         p.Username,
		Password:         secret.Password,
		PrivateKey:       []byte(secret.PrivateKey),
		Passphrase:       secret.Passphrase,
		KnownFingerprint: h.HostKey,
		Timeout:          m.dialTimeout,
	})
	if err != nil {
		t.abortStartup()
		return err
	}
	client := dialRes.Client
	session, stdin, stdout, err := m.openShellSession(ctx, client)
	if err != nil {
		client.Close()
		t.abortStartup()
		return err
	}

	t.client = client
	t.session = session
	t.stdin = stdin
	t.setStatus(core.TerminalStarting)

	// Start keepalive before the pump so onSessionEnd always observes a
	// configured cancel function.
	t.startKeepalive()
	go t.pump(stdout)
	go func() {
		// StdoutPipe must be drained before Wait; pump signals when the remote
		// side closed the channel. Waiting here only reaps session resources.
		<-t.pumpDone
		_ = session.Wait()
	}()

	token := randomToken()
	t.mu.Lock()
	t.startupDone = false
	t.mu.Unlock()
	t.parser.SetToken(token, nil)
	if err := t.write([]byte(startupCommand(token))); err != nil {
		t.forceClose()
		return core.Errorf(502, "shell_failed", "cannot write to remote shell: %v", err)
	}

	select {
	case <-t.startupCh:
	case <-t.done:
		return core.Errorf(502, "shell_failed", "remote shell closed during initialization")
	case <-ctx.Done():
		t.forceClose()
		select {
		case <-t.done:
		case <-time.After(3 * time.Second):
		}
		return core.Errorf(502, "shell_failed", "terminal initialization was cancelled: %v", ctx.Err())
	case <-time.After(m.startupTimeout):
		t.forceClose()
		select {
		case <-t.done:
		case <-time.After(3 * time.Second):
		}
		return core.Errorf(502, "shell_unsupported",
			"the remote shell did not answer the startup frame within %s; only sh, bash and zsh compatible shells are supported", m.startupTimeout)
	}
	t.mu.Lock()
	if t.startupErr != "" {
		msg := t.startupErr
		t.mu.Unlock()
		t.forceClose()
		return core.Errorf(502, "shell_unsupported",
			"the remote shell did not report a usable shell identity: %s", msg)
	}
	if t.status == core.TerminalDisconnected || t.status == core.TerminalClosed {
		t.mu.Unlock()
		return core.Errorf(502, "shell_failed", "remote shell closed during initialization")
	}
	t.status = core.TerminalIdle
	t.lastActivity = time.Now()
	t.mu.Unlock()
	return nil
}

// openShellSession opens a session, PTY and shell on client. ssh library calls
// have no context of their own and block until the server answers, so the
// work runs in a goroutine: cancelling ctx or exceeding the startup timeout
// closes the connection, which aborts the pending SSH requests.
func (m *Manager) openShellSession(ctx context.Context, client *ssh.Client) (*ssh.Session, io.WriteCloser, io.Reader, error) {
	type result struct {
		session *ssh.Session
		stdin   io.WriteCloser
		stdout  io.Reader
		err     error
	}
	done := make(chan result, 1)
	go func() {
		session, err := client.NewSession()
		if err != nil {
			done <- result{err: core.Errorf(502, "ssh_session_failed", "cannot open ssh session: %v", err)}
			return
		}
		stdin, err := session.StdinPipe()
		if err != nil {
			session.Close()
			done <- result{err: core.Errorf(502, "ssh_session_failed", "cannot open session stdin: %v", err)}
			return
		}
		stdout, err := session.StdoutPipe()
		if err != nil {
			session.Close()
			done <- result{err: core.Errorf(502, "ssh_session_failed", "cannot open session stdout: %v", err)}
			return
		}
		session.Stderr = io.Discard
		modes := ssh.TerminalModes{
			ssh.ECHO:          0,
			ssh.TTY_OP_ISPEED: 14400,
			ssh.TTY_OP_OSPEED: 14400,
		}
		if err := session.RequestPty("xterm-256color", 40, 120, modes); err != nil {
			session.Close()
			done <- result{err: core.Errorf(502, "pty_failed", "cannot request a remote PTY: %v", err)}
			return
		}
		if err := session.Shell(); err != nil {
			session.Close()
			done <- result{err: core.Errorf(502, "shell_failed", "cannot start remote shell: %v", err)}
			return
		}
		done <- result{session: session, stdin: stdin, stdout: stdout}
	}()

	timer := time.NewTimer(m.startupTimeout)
	defer timer.Stop()
	select {
	case res := <-done:
		if res.err != nil {
			return nil, nil, nil, res.err
		}
		return res.session, res.stdin, res.stdout, nil
	case <-ctx.Done():
		_ = client.Close()
		<-done
		return nil, nil, nil, core.Errorf(502, "ssh_session_failed", "terminal setup was cancelled: %v", ctx.Err())
	case <-timer.C:
		_ = client.Close()
		<-done
		return nil, nil, nil, core.Errorf(502, "ssh_session_failed",
			"the remote server did not open a shell within %s", m.startupTimeout)
	}
}

func (t *Terminal) setStatus(status string) {
	t.mu.Lock()
	t.status = status
	t.mu.Unlock()
}

// pump reads the remote PTY continuously. Output must always be drained, so
// parsing and disk writes happen inline and never block on API readers. The
// pump owns session teardown: it processes every frame that arrived before EOF
// and only then reports the disconnect, so a task whose END marker was already
// received is never rewritten as unknown by session.Wait.
func (t *Terminal) pump(r io.Reader) {
	defer close(t.pumpDone)
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			events := t.parser.Feed(buf[:n])
			if len(events) > 0 {
				t.handleEvents(events)
			}
		}
		if err != nil {
			msg := "ssh connection lost before the task completed: " + err.Error()
			if errors.Is(err, io.EOF) {
				msg = "remote shell closed before the task completed"
			}
			t.onSessionEnd(msg)
			return
		}
	}
}

func (t *Terminal) handleEvents(events []frameEvent) {
	for _, ev := range events {
		if ev.kind != frameEnd {
			continue
		}
		t.mu.Lock()
		startupPending := !t.startupDone
		cur := t.current
		pid := t.pid
		t.mu.Unlock()

		if startupPending {
			t.mu.Lock()
			if ev.pid == "" || ev.shellPID != ev.pid {
				t.startupErr = fmt.Sprintf("startup marker reported pid %q and shell variable %q", ev.pid, ev.shellPID)
			} else {
				t.pid = ev.pid
			}
			t.startupDone = true
			close(t.startupCh)
			t.mu.Unlock()
			continue
		}
		if cur == nil {
			continue
		}
		if ev.pid == "" || ev.shellPID == "" || pid == "" || ev.pid != pid || ev.shellPID != pid {
			t.finishCurrent(core.TaskUnknown, nil,
				fmt.Sprintf("the remote shell was replaced before the completion marker (expected pid %q, got pid %q and shell variable %q); the task result is unknown",
					pid, ev.pid, ev.shellPID), cur.id)
			continue
		}
		if ev.rc < 0 {
			t.finishCurrent(core.TaskUnknown, nil, "the completion marker did not report an exit status", cur.id)
			continue
		}
		rc := ev.rc
		status := core.TaskSucceeded
		if rc != 0 {
			status = core.TaskFailed
		}
		t.finishCurrent(status, &rc, "", cur.id)
	}
}

// finishCurrent records the outcome of the current task exactly once.
func (t *Terminal) finishCurrent(status string, exit *int, errMsg, taskID string) {
	t.mu.Lock()
	ex := t.current
	if ex == nil || (taskID != "" && ex.id != taskID) {
		t.mu.Unlock()
		return
	}
	t.current = nil
	if t.status == core.TerminalRunning {
		t.status = core.TerminalIdle
	}
	termStatus := t.status
	persisted := t.persisted
	t.lastActivity = time.Now()
	idleSnap := t.snapshotLocked(t.baseTerminal())
	t.mu.Unlock()

	if !ex.finish() {
		return
	}
	ex.close()

	ctx := context.Background()
	if ex.truncated {
		_ = t.mgr.store.MarkTaskTruncated(ctx, ex.id)
		t.mgr.audit("task.output_truncated", "system", t.hostID, t.id, ex.id,
			fmt.Sprintf("task output exceeded the %d byte limit and was truncated", ex.limit))
	}
	if err := t.mgr.store.FinishTask(ctx, ex.id, status, exit, errMsg); err != nil {
		slog.Error("finish task", "task", ex.id, "error", err)
	}
	t.mgr.publishTaskUpdated(ex.id)
	msg := "task finished with status " + status
	if exit != nil {
		msg = fmt.Sprintf("task finished with status %s (exit code %d)", status, *exit)
	} else if errMsg != "" {
		msg = "task finished with status " + status + ": " + errMsg
	}
	t.mgr.audit("task."+status, "system", t.hostID, t.id, ex.id, msg)
	if !persisted {
		return
	}
	switch termStatus {
	case core.TerminalIdle:
		// Only clear the terminal row if it still points at this task: a new
		// task may already have started after current was released.
		changed, err := t.mgr.store.SetTerminalIdleIfTask(ctx, t.id, ex.id)
		if err != nil {
			slog.Error("update terminal status", "terminal", t.id, "error", err)
		} else if changed {
			t.mgr.publish(events.TypeTerminalUpdated, idleSnap)
		}
	case core.TerminalClosed:
		if err := t.mgr.store.SetTerminalStatus(ctx, t.id, termStatus, ""); err != nil {
			slog.Error("update terminal status", "terminal", t.id, "error", err)
		}
	}
}

// onSessionEnd handles disconnects and shell exits. It is idempotent.
func (t *Terminal) onSessionEnd(msg string) {
	t.endOnce.Do(func() {
		t.mu.Lock()
		closing := t.closing
		status := core.TerminalDisconnected
		if closing {
			status = core.TerminalClosed
		}
		t.status = status
		persisted := t.persisted
		lastErr := ""
		if !closing {
			lastErr = msg
		}
		t.lastErr = lastErr
		t.lastActivity = time.Now()
		t.mu.Unlock()

		t.parser.Reset()
		if closing {
			t.finishCurrent(core.TaskCancelled, nil, "terminal was closed", "")
		} else {
			t.finishCurrent(core.TaskUnknown, nil, msg, "")
		}
		if t.keepaliveCancel != nil {
			t.keepaliveCancel()
		}
		if t.stdin != nil {
			_ = t.stdin.Close()
		}
		if t.client != nil {
			_ = t.client.Close()
		}
		if persisted {
			if err := t.mgr.store.SetTerminalStatus(context.Background(), t.id, status, lastErr); err != nil {
				slog.Error("update terminal status", "terminal", t.id, "error", err)
			}
		}
		if closing {
			t.mgr.publish(events.TypeTerminalDeleted, events.IDPayload{ID: t.id})
			t.mgr.audit("terminal.closed", "system", t.hostID, t.id, "", "terminal closed")
		} else {
			t.mgr.publish(events.TypeTerminalUpdated, t.snapshot(t.baseTerminal()))
			t.mgr.audit("terminal.disconnected", "system", t.hostID, t.id, "", msg)
		}
		t.mgr.remove(t)
		close(t.done)
	})
}

// forceClose tears down the SSH connection; onSessionEnd runs from the output
// pump.
func (t *Terminal) forceClose() {
	if t.client != nil {
		_ = t.client.Close()
	}
}

// abortStartup closes done for a terminal whose shell never started. No pump
// or Wait goroutine exists yet, so there is no onSessionEnd to run.
func (t *Terminal) abortStartup() {
	t.endOnce.Do(func() { close(t.done) })
}

func (t *Terminal) startKeepalive() {
	ctx, cancel := context.WithCancel(context.Background())
	t.keepaliveCancel = cancel
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if t.client == nil {
					return
				}
				if _, _, err := t.client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
					_ = t.client.Close()
					return
				}
			}
		}
	}()
}

func (t *Terminal) write(b []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if t.stdin == nil {
		return errors.New("terminal shell is not connected")
	}
	_, err := t.stdin.Write(b)
	return err
}

// touch records operator activity. Only control operations (creating a
// terminal, submitting a task, interrupting a task) refresh it: output and
// keepalives say nothing about whether anyone still uses the terminal, and the
// idle reaper must be able to close a healthy but unused connection.
func (t *Terminal) touch() {
	t.mu.Lock()
	t.lastActivity = time.Now()
	t.mu.Unlock()
}

// interrupt writes Ctrl-C into the remote PTY.
func (t *Terminal) interrupt() error {
	return t.write([]byte{0x03})
}

// baseTerminal returns the immutable terminal fields used to build snapshots.
func (t *Terminal) baseTerminal() core.Terminal {
	return core.Terminal{
		ID:        t.id,
		HostID:    t.hostID,
		ProfileID: t.profileID,
		Title:     t.title,
		CreatedAt: t.createdAt,
	}
}

// snapshot returns a copy of the live state for the API.
func (t *Terminal) snapshot(created core.Terminal) core.Terminal {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.snapshotLocked(created)
}

// snapshotLocked is snapshot for callers that already hold t.mu.
func (t *Terminal) snapshotLocked(created core.Terminal) core.Terminal {
	created.Status = t.status
	created.LastActivity = core.FormatTime(t.lastActivity)
	created.LastError = t.lastErr
	if t.current != nil {
		id := t.current.id
		created.CurrentTaskID = &id
	} else {
		created.CurrentTaskID = nil
	}
	return created
}

// outputPath returns the on-disk output file for a task.
func (m *Manager) outputPath(taskID string) string {
	return filepath.Join(m.outputDir, taskID+".log")
}
