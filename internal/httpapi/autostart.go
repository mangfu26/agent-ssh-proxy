package httpapi

import (
	"errors"
	"fmt"
	"net/http"

	"agent-ssh-proxy/internal/autostart"
	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

type autostartInput struct {
	Enabled *bool `json:"enabled"`
}

func (s *Server) handleGetAutostart(w http.ResponseWriter, r *http.Request) {
	if s.autostart == nil {
		writeJSON(w, http.StatusOK, autostart.Status{
			Supported: false,
			Reason:    "autostart is not available",
		})
		return
	}
	st, err := s.autostart.Inspect()
	if err != nil {
		writeAPIError(w, core.Errorf(http.StatusInternalServerError, "autostart_failed",
			"inspect autostart: %s", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleUpdateAutostart(w http.ResponseWriter, r *http.Request) {
	if s.autostart == nil {
		writeAPIError(w, core.Errorf(http.StatusBadRequest, "autostart_unsupported", "autostart is not available"))
		return
	}
	var in autostartInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		writeAPIError(w, core.Errorf(http.StatusBadRequest, "invalid_autostart", "enabled is required (true or false)"))
		return
	}

	var (
		st  autostart.Status
		err error
	)
	if *in.Enabled {
		st, err = s.autostart.Enable()
	} else {
		st, err = s.autostart.Disable()
	}
	if err != nil {
		writeAPIError(w, autostartError(err))
		return
	}

	s.publish(events.TypeAutostartUpdated, st)
	if *in.Enabled {
		msg := fmt.Sprintf("autostart enabled via %s: %s", st.Mechanism, st.Command)
		if containsArg(s.autostartArgs, "--allow-remote") {
			msg += "; warning: --allow-remote is persisted in the autostart registration and applies at every login"
		}
		s.audit("autostart.enabled", "web", "", "", "", msg)
	} else {
		s.audit("autostart.disabled", "web", "", "", "",
			fmt.Sprintf("autostart disabled via %s", st.Mechanism))
	}
	writeJSON(w, http.StatusOK, st)
}

func autostartError(err error) *core.APIError {
	switch {
	case errors.Is(err, autostart.ErrUnsupported):
		return core.Errorf(http.StatusBadRequest, "autostart_unsupported", "%s", err.Error())
	case errors.Is(err, autostart.ErrTransientExe):
		return core.Errorf(http.StatusBadRequest, "autostart_transient_executable", "%s", err.Error())
	default:
		return core.Errorf(http.StatusInternalServerError, "autostart_failed",
			"autostart operation failed: %s", err.Error())
	}
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}
