//go:build linux

package autostart

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	linuxServiceName      = "agent-ssh-proxy.service"
	linuxDesktopName      = "agent-ssh-proxy.desktop"
	linuxSystemctlTimeout = 5 * time.Second
)

// systemdRunner runs a systemctl --user subcommand and returns its trimmed
// combined output. Tests inject a fake runner.
type systemdRunner func(args ...string) (string, error)

type linuxController struct {
	exePath    string
	args       []string
	unitDir    string
	desktopDir string
	run        systemdRunner
}

func newController(exePath string, args []string) (Controller, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return nil, fmt.Errorf("autostart: determine config directory: %w", err)
		}
		configDir = filepath.Join(home, ".config")
	}
	return newLinuxController(
		exePath,
		args,
		filepath.Join(configDir, "systemd", "user"),
		filepath.Join(configDir, "autostart"),
		execSystemctl,
	), nil
}

func newLinuxController(exePath string, args []string, unitDir, desktopDir string, run systemdRunner) *linuxController {
	return &linuxController{
		exePath:    exePath,
		args:       append([]string(nil), args...),
		unitDir:    unitDir,
		desktopDir: desktopDir,
		run:        run,
	}
}

func execSystemctl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), linuxSystemctlTimeout)
	defer cancel()
	full := append([]string{"--user"}, args...)
	out, err := exec.CommandContext(ctx, "systemctl", full...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (c *linuxController) unitPath() string {
	return filepath.Join(c.unitDir, linuxServiceName)
}

func (c *linuxController) desktopPath() string {
	return filepath.Join(c.desktopDir, linuxDesktopName)
}

func (c *linuxController) probeSystemd() bool {
	_, err := c.run("show-environment")
	return err == nil
}

func (c *linuxController) systemdEnabled() bool {
	out, err := c.run("is-enabled", linuxServiceName)
	return err == nil && strings.TrimSpace(out) == "enabled"
}

func (c *linuxController) systemdExecLine() string {
	return "ExecStart=" + systemdJoin(append([]string{c.exePath}, c.args...))
}

func (c *linuxController) desktopExecLine() string {
	return "Exec=" + desktopExecValue(append([]string{c.exePath}, c.args...))
}

// renderSystemdUnit renders the user service unit. Restart=on-failure keeps
// the service alive after unexpected exits.
func renderSystemdUnit(exePath string, args []string) string {
	return "[Unit]\n" +
		"Description=Agent SSH Proxy\n" +
		"After=network-online.target\n" +
		"\n" +
		"[Service]\n" +
		"ExecStart=" + systemdJoin(append([]string{exePath}, args...)) + "\n" +
		"Restart=on-failure\n" +
		"RestartSec=3\n" +
		"\n" +
		"[Install]\n" +
		"WantedBy=default.target\n"
}

// renderDesktopEntry renders the XDG autostart desktop entry.
func renderDesktopEntry(exePath string, args []string) string {
	return "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=Agent SSH Proxy\n" +
		"Exec=" + desktopExecValue(append([]string{exePath}, args...)) + "\n" +
		"Terminal=false\n" +
		"X-GNOME-Autostart-enabled=true\n"
}

func systemdJoin(args []string) string {
	parts := make([]string, len(args))
	for i, arg := range args {
		parts[i] = systemdQuote(arg)
	}
	return strings.Join(parts, " ")
}

func systemdQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '%':
			b.WriteString("%%")
		case '$':
			b.WriteString("$$")
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func desktopExecValue(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = desktopQuoteArg(arg)
	}
	line := strings.Join(quoted, " ")
	// The desktop entry value is a string: backslash is escaped once more
	// before the Exec quoting layer is applied.
	return strings.ReplaceAll(line, `\`, `\\`)
}

func desktopQuoteArg(arg string) string {
	arg = strings.ReplaceAll(arg, "%", "%%")
	if arg == "" || strings.ContainsAny(arg, " \t\n\"'\\><~|&;$*?#()`") {
		var b strings.Builder
		b.WriteByte('"')
		for _, r := range arg {
			switch r {
			case '"', '`', '$', '\\':
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		b.WriteByte('"')
		return b.String()
	}
	return arg
}

func readExecLine(path, prefix string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("autostart: read %s: %w", path, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) {
			return trimmed, true, nil
		}
	}
	return "", false, nil
}

func (c *linuxController) Inspect() (Status, error) {
	systemdAvailable := c.probeSystemd()
	st := Status{
		Supported: true,
		Mechanism: MechanismLinuxXDGAutostart,
	}
	if systemdAvailable {
		st.Mechanism = MechanismLinuxSystemdUser
	}
	currentSystemd := c.systemdExecLine()
	currentDesktop := c.desktopExecLine()

	// Historical registrations may live in either location. A systemd unit is
	// active only when the unit file exists and systemd reports it enabled.
	unitLine, unitExists, err := readExecLine(c.unitPath(), "ExecStart=")
	if err != nil {
		return Status{}, err
	}
	if systemdAvailable && unitExists && c.systemdEnabled() {
		st.Mechanism = MechanismLinuxSystemdUser
		st.Enabled = true
		st.Command = unitLine
		st.CurrentCommand = currentSystemd
		st.Stale = unitLine != currentSystemd
		return st, nil
	}

	desktopLine, desktopExists, err := readExecLine(c.desktopPath(), "Exec=")
	if err != nil {
		return Status{}, err
	}
	if desktopExists {
		st.Mechanism = MechanismLinuxXDGAutostart
		st.Enabled = true
		st.Command = desktopLine
		st.CurrentCommand = currentDesktop
		st.Stale = desktopLine != currentDesktop
		return st, nil
	}

	if systemdAvailable {
		st.CurrentCommand = currentSystemd
	} else {
		st.CurrentCommand = currentDesktop
	}
	return st, nil
}

func (c *linuxController) Enable() (Status, error) {
	if err := checkTransientExe(c.exePath); err != nil {
		return Status{}, err
	}
	if c.probeSystemd() {
		return c.enableSystemd()
	}
	return c.enableXDG()
}

func (c *linuxController) enableSystemd() (Status, error) {
	if err := os.MkdirAll(c.unitDir, 0o755); err != nil {
		return Status{}, fmt.Errorf("autostart: create systemd user directory: %w", err)
	}
	unit := renderSystemdUnit(c.exePath, c.args)
	if err := os.WriteFile(c.unitPath(), []byte(unit), 0o644); err != nil {
		return Status{}, fmt.Errorf("autostart: write systemd unit: %w", err)
	}
	if _, err := c.run("daemon-reload"); err != nil {
		return Status{}, fmt.Errorf("autostart: systemctl daemon-reload: %w", err)
	}
	if _, err := c.run("enable", linuxServiceName); err != nil {
		return Status{}, fmt.Errorf("autostart: systemctl enable: %w", err)
	}
	return c.Inspect()
}

func (c *linuxController) enableXDG() (Status, error) {
	if err := os.MkdirAll(c.desktopDir, 0o755); err != nil {
		return Status{}, fmt.Errorf("autostart: create autostart directory: %w", err)
	}
	entry := renderDesktopEntry(c.exePath, c.args)
	if err := os.WriteFile(c.desktopPath(), []byte(entry), 0o644); err != nil {
		return Status{}, fmt.Errorf("autostart: write desktop entry: %w", err)
	}
	return c.Inspect()
}

func (c *linuxController) Disable() (Status, error) {
	systemdAvailable := c.probeSystemd()
	_, statErr := os.Stat(c.unitPath())
	unitExists := statErr == nil
	if unitExists || systemdAvailable {
		_, _ = c.run("disable", linuxServiceName)
	}
	if err := os.Remove(c.unitPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Status{}, fmt.Errorf("autostart: remove systemd unit: %w", err)
	}
	if unitExists || systemdAvailable {
		_, _ = c.run("daemon-reload")
	}
	if err := os.Remove(c.desktopPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Status{}, fmt.Errorf("autostart: remove desktop entry: %w", err)
	}
	return c.Inspect()
}
