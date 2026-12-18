// Package events is an in-process event hub. Publishers record events with a
// process-local monotonic sequence number and the hub fans them out to SSE
// subscribers without ever blocking on a slow subscriber. Recent events are
// kept in a bounded ring buffer so a reconnecting client can resume with
// Last-Event-ID; a subscriber that falls behind is told to resync instead.
package events

import (
	"encoding/json"
	"sync"
)

// DefaultBufferSize is the number of recent events kept for Last-Event-ID
// replay when NewHub is called with a non-positive size.
const DefaultBufferSize = 1024

// Event type names. Payload shapes are documented in docs/api.md.
const (
	TypeHostCreated  = "host.created"
	TypeHostUpdated  = "host.updated"
	TypeHostDeleted  = "host.deleted"
	TypeCredentialCreated = "credential.created"
	TypeCredentialUpdated = "credential.updated"
	TypeCredentialDeleted = "credential.deleted"
	TypeProfileCreated    = "profile.created"
	TypeProfileUpdated    = "profile.updated"
	TypeProfileDeleted    = "profile.deleted"
	TypeSettingsUpdated   = "settings.updated"
	TypeAutostartUpdated  = "autostart.updated"
	TypeTerminalCreated   = "terminal.created"
	TypeTerminalUpdated   = "terminal.updated"
	TypeTerminalDeleted   = "terminal.deleted"
	TypeTaskCreated       = "task.created"
	TypeTaskUpdated       = "task.updated"
	TypeTaskOutput        = "task.output"
	TypeAuditCreated      = "audit.created"
	TypeResync            = "resync"
)

// Event is one published event. Seq starts at 1 for the lifetime of a process
// and resets on restart; Data is the JSON-encoded payload.
type Event struct {
	Seq  uint64
	Type string
	Data json.RawMessage
}

// IDPayload is the payload of delete/close events that only carry an id.
type IDPayload struct {
	ID string `json:"id"`
}

// ResyncPayload is the payload of a resync event.
type ResyncPayload struct {
	Reason string `json:"reason"`
}

// TaskOutputPayload is the payload of a task.output event. Offset and
// NextOffset are byte positions in the task's output file, matching the byte
// cursor of GET /api/tasks/{id}/output; NextOffset = Offset + len(Data in bytes).
type TaskOutputPayload struct {
	TaskID     string `json:"task_id"`
	Offset     int64  `json:"offset"`
	Data       string `json:"data"`
	NextOffset int64  `json:"next_offset"`
}

// Hub is a concurrency-safe event hub with a bounded replay buffer.
type Hub struct {
	mu     sync.Mutex
	seq    uint64
	buf    []Event // ring buffer: when full, head points at the oldest entry
	head   int
	subs   map[*Subscription]struct{}
	closed bool
	done   chan struct{}
}

// NewHub builds a hub that keeps bufferSize recent events for replay. A
// non-positive size uses DefaultBufferSize.
func NewHub(bufferSize int) *Hub {
	if bufferSize <= 0 {
		bufferSize = DefaultBufferSize
	}
	return &Hub{
		buf:  make([]Event, 0, bufferSize),
		subs: make(map[*Subscription]struct{}),
		done: make(chan struct{}),
	}
}

// Done is closed when the hub has been closed.
func (h *Hub) Done() <-chan struct{} { return h.done }

// Publish assigns the next sequence number, stores the event in the replay
// buffer and queues it on every subscriber. It never blocks on subscribers: a
// subscriber whose queue is full is marked lagged and will receive a resync
// event instead. Publishing after Close is a no-op and returns a zero Event.
func (h *Hub) Publish(typ string, payload any) Event {
	data, err := encodePayload(payload)
	if err != nil {
		data = json.RawMessage("null")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return Event{}
	}
	h.seq++
	ev := Event{Seq: h.seq, Type: typ, Data: data}
	if len(h.buf) < cap(h.buf) {
		h.buf = append(h.buf, ev)
	} else {
		h.buf[h.head] = ev
		h.head = (h.head + 1) % cap(h.buf)
	}
	for sub := range h.subs {
		sub.push(ev)
	}
	return ev
}

// Subscribe registers a live subscriber. When resumeAfter is non-nil the hub
// also returns buffered events with a sequence greater than *resumeAfter, and
// resync reports that the cursor can no longer be served (evicted, ahead of
// the hub, or otherwise invalid). In that case resyncSeq is the sequence to
// stamp on the resync event: it is the hub's latest sequence at subscription
// time, so every event delivered afterwards has a greater sequence. The
// replay snapshot and the subscription are taken under the same lock, so no
// event can slip between them.
func (h *Hub) Subscribe(resumeAfter *uint64) (sub *Subscription, replay []Event, resyncSeq uint64, resync bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	sub = newSubscription(h)
	if h.closed {
		sub.mu.Lock()
		sub.closed = true
		sub.mu.Unlock()
		return sub, nil, h.seq, false
	}
	if resumeAfter != nil {
		after := *resumeAfter
		switch {
		case after > h.seq:
			resync = true
			resyncSeq = h.seq
		case len(h.buf) == 0:
			// The hub has no events yet; only after == 0 is reachable here.
		default:
			oldest := h.buf[0].Seq
			if len(h.buf) == cap(h.buf) {
				oldest = h.buf[h.head].Seq
			}
			if after < oldest-1 {
				resync = true
				resyncSeq = h.seq
			} else {
				for _, ev := range h.orderedLocked() {
					if ev.Seq > after {
						replay = append(replay, ev)
					}
				}
			}
		}
	}
	h.subs[sub] = struct{}{}
	return sub, replay, resyncSeq, resync
}

// orderedLocked returns the buffered events oldest first. h.mu must be held.
func (h *Hub) orderedLocked() []Event {
	n := len(h.buf)
	if n == 0 {
		return nil
	}
	out := make([]Event, 0, n)
	if n < cap(h.buf) {
		return append(out, h.buf...)
	}
	out = append(out, h.buf[h.head:]...)
	return append(out, h.buf[:h.head]...)
}

// SubscriberCount reports the number of live subscribers.
func (h *Hub) SubscriberCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Close shuts the hub down: subscribers are woken and marked closed, and any
// later Publish is dropped. It is idempotent and never blocks.
func (h *Hub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	close(h.done)
	subs := make([]*Subscription, 0, len(h.subs))
	for sub := range h.subs {
		subs = append(subs, sub)
	}
	h.mu.Unlock()
	for _, sub := range subs {
		if sub.markClosed() {
			sub.wakeUp()
		}
	}
}

func (h *Hub) unsubscribe(sub *Subscription) {
	h.mu.Lock()
	delete(h.subs, sub)
	changed := sub.markClosed()
	h.mu.Unlock()
	if changed {
		sub.wakeUp()
	}
}

// Subscription is one subscriber of a Hub. Events are queued in a bounded
// buffer; Poll drains it without blocking the publisher.
type Subscription struct {
	hub   *Hub
	mu    sync.Mutex
	queue []Event
	limit int
	// lagged reports that queued events were dropped. lagSeq is the sequence
	// of the event whose arrival overflowed the queue; every event queued
	// afterwards has a larger sequence.
	lagged bool
	lagSeq uint64
	closed bool
	wake   chan struct{}
}

// defaultSubscriptionQueue bounds how many events may wait for one subscriber
// before it is considered lagged.
const defaultSubscriptionQueue = 256

func newSubscription(h *Hub) *Subscription {
	return &Subscription{
		hub:   h,
		limit: defaultSubscriptionQueue,
		wake:  make(chan struct{}, 1),
	}
}

// push queues an event, called from Hub.Publish while h.mu is held. It never
// blocks: when the queue is full it drops the queued events and marks the
// subscription lagged.
func (s *Subscription) push(ev Event) {
	s.mu.Lock()
	if !s.closed {
		if len(s.queue) >= s.limit {
			s.lagged = true
			s.lagSeq = ev.Seq
			s.queue = s.queue[:0]
		} else {
			s.queue = append(s.queue, ev)
		}
	}
	s.mu.Unlock()
	s.wakeUp()
}

func (s *Subscription) wakeUp() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Wake is signalled when events are queued or the subscription ends.
func (s *Subscription) Wake() <-chan struct{} { return s.wake }

// Poll returns the queued events and clears the queue. lagged reports that
// events were dropped and the caller must emit a resync event stamped lagSeq
// before forwarding the returned events. closed reports that the subscription
// has ended.
func (s *Subscription) Poll() (evs []Event, lagged bool, lagSeq uint64, closed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) > 0 {
		evs = s.queue
		s.queue = nil
	}
	if s.lagged {
		lagged = true
		lagSeq = s.lagSeq
		s.lagged = false
	}
	return evs, lagged, lagSeq, s.closed
}

// Lagged reports whether events have been dropped since the last Poll.
func (s *Subscription) Lagged() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lagged
}

// Close ends the subscription and removes it from its hub. It is idempotent.
func (s *Subscription) Close() {
	if s.hub != nil {
		s.hub.unsubscribe(s)
	}
}

func (s *Subscription) markClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.closed = true
	return true
}

func encodePayload(payload any) (json.RawMessage, error) {
	if raw, ok := payload.(json.RawMessage); ok {
		return raw, nil
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(data), nil
}
