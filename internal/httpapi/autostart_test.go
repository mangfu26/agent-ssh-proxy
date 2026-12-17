package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"agent-ssh-proxy/internal/autostart"
	"agent-ssh-proxy/internal/core"
)

type fakeAutostartController struct {
	status     autostart.Status
	inspectErr error
	enableErr  error
	disableErr error
	calls      []string
}

func (f *fakeAutostartController) Inspect() (autostart.Status, error) {
	f.calls = append(f.calls, "inspect")
	if f.inspectErr != nil {
		return autostart.Status{}, f.inspectErr
	}
	return f.status, nil
}

func (f *fakeAutostartController) Enable() (autostart.Status, error) {
	f.calls = append(f.calls, "enable")
	if f.enableErr != nil {
		return autostart.Status{}, f.enableErr
	}
	f.status.Enabled = true
	if f.status.Command == "" {
		f.status.Command = f.status.CurrentCommand
	}
	return f.status, nil
}

func (f *fakeAutostartController) Disable() (autostart.Status, error) {
	f.calls = append(f.calls, "disable")
	if f.disableErr != nil {
		return autostart.Status{}, f.disableErr
	}
	f.status.Enabled = false
	f.status.Command = ""
	return f.status, nil
}

func newAutostartServer(t *testing.T, ctl autostart.Controller, args []string) *Server {
	t.Helper()
	s := newTestServer(t)
	s.autostart = ctl
	s.autostartArgs = args
	return s
}

func sampleAutostartStatus() autostart.Status {
	return autostart.Status{
		Supported:      true,
		Enabled:        true,
		Mechanism:      autostart.MechanismWindowsRunKey,
		Command:        `powershell.exe -NoProfile -NonInteractive -WindowStyle Hidden -Command "Start-Process -FilePath 'C:\bin\agent-ssh-proxy.exe' -WindowStyle Hidden"`,
		CurrentCommand: `powershell.exe -NoProfile -NonInteractive -WindowStyle Hidden -Command "Start-Process -FilePath 'C:\bin\agent-ssh-proxy.exe' -WindowStyle Hidden"`,
		Stale:          false,
	}
}

func TestAutostartGetUnavailableWithoutController(t *testing.T) {
	s := newTestServer(t)
	rec := s.do(t, request{method: "GET", path: "/api/autostart"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var st autostart.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if st.Supported || st.Reason != "autostart is not available" || st.Enabled {
		t.Fatalf("status = %+v", st)
	}
}

func TestAutostartGetShape(t *testing.T) {
	want := sampleAutostartStatus()
	fake := &fakeAutostartController{status: want}
	s := newAutostartServer(t, fake, nil)
	rec := s.do(t, request{method: "GET", path: "/api/autostart"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw: %v", err)
	}
	for _, key := range []string{"supported", "enabled", "mechanism", "command", "current_command", "stale"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("response missing %q: %s", key, rec.Body.String())
		}
	}
	if _, ok := raw["reason"]; ok {
		t.Fatalf("supported response should omit empty reason: %s", rec.Body.String())
	}
	var st autostart.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if st != want {
		t.Fatalf("status = %+v, want %+v", st, want)
	}
	if len(fake.calls) != 1 || fake.calls[0] != "inspect" {
		t.Fatalf("calls = %v", fake.calls)
	}
}

func TestAutostartPutEnableDisableAndAudit(t *testing.T) {
	fake := &fakeAutostartController{status: sampleAutostartStatus()}
	fake.status.Enabled = false
	fake.status.Command = ""
	s := newAutostartServer(t, fake, nil)

	rec := s.do(t, request{method: "PUT", path: "/api/autostart", body: `{"enabled":true}`})
	if rec.Code != http.StatusOK {
		t.Fatalf("enable status = %d: %s", rec.Code, rec.Body.String())
	}
	var st autostart.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode enable: %v", err)
	}
	if !st.Enabled || st.Mechanism != autostart.MechanismWindowsRunKey || st.Command != fake.status.Command {
		t.Fatalf("enable status = %+v", st)
	}
	if len(fake.calls) != 1 || fake.calls[0] != "enable" {
		t.Fatalf("calls = %v", fake.calls)
	}

	rec = s.do(t, request{method: "PUT", path: "/api/autostart", body: `{"enabled":false}`})
	if rec.Code != http.StatusOK {
		t.Fatalf("disable status = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode disable: %v", err)
	}
	if st.Enabled || st.Command != "" {
		t.Fatalf("disable status = %+v", st)
	}
	if len(fake.calls) != 2 || fake.calls[1] != "disable" {
		t.Fatalf("calls = %v", fake.calls)
	}

	rec = s.do(t, request{method: "GET", path: "/api/audit"})
	if rec.Code != http.StatusOK {
		t.Fatalf("audit status = %d", rec.Code)
	}
	var entries []core.AuditEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatalf("decode audit: %v", err)
	}
	var enabledMsg, disabledMsg string
	for _, e := range entries {
		switch e.Type {
		case "autostart.enabled":
			if e.ActorID != "web" {
				t.Fatalf("enabled audit actor = %q", e.ActorID)
			}
			enabledMsg = e.Message
		case "autostart.disabled":
			if e.ActorID != "web" {
				t.Fatalf("disabled audit actor = %q", e.ActorID)
			}
			disabledMsg = e.Message
		}
	}
	if !strings.Contains(enabledMsg, autostart.MechanismWindowsRunKey) || !strings.Contains(enabledMsg, sampleAutostartStatus().Command) {
		t.Fatalf("enabled audit message = %q", enabledMsg)
	}
	if strings.Contains(enabledMsg, "--allow-remote") {
		t.Fatalf("unexpected allow-remote warning: %q", enabledMsg)
	}
	if !strings.Contains(disabledMsg, autostart.MechanismWindowsRunKey) {
		t.Fatalf("disabled audit message = %q", disabledMsg)
	}
}

func TestAutostartAllowRemoteAuditWarning(t *testing.T) {
	fake := &fakeAutostartController{status: sampleAutostartStatus()}
	s := newAutostartServer(t, fake, []string{"--listen", "0.0.0.0:8080", "--allow-remote"})
	rec := s.do(t, request{method: "PUT", path: "/api/autostart", body: `{"enabled":true}`})
	if rec.Code != http.StatusOK {
		t.Fatalf("enable status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = s.do(t, request{method: "GET", path: "/api/audit"})
	var entries []core.AuditEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatalf("decode audit: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.Type == "autostart.enabled" {
			found = true
			if !strings.Contains(e.Message, "--allow-remote") || !strings.Contains(e.Message, "warning") {
				t.Fatalf("audit message without allow-remote warning: %q", e.Message)
			}
		}
	}
	if !found {
		t.Fatalf("autostart.enabled audit entry not found")
	}
}

func TestAutostartPutRequiresEnabled(t *testing.T) {
	fake := &fakeAutostartController{status: sampleAutostartStatus()}
	s := newAutostartServer(t, fake, nil)
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"other":true}`} {
		rec := s.do(t, request{method: "PUT", path: "/api/autostart", body: body})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400: %s", body, rec.Code, rec.Body.String())
		}
		var errBody errorBody
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("body %s: decode: %v", body, err)
		}
		if errBody.Code != "invalid_autostart" || !strings.Contains(errBody.Error, "enabled") {
			t.Fatalf("body %s: error body = %+v", body, errBody)
		}
	}
	if len(fake.calls) != 0 {
		t.Fatalf("invalid requests reached the controller: %v", fake.calls)
	}

	rec := s.do(t, request{method: "PUT", path: "/api/autostart", body: `{`})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON status = %d, want 400", rec.Code)
	}
	var errBody errorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if errBody.Code != "invalid_json" {
		t.Fatalf("malformed JSON error body = %+v", errBody)
	}
}

func TestAutostartErrorMapping(t *testing.T) {
	t.Run("inspect failure", func(t *testing.T) {
		fake := &fakeAutostartController{inspectErr: errors.New("registry unavailable")}
		s := newAutostartServer(t, fake, nil)
		rec := s.do(t, request{method: "GET", path: "/api/autostart"})
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", rec.Code)
		}
		var errBody errorBody
		_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
		if errBody.Code != "autostart_failed" || !strings.Contains(errBody.Error, "registry unavailable") {
			t.Fatalf("error body = %+v", errBody)
		}
	})

	cases := []struct {
		name     string
		enable   error // for PUT true
		disable  error // for PUT false
		body     string
		wantCode int
		wantName string
	}{
		{"unsupported sentinel", autostart.ErrUnsupported, nil, `{"enabled":true}`, http.StatusBadRequest, "autostart_unsupported"},
		{"unsupported wrapped", fmt.Errorf("probe: %w", autostart.ErrUnsupported), nil, `{"enabled":true}`, http.StatusBadRequest, "autostart_unsupported"},
		{"transient sentinel", autostart.ErrTransientExe, nil, `{"enabled":true}`, http.StatusBadRequest, "autostart_transient_executable"},
		{"transient wrapped", fmt.Errorf("%w: C:\\Temp\\x.exe", autostart.ErrTransientExe), nil, `{"enabled":true}`, http.StatusBadRequest, "autostart_transient_executable"},
		{"generic enable error", errors.New("write failed"), nil, `{"enabled":true}`, http.StatusInternalServerError, "autostart_failed"},
		{"generic disable error", nil, errors.New("remove failed"), `{"enabled":false}`, http.StatusInternalServerError, "autostart_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeAutostartController{
				status:     sampleAutostartStatus(),
				enableErr:  tc.enable,
				disableErr: tc.disable,
			}
			s := newAutostartServer(t, fake, nil)
			rec := s.do(t, request{method: "PUT", path: "/api/autostart", body: tc.body})
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			var errBody errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if errBody.Code != tc.wantName || errBody.Error == "" {
				t.Fatalf("error body = %+v, want code %q", errBody, tc.wantName)
			}
			// Failures must not write audit entries.
			rec = s.do(t, request{method: "GET", path: "/api/audit"})
			if strings.Contains(rec.Body.String(), "autostart.") {
				t.Fatalf("failed update was audited: %s", rec.Body.String())
			}
		})
	}

	t.Run("put without controller", func(t *testing.T) {
		s := newTestServer(t)
		for _, body := range []string{`{"enabled":true}`, `{"enabled":false}`} {
			rec := s.do(t, request{method: "PUT", path: "/api/autostart", body: body})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			var errBody errorBody
			_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
			if errBody.Code != "autostart_unsupported" {
				t.Fatalf("error body = %+v", errBody)
			}
		}
	})
}

func TestAutostartRequiresAuthAndSameOrigin(t *testing.T) {
	fake := &fakeAutostartController{status: sampleAutostartStatus()}
	s := newAutostartServer(t, fake, nil)

	for _, tc := range []request{
		{method: "GET", path: "/api/autostart", token: "-"},
		{method: "GET", path: "/api/autostart", token: "wrong-token"},
		{method: "PUT", path: "/api/autostart", body: `{"enabled":true}`, token: "-"},
	} {
		rec := s.do(t, tc)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s token %q: status = %d, want 401", tc.method, tc.path, tc.token, rec.Code)
		}
	}

	for _, tc := range []request{
		{method: "GET", path: "/api/autostart", host: "proxy.test", origin: "http://evil.test"},
		{method: "PUT", path: "/api/autostart", body: `{"enabled":true}`, host: "proxy.test", origin: "http://evil.test"},
	} {
		rec := s.do(t, tc)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s cross-origin: status = %d, want 403: %s", tc.method, rec.Code, rec.Body.String())
		}
		var errBody errorBody
		_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
		if errBody.Code != "origin_forbidden" {
			t.Fatalf("%s cross-origin body = %+v", tc.method, errBody)
		}
	}
	if len(fake.calls) != 0 {
		t.Fatalf("rejected requests reached the controller: %v", fake.calls)
	}

	rec := s.do(t, request{method: "PUT", path: "/api/autostart", body: `{"enabled":true}`, host: "proxy.test", origin: "http://proxy.test"})
	if rec.Code != http.StatusOK {
		t.Fatalf("same-origin PUT status = %d: %s", rec.Code, rec.Body.String())
	}
}
