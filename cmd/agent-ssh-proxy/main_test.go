package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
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
