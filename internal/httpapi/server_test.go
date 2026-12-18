package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
	"agent-ssh-proxy/internal/secret"
	"agent-ssh-proxy/internal/sshx"
	"agent-ssh-proxy/internal/store"
)

const testToken = "test-token-0123456789abcdef0123456789abcdef"

func newTestServer(t *testing.T) *Server {
	t.Helper()
	return newTestServerWithHub(t, events.NewHub(events.DefaultBufferSize))
}

// newTestServerWithHub builds a test server whose store, manager and HTTP
// layer all publish to hub.
func newTestServerWithHub(t *testing.T, hub *events.Hub) *Server {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	st.SetEventHub(hub)
	box, err := secret.NewBox(make([]byte, secret.KeySize))
	if err != nil {
		t.Fatalf("box: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr, err := sshx.NewManager(st, box, log, sshx.Options{DataDir: dir, Events: hub})
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	t.Cleanup(func() {
		mgr.Close()
		st.Close()
		hub.Close()
	})
	return New(st, box, mgr, log, Options{
		Listen:  "127.0.0.1:8080",
		DataDir: dir,
		Token:   testToken,
		Version: core.Version,
		Events:  hub,
	})
}

type request struct {
	method  string
	path    string
	body    string
	host    string
	origin  string
	token   string
	headers map[string]string
}

func (s *Server) do(t *testing.T, r request) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if r.body != "" {
		body = strings.NewReader(r.body)
	}
	req := httptest.NewRequest(r.method, r.path, body)
	if r.host != "" {
		req.Host = r.host
	} else {
		req.Host = "proxy.test"
	}
	if r.origin != "" {
		req.Header.Set("Origin", r.origin)
	}
	token := r.token
	if token == "" {
		token = testToken
	}
	if token != "-" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range r.headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestHealthzIsPublic(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{method: "GET", path: "/healthz", token: "-"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["status"] != "ok" || body["version"] != core.Version {
		t.Fatalf("health body = %v", body)
	}
}

func TestAPIRequiresBearerToken(t *testing.T) {
	s := newTestServer(t)
	for _, token := range []string{"-", "wrong-token"} {
		rec := s.do(t, request{method: "GET", path: "/api/hosts", token: token})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: status = %d, want 401", token, rec.Code)
		}
		var body errorBody
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.Code != "unauthorized" || body.Error == "" {
			t.Fatalf("401 body = %+v", body)
		}
	}
}

func TestCredentialsAreNeverReturned(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{
		method: "POST", path: "/api/credentials",
		body: `{"name":"deploy key","type":"password","password":"hunter2-secret"}`,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = s.do(t, request{method: "GET", path: "/api/credentials"})
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("hunter2-secret")) {
		t.Fatalf("credential list leaked the secret: %s", rec.Body.String())
	}
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list = %v", list)
	}
	for _, key := range []string{"password", "private_key", "passphrase", "secret"} {
		if _, ok := list[0][key]; ok {
			t.Fatalf("credential payload contains %q", key)
		}
	}
}

func TestHostCRUDShape(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{
		method: "POST", path: "/api/hosts",
		body: `{"name":"web-1","address":"10.0.0.5","notes":"staging"}`,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", rec.Code, rec.Body.String())
	}
	var host core.Host
	if err := json.Unmarshal(rec.Body.Bytes(), &host); err != nil {
		t.Fatalf("decode host: %v", err)
	}
	if host.ID == "" || host.Port != 22 || host.HostKey != "" {
		t.Fatalf("host = %+v", host)
	}
	if _, err := time.Parse(time.RFC3339, host.CreatedAt); err != nil {
		t.Fatalf("created_at %q is not RFC3339: %v", host.CreatedAt, err)
	}

	rec = s.do(t, request{method: "GET", path: "/api/hosts"})
	var hosts []core.Host
	if err := json.Unmarshal(rec.Body.Bytes(), &hosts); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(hosts) != 1 || hosts[0].ID != host.ID {
		t.Fatalf("hosts = %+v", hosts)
	}

	rec = s.do(t, request{
		method: "PUT", path: "/api/hosts/" + host.ID,
		body: `{"name":"web-1b","address":"10.0.0.6","port":2222,"notes":"prod"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &host); err != nil {
		t.Fatalf("decode updated host: %v", err)
	}
	if host.Name != "web-1b" || host.Port != 2222 || host.Address != "10.0.0.6" {
		t.Fatalf("updated host = %+v", host)
	}

	rec = s.do(t, request{method: "DELETE", path: "/api/hosts/" + host.ID})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = s.do(t, request{method: "GET", path: "/api/hosts"})
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty host list = %q, want []", rec.Body.String())
	}
}

func TestEmptyListsAreArrays(t *testing.T) {
	s := newTestServer(t)
	for _, path := range []string{"/api/hosts", "/api/credentials", "/api/profiles", "/api/terminals", "/api/tasks", "/api/audit"} {
		rec := s.do(t, request{method: "GET", path: path})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d: %s", path, rec.Code, rec.Body.String())
		}
		got := strings.TrimSpace(rec.Body.String())
		if !strings.HasPrefix(got, "[") {
			t.Fatalf("%s returned %q, want a JSON array", path, got)
		}
	}
}

func TestSettingsShape(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{method: "GET", path: "/api/settings"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var settings core.Settings
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if settings.MaxTerminalsPerHost != 10 || settings.MCPEndpoint != "/mcp" ||
		settings.IdleTimeoutMinutes != 10 || settings.TaskOutputLimitMiB != 100 ||
		settings.Version != core.Version || settings.Listen == "" || settings.DataDir == "" {
		t.Fatalf("settings = %+v", settings)
	}
	if !strings.Contains(rec.Body.String(), `"data_dir"`) {
		t.Fatalf("settings body = %s", rec.Body.String())
	}
}

func TestSettingsUpdateIsPartialAndLive(t *testing.T) {
	s := newTestServer(t)

	rec := s.do(t, request{
		method: "PUT", path: "/api/settings",
		body: `{"idle_timeout_minutes":45}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("partial update status = %d: %s", rec.Code, rec.Body.String())
	}
	var settings core.Settings
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if settings.IdleTimeoutMinutes != 45 || settings.MaxTerminalsPerHost != 10 || settings.TaskOutputLimitMiB != 100 {
		t.Fatalf("settings after partial update = %+v", settings)
	}

	// The other two fields change and the first one is kept.
	rec = s.do(t, request{
		method: "PUT", path: "/api/settings",
		body: `{"max_terminals_per_host":4,"task_output_limit_mib":250}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("second update status = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if settings.IdleTimeoutMinutes != 45 || settings.MaxTerminalsPerHost != 4 || settings.TaskOutputLimitMiB != 250 {
		t.Fatalf("settings after second update = %+v", settings)
	}

	// GET reports the live, persisted values and the static fields as well.
	rec = s.do(t, request{method: "GET", path: "/api/settings"})
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if settings.IdleTimeoutMinutes != 45 || settings.MaxTerminalsPerHost != 4 ||
		settings.TaskOutputLimitMiB != 250 || settings.MCPEndpoint != "/mcp" || settings.Version != core.Version {
		t.Fatalf("settings after GET = %+v", settings)
	}
	stored, err := s.store.GetSettings(context.Background())
	if err != nil {
		t.Fatalf("store settings: %v", err)
	}
	if stored != (core.RuntimeSettings{IdleTimeoutMinutes: 45, MaxTerminalsPerHost: 4, TaskOutputLimitMiB: 250}) {
		t.Fatalf("stored settings = %+v", stored)
	}

	// Boundary values are accepted.
	rec = s.do(t, request{
		method: "PUT", path: "/api/settings",
		body: `{"idle_timeout_minutes":1,"max_terminals_per_host":100,"task_output_limit_mib":1024}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("boundary status = %d: %s", rec.Code, rec.Body.String())
	}

	// Every change is audited with the old and new value.
	rec = s.do(t, request{method: "GET", path: "/api/audit"})
	var entries []core.AuditEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatalf("decode audit: %v", err)
	}
	var updated int
	var messages []string
	for _, e := range entries {
		if e.Type == "settings.updated" {
			updated++
			messages = append(messages, e.Message)
		}
	}
	if updated != 3 {
		t.Fatalf("settings.updated entries = %d (%v), want 3", updated, messages)
	}
	joined := strings.Join(messages, "\n")
	for _, want := range []string{
		"idle_timeout_minutes 10 -> 45",
		"max_terminals_per_host 10 -> 4",
		"task_output_limit_mib 100 -> 250",
		"idle_timeout_minutes 45 -> 1",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("audit messages %q do not contain %q", joined, want)
		}
	}
}

func TestSettingsUpdateRejectsInvalidValues(t *testing.T) {
	s := newTestServer(t)
	cases := []struct{ name, body string }{
		{"no fields", `{}`},
		{"null fields", `{"idle_timeout_minutes":null}`},
		{"empty body", ``},
		{"wrong type", `{"idle_timeout_minutes":"ten"}`},
		{"idle below minimum", `{"idle_timeout_minutes":0}`},
		{"idle above maximum", `{"idle_timeout_minutes":10081}`},
		{"terminals below minimum", `{"max_terminals_per_host":0}`},
		{"terminals above maximum", `{"max_terminals_per_host":101}`},
		{"output below minimum", `{"task_output_limit_mib":0}`},
		{"output above maximum", `{"task_output_limit_mib":1025}`},
		{"two documents", `{"idle_timeout_minutes":5}{"idle_timeout_minutes":6}`},
	}
	for _, tc := range cases {
		rec := s.do(t, request{method: "PUT", path: "/api/settings", body: tc.body})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400: %s", tc.name, rec.Code, rec.Body.String())
		}
		var body errorBody
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: decode: %v", tc.name, err)
		}
		if body.Code != "invalid_settings" || body.Error == "" {
			t.Fatalf("%s: body = %+v", tc.name, body)
		}
	}

	stored, err := s.store.GetSettings(context.Background())
	if err != nil {
		t.Fatalf("store settings: %v", err)
	}
	if stored != (core.RuntimeSettings{IdleTimeoutMinutes: 10, MaxTerminalsPerHost: 10, TaskOutputLimitMiB: 100}) {
		t.Fatalf("rejected updates changed stored settings: %+v", stored)
	}
	rec := s.do(t, request{method: "GET", path: "/api/audit"})
	if strings.Contains(rec.Body.String(), "settings.updated") {
		t.Fatalf("rejected updates were audited: %s", rec.Body.String())
	}
}

func TestOriginChecks(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{method: "GET", path: "/api/hosts", host: "proxy.test", origin: "http://evil.test"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", rec.Code)
	}
	var body errorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Code != "origin_forbidden" {
		t.Fatalf("cross-origin body = %+v", body)
	}

	rec = s.do(t, request{method: "GET", path: "/api/hosts", host: "proxy.test", origin: "http://proxy.test"})
	if rec.Code != http.StatusOK {
		t.Fatalf("same-origin status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

func TestMCPEndpointUsesSameAuth(t *testing.T) {
	s := newTestServer(t)
	s.SetMCPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0"}`))
	}))
	rec := s.do(t, request{method: "POST", path: "/mcp", token: "-", body: `{}`})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated MCP status = %d, want 401", rec.Code)
	}
	rec = s.do(t, request{method: "POST", path: "/mcp", body: `{}`})
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated MCP status = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestUnknownAPIPathReturnsJSON404(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{method: "GET", path: "/api/nope"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content type = %q", ct)
	}
}

func TestOriginRejectsNonHTTPAndNonOriginValues(t *testing.T) {
	s := newTestServer(t)
	for _, origin := range []string{
		"ftp://proxy.test",
		"file://proxy.test",
		"chrome-extension://proxy.test",
		"http://proxy.test/path",
		"http://proxy.test?query=1",
		"http://proxy.test#frag",
		"http://user:pass@proxy.test",
		"null",
	} {
		rec := s.do(t, request{method: "GET", path: "/api/hosts", host: "proxy.test", origin: origin})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("origin %q: status = %d, want 403: %s", origin, rec.Code, rec.Body.String())
		}
		var body errorBody
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body.Code != "origin_forbidden" {
			t.Fatalf("origin %q: body = %+v", origin, body)
		}
	}
}

func TestOriginAcceptsSameHostHTTPSAndDefaultPorts(t *testing.T) {
	s := newTestServer(t)
	cases := []struct{ host, origin string }{
		{"proxy.test", "http://proxy.test"},
		{"proxy.test", "https://proxy.test"},
		{"proxy.test", "http://proxy.test:80"},
		{"proxy.test", "https://proxy.test:443"},
		{"proxy.test:80", "http://proxy.test"},
		{"proxy.test:443", "https://proxy.test"},
		{"proxy.test:8080", "http://proxy.test:8080"},
		{"proxy.test:8443", "https://proxy.test:8443"},
	}
	for _, tc := range cases {
		rec := s.do(t, request{method: "GET", path: "/api/hosts", host: tc.host, origin: tc.origin})
		if rec.Code != http.StatusOK {
			t.Fatalf("host %q origin %q: status = %d, want 200: %s", tc.host, tc.origin, rec.Code, rec.Body.String())
		}
	}
}

func TestOriginRejectsMismatchedSchemeDefaultPorts(t *testing.T) {
	s := newTestServer(t)
	cases := []struct{ host, origin string }{
		// http's default port is 80, so an explicit :80 origin must not match a :443 host.
		{"proxy.test:443", "http://proxy.test:80"},
		{"proxy.test:443", "http://proxy.test"},
		// https's default port is 443, so an explicit :443 origin must not match an :80 host.
		{"proxy.test:80", "https://proxy.test:443"},
		{"proxy.test:80", "https://proxy.test"},
		{"proxy.test:8443", "https://proxy.test"},
	}
	for _, tc := range cases {
		rec := s.do(t, request{method: "GET", path: "/api/hosts", host: tc.host, origin: tc.origin})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("host %q origin %q: status = %d, want 403: %s", tc.host, tc.origin, rec.Code, rec.Body.String())
		}
	}
}

func TestRequestBodiesAreSingleDocuments(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{
		method: "POST", path: "/api/hosts",
		body: `{"name":"a","address":"10.0.0.1"}{"name":"b","address":"10.0.0.2"}`,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("two documents: status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	var body errorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Code != "invalid_json" {
		t.Fatalf("two documents: body = %+v", body)
	}

	rec = s.do(t, request{
		method: "POST", path: "/api/hosts",
		body: "{\"name\":\"a\",\"address\":\"10.0.0.1\"}\n\t \r\n",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("trailing whitespace: status = %d, want 201: %s", rec.Code, rec.Body.String())
	}

	big := `{"name":"` + strings.Repeat("a", 1<<20) + `","address":"10.0.0.1"}`
	rec = s.do(t, request{method: "POST", path: "/api/hosts", body: big})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body: status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestCredentialUpdatePreservesSecretAndReplacesPassphrase(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{
		method: "POST", path: "/api/credentials",
		body: `{"name":"deploy","type":"private_key","private_key":"KEY1","passphrase":"old"}`,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", rec.Code, rec.Body.String())
	}
	var cred core.Credential
	if err := json.Unmarshal(rec.Body.Bytes(), &cred); err != nil {
		t.Fatalf("decode credential: %v", err)
	}

	// Metadata-only update keeps the stored secret untouched.
	rec = s.do(t, request{
		method: "PUT", path: "/api/credentials/" + cred.ID,
		body: `{"name":"deploy-renamed","type":"private_key"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("rename status = %d: %s", rec.Code, rec.Body.String())
	}
	sec, err := s.openSecret(context.Background(), cred.ID)
	if err != nil {
		t.Fatalf("open secret: %v", err)
	}
	if sec.PrivateKey != "KEY1" || sec.Passphrase != "old" {
		t.Fatalf("secret after rename = %+v", sec)
	}

	// Replacing the key without a passphrase clears the old key's passphrase.
	rec = s.do(t, request{
		method: "PUT", path: "/api/credentials/" + cred.ID,
		body: `{"name":"deploy-renamed","type":"private_key","private_key":"KEY2"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("replace key status = %d: %s", rec.Code, rec.Body.String())
	}
	sec, err = s.openSecret(context.Background(), cred.ID)
	if err != nil {
		t.Fatalf("open secret: %v", err)
	}
	if sec.PrivateKey != "KEY2" || sec.Passphrase != "" {
		t.Fatalf("secret after key replacement = %+v", sec)
	}

	// An explicit passphrase is stored with the new key.
	rec = s.do(t, request{
		method: "PUT", path: "/api/credentials/" + cred.ID,
		body: `{"name":"deploy-renamed","type":"private_key","private_key":"KEY3","passphrase":"new"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("replace key+passphrase status = %d: %s", rec.Code, rec.Body.String())
	}
	sec, err = s.openSecret(context.Background(), cred.ID)
	if err != nil {
		t.Fatalf("open secret: %v", err)
	}
	if sec.PrivateKey != "KEY3" || sec.Passphrase != "new" {
		t.Fatalf("secret after explicit passphrase = %+v", sec)
	}
}

func TestProfileRenameDoesNotTouchIdentity(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{method: "POST", path: "/api/hosts", body: `{"name":"h","address":"10.0.0.9"}`})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create host: %d %s", rec.Code, rec.Body.String())
	}
	var host core.Host
	_ = json.Unmarshal(rec.Body.Bytes(), &host)
	rec = s.do(t, request{method: "POST", path: "/api/credentials", body: `{"name":"c","type":"password","password":"pw"}`})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create credential: %d %s", rec.Code, rec.Body.String())
	}
	var cred core.Credential
	_ = json.Unmarshal(rec.Body.Bytes(), &cred)
	rec = s.do(t, request{
		method: "POST", path: "/api/profiles",
		body: `{"name":"p","host_id":"` + host.ID + `","username":"root","credential_id":"` + cred.ID + `"}`,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create profile: %d %s", rec.Code, rec.Body.String())
	}
	var profile core.Profile
	_ = json.Unmarshal(rec.Body.Bytes(), &profile)

	rec = s.do(t, request{
		method: "PUT", path: "/api/profiles/" + profile.ID,
		body: `{"name":"p2","host_id":"` + host.ID + `","username":"root","credential_id":"` + cred.ID + `"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("rename profile: %d %s", rec.Code, rec.Body.String())
	}
	var updated core.Profile
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode profile: %v", err)
	}
	if updated.Name != "p2" || updated.HostID != host.ID || updated.Username != "root" || updated.CredentialID != cred.ID {
		t.Fatalf("updated profile = %+v", updated)
	}
}
