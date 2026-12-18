package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

type hostInput struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	Notes   string `json:"notes"`
}

func (s *Server) handleListHosts(w http.ResponseWriter, r *http.Request) {
	hosts, err := s.store.ListHosts(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hosts)
}

func (s *Server) handleCreateHost(w http.ResponseWriter, r *http.Request) {
	var in hostInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Address = strings.TrimSpace(in.Address)
	if in.Name == "" || in.Address == "" {
		writeErr(w, http.StatusBadRequest, "invalid_host", "name and address are required")
		return
	}
	if in.Port == 0 {
		in.Port = 22
	}
	if in.Port < 1 || in.Port > 65535 {
		writeErr(w, http.StatusBadRequest, "invalid_port", "port must be between 1 and 65535")
		return
	}
	host := core.Host{Name: in.Name, Address: in.Address, Port: in.Port, Notes: in.Notes}
	if err := s.store.CreateHost(r.Context(), &host); err != nil {
		writeAPIError(w, err)
		return
	}
	s.publish(events.TypeHostCreated, host)
	s.audit("host.created", "web", host.ID, "", "", "host "+host.Name+" ("+host.Address+") created")
	writeJSON(w, http.StatusCreated, host)
}

func (s *Server) handleUpdateHost(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	host, err := s.store.GetHost(r.Context(), id)
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "host"))
		return
	}
	var in hostInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Address = strings.TrimSpace(in.Address)
	if in.Name == "" || in.Address == "" {
		writeErr(w, http.StatusBadRequest, "invalid_host", "name and address are required")
		return
	}
	oldAddress, oldPort := host.Address, host.Port
	host.Name = in.Name
	host.Address = in.Address
	host.Notes = in.Notes
	if in.Port != 0 {
		if in.Port < 1 || in.Port > 65535 {
			writeErr(w, http.StatusBadRequest, "invalid_port", "port must be between 1 and 65535")
			return
		}
		host.Port = in.Port
	}
	if (host.Address != oldAddress || host.Port != oldPort) && s.manager.HasActiveTerminals(id) {
		writeErr(w, http.StatusConflict, "host_in_use",
			"address and port cannot change while the host has active terminals; close them first")
		return
	}
	if err := s.store.UpdateHost(r.Context(), host); err != nil {
		writeAPIError(w, mapStoreErr(err, "host"))
		return
	}
	s.publish(events.TypeHostUpdated, host)
	s.audit("host.updated", "web", host.ID, "", "", "host "+host.Name+" updated")
	writeJSON(w, http.StatusOK, host)
}

func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	host, err := s.store.GetHost(r.Context(), id)
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "host"))
		return
	}
	if s.manager.HasActiveTerminals(id) {
		writeErr(w, http.StatusConflict, "host_in_use", "host has active terminals; close them first")
		return
	}
	if err := s.store.DeleteHost(r.Context(), id); err != nil {
		writeAPIError(w, mapStoreErr(err, "host"))
		return
	}
	s.publish(events.TypeHostDeleted, events.IDPayload{ID: id})
	s.audit("host.deleted", "web", id, "", "", "host "+host.Name+" and its profiles deleted")
	w.WriteHeader(http.StatusNoContent)
}

// mapStoreErr converts a not-found sentinel into a typed 404.
func mapStoreErr(err error, kind string) error {
	if errors.Is(err, core.ErrNotFound) {
		return core.NotFound(kind)
	}
	return err
}
