package main

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-ssh-proxy/internal/core"
)

func TestDefaultDataDirJoinsUserConfigDir(t *testing.T) {
	base, err := os.UserConfigDir()
	if err != nil {
		t.Skipf("os.UserConfigDir unavailable on this platform: %v", err)
	}
	dir, err := defaultDataDir()
	if err != nil {
		t.Fatalf("defaultDataDir: %v", err)
	}
	want := filepath.Join(base, "agent-ssh-proxy")
	if dir != want {
		t.Fatalf("defaultDataDir = %q, want %q", dir, want)
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("defaultDataDir = %q, want an absolute path", dir)
	}
}

func TestUsageTextIsChineseAndDoubleDash(t *testing.T) {
	var buf bytes.Buffer
	writeUsage(&buf)
	out := buf.String()
	for _, want := range []string{
		"用法: agent-ssh-proxy",
		"--listen", "--data-dir", "--allow-remote", "--version", "--print-token", "--help",
		"127.0.0.1:8080", "系统用户配置目录", "拒绝监听非回环地址", "管理员令牌",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("usage missing %q", want)
		}
	}
	for _, bad := range []string{"Usage:", " -listen", " -data-dir", " -allow-remote", " -version", " -print-token", " -help"} {
		if strings.Contains(out, bad) {
			t.Errorf("usage unexpectedly contains single-dash form %q", bad)
		}
	}
	if !strings.ContainsFunc(out, func(r rune) bool { return r >= 0x4e00 && r <= 0x9fff }) {
		t.Errorf("usage has no Chinese text")
	}
}

func TestHelpGoesToStdoutAndExitsZero(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		var stdout, stderr bytes.Buffer
		if code := run([]string{arg}, &stdout, &stderr); code != 0 {
			t.Fatalf("%s exit code = %d, want 0 (stderr: %s)", arg, code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("%s wrote to stderr: %q", arg, stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "用法: agent-ssh-proxy") || !strings.Contains(out, "--print-token") {
			t.Errorf("%s stdout does not look like the full usage text: %q", arg, out)
		}
		if strings.Contains(out, "Usage:") || strings.Contains(out, " -listen") {
			t.Errorf("%s stdout contains English or single-dash usage: %q", arg, out)
		}
	}
}

func TestUnknownFlagReportsChineseErrorAndUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--no-such-flag"}, &stdout, &stderr); code == 0 {
		t.Fatalf("unknown flag exit code = 0, want nonzero")
	}
	if stdout.Len() != 0 {
		t.Errorf("unknown flag wrote to stdout: %q", stdout.String())
	}
	errOut := stderr.String()
	for _, want := range []string{"启动参数错误", "用法: agent-ssh-proxy", "--listen", "--print-token"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("unknown flag stderr missing %q: %q", want, errOut)
		}
	}
}

func TestVersionPrintsVersionAndCreatesNoFiles(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "not-created")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--data-dir", dir, "--version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--version exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	want := "agent-ssh-proxy " + core.Version + "\n"
	if stdout.String() != want {
		t.Fatalf("--version stdout = %q, want %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Errorf("--version wrote to stderr: %q", stderr.String())
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("--version created the data directory %q", dir)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("--version created files in %q: %v", base, entries)
	}
}

func TestVersionTakesPrecedenceOverPrintToken(t *testing.T) {
	var stdout, stderr bytes.Buffer
	dir := filepath.Join(t.TempDir(), "missing")
	if code := run([]string{"--print-token", "--data-dir", dir, "--version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--version --print-token exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if want := "agent-ssh-proxy " + core.Version + "\n"; stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestPrintTokenReadsExistingTokenWithoutTouchingFiles(t *testing.T) {
	dir := t.TempDir()
	token := strings.Repeat("a1", 32)
	tokenPath := filepath.Join(dir, "api_token")
	if err := os.WriteFile(tokenPath, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"--data-dir", dir, "--print-token"},
		{"--print-token", "--data-dir", dir},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%v exit code = %d, want 0 (stderr: %s)", args, code, stderr.String())
		}
		if stdout.String() != token+"\n" {
			t.Fatalf("%v stdout = %q, want the bare token line", args, stdout.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("%v wrote to stderr: %q", args, stderr.String())
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "api_token" {
		t.Fatalf("--print-token changed directory entries: %v", entries)
	}
	content, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != token+"\n" {
		t.Fatalf("--print-token modified api_token content: %q", string(content))
	}
	after, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("--print-token modified api_token metadata: before=%v after=%v", before, after)
	}
}

func TestPrintTokenMissingTokenFailsWithoutCreatingFiles(t *testing.T) {
	t.Run("existing empty data dir", func(t *testing.T) {
		dir := t.TempDir()
		var stdout, stderr bytes.Buffer
		if code := run([]string{"--data-dir", dir, "--print-token"}, &stdout, &stderr); code == 0 {
			t.Fatalf("missing token exit code = 0, want nonzero")
		}
		if stdout.Len() != 0 {
			t.Errorf("missing token wrote to stdout: %q", stdout.String())
		}
		errOut := stderr.String()
		if !strings.Contains(errOut, "api_token") || !strings.Contains(errOut, "没有访问令牌") {
			t.Errorf("missing token stderr = %q", errOut)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("--print-token created files in data dir: %v", entries)
		}
	})

	t.Run("missing data dir", func(t *testing.T) {
		base := t.TempDir()
		dir := filepath.Join(base, "missing-data")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"--data-dir", dir, "--print-token"}, &stdout, &stderr); code == 0 {
			t.Fatalf("missing data dir exit code = 0, want nonzero")
		}
		if stdout.Len() != 0 {
			t.Errorf("missing data dir wrote to stdout: %q", stdout.String())
		}
		if stderr.Len() == 0 {
			t.Errorf("missing data dir produced no error message")
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("--print-token created the data directory %q", dir)
		}
	})
}

func TestPrintTokenRejectsCorruptTokenWithoutOverwriting(t *testing.T) {
	cases := map[string]string{
		"too short":  "short-secret\n",
		"whitespace": strings.Repeat("a", 40) + " " + strings.Repeat("b", 23) + "\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			tokenPath := filepath.Join(dir, "api_token")
			if err := os.WriteFile(tokenPath, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			if code := run([]string{"--data-dir", dir, "--print-token"}, &stdout, &stderr); code == 0 {
				t.Fatalf("corrupt token exit code = 0, want nonzero")
			}
			if stdout.Len() != 0 {
				t.Errorf("corrupt token wrote to stdout: %q", stdout.String())
			}
			errOut := stderr.String()
			if errOut == "" {
				t.Errorf("corrupt token produced no error message")
			}
			if strings.Contains(errOut, "short-secret") || strings.Contains(errOut, strings.Repeat("a", 8)) {
				t.Errorf("error message echoed token content: %q", errOut)
			}
			got, err := os.ReadFile(tokenPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != content {
				t.Fatalf("corrupt api_token was modified: %q", string(got))
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() != "api_token" {
				t.Fatalf("--print-token changed directory entries: %v", entries)
			}
		})
	}
}

func TestDataDirFlagDefaultsAndOverride(t *testing.T) {
	def, err := defaultDataDir()
	if err != nil {
		t.Skipf("default data dir unavailable on this platform: %v", err)
	}

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg := registerFlags(fs, def)
	if cfg.dataDir != def {
		t.Fatalf("default --data-dir = %q, want %q", cfg.dataDir, def)
	}
	if cfg.listen != "127.0.0.1:8080" || cfg.allowRemote {
		t.Fatalf("defaults = %+v", cfg)
	}

	custom := filepath.Join(t.TempDir(), "custom-data")
	if err := fs.Parse([]string{"--data-dir", custom}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if cfg.dataDir != custom {
		t.Fatalf("explicit --data-dir = %q, want %q", cfg.dataDir, custom)
	}
}

func TestExplicitAutostartArgs(t *testing.T) {
	// No explicit flags registers no arguments.
	fs := flag.NewFlagSet("defaults", flag.ContinueOnError)
	cfg := registerFlags(fs, t.TempDir())
	if err := fs.Parse(nil); err != nil {
		t.Fatalf("parse defaults: %v", err)
	}
	args, err := explicitAutostartArgs(fs, cfg)
	if err != nil || len(args) != 0 {
		t.Fatalf("default args = %v, %v; want none", args, err)
	}

	// Explicit flags are emitted in fixed order, regardless of input order,
	// and a relative data directory becomes absolute.
	relDir := filepath.Join("relative", "data-dir")
	fs = flag.NewFlagSet("explicit", flag.ContinueOnError)
	cfg = registerFlags(fs, "ignored-default")
	if err := fs.Parse([]string{"--allow-remote", "--data-dir", relDir, "--listen", "127.0.0.1:19090"}); err != nil {
		t.Fatalf("parse explicit: %v", err)
	}
	args, err = explicitAutostartArgs(fs, cfg)
	if err != nil {
		t.Fatalf("explicit args: %v", err)
	}
	wantAbs, err := filepath.Abs(relDir)
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	want := []string{"--listen", "127.0.0.1:19090", "--data-dir", wantAbs, "--allow-remote"}
	if len(args) != len(want) {
		t.Fatalf("explicit args = %v, want %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("explicit args = %v, want %v", args, want)
		}
	}

	// An explicit false --allow-remote is not persisted.
	fs = flag.NewFlagSet("no-remote", flag.ContinueOnError)
	cfg = registerFlags(fs, "ignored-default")
	if err := fs.Parse([]string{"--allow-remote=false"}); err != nil {
		t.Fatalf("parse false: %v", err)
	}
	args, err = explicitAutostartArgs(fs, cfg)
	if err != nil || len(args) != 0 {
		t.Fatalf("--allow-remote=false args = %v, %v; want none", args, err)
	}

	// Exit-only flags (--version, --print-token) are never persisted.
	fs = flag.NewFlagSet("actions", flag.ContinueOnError)
	cfg = registerFlags(fs, "ignored-default")
	if err := fs.Parse([]string{"--version", "--print-token", "--listen", "127.0.0.1:19091"}); err != nil {
		t.Fatalf("parse actions: %v", err)
	}
	args, err = explicitAutostartArgs(fs, cfg)
	if err != nil {
		t.Fatalf("actions args: %v", err)
	}
	want = []string{"--listen", "127.0.0.1:19091"}
	if len(args) != len(want) {
		t.Fatalf("actions args = %v, want %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("actions args = %v, want %v", args, want)
		}
	}
}

func TestLoopbackListenClassification(t *testing.T) {
	tests := map[string]bool{
		"127.0.0.1": true, "::1": true, "[::1]": true,
		"localhost": true, "LOCALHOST": true,
		"": false, "0.0.0.0": false, "::": false,
		"192.0.2.1": false, "example.com": false,
	}
	for host, want := range tests {
		if got := isLoopbackHost(host); got != want {
			t.Errorf("isLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestSecretsPersistAcrossStartup(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "api_token")
	token, err := loadOrCreateToken(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	again, err := loadOrCreateToken(tokenPath)
	if err != nil || token != again || len(token) != 64 {
		t.Fatalf("token did not persist: equal=%v error=%v", token == again, err)
	}
	keyPath := filepath.Join(dir, "master.key")
	key, err := loadOrCreateKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	againKey, err := loadOrCreateKey(keyPath)
	if err != nil || !bytes.Equal(key, againKey) || len(key) != 32 {
		t.Fatalf("master key did not persist: equal=%v error=%v", bytes.Equal(key, againKey), err)
	}
}

func TestCorruptSecretsAreNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	bad := []byte("damaged-but-must-be-preserved\n")
	for _, name := range []string{"master.key", "api_token"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		var err error
		if name == "master.key" {
			_, err = loadOrCreateKey(path)
		} else {
			_, err = loadOrCreateToken(path)
		}
		if err == nil {
			t.Fatalf("expected invalid %s to be rejected", name)
		}
		got, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(got, bad) {
			t.Fatalf("%s was modified after failed load", name)
		}
	}
}
