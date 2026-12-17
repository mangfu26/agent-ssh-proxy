//go:build windows || darwin || linux

package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestJoinCommandQuotesAndIsDeterministic(t *testing.T) {
	got := joinCommand(`/opt/my app/agent`, []string{"--note", `a"b`, `c\d`})
	want := `"/opt/my app/agent" "--note" "a\"b" "c\\d"`
	if got != want {
		t.Fatalf("joinCommand = %q, want %q", got, want)
	}
	if again := joinCommand(`/opt/my app/agent`, []string{"--note", `a"b`, `c\d`}); again != got {
		t.Fatalf("joinCommand not deterministic: %q vs %q", again, got)
	}
}

func TestCheckTransientExe(t *testing.T) {
	tempExe := filepath.Join(os.TempDir(), "agent-ssh-proxy-test", "agent-ssh-proxy.exe")
	if err := checkTransientExe(tempExe); !errors.Is(err, ErrTransientExe) {
		t.Fatalf("checkTransientExe(%q) = %v, want ErrTransientExe", tempExe, err)
	}
	if err := checkTransientExe(exePathIn(t.TempDir())); !errors.Is(err, ErrTransientExe) {
		t.Fatalf("temp dir executable was not rejected: %v", err)
	}
	nonTemp := filepath.Join(string(filepath.Separator), "agent-ssh-proxy-not-temp", "agent-ssh-proxy")
	if err := checkTransientExe(nonTemp); err != nil {
		t.Fatalf("checkTransientExe(%q) = %v, want nil", nonTemp, err)
	}
}

func TestEnableRejectsTransientExecutable(t *testing.T) {
	exe := exePathIn(t.TempDir())
	ctl, err := New(exe, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := ctl.Enable(); !errors.Is(err, ErrTransientExe) {
		t.Fatalf("Enable with temp executable = %v, want ErrTransientExe", err)
	}
}

func exePathIn(dir string) string {
	name := "agent-ssh-proxy"
	if os.PathSeparator == '\\' {
		name += ".exe"
	}
	return filepath.Join(dir, name)
}
