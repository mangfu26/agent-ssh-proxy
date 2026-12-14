// Package mcpserver exposes the proxy over the Model Context Protocol using
// the official Go SDK (Streamable HTTP transport).
package mcpserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/sshx"
	"agent-ssh-proxy/internal/store"
)

// ToolError is the structured error payload returned inside tool results.
type ToolError struct {
	Error       string `json:"error"`
	Code        string `json:"code,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// HostView is a host without trust material.
type HostView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Address   string `json:"address"`
	Port      int    `json:"port"`
	Notes     string `json:"notes"`
	Trusted   bool   `json:"trusted"`
	CreatedAt string `json:"created_at"`
}

// Handler returns the Streamable HTTP handler for the MCP endpoint.
func Handler(st *store.Store, mgr *sshx.Manager, log *slog.Logger, version string) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "agent-ssh-proxy",
		Title:   "Agent SSH Proxy",
		Version: version,
	}, &mcp.ServerOptions{
		Instructions: "Manage SSH hosts, profiles and terminals. Commands run asynchronously in a persistent remote shell. " +
			"Poll commands_status and read commands_output. A task that never reported a completion marker " +
			"(disconnect, exec, shell exit) is marked unknown; never automatically retry unknown or failed commands. " +
			"Host trust must be established from the web console; this server never reveals credential secrets.",
		Logger: log,
	})

	addTools(srv, st, mgr)

	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless: true,
	})
}

func addTools(srv *mcp.Server, st *store.Store, mgr *sshx.Manager) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "hosts_list",
		Description: "List configured SSH hosts. Host key fingerprints and credentials are never included; 'trusted' reports whether a host key is pinned.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, HostsOut, error) {
		hosts, err := st.ListHosts(ctx)
		if err != nil {
			return failure[HostsOut](err)
		}
		out := HostsOut{Hosts: make([]HostView, 0, len(hosts))}
		for _, h := range hosts {
			out.Hosts = append(out.Hosts, HostView{
				ID: h.ID, Name: h.Name, Address: h.Address, Port: h.Port,
				Notes: h.Notes, Trusted: h.HostKey != "", CreatedAt: h.CreatedAt,
			})
		}
		return nil, out, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "profiles_list",
		Description: "List SSH profiles (host + username + credential reference). Credential secrets are never included.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ProfilesOut, error) {
		profiles, err := st.ListProfiles(ctx)
		if err != nil {
			return failure[ProfilesOut](err)
		}
		return nil, ProfilesOut{Profiles: profiles}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "terminals_list",
		Description: "List terminals and their live status. Status is one of starting, idle, running, disconnected, closed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, TerminalsOut, error) {
		terms, err := mgr.ListTerminals(ctx)
		if err != nil {
			return failure[TerminalsOut](err)
		}
		return nil, TerminalsOut{Terminals: terms}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "terminals_open",
		Description: "Open a new SSH terminal for a profile. Fails with host_key_untrusted/host_key_changed if the host key is not pinned; trust it from the web console first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in OpenTerminalIn) (*mcp.CallToolResult, TerminalOut, error) {
		term, err := mgr.CreateTerminal(ctx, in.ProfileID, in.Title, "mcp")
		if err != nil {
			return failure[TerminalOut](err)
		}
		return nil, TerminalOut{Terminal: term}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "terminals_close",
		Description: "Close a terminal. A running command may continue remotely and its result can become unknown; inspect commands_status before closing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CloseTerminalIn) (*mcp.CallToolResult, CloseTerminalOut, error) {
		if err := mgr.CloseTerminal(ctx, in.TerminalID, "mcp"); err != nil {
			return failure[CloseTerminalOut](err)
		}
		return nil, CloseTerminalOut{Closed: true, TerminalID: in.TerminalID}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "commands_run",
		Description: "Start a command in a terminal. Returns immediately with a task (usually running); this does not wait for completion. " +
			"Poll commands_status and read commands_output. One task per terminal: a busy terminal returns terminal_busy. " +
			"Provide request_id for idempotent retries. If a task ends as unknown (disconnect, exec, shell exit) never retry it automatically.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in RunCommandIn) (*mcp.CallToolResult, TaskOut, error) {
		task, replayed, err := mgr.StartTask(ctx, sshx.StartTaskRequest{
			TerminalID: in.TerminalID,
			Command:    in.Command,
			Purpose:    in.Purpose,
			ActorID:    in.ActorID,
			AgentID:    in.AgentID,
			RequestID:  in.RequestID,
		})
		if err != nil {
			return failure[TaskOut](err)
		}
		return nil, TaskOut{Task: *task, Replayed: replayed}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "commands_status",
		Description: "Read the current state of a task, including exit_code and error. Status unknown means the completion marker was never observed; do not retry automatically.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TaskIDIn) (*mcp.CallToolResult, TaskOut, error) {
		task, err := st.GetTask(ctx, in.TaskID)
		if err != nil {
			return failure[TaskOut](err)
		}
		return nil, TaskOut{Task: task}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "commands_output",
		Description: "Read a bounded chunk of a task's output by byte offset. Response: data, next_offset, has_more. Offsets are byte positions in the on-disk output.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in OutputIn) (*mcp.CallToolResult, OutputOut, error) {
		chunk, err := mgr.TaskOutput(ctx, in.TaskID, in.Offset, in.Limit)
		if err != nil {
			return failure[OutputOut](err)
		}
		return nil, OutputOut{OutputChunk: chunk}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "commands_interrupt",
		Description: "Send Ctrl-C (^C) to the terminal running a task. This does not fabricate a cancelled status: the real exit is reported once the shell completes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TaskIDIn) (*mcp.CallToolResult, TaskOut, error) {
		task, err := mgr.InterruptTask(ctx, in.TaskID, "mcp")
		if err != nil {
			return failure[TaskOut](err)
		}
		return nil, TaskOut{Task: *task}, nil
	})
}

// Input types.

type OpenTerminalIn struct {
	ProfileID string `json:"profile_id" jsonschema:"profile id from profiles_list"`
	Title     string `json:"title,omitempty" jsonschema:"optional terminal title"`
}

type CloseTerminalIn struct {
	TerminalID string `json:"terminal_id" jsonschema:"terminal id from terminals_list"`
}

type RunCommandIn struct {
	TerminalID string `json:"terminal_id" jsonschema:"terminal to run the command in"`
	Command    string `json:"command" jsonschema:"shell command; executed with eval in the persistent shell"`
	Purpose    string `json:"purpose,omitempty" jsonschema:"short description of why the command runs"`
	ActorID    string `json:"actor_id,omitempty" jsonschema:"actor id recorded in tasks and audit"`
	AgentID    string `json:"agent_id,omitempty" jsonschema:"agent id recorded in tasks and audit"`
	RequestID  string `json:"request_id,omitempty" jsonschema:"idempotency key; repeated calls with the same payload return the original task"`
}

type TaskIDIn struct {
	TaskID string `json:"task_id" jsonschema:"task id"`
}

type OutputIn struct {
	TaskID string `json:"task_id" jsonschema:"task id"`
	Offset int64  `json:"offset,omitempty" jsonschema:"byte offset, defaults to 0"`
	Limit  int64  `json:"limit,omitempty" jsonschema:"max bytes to return, defaults to 65536, max 1048576"`
}

// Output types.

type HostsOut struct {
	Hosts []HostView `json:"hosts"`
	Error *ToolError `json:"error,omitempty"`
}

type ProfilesOut struct {
	Profiles []core.Profile `json:"profiles"`
	Error    *ToolError     `json:"error,omitempty"`
}

type TerminalsOut struct {
	Terminals []core.Terminal `json:"terminals"`
	Error     *ToolError      `json:"error,omitempty"`
}

type TerminalOut struct {
	Terminal core.Terminal `json:"terminal"`
	Error    *ToolError    `json:"error,omitempty"`
}

type CloseTerminalOut struct {
	TerminalID string     `json:"terminal_id"`
	Closed     bool       `json:"closed"`
	Error      *ToolError `json:"error,omitempty"`
}

type TaskOut struct {
	Task     core.Task  `json:"task"`
	Replayed bool       `json:"replayed,omitempty"`
	Error    *ToolError `json:"error,omitempty"`
}

type OutputOut struct {
	core.OutputChunk
	Error *ToolError `json:"error,omitempty"`
}

// failure builds a tool error result with a structured JSON body.
func failure[Out any](err error) (*mcp.CallToolResult, Out, error) {
	var zero Out
	apiErr := core.AsAPIError(err)
	body, _ := json.Marshal(ToolError{Error: apiErr.Message, Code: apiErr.Code, Fingerprint: apiErr.Fingerprint})
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: string(body)}},
	}, zero, nil
}
