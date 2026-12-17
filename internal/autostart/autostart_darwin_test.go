//go:build darwin

package autostart

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRenderLaunchAgentPlist(t *testing.T) {
	exe := `/Applications/Agent & Proxy/agent-ssh-proxy`
	args := []string{"--listen", "127.0.0.1:8080", "--data-dir", `/Users/me/my data`, "--note", `a"b<c>`}
	plist := renderLaunchAgentPlist(exe, args)
	if again := renderLaunchAgentPlist(exe, args); again != plist {
		t.Fatalf("plist rendering is not deterministic")
	}
	for _, want := range []string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<plist version="1.0">`,
		`<key>Label</key>`,
		`<string>com.agent-ssh-proxy</string>`,
		`<key>ProgramArguments</key>`,
		`<key>RunAtLoad</key>`,
		`<true/>`,
		`Agent &amp; Proxy`,
		`a&#34;b&lt;c&gt;`,
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("plist missing %q:\n%s", want, plist)
		}
	}
	parsed, ok, err := parsePlistProgramArguments([]byte(plist))
	if err != nil || !ok {
		t.Fatalf("parse plist: ok=%v err=%v", ok, err)
	}
	want := append([]string{exe}, args...)
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("parsed ProgramArguments = %q, want %q", parsed, want)
	}
}

func TestParsePlistProgramArgumentsRejectsMalformed(t *testing.T) {
	if _, _, err := parsePlistProgramArguments([]byte("<plist><dict>")); err == nil {
		t.Fatalf("expected malformed plist to fail")
	}
	if _, ok, err := parsePlistProgramArguments([]byte("<plist><dict><key>Label</key><string>x</string></dict></plist>")); err != nil || ok {
		t.Fatalf("plist without ProgramArguments = ok %v err %v", ok, err)
	}
}

func TestDarwinLaunchAgentLifecycle(t *testing.T) {
	plistPath := filepath.Join(t.TempDir(), "LaunchAgents", "com.agent-ssh-proxy.plist")
	exe := "/opt/agent-ssh-proxy/agent-ssh-proxy"
	args := []string{"--listen", "127.0.0.1:8080"}
	c := newDarwinController(exe, args, plistPath)

	st, err := c.Inspect()
	if err != nil {
		t.Fatalf("Inspect before enable: %v", err)
	}
	if !st.Supported || st.Mechanism != MechanismMacOSLaunchAgent || st.Enabled || st.Command != "" || st.Stale {
		t.Fatalf("initial status = %+v", st)
	}
	if want := joinCommand(exe, args); st.CurrentCommand != want {
		t.Fatalf("CurrentCommand = %q, want %q", st.CurrentCommand, want)
	}

	st, err = c.Enable()
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if !st.Enabled || st.Stale || st.Command != joinCommand(exe, args) || st.Command != st.CurrentCommand {
		t.Fatalf("status after enable = %+v", st)
	}
	data, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("read plist: %v", err)
	}
	if string(data) != renderLaunchAgentPlist(exe, args) {
		t.Fatalf("plist content mismatch:\n%s", data)
	}

	other := newDarwinController(exe, []string{"--listen", "127.0.0.1:9090"}, plistPath)
	st, err = other.Inspect()
	if err != nil {
		t.Fatalf("Inspect stale: %v", err)
	}
	if !st.Enabled || !st.Stale {
		t.Fatalf("stale status = %+v", st)
	}

	// Enable overwrites a stale registration.
	st, err = other.Enable()
	if err != nil {
		t.Fatalf("repair Enable: %v", err)
	}
	if st.Stale || st.Command != joinCommand(exe, []string{"--listen", "127.0.0.1:9090"}) {
		t.Fatalf("repaired status = %+v", st)
	}

	st, err = c.Disable()
	if err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if st.Enabled || st.Command != "" || st.Stale {
		t.Fatalf("status after disable = %+v", st)
	}
	if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
		t.Fatalf("plist still exists after disable: %v", err)
	}
	if _, err := c.Disable(); err != nil {
		t.Fatalf("second Disable: %v", err)
	}
}

func TestDarwinMalformedPlistTreatedAsDisabled(t *testing.T) {
	plistPath := filepath.Join(t.TempDir(), "com.agent-ssh-proxy.plist")
	if err := os.WriteFile(plistPath, []byte("<plist><dict>"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := newDarwinController("/opt/agent-ssh-proxy/agent-ssh-proxy", nil, plistPath)
	st, err := c.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if st.Enabled || st.Stale || st.Command != "" {
		t.Fatalf("status = %+v", st)
	}
	if _, err := c.Enable(); err != nil {
		t.Fatalf("Enable over malformed plist: %v", err)
	}
	st, err = c.Inspect()
	if err != nil || !st.Enabled || st.Stale {
		t.Fatalf("status after repair = %+v, %v", st, err)
	}
}
