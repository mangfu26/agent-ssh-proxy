package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/store"
)

// maxTerminalListLimit caps the page size of GET /api/terminals.
const maxTerminalListLimit = 500

type terminalInput struct {
	ProfileID string `json:"profile_id"`
	Title     string `json:"title"`
}

func (s *Server) handleListTerminals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scope := q.Get("scope")
	switch scope {
	case "":
		scope = store.TerminalScopeAll
	case store.TerminalScopeAll, store.TerminalScopeOpen, store.TerminalScopeClosed:
	default:
		writeErr(w, http.StatusBadRequest, "invalid_scope", "scope must be all, open or closed")
		return
	}
	limit := 100
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid_limit", "limit must be a positive integer")
			return
		}
		limit = n
	}
	if limit > maxTerminalListLimit {
		limit = maxTerminalListLimit
	}
	filter := store.TerminalFilter{Scope: scope, Limit: limit}
	if before := q.Get("before"); before != "" {
		// The cursor terminal must exist, but it does not have to match the
		// current scope: paging continues strictly after its position.
		cursor, err := s.store.GetTerminal(r.Context(), before)
		if err != nil {
			if errors.Is(err, core.ErrNotFound) {
				writeErr(w, http.StatusBadRequest, "invalid_cursor", "cursor terminal not found")
				return
			}
			writeAPIError(w, err)
			return
		}
		filter.BeforeCreatedAt = cursor.CreatedAt
		filter.BeforeID = cursor.ID
	}
	terms, err := s.manager.ListTerminalsPage(r.Context(), filter)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, terms)
}

func (s *Server) handleGetTerminal(w http.ResponseWriter, r *http.Request) {
	term, err := s.manager.GetTerminal(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "terminal"))
		return
	}
	writeJSON(w, http.StatusOK, term)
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
