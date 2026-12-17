// Package autostart manages per-user login autostart registration for the
// agent-ssh-proxy executable. The operating system registration is the single
// source of truth; no database state is kept.
package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Mechanism names reported in Status.
const (
	MechanismWindowsRunKey     = "windows-run-key"
	MechanismMacOSLaunchAgent  = "macos-launch-agent"
	MechanismLinuxSystemdUser  = "linux-systemd-user"
	MechanismLinuxXDGAutostart = "linux-xdg-autostart"
)

// Status describes the operating system autostart registration together with
// what the current executable and arguments would register.
type Status struct {
	Supported      bool   `json:"supported"`
	Enabled        bool   `json:"enabled"`
	Mechanism      string `json:"mechanism"`
	Command        string `json:"command"`
	CurrentCommand string `json:"current_command"`
	Stale          bool   `json:"stale"`
	Reason         string `json:"reason,omitempty"`
}

// Controller inspects and changes the login autostart registration.
type Controller interface {
	Inspect() (Status, error)
	Enable() (Status, error)
	Disable() (Status, error)
}

var (
	// ErrUnsupported is returned when the current environment cannot register
	// login autostart.
	ErrUnsupported = errors.New("autostart is not supported in this environment")
	// ErrTransientExe is returned by Enable when the executable lives inside the
	// operating system temporary directory (for example when started by go run).
	ErrTransientExe = errors.New("cannot register an executable inside the temporary directory")
)

// New returns the controller for the given executable path and startup
// arguments. The path is made absolute so the registration does not depend on
// the working directory at login time.
func New(exePath string, args []string) (Controller, error) {
	if strings.TrimSpace(exePath) == "" {
		return nil, errors.New("autostart: executable path is required")
	}
	abs, err := filepath.Abs(exePath)
	if err != nil {
		return nil, fmt.Errorf("autostart: resolve executable path: %w", err)
	}
	return newController(abs, append([]string(nil), args...))
}

// checkTransientExe rejects executables under the operating system temporary
// directory, which would disappear after a go run session ends.
func checkTransientExe(exePath string) error {
	if isUnderDir(exePath, os.TempDir()) {
		return fmt.Errorf("%w: %s", ErrTransientExe, exePath)
	}
	return nil
}

// isUnderDir reports whether path lies inside dir, resolving symlinks on both
// sides as far as the filesystem allows.
func isUnderDir(path, dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	rel, err := filepath.Rel(canonicalPath(dir), canonicalPath(path))
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// canonicalPath resolves symlinks for the deepest existing ancestor of p and
// rebuilds the remaining path components on top of it.
func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	cur := abs
	rest := ""
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		base := filepath.Base(cur)
		if rest == "" {
			rest = base
		} else {
			rest = filepath.Join(base, rest)
		}
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			return filepath.Join(resolved, rest)
		}
		cur = parent
	}
	return abs
}

// joinCommand renders exePath and args as a deterministic double-quoted command
// string used by the macOS launch agent status comparison.
func joinCommand(exePath string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, quoteCommandArg(exePath))
	for _, a := range args {
		parts = append(parts, quoteCommandArg(a))
	}
	return strings.Join(parts, " ")
}

func quoteCommandArg(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
