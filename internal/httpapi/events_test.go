package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

type sseFrame struct {
	id    string
	event string
	data  string
}

type sseConn struct {
	t      *testing.T
	resp   *http.Response
	reader *bufio.Reader
	cancel context.CancelFunc
}

func openSSE(t *testing.T, baseURL, token string, headers map[string]string) *sseConn {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/events", nil)
	if err != nil {
		cancel()
		t.Fatalf("new request: %v", err)
	}
	if token != "-" {
		if token == "" {
			token = testToken
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open SSE stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		t.Fatalf("SSE status = %d: %s", resp.StatusCode, body)
	}
	c := &sseConn{t: t, resp: resp, reader: bufio.NewReader(resp.Body), cancel: cancel}
	t.Cleanup(c.close)
	return c
}

func (c *sseConn) close() {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	if c.resp != nil && c.resp.Body != nil {
		_ = c.resp.Body.Close()
		c.resp = nil
	}
}

func (c *sseConn) nextFrame() sseFrame {
	c.t.Helper()
	timer := time.AfterFunc(3*time.Second, c.cancel)
	defer timer.Stop()
	var f sseFrame
	has := false
	for {
		line, err := c.reader.ReadString('\n')
		if err != nil {
			c.t.Fatalf("read SSE frame: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if has {
				return f
			}
			continue
		}
		has = true
		switch {
		case strings.HasPrefix(line, ":"):
			f.event = "#comment"
			f.data = strings.TrimSpace(strings.TrimPrefix(line, ":"))
		case strings.HasPrefix(line, "id:"):
			f.id = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
		case strings.HasPrefix(line, "event:"):
			f.event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			f.data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		default:
			c.t.Fatalf("unexpected SSE line %q", line)
		}
	}
}

// nextEvent skips heartbeat comment frames.
func (c *sseConn) nextEvent() sseFrame {
	c.t.Helper()
	for {
		f := c.nextFrame()
		if f.event == "#comment" {
			continue
		}
		return f
	}
}

func TestEventsRequiresAuthAndSameOrigin(t *testing.T) {
	s := newTestServer(t)
	for _, token := range []string{"-", "wrong-token"} {
		rec := s.do(t, request{method: "GET", path: "/api/events", token: token})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: status = %d, want 401", token, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("token %q: content type = %q, want JSON error", token, ct)
		}
		if strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream") {
			t.Fatalf("rejected request started an event stream")
		}
		if rec.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("token %q: missing WWW-Authenticate", token)
		}
		var body errorBody
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("token %q: decode error: %v", token, err)
		}
		if body.Code != "unauthorized" {
			t.Fatalf("token %q: error body = %+v", token, body)
		}
	}

	rec := s.do(t, request{
		method: "GET", path: "/api/events",
		host: "proxy.test", origin: "http://evil.test",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode cross-origin error: %v", err)
	}
	if body.Code != "origin_forbidden" {
		t.Fatalf("cross-origin body = %+v", body)
	}

	rec = s.do(t, request{method: "GET", path: "/api/events", host: "proxy.test", origin: "http://proxy.test", token: "wrong-token"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("same-origin wrong token status = %d, want 401", rec.Code)
	}
}

func TestEventsHeadersAndConfigEvents(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	conn := openSSE(t, ts.URL, testToken, nil)
	h := conn.resp.Header
	if ct := h.Get("Content-Type"); ct != "text/event-stream; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := h.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if xab := h.Get("X-Accel-Buffering"); xab != "no" {
		t.Fatalf("X-Accel-Buffering = %q", xab)
	}
	if conn := h.Get("Connection"); !strings.EqualFold(conn, "keep-alive") {
		t.Fatalf("Connection = %q, want keep-alive", conn)
	}

	rec := s.do(t, request{
		method: "POST", path: "/api/hosts",
		body: `{"name":"alpha","address":"10.0.0.5"}`,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create host status = %d: %s", rec.Code, rec.Body.String())
	}
	var host core.Host
	if err := json.Unmarshal(rec.Body.Bytes(), &host); err != nil {
		t.Fatalf("decode host: %v", err)
	}

	created := conn.nextEvent()
	if created.event != events.TypeHostCreated {
		t.Fatalf("first event = %q, want %q", created.event, events.TypeHostCreated)
	}
	var evHost core.Host
	if err := json.Unmarshal([]byte(created.data), &evHost); err != nil {
		t.Fatalf("decode host.created payload: %v", err)
	}
	if evHost.ID != host.ID || evHost.Name != "alpha" || evHost.Address != "10.0.0.5" {
		t.Fatalf("host.created payload = %+v, want %+v", evHost, host)
	}

	audit := conn.nextEvent()
	if audit.event != events.TypeAuditCreated {
		t.Fatalf("second event = %q, want %q", audit.event, events.TypeAuditCreated)
	}
	var entry core.AuditEntry
	if err := json.Unmarshal([]byte(audit.data), &entry); err != nil {
		t.Fatalf("decode audit.created payload: %v", err)
	}
	if entry.Type != "host.created" || entry.Message == "" || entry.ID == 0 {
		t.Fatalf("audit.created payload = %+v", entry)
	}
	if !(created.id < audit.id) {
		t.Fatalf("event ids not increasing: %q then %q", created.id, audit.id)
	}

	// Credential events must not carry secrets either.
	rec = s.do(t, request{
		method: "POST", path: "/api/credentials",
		body: `{"name":"cred","type":"password","password":"hunter2-secret"}`,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create credential status = %d: %s", rec.Code, rec.Body.String())
	}
	credEv := conn.nextEvent()
	if credEv.event != events.TypeCredentialCreated {
		t.Fatalf("credential event = %q", credEv.event)
	}
	if strings.Contains(credEv.data, "hunter2-secret") || strings.Contains(credEv.data, "password\":") {
		t.Fatalf("credential.created leaked secret fields: %s", credEv.data)
	}
	audit2 := conn.nextEvent()
	if audit2.event != events.TypeAuditCreated {
		t.Fatalf("expected audit event after credential create, got %q", audit2.event)
	}
	if strings.Contains(audit2.data, "hunter2-secret") {
		t.Fatalf("audit.created leaked secret: %s", audit2.data)
	}
}

func TestEventsLastEventIDReplaysBuffered(t *testing.T) {
	hub := events.NewHub(16)
	s := newTestServerWithHub(t, hub)
	hub.Publish(events.TypeHostUpdated, core.Host{ID: "host_1", Name: "a"})
	hub.Publish(events.TypeHostUpdated, core.Host{ID: "host_2", Name: "b"})
	last := hub.Publish(events.TypeHostUpdated, core.Host{ID: "host_3", Name: "c"})
	if last.Seq != 3 {
		t.Fatalf("seeded seq = %d, want 3", last.Seq)
	}

	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	conn := openSSE(t, ts.URL, testToken, map[string]string{"last-event-id": "1"})

	f1 := conn.nextEvent()
	if f1.event != events.TypeHostUpdated || f1.id != "2" {
		t.Fatalf("replay event 1 = %+v, want id 2", f1)
	}
	var h2 core.Host
	if err := json.Unmarshal([]byte(f1.data), &h2); err != nil || h2.ID != "host_2" {
		t.Fatalf("replay payload 1 = %s (err %v)", f1.data, err)
	}
	f2 := conn.nextEvent()
	if f2.event != events.TypeHostUpdated || f2.id != "3" {
		t.Fatalf("replay event 2 = %+v, want id 3", f2)
	}

	live := hub.Publish(events.TypeHostDeleted, events.IDPayload{ID: "host_2"})
	f3 := conn.nextEvent()
	if f3.event != events.TypeHostDeleted || f3.id != "4" {
		t.Fatalf("live event = %+v, want id 4 (seq %d)", f3, live.Seq)
	}
	if f3.event == events.TypeResync {
		t.Fatalf("unexpected resync on replayable cursor")
	}
}

func TestEventsResyncForStaleInvalidAndAheadLastEventID(t *testing.T) {
	t.Run("stale", func(t *testing.T) {
		hub := events.NewHub(2)
		s := newTestServerWithHub(t, hub)
		hub.Publish("seed", 1)
		hub.Publish("seed", 2)
		hub.Publish("seed", 3)
		ts := httptest.NewServer(s.Handler())
		t.Cleanup(ts.Close)
		conn := openSSE(t, ts.URL, testToken, map[string]string{"Last-Event-ID": "0"})
		f := conn.nextEvent()
		if f.event != events.TypeResync {
			t.Fatalf("first event = %q, want resync", f.event)
		}
		if f.id != "3" {
			t.Fatalf("resync id = %q, want 3", f.id)
		}
		var payload events.ResyncPayload
		if err := json.Unmarshal([]byte(f.data), &payload); err != nil {
			t.Fatalf("decode resync payload: %v", err)
		}
		if payload.Reason == "" {
			t.Fatalf("resync payload has no reason: %s", f.data)
		}
		live := hub.Publish(events.TypeHostDeleted, events.IDPayload{ID: "h"})
		next := conn.nextEvent()
		if next.event != events.TypeHostDeleted || next.id != "4" {
			t.Fatalf("live after resync = %+v (seq %d)", next, live.Seq)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		hub := events.NewHub(4)
		s := newTestServerWithHub(t, hub)
		hub.Publish("seed", 1)
		ts := httptest.NewServer(s.Handler())
		t.Cleanup(ts.Close)
		conn := openSSE(t, ts.URL, testToken, map[string]string{"Last-Event-ID": "not-a-number"})
		f := conn.nextEvent()
		if f.event != events.TypeResync {
			t.Fatalf("first event = %q, want resync", f.event)
		}
		var payload events.ResyncPayload
		if err := json.Unmarshal([]byte(f.data), &payload); err != nil {
			t.Fatalf("decode resync payload: %v", err)
		}
		if payload.Reason != resyncReasonInvalidLastEventID {
			t.Fatalf("resync reason = %q, want %q", payload.Reason, resyncReasonInvalidLastEventID)
		}
		live := hub.Publish("live", 2)
		next := conn.nextEvent()
		if next.id != "2" || live.Seq != 2 {
			t.Fatalf("live after invalid cursor resync = %+v", next)
		}
	})

	t.Run("ahead", func(t *testing.T) {
		hub := events.NewHub(4)
		s := newTestServerWithHub(t, hub)
		hub.Publish("seed", 1)
		ts := httptest.NewServer(s.Handler())
		t.Cleanup(ts.Close)
		conn := openSSE(t, ts.URL, testToken, map[string]string{"Last-Event-ID": "999"})
		f := conn.nextEvent()
		if f.event != events.TypeResync || f.id != "1" {
			t.Fatalf("ahead cursor frame = %+v, want resync id 1", f)
		}
	})
}

func TestEventsHeartbeat(t *testing.T) {
	s := newTestServer(t)
	s.heartbeat = 25 * time.Millisecond
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	conn := openSSE(t, ts.URL, testToken, nil)

	for i := 0; i < 2; i++ {
		f := conn.nextFrame()
		if f.event != "#comment" || f.data != "ping" {
			t.Fatalf("frame %d = %+v, want heartbeat ping comment", i, f)
		}
		if f.id != "" {
			t.Fatalf("heartbeat frame carried id %q", f.id)
		}
	}
}

func TestEventsConcurrentSubscribersUnsubscribe(t *testing.T) {
	hub := events.NewHub(64)
	s := newTestServerWithHub(t, hub)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	const n = 8
	conns := make([]*sseConn, 0, n)
	for i := 0; i < n; i++ {
		conns = append(conns, openSSE(t, ts.URL, testToken, nil))
	}
	waitFor(t, 3*time.Second, func() bool { return hub.SubscriberCount() == n }, "all subscribers connected")

	ev := hub.Publish(events.TypeSettingsUpdated, core.Settings{Version: "test"})
	for i, c := range conns {
		f := c.nextEvent()
		if f.event != events.TypeSettingsUpdated {
			t.Fatalf("conn %d event = %q", i, f.event)
		}
		if f.id != "1" || ev.Seq != 1 {
			t.Fatalf("conn %d id = %q, want 1", i, f.id)
		}
	}

	for _, c := range conns {
		c.close()
	}
	waitFor(t, 3*time.Second, func() bool { return hub.SubscriberCount() == 0 }, "subscribers removed after disconnect")

	// The hub remains healthy after concurrent disconnects.
	hub.Publish(events.TypeSettingsUpdated, core.Settings{Version: "again"})
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
