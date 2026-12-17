//go:build windows

package autostart

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	windowsRunKeyPath    = `Software\Microsoft\Windows\CurrentVersion\Run`
	windowsRunValueName  = "AgentSshProxy"
	windowsPowerShellExe = "powershell.exe"
)

type windowsController struct {
	exePath   string
	args      []string
	keyPath   string
	valueName string
}

func newController(exePath string, args []string) (Controller, error) {
	return newWindowsController(exePath, args, windowsRunKeyPath, windowsRunValueName), nil
}

func newWindowsController(exePath string, args []string, keyPath, valueName string) *windowsController {
	return &windowsController{
		exePath:   exePath,
		args:      append([]string(nil), args...),
		keyPath:   keyPath,
		valueName: valueName,
	}
}

// renderWindowsRunValue renders the HKCU Run value. It starts the binary in a
// hidden window through Start-Process; the rendering is deterministic so stale
// detection can compare strings.
func renderWindowsRunValue(exePath string, args []string) string {
	var cmd strings.Builder
	cmd.WriteString("Start-Process -FilePath '")
	cmd.WriteString(psSingleQuote(exePath))
	cmd.WriteString("'")
	if len(args) > 0 {
		parts := make([]string, len(args))
		for i, arg := range args {
			value := arg
			if strings.ContainsAny(value, " \t") {
				value = `"` + value + `"`
			}
			parts[i] = "'" + psSingleQuote(value) + "'"
		}
		cmd.WriteString(" -ArgumentList ")
		cmd.WriteString(strings.Join(parts, ","))
	}
	cmd.WriteString(" -WindowStyle Hidden")
	return windowsPowerShellExe + ` -NoProfile -NonInteractive -WindowStyle Hidden -Command "` + cmd.String() + `"`
}

func psSingleQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func (c *windowsController) Inspect() (Status, error) {
	current := renderWindowsRunValue(c.exePath, c.args)
	st := Status{
		Supported:      true,
		Mechanism:      MechanismWindowsRunKey,
		CurrentCommand: current,
	}
	registered, found, err := readWindowsRunValue(c.keyPath, c.valueName)
	if err != nil {
		return Status{}, err
	}
	if !found {
		return st, nil
	}
	st.Enabled = true
	st.Command = registered
	st.Stale = registered != current
	return st, nil
}

func readWindowsRunValue(keyPath, valueName string) (string, bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("autostart: open registry key: %w", err)
	}
	defer k.Close()
	value, typ, err := k.GetStringValue(valueName)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("autostart: read registry value: %w", err)
	}
	if typ != registry.SZ && typ != registry.EXPAND_SZ {
		return "", false, fmt.Errorf("autostart: registry value %q has unexpected type %d", valueName, typ)
	}
	return value, true, nil
}

func (c *windowsController) Enable() (Status, error) {
	if err := checkTransientExe(c.exePath); err != nil {
		return Status{}, err
	}
	value := renderWindowsRunValue(c.exePath, c.args)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, c.keyPath, registry.SET_VALUE)
	if err != nil {
		return Status{}, fmt.Errorf("autostart: open registry key: %w", err)
	}
	defer k.Close()
	if err := k.SetStringValue(c.valueName, value); err != nil {
		return Status{}, fmt.Errorf("autostart: write registry value: %w", err)
	}
	return c.Inspect()
}

func (c *windowsController) Disable() (Status, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, c.keyPath, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return c.Inspect()
		}
		return Status{}, fmt.Errorf("autostart: open registry key: %w", err)
	}
	defer k.Close()
	if err := k.DeleteValue(c.valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return Status{}, fmt.Errorf("autostart: delete registry value: %w", err)
	}
	return c.Inspect()
}
