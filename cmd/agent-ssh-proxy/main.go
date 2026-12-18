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
	"io"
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
	"agent-ssh-proxy/internal/events"
	"agent-ssh-proxy/internal/httpapi"
	"agent-ssh-proxy/internal/mcpserver"
	"agent-ssh-proxy/internal/secret"
	"agent-ssh-proxy/internal/sshx"
	"agent-ssh-proxy/internal/store"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// config holds the parsed command line flags.
type config struct {
	listen      string
	dataDir     string
	allowRemote bool
	version     bool
	printToken  bool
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
// --data-dir default, and installs the Chinese usage text.
func registerFlags(fs *flag.FlagSet, defDataDir string) *config {
	c := &config{}
	fs.StringVar(&c.listen, "listen", "127.0.0.1:8080", "HTTP 监听地址，默认 127.0.0.1:8080")
	fs.StringVar(&c.dataDir, "data-dir", defDataDir,
		"数据目录，默认是系统用户配置目录下的 agent-ssh-proxy（如 %AppData%\\agent-ssh-proxy 或 ~/.config/agent-ssh-proxy）")
	fs.BoolVar(&c.allowRemote, "allow-remote", false, "允许监听非回环地址；未指定本参数时拒绝监听非回环地址")
	fs.BoolVar(&c.version, "version", false, "打印版本后退出，不启动服务，不创建或修改任何文件")
	fs.BoolVar(&c.printToken, "print-token", false, "打印数据目录中已有的访问令牌后退出，只读，不创建或修改任何文件")
	fs.Usage = func() { writeUsage(fs.Output()) }
	return c
}

// writeUsage prints the Chinese command line help. Every flag is rendered with
// double dashes regardless of the single-dash form Go's flag package also
// accepts.
func writeUsage(w io.Writer) {
	fmt.Fprint(w, `用法: agent-ssh-proxy [选项]

选项:
  --listen <地址>      HTTP 监听地址（REST、MCP、Web 管理台共用），默认 127.0.0.1:8080
  --data-dir <目录>    数据目录，保存数据库、访问令牌、主密钥和任务输出；默认是系统用户配置目录下的 agent-ssh-proxy（如 %AppData%\agent-ssh-proxy 或 ~/.config/agent-ssh-proxy）
  --allow-remote       允许监听非回环地址；未指定本参数时拒绝监听非回环地址
  --version            打印版本后退出，不启动服务，不创建或修改任何文件
  --print-token        打印数据目录中已有的访问令牌（管理员令牌）后退出，只读，不启动服务，不创建或修改任何文件
  --help               打印本帮助后退出

说明:
  - 所有参数统一使用双横线写法。
  - 解析参数时 --help 最先处理并退出；同时指定 --version 与 --print-token 时 --version 优先。
  - --print-token 可与 --data-dir 组合使用；数据目录或令牌不存在、令牌文件损坏时返回错误且不会创建或覆盖文件，错误信息不回显令牌内容。
  - --print-token 输出的令牌拥有完整管理权限，注意不要泄露到日志或共享终端历史。
`)
}

// run executes the CLI and returns the process exit code: 0 on success
// (including --help, --version and --print-token) and 1 on any failure.
func run(args []string, stdout, stderr io.Writer) int {
	defDataDir, err := defaultDataDir()
	if err != nil {
		fmt.Fprintln(stderr, "agent-ssh-proxy:", err)
		return 1
	}
	fs := flag.NewFlagSet("agent-ssh-proxy", flag.ContinueOnError)
	// Parse errors and help are rendered explicitly below so --help can go to
	// stdout with exit code 0 while parse failures go to stderr.
	fs.SetOutput(io.Discard)
	cfg := registerFlags(fs, defDataDir)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			writeUsage(stdout)
			return 0
		}
		fmt.Fprintf(stderr, "启动参数错误：%v\n\n", err)
		writeUsage(stderr)
		return 1
	}

	// Action precedence: --help is handled during parsing above, then
	// --version, then --print-token; otherwise start the server.
	if cfg.version {
		fmt.Fprintf(stdout, "agent-ssh-proxy %s\n", core.Version)
		return 0
	}
	if cfg.printToken {
		if err := printToken(cfg.dataDir, stdout); err != nil {
			fmt.Fprintln(stderr, "agent-ssh-proxy:", err)
			return 1
		}
		return 0
	}

	if err := serve(fs, cfg, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "agent-ssh-proxy:", err)
		return 1
	}
	return 0
}

// printToken reads and validates the existing API token in dataDir without
// creating or modifying any file, then writes the bare token to stdout.
func printToken(dataDir string, stdout io.Writer) error {
	token, err := readToken(filepath.Join(dataDir, "api_token"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("数据目录 %q 中没有访问令牌文件 api_token；请确认 --data-dir 指向已启动过的数据目录（不会创建新令牌）", dataDir)
		}
		return err
	}
	fmt.Fprintln(stdout, token)
	return nil
}

// serve runs the HTTP proxy server until it is shut down or fails.
func serve(fs *flag.FlagSet, cfg *config, stdout, stderr io.Writer) error {
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	host, _, err := net.SplitHostPort(cfg.listen)
	if err != nil {
		return fmt.Errorf("invalid --listen %q: %w", cfg.listen, err)
	}
	if !isLoopbackHost(host) && !cfg.allowRemote {
		return fmt.Errorf("refusing to listen on non-loopback address %q without --allow-remote", cfg.listen)
	}

	var autostartCtl autostart.Controller
	autostartArgs, argErr := explicitAutostartArgs(fs, cfg)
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

	// One hub feeds the SSE stream and receives events from every source.
	hub := events.NewHub(events.DefaultBufferSize)
	defer hub.Close()
	st.SetEventHub(hub)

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
		Events:              hub,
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
		Events:        hub,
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

	fmt.Fprintf(stdout, "agent-ssh-proxy %s\n", core.Version)
	fmt.Fprintf(stdout, "listening on http://%s\n", addr)
	fmt.Fprintf(stdout, "console: http://%s/#token=%s\n", base, token)
	fmt.Fprintf(stdout, "mcp endpoint: http://%s/mcp\n", base)
	fmt.Fprintf(stdout, "data dir: %s\n", cfg.dataDir)
	fmt.Fprintln(stdout, "press Ctrl-C to stop")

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
		// Close the event hub first so SSE handlers return and Shutdown does
		// not wait for long-lived streams.
		hub.Close()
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

// readToken reads and validates an existing API token file without creating or
// modifying anything. Error messages never include the token contents.
func readToken(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取访问令牌文件失败：%w", err)
	}
	tok := strings.TrimSpace(string(data))
	if len(tok) < 32 || strings.ContainsAny(tok, " \t\r\n") {
		return "", fmt.Errorf("访问令牌文件 %q 无效（长度不足 32 个字符或包含空白字符）；拒绝覆盖该文件", path)
	}
	return tok, nil
}

func loadOrCreateToken(path string) (string, error) {
	if tok, err := readToken(path); err == nil {
		_ = os.Chmod(path, 0o600)
		return tok, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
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
