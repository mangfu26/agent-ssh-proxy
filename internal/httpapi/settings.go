package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

// settingsInput is a partial update: a nil field keeps the stored value.
type settingsInput struct {
	IdleTimeoutMinutes  *int `json:"idle_timeout_minutes"`
	MaxTerminalsPerHost *int `json:"max_terminals_per_host"`
	TaskOutputLimitMiB  *int `json:"task_output_limit_mib"`
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	vals, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.settingsView(vals))
}

// settingsView renders the live runtime settings together with the values that
// are fixed for the lifetime of the process.
func (s *Server) settingsView(vals core.RuntimeSettings) core.Settings {
	return core.Settings{
		Listen:              s.opts.Listen,
		DataDir:             s.opts.DataDir,
		MaxTerminalsPerHost: vals.MaxTerminalsPerHost,
		Version:             s.opts.Version,
		MCPEndpoint:         "/mcp",
		IdleTimeoutMinutes:  vals.IdleTimeoutMinutes,
		TaskOutputLimitMiB:  vals.TaskOutputLimitMiB,
	}
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsInput
	if err := decodeBody(w, r, &in); err != nil {
		writeAPIError(w, core.Errorf(400, "invalid_settings", "invalid settings payload: %s", err.Error()))
		return
	}
	if in.IdleTimeoutMinutes == nil && in.MaxTerminalsPerHost == nil && in.TaskOutputLimitMiB == nil {
		writeAPIError(w, core.Errorf(400, "invalid_settings", "at least one setting must be provided"))
		return
	}

	current, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	next := current
	changes := make([]string, 0, 3)

	if in.IdleTimeoutMinutes != nil {
		if err := checkRange("idle_timeout_minutes", *in.IdleTimeoutMinutes, 1, 10080); err != nil {
			writeAPIError(w, err)
			return
		}
		if *in.IdleTimeoutMinutes != current.IdleTimeoutMinutes {
			changes = append(changes, fmt.Sprintf("idle_timeout_minutes %d -> %d",
				current.IdleTimeoutMinutes, *in.IdleTimeoutMinutes))
		}
		next.IdleTimeoutMinutes = *in.IdleTimeoutMinutes
	}
	if in.MaxTerminalsPerHost != nil {
		if err := checkRange("max_terminals_per_host", *in.MaxTerminalsPerHost, 1, 100); err != nil {
			writeAPIError(w, err)
			return
		}
		if *in.MaxTerminalsPerHost != current.MaxTerminalsPerHost {
			changes = append(changes, fmt.Sprintf("max_terminals_per_host %d -> %d",
				current.MaxTerminalsPerHost, *in.MaxTerminalsPerHost))
		}
		next.MaxTerminalsPerHost = *in.MaxTerminalsPerHost
	}
	if in.TaskOutputLimitMiB != nil {
		if err := checkRange("task_output_limit_mib", *in.TaskOutputLimitMiB, 1, 1024); err != nil {
			writeAPIError(w, err)
			return
		}
		if *in.TaskOutputLimitMiB != current.TaskOutputLimitMiB {
			changes = append(changes, fmt.Sprintf("task_output_limit_mib %d -> %d",
				current.TaskOutputLimitMiB, *in.TaskOutputLimitMiB))
		}
		next.TaskOutputLimitMiB = *in.TaskOutputLimitMiB
	}

	// Persist first, then apply to the running manager: a store failure leaves
	// the process on the previous values instead of diverging from disk.
	if err := s.store.UpdateSettings(r.Context(), next); err != nil {
		writeAPIError(w, err)
		return
	}
	s.manager.ApplySettings(next)

	view := s.settingsView(next)
	s.publish(events.TypeSettingsUpdated, view)
	msg := "settings updated with no changes"
	if len(changes) > 0 {
		msg = "settings updated: " + strings.Join(changes, "; ")
	}
	s.audit("settings.updated", "web", "", "", "", msg)
	writeJSON(w, http.StatusOK, view)
}

// checkRange builds the shared out-of-range error for one settings field.
func checkRange(field string, value, min, max int) error {
	if value < min || value > max {
		return core.Errorf(400, "invalid_settings", "%s must be between %d and %d", field, min, max)
	}
	return nil
}
