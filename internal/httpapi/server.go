// Package httpapi implements the REST API and serves the bundled web console.
package httpapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"agent-ssh-proxy/internal/autostart"
	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
	"agent-ssh-proxy/internal/secret"
	"agent-ssh-proxy/internal/sshx"
	"agent-ssh-proxy/internal/store"
	"agent-ssh-proxy/internal/web"
)

// Options configures the API server. The runtime limits are not part of it:
// they are persisted in the store and applied to the terminal manager, so
// GET /api/settings always reports the live values.
type Options struct {
	Listen  string
	DataDir string
	Token   string
	Version string
	// Autostart is the login autostart controller; nil reports autostart as
	// unavailable.
	Autostart autostart.Controller
	// AutostartArgs are the startup arguments registered for autostart, used
	// to warn when a remote-exposure flag becomes persistent.
	AutostartArgs []string
	// Events is the event hub shared with the store and the SSH manager. When
	// nil the server creates a private hub, so /api/events still works for
	// live events published by the HTTP layer itself.
	Events *events.Hub
}

// sseHeartbeatInterval is how often an idle SSE stream sends a comment frame.
const sseHeartbeatInterval = 15 * time.Second

// Server wires the HTTP API to the store and terminal manager.
type Server struct {
	store         *store.Store
	box           *secret.Box
	manager       *sshx.Manager
	log           *slog.Logger
	opts          Options
	assets        fs.FS
	mux           *http.ServeMux
	mcp           http.Handler
	autostart     autostart.Controller
	autostartArgs []string
	events        *events.Hub
	// heartbeat is the SSE comment interval; tests may shorten it. It is not
	// an externally configurable option.
	heartbeat time.Duration
}

// New builds the API server and its routes.
func New(st *store.Store, box *secret.Box, manager *sshx.Manager, log *slog.Logger, opts Options) *Server {
	if log == nil {
		log = slog.Default()
	}
	hub := opts.Events
	if hub == nil {
		hub = events.NewHub(events.DefaultBufferSize)
	}
	s := &Server{
		store:         st,
		box:           box,
		manager:       manager,
		log:           log,
		opts:          opts,
		assets:        web.Assets(),
		mux:           http.NewServeMux(),
		autostart:     opts.Autostart,
		autostartArgs: append([]string(nil), opts.AutostartArgs...),
		events:        hub,
		heartbeat:     sseHeartbeatInterval,
	}
	s.routes()
	return s
}

// publish broadcasts a resource event when a hub is attached. Publishing is
// non-blocking and safe to call while holding the configuration lock.
func (s *Server) publish(typ string, payload any) {
	if s.events != nil {
		s.events.Publish(typ, payload)
	}
}

// SetMCPHandler mounts the MCP endpoint behind the same auth and origin
// checks as the REST API.
func (s *Server) SetMCPHandler(h http.Handler) {
	s.mcp = h
	s.mux.Handle("/mcp", s.protect(h))
	s.mux.Handle("/mcp/", s.protect(h))
}

func (s *Server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.originAllowed(w, r) {
			return
		}
		if !s.tokenValid(r) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="agent-ssh-proxy"`)
			writeErr(w, http.StatusUnauthorized, "unauthorized", "missing or invalid API token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// configMutation runs a configuration write under the SSH manager's
// configuration lock, so "check active terminals, then write" cannot race with
// terminal creation or host trust persistence. Terminal, task and profile test
// routes must not be wrapped: they take the same lock themselves.
func (s *Server) configMutation(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.manager.WithConfigurationLock(func() {
			next(w, r)
		})
	})
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)

	s.mux.Handle("GET /api/events", s.protect(http.HandlerFunc(s.handleEvents)))
	s.mux.Handle("GET /api/settings", s.protect(http.HandlerFunc(s.handleGetSettings)))
	s.mux.Handle("PUT /api/settings", s.protect(s.configMutation(s.handleUpdateSettings)))
	s.mux.Handle("GET /api/autostart", s.protect(http.HandlerFunc(s.handleGetAutostart)))
	s.mux.Handle("PUT /api/autostart", s.protect(s.configMutation(s.handleUpdateAutostart)))
	s.mux.Handle("GET /api/audit", s.protect(http.HandlerFunc(s.handleAudit)))

	s.mux.Handle("GET /api/hosts", s.protect(http.HandlerFunc(s.handleListHosts)))
	s.mux.Handle("POST /api/hosts", s.protect(s.configMutation(s.handleCreateHost)))
	s.mux.Handle("PUT /api/hosts/{id}", s.protect(s.configMutation(s.handleUpdateHost)))
	s.mux.Handle("DELETE /api/hosts/{id}", s.protect(s.configMutation(s.handleDeleteHost)))

	s.mux.Handle("GET /api/credentials", s.protect(http.HandlerFunc(s.handleListCredentials)))
	s.mux.Handle("POST /api/credentials", s.protect(s.configMutation(s.handleCreateCredential)))
	s.mux.Handle("PUT /api/credentials/{id}", s.protect(s.configMutation(s.handleUpdateCredential)))
	s.mux.Handle("DELETE /api/credentials/{id}", s.protect(s.configMutation(s.handleDeleteCredential)))

	s.mux.Handle("GET /api/profiles", s.protect(http.HandlerFunc(s.handleListProfiles)))
	s.mux.Handle("POST /api/profiles", s.protect(s.configMutation(s.handleCreateProfile)))
	s.mux.Handle("PUT /api/profiles/{id}", s.protect(s.configMutation(s.handleUpdateProfile)))
	s.mux.Handle("DELETE /api/profiles/{id}", s.protect(s.configMutation(s.handleDeleteProfile)))
	s.mux.Handle("POST /api/profiles/{id}/test", s.protect(http.HandlerFunc(s.handleTestProfile)))

	s.mux.Handle("GET /api/terminals", s.protect(http.HandlerFunc(s.handleListTerminals)))
	s.mux.Handle("POST /api/terminals", s.protect(http.HandlerFunc(s.handleCreateTerminal)))
	s.mux.Handle("GET /api/terminals/{id}", s.protect(http.HandlerFunc(s.handleGetTerminal)))
	s.mux.Handle("DELETE /api/terminals/{id}", s.protect(http.HandlerFunc(s.handleDeleteTerminal)))

	s.mux.Handle("GET /api/tasks", s.protect(http.HandlerFunc(s.handleListTasks)))
	s.mux.Handle("POST /api/tasks", s.protect(http.HandlerFunc(s.handleCreateTask)))
	s.mux.Handle("GET /api/tasks/summary", s.protect(http.HandlerFunc(s.handleTaskSummary)))
	s.mux.Handle("GET /api/tasks/{id}", s.protect(http.HandlerFunc(s.handleGetTask)))
	s.mux.Handle("POST /api/tasks/{id}/interrupt", s.protect(http.HandlerFunc(s.handleInterruptTask)))
	s.mux.Handle("GET /api/tasks/{id}/output", s.protect(http.HandlerFunc(s.handleTaskOutput)))

	s.mux.Handle("/api/", s.protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "unknown API endpoint")
	})))

	s.mux.Handle("/", http.HandlerFunc(s.handleStatic))
}

// sshOperationTimeout bounds API-triggered SSH connect/startup operations.
const sshOperationTimeout = 90 * time.Second

// Handler returns the root handler.
func (s *Server) Handler() http.Handler { return s.mux }

// originAllowed rejects cross-origin browser requests. Requests without an
// Origin header (curl, MCP clients, native apps) are allowed.
func (s *Server) originAllowed(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if origin == "null" {
		writeErr(w, http.StatusForbidden, "origin_forbidden", "origin is not allowed")
		return false
	}
	u, err := parseOrigin(origin)
	if err != nil {
		writeErr(w, http.StatusForbidden, "origin_forbidden", "origin is not allowed")
		return false
	}
	if !sameAuthority(u.Scheme, u.Hostname(), u.Port(), r.Host) {
		writeErr(w, http.StatusForbidden, "origin_forbidden", "cross-origin requests are not allowed")
		return false
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Session-Id, Mcp-Protocol-Version")
		w.Header().Set("Vary", "Origin")
		w.WriteHeader(http.StatusNoContent)
		return false
	}
	return true
}

// parseOrigin parses an Origin header value. Only http and https origins with
// an authority and no path, query or fragment are accepted; the scheme is not
// compared with the request transport, so TLS-terminating proxies keep working.
func parseOrigin(origin string) (*url.URL, error) {
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("origin scheme must be http or https")
	}
	if u.Host == "" || u.User != nil {
		return nil, errors.New("origin must contain a host")
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("origin must not contain a path, query or fragment")
	}
	return u, nil
}

// sameAuthority compares an origin authority with a request Host header. Both
// sides get the origin scheme's default port filled in when no port is given
// (http 80, https 443); explicit ports must match exactly. The request's own
// scheme is never inspected, so TLS-terminating proxies keep working when they
// preserve the original Host header.
func sameAuthority(originScheme, originHost, originPort, reqHost string) bool {
	defPort := "80"
	if originScheme == "https" {
		defPort = "443"
	}
	reqName, reqPort := splitAuthority(reqHost)
	if originPort == "" {
		originPort = defPort
	}
	if reqPort == "" {
		reqPort = defPort
	}
	return strings.EqualFold(originHost, reqName) && originPort == reqPort
}

// splitAuthority splits host:port, tolerating bracketed IPv6 without a port.
func splitAuthority(hostport string) (host, port string) {
	if h, p, err := net.SplitHostPort(hostport); err == nil {
		return h, p
	}
	return strings.Trim(hostport, "[]"), ""
}

// tokenValid checks the bearer token in constant time.
func (s *Server) tokenValid(r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	const prefix = "bearer "
	if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return false
	}
	got := strings.TrimSpace(auth[len(prefix):])
	if len(got) != len(s.opts.Token) || s.opts.Token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.opts.Token)) == 1
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.opts.Version})
}

// handleStatic serves the embedded SPA with index.html fallback.
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if clean == "" {
		clean = "index.html"
	}
	name := clean
	if info, err := fs.Stat(s.assets, name); err != nil || info.IsDir() {
		name = "index.html"
	}
	f, err := s.assets.Open(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "web assets are not available")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "cannot read web asset")
		return
	}
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	} else if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	data, err := io.ReadAll(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "cannot read web asset")
		return
	}
	http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(data))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The response is already committed; nothing else to do.
		return
	}
}

func writeErr(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: message, Code: code})
}

func writeAPIError(w http.ResponseWriter, err error) {
	apiErr := core.AsAPIError(err)
	body := errorBody{Error: apiErr.Message, Code: apiErr.Code, Fingerprint: apiErr.Fingerprint}
	writeJSON(w, apiErr.Status, body)
}

type errorBody struct {
	Error       string `json:"error"`
	Code        string `json:"code,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// maxJSONBody bounds decoded request bodies.
const maxJSONBody = 1 << 20

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := decodeBody(w, r, v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json", err.Error())
		return false
	}
	return true
}

// decodeBody reads a single bounded JSON document from the request body and
// returns the reason it could not be decoded. It writes nothing, so callers
// that need a different error code can render the failure themselves.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) error {
	if r.Body == nil {
		return errors.New("request body is required")
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody))
	if err != nil {
		return errors.New("cannot read request body: " + err.Error())
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("request body is required")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(v); err != nil {
		return errors.New("cannot parse request body: " + err.Error())
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("request body must contain a single JSON document")
	}
	return nil
}

func (s *Server) audit(typ, actor, hostID, terminalID, taskID, message string) {
	e := core.AuditEntry{Type: typ, ActorID: actor, Message: message}
	if hostID != "" {
		e.HostID = &hostID
	}
	if terminalID != "" {
		e.TerminalID = &terminalID
	}
	if taskID != "" {
		e.TaskID = &taskID
	}
	if err := s.store.AddAudit(context.Background(), &e); err != nil {
		s.log.Error("write audit entry", "type", typ, "error", err)
	}
}

// deadlineCtx bounds API-triggered SSH operations.
func deadlineCtx(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}
