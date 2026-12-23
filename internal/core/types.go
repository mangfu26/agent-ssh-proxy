// Package core contains the domain types shared by the HTTP API, the SSH
// terminal manager and the MCP server.
package core

import (
	"errors"
	"fmt"
	"time"
)

// Version is the application version reported by /healthz and /api/settings.
// It is the default for local builds; release CI checks it against the pushed
// git tag and overrides it with -ldflags "-X agent-ssh-proxy/internal/core.Version=<version>".
// It must stay a package-level variable because the linker's -X flag only
// patches string variables, not constants.
var Version = "0.6.0"

// TimeFormat is the RFC3339 layout used for every timestamp on the wire.
const TimeFormat = time.RFC3339

// Now returns the current timestamp formatted for the API.
func Now() string { return time.Now().UTC().Format(TimeFormat) }

// FormatTime formats a time for the API.
func FormatTime(t time.Time) string { return t.UTC().Format(TimeFormat) }

// Host is an SSH target.
type Host struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Address   string `json:"address"`
	Port      int    `json:"port"`
	Notes     string `json:"notes"`
	HostKey   string `json:"host_key"`
	CreatedAt string `json:"created_at"`
}

// Credential is a stored SSH secret. Secrets are never serialized.
type Credential struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
}

// Credential types.
const (
	CredentialPassword   = "password"
	CredentialPrivateKey = "private_key"
)

// CredentialSecret is the plaintext payload sealed inside a credential.
type CredentialSecret struct {
	Password   string `json:"password,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// Profile binds a host, a username and a credential into something that can
// be connected to.
type Profile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	HostID       string `json:"host_id"`
	Username     string `json:"username"`
	CredentialID string `json:"credential_id"`
	InitScript   string `json:"init_script"`
	CreatedAt    string `json:"created_at"`
}

// Terminal states.
const (
	TerminalStarting     = "starting"
	TerminalIdle         = "idle"
	TerminalRunning      = "running"
	TerminalDisconnected = "disconnected"
	TerminalClosed       = "closed"
)

// Terminal is one independent SSH shell.
type Terminal struct {
	ID            string  `json:"id"`
	HostID        string  `json:"host_id"`
	ProfileID     string  `json:"profile_id"`
	Title         string  `json:"title"`
	Status        string  `json:"status"`
	CreatedAt     string  `json:"created_at"`
	LastActivity  string  `json:"last_activity"`
	CurrentTaskID *string `json:"current_task_id,omitempty"`
	LastError     string  `json:"last_error,omitempty"`
}

// Task states.
const (
	TaskQueued           = "queued"
	TaskEvaluating       = "evaluating"
	TaskAwaitingApproval = "awaiting_approval"
	TaskRunning          = "running"
	TaskSucceeded        = "succeeded"
	TaskFailed           = "failed"
	TaskRejected         = "rejected"
	TaskCancelled        = "cancelled"
	TaskExpired          = "expired"
	TaskUnknown          = "unknown"
)

// Task is one command executed in a terminal.
type Task struct {
	ID          string  `json:"id"`
	TerminalID  string  `json:"terminal_id"`
	HostID      string  `json:"host_id"`
	Command     string  `json:"command"`
	Purpose     string  `json:"purpose"`
	ActorID     string  `json:"actor_id"`
	AgentID     string  `json:"agent_id"`
	Status      string  `json:"status"`
	ExitCode    *int    `json:"exit_code,omitempty"`
	CreatedAt   string  `json:"created_at"`
	StartedAt   *string `json:"started_at,omitempty"`
	FinishedAt  *string `json:"finished_at,omitempty"`
	Error       *string `json:"error,omitempty"`
	RequestID   string  `json:"-"`
	PayloadHash string  `json:"-"`
	OutputPath  string  `json:"-"`
	Truncated   bool    `json:"output_truncated"`
}

// TaskSummary is the lightweight task counters returned by
// GET /api/tasks/summary.
type TaskSummary struct {
	Active           int `json:"active"`
	AwaitingApproval int `json:"awaiting_approval"`
	Abnormal24h      int `json:"abnormal_24h"`
}

// AuditEntry is a recorded operation or lifecycle event.
type AuditEntry struct {
	ID         int64   `json:"id"`
	Type       string  `json:"type"`
	ActorID    string  `json:"actor_id"`
	HostID     *string `json:"host_id,omitempty"`
	TerminalID *string `json:"terminal_id,omitempty"`
	TaskID     *string `json:"task_id,omitempty"`
	Message    string  `json:"message"`
	CreatedAt  string  `json:"created_at"`
}

// RuntimeSettings are the operator-tunable settings persisted in the store.
// They are applied to the terminal manager at startup and on every update.
type RuntimeSettings struct {
	IdleTimeoutMinutes  int `json:"idle_timeout_minutes"`
	MaxTerminalsPerHost int `json:"max_terminals_per_host"`
	TaskOutputLimitMiB  int `json:"task_output_limit_mib"`
}

// Settings is the settings payload returned by GET /api/settings. The runtime
// limits are read from the store; listen, data_dir, version and mcp_endpoint
// are fixed for the lifetime of the process.
type Settings struct {
	Listen              string `json:"listen"`
	DataDir             string `json:"data_dir"`
	MaxTerminalsPerHost int    `json:"max_terminals_per_host"`
	Version             string `json:"version"`
	MCPEndpoint         string `json:"mcp_endpoint"`
	IdleTimeoutMinutes  int    `json:"idle_timeout_minutes"`
	TaskOutputLimitMiB  int    `json:"task_output_limit_mib"`
}

// OutputChunk is the incremental task output payload.
type OutputChunk struct {
	Data       string `json:"data"`
	NextOffset int64  `json:"next_offset"`
	HasMore    bool   `json:"has_more"`
}

// APIError is an error that can be rendered as an API response. Handlers map
// it to the documented {error,code,fingerprint} body shape.
type APIError struct {
	Status      int
	Code        string
	Message     string
	Fingerprint string
}

func (e *APIError) Error() string { return e.Message }

// Errorf builds an APIError.
func Errorf(status int, code, format string, args ...any) *APIError {
	return &APIError{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrNotFound is returned by the store when a row does not exist.
var ErrNotFound = errors.New("not found")

// NotFound builds a 404 APIError for a resource kind.
func NotFound(kind string) *APIError {
	return Errorf(404, "not_found", "%s not found", kind)
}

// AsAPIError converts err to an *APIError, defaulting to a 500.
func AsAPIError(err error) *APIError {
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr
	}
	if errors.Is(err, ErrNotFound) {
		return Errorf(404, "not_found", "resource not found")
	}
	return Errorf(500, "internal_error", "%s", err.Error())
}
