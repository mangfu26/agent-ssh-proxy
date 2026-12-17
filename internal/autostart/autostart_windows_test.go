//go:build windows

package autostart

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRenderWindowsRunValue(t *testing.T) {
	exe := `C:\Program Files\Agent's Proxy\agent-ssh-proxy.exe`
	args := []string{"--listen", "127.0.0.1:8080", "--data-dir", `C:\my data`, "--note", "it's"}
	wantInner := `Start-Process -FilePath 'C:\Program Files\Agent''s Proxy\agent-ssh-proxy.exe'` +
		` -ArgumentList '--listen','127.0.0.1:8080','--data-dir','"C:\my data"','--note','it''s'` +
		` -WindowStyle Hidden`
	want := `powershell.exe -NoProfile -NonInteractive -WindowStyle Hidden -Command "` + wantInner + `"`
	if got := renderWindowsRunValue(exe, args); got != want {
		t.Fatalf("renderWindowsRunValue =\n%q\nwant\n%q", got, want)
	}
	if again := renderWindowsRunValue(exe, args); again != want {
		t.Fatalf("renderWindowsRunValue is not deterministic:\n%q\n%q", again, want)
	}

	noArgs := renderWindowsRunValue(`C:\bin\agent-ssh-proxy.exe`, nil)
	wantNoArgs := `powershell.exe -NoProfile -NonInteractive -WindowStyle Hidden -Command "` +
		`Start-Process -FilePath 'C:\bin\agent-ssh-proxy.exe' -WindowStyle Hidden"`
	if noArgs != wantNoArgs {
		t.Fatalf("no-args render = %q, want %q", noArgs, wantNoArgs)
	}
}

func randomTestKeyPath(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("random: %v", err)
	}
	return `Software\AgentSshProxyTest-` + hex.EncodeToString(buf)
}

func TestWindowsRegistryRoundTrip(t *testing.T) {
	keyPath := randomTestKeyPath(t)
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, keyPath)
	})
	valueName := "AgentSshProxy"
	exe := `C:\Tools\agent-ssh-proxy\agent-ssh-proxy.exe`
	args := []string{"--listen", "127.0.0.1:8080"}
	c := newWindowsController(exe, args, keyPath, valueName)

	st, err := c.Inspect()
	if err != nil {
		t.Fatalf("Inspect before enable: %v", err)
	}
	if !st.Supported || st.Mechanism != MechanismWindowsRunKey || st.Enabled || st.Command != "" || st.Stale {
		t.Fatalf("initial status = %+v", st)
	}
	if want := renderWindowsRunValue(exe, args); st.CurrentCommand != want {
		t.Fatalf("CurrentCommand = %q, want %q", st.CurrentCommand, want)
	}

	st, err = c.Enable()
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if !st.Enabled || st.Command != st.CurrentCommand || st.Stale {
		t.Fatalf("status after enable = %+v", st)
	}
	if st.Mechanism != MechanismWindowsRunKey {
		t.Fatalf("mechanism = %q", st.Mechanism)
	}
	if st.Command != renderWindowsRunValue(exe, args) {
		t.Fatalf("registered command = %q", st.Command)
	}

	// The value is really stored in the injected test key, not the real Run key.
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("open test key: %v", err)
	}
	stored, typ, err := k.GetStringValue(valueName)
	_ = k.Close()
	if err != nil {
		t.Fatalf("read test value: %v", err)
	}
	if stored != st.Command || typ != registry.SZ {
		t.Fatalf("stored value = %q (type %d), want %q (REG_SZ)", stored, typ, st.Command)
	}

	// Enable is idempotent and can repair a stale registration.
	st, err = c.Enable()
	if err != nil {
		t.Fatalf("second Enable: %v", err)
	}
	if !st.Enabled || st.Stale {
		t.Fatalf("status after second enable = %+v", st)
	}

	// Different arguments make the registration stale.
	other := newWindowsController(exe, []string{"--listen", "127.0.0.1:9090"}, keyPath, valueName)
	st, err = other.Inspect()
	if err != nil {
		t.Fatalf("Inspect stale: %v", err)
	}
	if !st.Enabled || !st.Stale {
		t.Fatalf("stale status = %+v", st)
	}

	// Enable with the new arguments overwrites the value.
	if st, err = other.Enable(); err != nil {
		t.Fatalf("repair Enable: %v", err)
	}
	if st.Stale || st.Command != renderWindowsRunValue(exe, []string{"--listen", "127.0.0.1:9090"}) {
		t.Fatalf("repaired status = %+v", st)
	}

	st, err = c.Disable()
	if err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if st.Enabled || st.Command != "" || st.Stale {
		t.Fatalf("status after disable = %+v", st)
	}
	if _, err := c.Disable(); err != nil {
		t.Fatalf("second Disable: %v", err)
	}
	st, err = c.Inspect()
	if err != nil || st.Enabled {
		t.Fatalf("Inspect after disable = %+v, %v", st, err)
	}
	if strings.Contains(st.Command, "powershell") {
		t.Fatalf("disabled status still exposes a command: %+v", st)
	}
}

func TestWindowsTransientExecutableLeavesRegistryUntouched(t *testing.T) {
	keyPath := randomTestKeyPath(t)
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, keyPath)
	})
	exe := exePathIn(t.TempDir())
	c := newWindowsController(exe, nil, keyPath, "AgentSshProxy")
	if _, err := c.Enable(); !errors.Is(err, ErrTransientExe) {
		t.Fatalf("Enable = %v, want ErrTransientExe", err)
	}
	st, err := c.Inspect()
	if err != nil {
		t.Fatalf("Inspect after rejected enable: %v", err)
	}
	if st.Enabled {
		t.Fatalf("rejected enable wrote a registration: %+v", st)
	}
}
