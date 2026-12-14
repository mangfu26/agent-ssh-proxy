package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/secret"
	"agent-ssh-proxy/internal/sshx"
	"agent-ssh-proxy/internal/store"
)

// newTestSession starts the real Streamable HTTP MCP server over httptest and
// returns an initialized official-SDK client session plus the backing store.
func newTestSession(t *testing.T) (*mcp.ClientSession, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	box, err := secret.NewBox(make([]byte, secret.KeySize))
	if err != nil {
		t.Fatalf("box: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr, err := sshx.NewManager(st, box, log, sshx.Options{DataDir: dir})
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	ts := httptest.NewServer(Handler(st, mgr, log, core.Version))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(func() {
		cancel()
		ts.Close()
		mgr.Close()
		st.Close()
	})

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             ts.URL,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, st
}

// callTool invokes a tool and returns the result.
func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return res
}

func TestToolsListInitializesSchemas(t *testing.T) {
	session, _ := newTestSession(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	want := []string{
		"commands_interrupt", "commands_output", "commands_run", "commands_status",
		"hosts_list", "profiles_list", "terminals_close", "terminals_list", "terminals_open",
	}
	var got []string
	for _, tool := range res.Tools {
		got = append(got, tool.Name)
		if tool.Description == "" {
			t.Errorf("tool %q has no description", tool.Name)
		}
		schema, ok := tool.InputSchema.(map[string]any)
		if !ok {
			t.Fatalf("tool %q input schema = %T, want a JSON object", tool.Name, tool.InputSchema)
		}
		if schema["type"] != "object" {
			t.Errorf("tool %q input schema type = %v, want object", tool.Name, schema["type"])
		}
		if tool.Name == "terminals_close" && !strings.Contains(tool.Description, "unknown") {
			t.Errorf("terminals_close description lost the unknown-outcome warning: %q", tool.Description)
		}
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tools = %v, want %v", got, want)
	}
}

func TestHostsListReturnsStructuredHosts(t *testing.T) {
	session, st := newTestSession(t)
	host := core.Host{Name: "web-1", Address: "10.0.0.5", Port: 22, Notes: "staging", HostKey: "SHA256:pin"}
	if err := st.CreateHost(context.Background(), &host); err != nil {
		t.Fatalf("create host: %v", err)
	}

	res := callTool(t, session, "hosts_list", map[string]any{})
	if res.IsError {
		t.Fatalf("hosts_list failed: %+v", res.Content)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if strings.Contains(string(raw), "SHA256:pin") || strings.Contains(string(raw), "host_key") {
		t.Fatalf("host trust material leaked: %s", raw)
	}
	var out HostsOut
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode hosts: %v", err)
	}
	if len(out.Hosts) != 1 {
		t.Fatalf("hosts = %+v", out.Hosts)
	}
	got := out.Hosts[0]
	if got.ID != host.ID || got.Name != "web-1" || got.Address != "10.0.0.5" || got.Port != 22 || !got.Trusted {
		t.Fatalf("host view = %+v", got)
	}
	if _, err := time.Parse(time.RFC3339, got.CreatedAt); err != nil {
		t.Fatalf("created_at %q is not RFC3339: %v", got.CreatedAt, err)
	}
}

func TestEmptyListsAreArrays(t *testing.T) {
	session, _ := newTestSession(t)
	for _, tool := range []string{"hosts_list", "profiles_list", "terminals_list"} {
		res := callTool(t, session, tool, map[string]any{})
		if res.IsError {
			t.Fatalf("%s failed: %+v", tool, res.Content)
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("%s: marshal structured content: %v", tool, err)
		}
		if strings.Contains(string(raw), ":null") {
			t.Fatalf("%s returned null for an empty list: %s", tool, raw)
		}
		if !strings.Contains(string(raw), "[]") {
			t.Fatalf("%s did not return a JSON array: %s", tool, raw)
		}
	}
}

func TestToolErrorsUseStructuredBody(t *testing.T) {
	session, _ := newTestSession(t)
	res := callTool(t, session, "commands_status", map[string]any{"task_id": "task_missing"})
	if !res.IsError {
		t.Fatalf("commands_status on a missing task did not report an error: %+v", res)
	}
	if len(res.Content) != 1 {
		t.Fatalf("content = %+v", res.Content)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content[0] = %T, want text", res.Content[0])
	}
	var body ToolError
	if err := json.Unmarshal([]byte(text.Text), &body); err != nil {
		t.Fatalf("decode tool error %q: %v", text.Text, err)
	}
	if body.Code != "not_found" || body.Error == "" {
		t.Fatalf("tool error body = %+v", body)
	}
}
