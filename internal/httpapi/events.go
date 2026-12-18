package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"agent-ssh-proxy/internal/events"
)

// Resync reasons delivered in the resync event payload.
const (
	resyncReasonInvalidLastEventID = "invalid_last_event_id"
	resyncReasonLastEventIDStale   = "last_event_id_stale"
	resyncReasonSubscriberLagged   = "subscriber_lagged"
)

// handleEvents serves GET /api/events as a Server-Sent Events stream. The
// endpoint sits behind the same Bearer token and same-origin checks as the
// REST routes, so authentication and origin failures use the regular JSON
// error bodies.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	// SSE connections are long-lived; clear any write deadline inherited from
	// the server configuration.
	_ = rc.SetWriteDeadline(time.Time{})

	var resume *uint64
	invalidID := false
	if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			invalidID = true
		} else {
			resume = &v
		}
	}

	var (
		sub       *events.Subscription
		replay    []events.Event
		resyncSeq uint64
		resync    bool
		reason    string
	)
	if invalidID {
		sub, _, resyncSeq, _ = s.events.Subscribe(nil)
		resync = true
		reason = resyncReasonInvalidLastEventID
	} else {
		sub, replay, resyncSeq, resync = s.events.Subscribe(resume)
		reason = resyncReasonLastEventIDStale
	}
	defer sub.Close()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		return
	}

	writeFrame := func(seq uint64, typ string, data []byte) bool {
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", seq, typ, data); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	writeEvent := func(ev events.Event) bool {
		return writeFrame(ev.Seq, ev.Type, ev.Data)
	}
	writeResync := func(seq uint64, reason string) bool {
		data, err := json.Marshal(events.ResyncPayload{Reason: reason})
		if err != nil {
			data = []byte(`{}`)
		}
		return writeFrame(seq, events.TypeResync, data)
	}

	if resync {
		if !writeResync(resyncSeq, reason) {
			return
		}
	}
	for _, ev := range replay {
		if !writeEvent(ev) {
			return
		}
	}

	heartbeat := s.heartbeat
	if heartbeat <= 0 {
		heartbeat = sseHeartbeatInterval
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()

	for {
		evs, lagged, lagSeq, closed := sub.Poll()
		if lagged {
			if !writeResync(lagSeq, resyncReasonSubscriberLagged) {
				return
			}
		}
		for _, ev := range evs {
			if !writeEvent(ev) {
				return
			}
		}
		if closed {
			return
		}
		if len(evs) > 0 {
			continue
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.events.Done():
			return
		case <-sub.Wake():
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}
