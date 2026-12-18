package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

type profileInput struct {
	Name         string  `json:"name"`
	HostID       string  `json:"host_id"`
	Username     string  `json:"username"`
	CredentialID string  `json:"credential_id"`
	InitScript   *string `json:"init_script"`
}

func (s *Server) handleListProfiles(w http.ResponseWriter, r *http.Request) {
	profiles, err := s.store.ListProfiles(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, profiles)
}

func (s *Server) validateProfileRefs(w http.ResponseWriter, r *http.Request, in profileInput) bool {
	if _, err := s.store.GetHost(r.Context(), in.HostID); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeErr(w, http.StatusBadRequest, "invalid_host", "host_id does not exist")
		} else {
			writeAPIError(w, err)
		}
		return false
	}
	if _, err := s.store.GetCredential(r.Context(), in.CredentialID); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeErr(w, http.StatusBadRequest, "invalid_credential", "credential_id does not exist")
		} else {
			writeAPIError(w, err)
		}
		return false
	}
	return true
}

func (s *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var in profileInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.HostID = strings.TrimSpace(in.HostID)
	in.Username = strings.TrimSpace(in.Username)
	in.CredentialID = strings.TrimSpace(in.CredentialID)
	if in.Name == "" || in.HostID == "" || in.Username == "" || in.CredentialID == "" {
		writeErr(w, http.StatusBadRequest, "invalid_profile", "name, host_id, username and credential_id are required")
		return
	}
	if !s.validateProfileRefs(w, r, in) {
		return
	}
	profile := core.Profile{
		Name:         in.Name,
		HostID:       in.HostID,
		Username:     in.Username,
		CredentialID: in.CredentialID,
	}
	if in.InitScript != nil {
		profile.InitScript = *in.InitScript
	}
	if err := s.store.CreateProfile(r.Context(), &profile); err != nil {
		writeAPIError(w, err)
		return
	}
	s.publish(events.TypeProfileCreated, profile)
	s.audit("profile.created", "web", profile.HostID, "", "", "profile "+profile.Name+" created")
	writeJSON(w, http.StatusCreated, profile)
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	profile, err := s.store.GetProfile(r.Context(), id)
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "profile"))
		return
	}
	var in profileInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.HostID = strings.TrimSpace(in.HostID)
	in.Username = strings.TrimSpace(in.Username)
	in.CredentialID = strings.TrimSpace(in.CredentialID)
	if in.Name == "" || in.HostID == "" || in.Username == "" || in.CredentialID == "" {
		writeErr(w, http.StatusBadRequest, "invalid_profile", "name, host_id, username and credential_id are required")
		return
	}
	if !s.validateProfileRefs(w, r, in) {
		return
	}
	identityChanged := in.HostID != profile.HostID || in.Username != profile.Username || in.CredentialID != profile.CredentialID
	if identityChanged && s.manager.ProfileHasActiveTerminals(id) {
		writeErr(w, http.StatusConflict, "profile_in_use",
			"host, username and credential cannot change while the profile has active terminals; close them first")
		return
	}
	profile.Name = in.Name
	profile.HostID = in.HostID
	profile.Username = in.Username
	profile.CredentialID = in.CredentialID
	if in.InitScript != nil {
		profile.InitScript = *in.InitScript
	}
	if err := s.store.UpdateProfile(r.Context(), profile); err != nil {
		writeAPIError(w, mapStoreErr(err, "profile"))
		return
	}
	s.publish(events.TypeProfileUpdated, profile)
	s.audit("profile.updated", "web", profile.HostID, "", "", "profile "+profile.Name+" updated")
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	profile, err := s.store.GetProfile(r.Context(), id)
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "profile"))
		return
	}
	if s.manager.ProfileHasActiveTerminals(id) {
		writeErr(w, http.StatusConflict, "profile_in_use", "profile has active terminals; close them first")
		return
	}
	if err := s.store.DeleteProfile(r.Context(), id); err != nil {
		writeAPIError(w, mapStoreErr(err, "profile"))
		return
	}
	s.publish(events.TypeProfileDeleted, events.IDPayload{ID: id})
	s.audit("profile.deleted", "web", profile.HostID, "", "", "profile "+profile.Name+" deleted")
	w.WriteHeader(http.StatusNoContent)
}

type testProfileInput struct {
	TrustFingerprint string `json:"trust_fingerprint"`
}

func (s *Server) handleTestProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in testProfileInput
	// An empty body is acceptable for a plain connection test.
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &in) {
			return
		}
	}
	ctx, cancel := deadlineCtx(r, sshOperationTimeout)
	defer cancel()
	fingerprint, err := s.manager.TestProfile(ctx, id, in.TrustFingerprint, "web")
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"fingerprint": fingerprint,
	})
}
