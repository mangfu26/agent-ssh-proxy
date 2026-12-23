package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/sshx"
	"agent-ssh-proxy/internal/store"
)

// maxTaskListLimit caps the page size of GET /api/tasks.
const maxTaskListLimit = 1000

type taskInput struct {
	TerminalID string `json:"terminal_id"`
	Command    string `json:"command"`
	Purpose    string `json:"purpose"`
	ActorID    string `json:"actor_id"`
	AgentID    string `json:"agent_id"`
	RequestID  string `json:"request_id"`
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 500
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid_limit", "limit must be a positive integer")
			return
		}
		limit = n
	}
	if limit > maxTaskListLimit {
		limit = maxTaskListLimit
	}
	filter := store.TaskFilter{
		TerminalID: q.Get("terminal_id"),
		HostID:     q.Get("host_id"),
		Status:     q.Get("status"),
		Limit:      limit,
	}
	if before := q.Get("before"); before != "" {
		// The cursor task must exist, but it does not have to match the
		// current filter: paging continues strictly after its position.
		cursor, err := s.store.GetTask(r.Context(), before)
		if err != nil {
			if errors.Is(err, core.ErrNotFound) {
				writeErr(w, http.StatusBadRequest, "invalid_cursor", "cursor task not found")
				return
			}
			writeAPIError(w, err)
			return
		}
		filter.BeforeCreatedAt = cursor.CreatedAt
		filter.BeforeID = cursor.ID
	}
	tasks, err := s.store.ListTasks(r.Context(), filter)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleTaskSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := s.store.SummarizeTasks(r.Context(), time.Now())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.TerminalID = strings.TrimSpace(in.TerminalID)
	if in.TerminalID == "" {
		writeErr(w, http.StatusBadRequest, "invalid_task", "terminal_id is required")
		return
	}
	if strings.TrimSpace(in.Command) == "" {
		writeErr(w, http.StatusBadRequest, "invalid_command", "command must not be empty")
		return
	}
	if in.ActorID == "" {
		in.ActorID = "web"
	}
	task, replayed, err := s.manager.StartTask(r.Context(), sshx.StartTaskRequest{
		TerminalID: in.TerminalID,
		Command:    in.Command,
		Purpose:    in.Purpose,
		ActorID:    in.ActorID,
		AgentID:    in.AgentID,
		RequestID:  in.RequestID,
	})
	if err != nil {
		writeAPIError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, task)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.store.GetTask(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "task"))
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleInterruptTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.manager.InterruptTask(r.Context(), r.PathValue("id"), "web")
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleTaskOutput(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var offset, limit int64
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			writeErr(w, http.StatusBadRequest, "invalid_offset", "offset must be a non-negative integer")
			return
		}
		offset = n
	}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid_limit", "limit must be a positive integer")
			return
		}
		limit = n
	}
	chunk, err := s.manager.TaskOutput(r.Context(), r.PathValue("id"), offset, limit)
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "task"))
		return
	}
	writeJSON(w, http.StatusOK, chunk)
}
