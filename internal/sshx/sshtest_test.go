package sshx

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
)

// testSSHServer is a minimal in-process SSH server used by the integration
// tests. It accepts password authentication, allocates a "PTY" (the request is
// acknowledged) and runs a real POSIX shell with the SSH channel as its
// stdin/stdout, which is enough to exercise the frame protocol and shell
// semantics (cd/export/exit codes) without depending on a system sshd.
type testSSHServer struct {
	ln          net.Listener
	cfg         *ssh.ServerConfig
	fingerprint string
	shell       string
	shellArgs   []string
	workDir     string

	// stallSetup makes the server ignore session setup requests (pty-req,
	// shell), simulating a malicious or broken server that never answers.
	stallSetup atomic.Bool

	mu    sync.Mutex
	conns []net.Conn
	cmds  []*exec.Cmd
}

func newTestSSHServer(t *testing.T) *testSSHServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "tester" && string(pass) == "s3cret" {
				return nil, nil
			}
			return nil, fmt.Errorf("access denied")
		},
	}
	cfg.AddHostKey(signer)

	shell, args := testShell(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &testSSHServer{
		ln:          ln,
		cfg:         cfg,
		fingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
		shell:       shell,
		shellArgs:   args,
		workDir:     t.TempDir(),
	}
	go s.acceptLoop()
	t.Cleanup(s.Close)
	return s
}

func (s *testSSHServer) Addr() string { return s.ln.Addr().String() }

func (s *testSSHServer) Port() int {
	return s.ln.Addr().(*net.TCPAddr).Port
}

func (s *testSSHServer) Fingerprint() string { return s.fingerprint }

func (s *testSSHServer) acceptLoop() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, conn)
		s.mu.Unlock()
		go s.handleConn(conn)
	}
}

func (s *testSSHServer) handleConn(nc net.Conn) {
	sc, chans, reqs, err := ssh.NewServerConn(nc, s.cfg)
	if err != nil {
		nc.Close()
		return
	}
	go func() {
		for req := range reqs {
			if req.WantReply {
				_ = req.Reply(req.Type == "keepalive@openssh.com", nil)
			}
		}
	}()
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "only sessions are supported")
			continue
		}
		ch, chReqs, err := newChan.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ch, chReqs)
	}
	_ = sc.Wait()
}

func (s *testSSHServer) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	if s.stallSetup.Load() {
		// Read and ignore requests without replying; the client blocks until
		// it cancels.
		for range reqs {
		}
		return
	}
	for req := range reqs {
		switch req.Type {
		case "pty-req", "env":
			_ = req.Reply(true, nil)
		case "window-change":
			// No reply is expected for window-change.
		case "shell":
			_ = req.Reply(true, nil)
			go s.runShell(ch)
		default:
			_ = req.Reply(false, nil)
		}
	}
}

func (s *testSSHServer) runShell(ch ssh.Channel) {
	cmd := exec.Command(s.shell, s.shellArgs...)
	cmd.Dir = s.workDir
	cmd.Env = append(os.Environ(), "PS1=", "PS2=", "PROMPT_COMMAND=", "TERM=dumb")
	cmd.Stdin = ch
	cmd.Stdout = ch
	cmd.Stderr = ch
	if err := cmd.Start(); err != nil {
		ch.Close()
		return
	}
	s.mu.Lock()
	s.cmds = append(s.cmds, cmd)
	s.mu.Unlock()
	_ = cmd.Wait()
	ch.Close()
}

// CloseConnections simulates a network outage by closing every accepted
// connection.
func (s *testSSHServer) CloseConnections() {
	s.mu.Lock()
	conns := append([]net.Conn(nil), s.conns...)
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (s *testSSHServer) Close() {
	_ = s.ln.Close()
	s.CloseConnections()
	s.mu.Lock()
	cmds := append([]*exec.Cmd(nil), s.cmds...)
	s.mu.Unlock()
	for _, cmd := range cmds {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
}

// testShell locates a POSIX shell for the test server. The tests skip when no
// suitable shell is installed.
func testShell(t *testing.T) (string, []string) {
	t.Helper()
	if custom := os.Getenv("AGENT_SSH_PROXY_TEST_SHELL"); custom != "" {
		return custom, []string{"--noprofile", "--norc"}
	}
	var candidates []string
	if runtime.GOOS == "windows" {
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			candidates = append(candidates, filepath.Join(pf, "Git", "bin", "bash.exe"))
		}
		if p, err := exec.LookPath("bash.exe"); err == nil && !strings.Contains(strings.ToLower(p), "windowsapps") {
			candidates = append(candidates, p)
		}
	} else {
		candidates = append(candidates, "/bin/bash", "/usr/bin/bash", "/bin/sh")
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			base := strings.ToLower(filepath.Base(c))
			if strings.Contains(base, "bash") {
				return c, []string{"--noprofile", "--norc"}
			}
			return c, nil
		}
	}
	t.Skip("no POSIX shell available for the in-process SSH server")
	return "", nil
}
