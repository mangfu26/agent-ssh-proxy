//go:build linux

package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeSystemd struct {
	available bool
	enabled   bool
	calls     []string
}

func (f *fakeSystemd) run(args ...string) (string, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	if len(args) == 0 {
		return "", errors.New("missing subcommand")
	}
	if !f.available {
		return "", errors.New("systemctl unavailable")
	}
	switch args[0] {
	case "show-environment":
		return "HOME=/home/test\n", nil
	case "is-enabled":
		if f.enabled {
			return "enabled", nil
		}
		return "disabled", errors.New("exit status 1")
	case "enable":
		f.enabled = true
		return "", nil
	case "disable":
		f.enabled = false
		return "", nil
	case "daemon-reload":
		return "", nil
	default:
		return "", errors.New("unexpected systemctl argument: " + args[0])
	}
}

func (f *fakeSystemd) called(prefix string) bool {
	for _, c := range f.calls {
		if c == prefix || strings.HasPrefix(c, prefix+" ") {
			return true
		}
	}
	return false
}

func linuxTestDirs(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	return filepath.Join(base, "systemd", "user"), filepath.Join(base, "autostart")
}

const linuxTestExe = "/opt/agent-ssh-proxy/agent-ssh-proxy"

func TestRenderSystemdUnit(t *testing.T) {
	got := renderSystemdUnit(linuxTestExe, []string{"--listen", "127.0.0.1:8080", "--note", `a"b\c%$d`})
	want := "[Unit]\n" +
		"Description=Agent SSH Proxy\n" +
		"After=network-online.target\n" +
		"\n" +
		"[Service]\n" +
		"ExecStart=\"/opt/agent-ssh-proxy/agent-ssh-proxy\" \"--listen\" \"127.0.0.1:8080\" \"--note\" \"a\\\"b\\\\c%%$$d\"\n" +
		"Restart=on-failure\n" +
		"RestartSec=3\n" +
		"\n" +
		"[Install]\n" +
		"WantedBy=default.target\n"
	if got != want {
		t.Fatalf("renderSystemdUnit =\n%q\nwant\n%q", got, want)
	}
	if again := renderSystemdUnit(linuxTestExe, []string{"--listen", "127.0.0.1:8080", "--note", `a"b\c%$d`}); again != got {
		t.Fatalf("renderSystemdUnit is not deterministic")
	}
}

func TestRenderDesktopEntry(t *testing.T) {
	got := renderDesktopEntry("/opt/my app/agent", []string{"--data-dir", "/home/me/my data", "--note", "a'b%c"})
	want := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=Agent SSH Proxy\n" +
		"Exec=\"/opt/my app/agent\" --data-dir \"/home/me/my data\" --note \"a'b%%c\"\n" +
		"Terminal=false\n" +
		"X-GNOME-Autostart-enabled=true\n"
	if got != want {
		t.Fatalf("renderDesktopEntry =\n%q\nwant\n%q", got, want)
	}
	if again := renderDesktopEntry("/opt/my app/agent", []string{"--data-dir", "/home/me/my data", "--note", "a'b%c"}); again != got {
		t.Fatalf("renderDesktopEntry is not deterministic")
	}
}

func TestLinuxSystemdLifecycle(t *testing.T) {
	unitDir, desktopDir := linuxTestDirs(t)
	fake := &fakeSystemd{available: true}
	args := []string{"--listen", "127.0.0.1:8080"}
	c := newLinuxController(linuxTestExe, args, unitDir, desktopDir, fake.run)

	st, err := c.Inspect()
	if err != nil {
		t.Fatalf("Inspect before enable: %v", err)
	}
	if !st.Supported || st.Mechanism != MechanismLinuxSystemdUser || st.Enabled || st.Command != "" || st.Stale {
		t.Fatalf("initial status = %+v", st)
	}
	if want := "ExecStart=" + systemdJoin(append([]string{linuxTestExe}, args...)); st.CurrentCommand != want {
		t.Fatalf("CurrentCommand = %q, want %q", st.CurrentCommand, want)
	}

	st, err = c.Enable()
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if !st.Enabled || st.Stale || st.Mechanism != MechanismLinuxSystemdUser {
		t.Fatalf("status after enable = %+v", st)
	}
	if st.Command != st.CurrentCommand || st.Command != "ExecStart="+systemdJoin(append([]string{linuxTestExe}, args...)) {
		t.Fatalf("registered command = %q", st.Command)
	}
	data, err := os.ReadFile(filepath.Join(unitDir, linuxServiceName))
	if err != nil {
		t.Fatalf("read unit: %v", err)
	}
	if string(data) != renderSystemdUnit(linuxTestExe, args) {
		t.Fatalf("unit content mismatch:\n%s", data)
	}
	for _, wantCall := range []string{"daemon-reload", "enable agent-ssh-proxy.service"} {
		if !fake.called(wantCall) {
			t.Fatalf("systemctl call %q missing from %v", wantCall, fake.calls)
		}
	}

	// Different arguments mark the registration stale; Enable repairs it.
	other := newLinuxController(linuxTestExe, []string{"--listen", "127.0.0.1:9090"}, unitDir, desktopDir, fake.run)
	st, err = other.Inspect()
	if err != nil {
		t.Fatalf("Inspect stale: %v", err)
	}
	if !st.Enabled || !st.Stale {
		t.Fatalf("stale status = %+v", st)
	}
	if st, err = other.Enable(); err != nil || st.Stale {
		t.Fatalf("repair Enable: %+v, %v", st, err)
	}

	fake.calls = nil
	st, err = other.Disable()
	if err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if st.Enabled || st.Command != "" || st.Stale || st.Mechanism != MechanismLinuxSystemdUser {
		t.Fatalf("status after disable = %+v", st)
	}
	if _, err := os.Stat(filepath.Join(unitDir, linuxServiceName)); !os.IsNotExist(err) {
		t.Fatalf("unit still exists after disable: %v", err)
	}
	for _, wantCall := range []string{"disable agent-ssh-proxy.service", "daemon-reload"} {
		if !fake.called(wantCall) {
			t.Fatalf("systemctl call %q missing from %v", wantCall, fake.calls)
		}
	}
	if _, err := other.Disable(); err != nil {
		t.Fatalf("second Disable: %v", err)
	}
}

func TestLinuxXDGFallbackLifecycle(t *testing.T) {
	unitDir, desktopDir := linuxTestDirs(t)
	fake := &fakeSystemd{available: false}
	args := []string{"--listen", "127.0.0.1:8080"}
	c := newLinuxController(linuxTestExe, args, unitDir, desktopDir, fake.run)

	st, err := c.Inspect()
	if err != nil {
		t.Fatalf("Inspect before enable: %v", err)
	}
	if !st.Supported || st.Mechanism != MechanismLinuxXDGAutostart || st.Enabled || st.Stale {
		t.Fatalf("initial status = %+v", st)
	}
	if want := "Exec=" + desktopExecValue(append([]string{linuxTestExe}, args...)); st.CurrentCommand != want {
		t.Fatalf("CurrentCommand = %q, want %q", st.CurrentCommand, want)
	}

	st, err = c.Enable()
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if !st.Enabled || st.Stale || st.Mechanism != MechanismLinuxXDGAutostart || st.Command != st.CurrentCommand {
		t.Fatalf("status after enable = %+v", st)
	}
	data, err := os.ReadFile(filepath.Join(desktopDir, linuxDesktopName))
	if err != nil {
		t.Fatalf("read desktop entry: %v", err)
	}
	if string(data) != renderDesktopEntry(linuxTestExe, args) {
		t.Fatalf("desktop content mismatch:\n%s", data)
	}
	for _, wantLine := range []string{
		"Type=Application",
		"Name=Agent SSH Proxy",
		"Terminal=false",
		"X-GNOME-Autostart-enabled=true",
	} {
		if !strings.Contains(string(data), wantLine) {
			t.Fatalf("desktop entry missing %q:\n%s", wantLine, data)
		}
	}
	if fake.called("enable") || fake.called("disable") || fake.called("daemon-reload") {
		t.Fatalf("XDG fallback changed systemd state: %v", fake.calls)
	}

	other := newLinuxController(linuxTestExe, []string{"--listen", "127.0.0.1:9090"}, unitDir, desktopDir, fake.run)
	st, err = other.Inspect()
	if err != nil {
		t.Fatalf("Inspect stale: %v", err)
	}
	if !st.Enabled || !st.Stale || st.Mechanism != MechanismLinuxXDGAutostart {
		t.Fatalf("stale status = %+v", st)
	}

	st, err = other.Disable()
	if err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if st.Enabled || st.Command != "" || st.Stale {
		t.Fatalf("status after disable = %+v", st)
	}
	if _, err := os.Stat(filepath.Join(desktopDir, linuxDesktopName)); !os.IsNotExist(err) {
		t.Fatalf("desktop entry still exists after disable: %v", err)
	}
	if _, err := other.Disable(); err != nil {
		t.Fatalf("second Disable: %v", err)
	}
}

func TestLinuxInspectPrefersSystemdAndDisableClearsBoth(t *testing.T) {
	unitDir, desktopDir := linuxTestDirs(t)
	fake := &fakeSystemd{available: true}
	args := []string{"--listen", "127.0.0.1:8080"}
	c := newLinuxController(linuxTestExe, args, unitDir, desktopDir, fake.run)

	if _, err := c.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	// Simulate a historical XDG registration left behind next to systemd.
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(desktopDir, linuxDesktopName),
		[]byte(renderDesktopEntry(linuxTestExe, args)), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := c.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !st.Enabled || st.Mechanism != MechanismLinuxSystemdUser {
		t.Fatalf("Inspect should report systemd first: %+v", st)
	}

	st, err = c.Disable()
	if err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if st.Enabled {
		t.Fatalf("status after disable = %+v", st)
	}
	for _, name := range []string{
		filepath.Join(unitDir, linuxServiceName),
		filepath.Join(desktopDir, linuxDesktopName),
	} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("%s still exists after disable: %v", name, err)
		}
	}
}

func TestLinuxHistoricalXDGReportedWhenSystemdAvailable(t *testing.T) {
	unitDir, desktopDir := linuxTestDirs(t)
	fake := &fakeSystemd{available: true, enabled: false}
	args := []string{"--listen", "127.0.0.1:8080"}
	c := newLinuxController(linuxTestExe, args, unitDir, desktopDir, fake.run)

	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(desktopDir, linuxDesktopName),
		[]byte(renderDesktopEntry(linuxTestExe, args)), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := c.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !st.Enabled || st.Stale || st.Mechanism != MechanismLinuxXDGAutostart {
		t.Fatalf("historical XDG status = %+v", st)
	}

	fake.calls = nil
	st, err = c.Disable()
	if err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if st.Enabled {
		t.Fatalf("status after disable = %+v", st)
	}
	if !fake.called("disable") || !fake.called("daemon-reload") {
		t.Fatalf("systemd disable was not attempted: %v", fake.calls)
	}
}
