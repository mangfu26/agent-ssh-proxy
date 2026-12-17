// Command agent-ssh-proxy runs the SSH proxy server: REST API, bundled web
// console and MCP endpoint over a single binary.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"agent-ssh-proxy/internal/autostart"
	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/httpapi"
	"agent-ssh-proxy/internal/mcpserver"
	"agent-ssh-proxy/internal/secret"
	"agent-ssh-proxy/internal/sshx"
	"agent-ssh-proxy/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "agent-ssh-proxy:", err)
		os.Exit(1)
	}
}

// config holds the parsed command line flags.
type config struct {
	listen      string
	dataDir     string
	allowRemote bool
}

// defaultDataDir returns the per-user data directory used when --data-dir is
// not given: the platform configuration directory (os.UserConfigDir) joined
// with "agent-ssh-proxy".
func defaultDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine the user configuration directory; pass --data-dir explicitly: %w", err)
	}
	return filepath.Join(base, "agent-ssh-proxy"), nil
}

// registerFlags defines the command line flags on fs, using defDataDir as the
// --data-dir default.
func registerFlags(fs *flag.FlagSet, defDataDir string) *config {
	c := &config{}
	fs.StringVar(&c.listen, "listen", "127.0.0.1:8080", "HTTP listen address")
	fs.StringVar(&c.dataDir, "data-dir", defDataDir,
		"data directory for the database, token and keys (default: the OS user config directory, e.g. %AppData%\\agent-ssh-proxy on Windows, ~/.config/agent-ssh-proxy on Linux)")
	fs.BoolVar(&c.allowRemote, "allow-remote", false, "allow listening on a non-loopback address")
	return c
}

func run() error {
	defDataDir, err := defaultDataDir()
	if err != nil {
		return err
	}
	cfg := registerFlags(flag.CommandLine, defDataDir)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	host, _, err := net.SplitHostPort(cfg.listen)
	if err != nil {
		return fmt.Errorf("invalid --listen %q: %w", cfg.listen, err)
	}
	if !isLoopbackHost(host) && !cfg.allowRemote {
		return fmt.Errorf("refusing to listen on non-loopback address %q without --allow-remote", cfg.listen)
	}

	var autostartCtl autostart.Controller
	autostartArgs, argErr := explicitAutostartArgs(flag.CommandLine, cfg)
	if argErr != nil {
		logger.Warn("autostart unavailable", "error", argErr)
	} else if exePath, err := currentExecutablePath(); err != nil {
		logger.Warn("autostart unavailable", "error", err)
	} else if ctl, err := autostart.New(exePath, autostartArgs); err != nil {
		logger.Warn("autostart unavailable", "error", err)
	} else {
		autostartCtl = ctl
	}

	if err := os.MkdirAll(cfg.dataDir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	_ = os.Chmod(cfg.dataDir, 0o700)

	token, err := loadOrCreateToken(filepath.Join(cfg.dataDir, "api_token"))
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(cfg.dataDir, "master.key")); errors.Is(err, os.ErrNotExist) {
		if _, dbErr := os.Stat(filepath.Join(cfg.dataDir, "agent-ssh-proxy.db")); dbErr == nil {
			return errors.New("master.key is missing for an existing database; restore the key from the data-directory backup")
		} else if !errors.Is(dbErr, os.ErrNotExist) {
			return fmt.Errorf("check existing database: %w", dbErr)
		}
	}
	key, err := loadOrCreateKey(filepath.Join(cfg.dataDir, "master.key"))
	if err != nil {
		return err
	}
	box, err := secret.NewBox(key)
	if err != nil {
		return err
	}

	st, err := store.Open(filepath.Join(cfg.dataDir, "agent-ssh-proxy.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	settings, err := st.GetSettings(context.Background())
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}

	terms, tasks, err := st.RecoverAfterRestart(context.Background())
	if err != nil {
		return fmt.Errorf("recover state: %w", err)
	}
	if terms > 0 || tasks > 0 {
		logger.Info("recovered previous state", "terminals_disconnected", terms, "tasks_unknown", tasks)
	}

	manager, err := sshx.NewManager(st, box, logger, sshx.Options{
		DataDir:             cfg.dataDir,
		MaxTerminalsPerHost: settings.MaxTerminalsPerHost,
		IdleTimeout:         time.Duration(settings.IdleTimeoutMinutes) * time.Minute,
		DialTimeout:         15 * time.Second,
		StartupTimeout:      20 * time.Second,
		OutputLimit:         int64(settings.TaskOutputLimitMiB) << 20,
	})
	if err != nil {
		return err
	}
	defer manager.Close()

	api := httpapi.New(st, box, manager, logger, httpapi.Options{
		Listen:        cfg.listen,
		DataDir:       cfg.dataDir,
		Token:         token,
		Version:       core.Version,
		Autostart:     autostartCtl,
		AutostartArgs: autostartArgs,
	})
	api.SetMCPHandler(mcpserver.Handler(st, manager, logger, core.Version))

	ln, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	addr := ln.Addr().String()
	base := consoleBase(addr)

	srv := &http.Server{
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	fmt.Printf("agent-ssh-proxy %s\n", core.Version)
	fmt.Printf("listening on http://%s\n", addr)
	fmt.Printf("console: http://%s/#token=%s\n", base, token)
	fmt.Printf("mcp endpoint: http://%s/mcp\n", base)
	fmt.Printf("data dir: %s\n", cfg.dataDir)
	fmt.Println("press Ctrl-C to stop")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Warn("http shutdown", "error", err)
		}
	}
	return nil
}

func isLoopbackHost(host string) bool {
	h := strings.Trim(host, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// consoleBase turns a listen address into a browser friendly host:port.
func consoleBase(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "::0" {
		host = "localhost"
	} else if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

// currentExecutablePath returns the absolute path of the running binary with
// symlinks resolved, as registered for login autostart.
func currentExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	return abs, nil
}

// explicitAutostartArgs collects the flags explicitly passed on the command
// line, in a fixed order (listen, data-dir, allow-remote), for the autostart
// registration command. Relative data directories are made absolute because
// the working directory differs at login time.
func explicitAutostartArgs(fs *flag.FlagSet, cfg *config) ([]string, error) {
	seen := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { seen[f.Name] = true })
	var args []string
	if seen["listen"] {
		args = append(args, "--listen", cfg.listen)
	}
	if seen["data-dir"] {
		abs, err := filepath.Abs(cfg.dataDir)
		if err != nil {
			return nil, fmt.Errorf("resolve --data-dir: %w", err)
		}
		args = append(args, "--data-dir", abs)
	}
	if seen["allow-remote"] && cfg.allowRemote {
		args = append(args, "--allow-remote")
	}
	return args, nil
}

func loadOrCreateToken(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		tok := strings.TrimSpace(string(data))
		if len(tok) < 32 || strings.ContainsAny(tok, " \t\r\n") {
			return "", fmt.Errorf("invalid API token file %q; refusing to overwrite it", path)
		}
		_ = os.Chmod(path, 0o600)
		return tok, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read API token: %w", err)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate api token: %w", err)
	}
	tok := hex.EncodeToString(buf)
	if err := writeNewSecret(path, []byte(tok+"\n")); errors.Is(err, os.ErrExist) {
		return loadOrCreateToken(path)
	} else if err != nil {
		return "", fmt.Errorf("write api token: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return tok, nil
}

func loadOrCreateKey(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		key, decodeErr := hex.DecodeString(strings.TrimSpace(string(data)))
		if decodeErr != nil || len(key) != secret.KeySize {
			return nil, fmt.Errorf("invalid master key file %q; refusing to overwrite it", path)
		}
		_ = os.Chmod(path, 0o600)
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read master key: %w", err)
	}
	key, err := secret.GenerateKey()
	if err != nil {
		return nil, err
	}
	if err := writeNewSecret(path, []byte(hex.EncodeToString(key)+"\n")); errors.Is(err, os.ErrExist) {
		return loadOrCreateKey(path)
	} else if err != nil {
		return nil, fmt.Errorf("write master key: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return key, nil
}

// Exclusive creation prevents a second startup from replacing an existing
// secret. Invalid existing files always require an explicit recovery action.
func writeNewSecret(path string, value []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(value); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
