package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

type credentialInput struct {
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Password   *string `json:"password"`
	PrivateKey *string `json:"private_key"`
	Passphrase *string `json:"passphrase"`
}

func (s *Server) handleListCredentials(w http.ResponseWriter, r *http.Request) {
	creds, err := s.store.ListCredentials(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, creds)
}

func (s *Server) handleCreateCredential(w http.ResponseWriter, r *http.Request) {
	var in credentialInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_credential", "name is required")
		return
	}
	if in.Type != core.CredentialPassword && in.Type != core.CredentialPrivateKey {
		writeErr(w, http.StatusBadRequest, "invalid_credential_type", "type must be password or private_key")
		return
	}
	cs := core.CredentialSecret{}
	switch in.Type {
	case core.CredentialPassword:
		if in.Password == nil || *in.Password == "" {
			writeErr(w, http.StatusBadRequest, "invalid_credential", "password is required for password credentials")
			return
		}
		cs.Password = *in.Password
	case core.CredentialPrivateKey:
		if in.PrivateKey == nil || *in.PrivateKey == "" {
			writeErr(w, http.StatusBadRequest, "invalid_credential", "private_key is required for private_key credentials")
			return
		}
		cs.PrivateKey = *in.PrivateKey
		if in.Passphrase != nil {
			cs.Passphrase = *in.Passphrase
		}
	}
	sealed, err := s.sealSecret(cs)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	cred := core.Credential{Name: in.Name, Type: in.Type}
	if err := s.store.CreateCredential(r.Context(), &cred, sealed); err != nil {
		writeAPIError(w, err)
		return
	}
	s.publish(events.TypeCredentialCreated, cred)
	s.audit("credential.created", "web", "", "", "", "credential "+cred.Name+" ("+cred.Type+") created")
	writeJSON(w, http.StatusCreated, cred)
}

func (s *Server) handleUpdateCredential(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cred, err := s.store.GetCredential(r.Context(), id)
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "credential"))
		return
	}
	var in credentialInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_credential", "name is required")
		return
	}
	if in.Type != "" && in.Type != core.CredentialPassword && in.Type != core.CredentialPrivateKey {
		writeErr(w, http.StatusBadRequest, "invalid_credential_type", "type must be password or private_key")
		return
	}

	secretChanged := in.Password != nil || in.PrivateKey != nil || in.Passphrase != nil
	if in.Type != "" && in.Type != cred.Type && !secretChanged {
		writeErr(w, http.StatusBadRequest, "invalid_credential", "a new secret is required when changing the credential type")
		return
	}

	newType := cred.Type
	if in.Type != "" {
		newType = in.Type
	}
	if secretChanged {
		cur, err := s.openSecret(r.Context(), id)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		if in.Password != nil {
			cur.Password = *in.Password
		}
		if in.PrivateKey != nil {
			cur.PrivateKey = *in.PrivateKey
			// A replacement key does not inherit the old key's passphrase;
			// callers must send passphrase explicitly for the new key.
			if in.Passphrase == nil {
				cur.Passphrase = ""
			}
		}
		if in.Passphrase != nil {
			cur.Passphrase = *in.Passphrase
		}
		switch newType {
		case core.CredentialPassword:
			if cur.Password == "" {
				writeErr(w, http.StatusBadRequest, "invalid_credential", "password is required for password credentials")
				return
			}
			cur.PrivateKey = ""
			cur.Passphrase = ""
		case core.CredentialPrivateKey:
			if cur.PrivateKey == "" {
				writeErr(w, http.StatusBadRequest, "invalid_credential", "private_key is required for private_key credentials")
				return
			}
			cur.Password = ""
		}
		sealed, err := s.sealSecret(cur)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		if err := s.store.UpdateCredential(r.Context(), core.Credential{ID: id, Name: in.Name, Type: newType}, sealed); err != nil {
			writeAPIError(w, mapStoreErr(err, "credential"))
			return
		}
	} else {
		if err := s.store.UpdateCredential(r.Context(), core.Credential{ID: id, Name: in.Name, Type: newType}, nil); err != nil {
			writeAPIError(w, mapStoreErr(err, "credential"))
			return
		}
	}

	cred.Name = in.Name
	cred.Type = newType
	s.publish(events.TypeCredentialUpdated, cred)
	s.audit("credential.updated", "web", "", "", "", "credential "+cred.Name+" updated")
	writeJSON(w, http.StatusOK, cred)
}

func (s *Server) handleDeleteCredential(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cred, err := s.store.GetCredential(r.Context(), id)
	if err != nil {
		writeAPIError(w, mapStoreErr(err, "credential"))
		return
	}
	count, err := s.store.CountProfilesByCredential(r.Context(), id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if count > 0 {
		writeErr(w, http.StatusConflict, "credential_in_use",
			"credential is referenced by profiles; update or delete those profiles first")
		return
	}
	if err := s.store.DeleteCredential(r.Context(), id); err != nil {
		writeAPIError(w, mapStoreErr(err, "credential"))
		return
	}
	s.publish(events.TypeCredentialDeleted, events.IDPayload{ID: id})
	s.audit("credential.deleted", "web", "", "", "", "credential "+cred.Name+" deleted")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) sealSecret(cs core.CredentialSecret) ([]byte, error) {
	plain, err := json.Marshal(cs)
	if err != nil {
		return nil, core.Errorf(500, "secret_seal_failed", "cannot encode credential secret")
	}
	sealed, err := s.box.Seal(plain)
	if err != nil {
		return nil, core.Errorf(500, "secret_seal_failed", "cannot encrypt credential secret")
	}
	return sealed, nil
}

func (s *Server) openSecret(ctx context.Context, id string) (core.CredentialSecret, error) {
	var cs core.CredentialSecret
	sealed, err := s.store.GetCredentialSecret(ctx, id)
	if err != nil {
		return cs, mapStoreErr(err, "credential")
	}
	plain, err := s.box.Open(sealed)
	if err != nil {
		return cs, core.Errorf(500, "secret_decrypt_failed", "cannot decrypt credential secret")
	}
	if err := json.Unmarshal(plain, &cs); err != nil {
		return cs, core.Errorf(500, "secret_invalid", "stored credential secret is malformed")
	}
	return cs, nil
}
