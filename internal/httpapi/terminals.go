package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"agent-ssh-proxy/internal/core"
)

type terminalInput struct {
	ProfileID string `json:"profile_id"`
	Title     string `json:"title"`
}

func (s *Server) handleListTerminals(w http.ResponseWriter, r *http.Request) {
	terms, err := s.manager.ListTerminals(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, terms)
}

func (s *Server) handleCreateTerminal(w http.ResponseWriter, r *http.Request) {
	var in terminalInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.ProfileID = strings.TrimSpace(in.ProfileID)
	if in.ProfileID == "" {
		writeErr(w, http.StatusBadRequest, "invalid_terminal", "profile_id is required")
		return
	}
	ctx, cancel := deadlineCtx(r, sshOperationTimeout)
	defer cancel()
	term, err := s.manager.CreateTerminal(ctx, in.ProfileID, strings.TrimSpace(in.Title), "web")
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, term)
}

func (s *Server) handleDeleteTerminal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx, cancel := deadlineCtx(r, 15*time.Second)
	defer cancel()
	if err := s.manager.CloseTerminal(ctx, id, "web"); err != nil {
		var apiErr *core.APIError
		if errors.As(err, &apiErr) {
			writeAPIError(w, apiErr)
			return
		}
		writeAPIError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
