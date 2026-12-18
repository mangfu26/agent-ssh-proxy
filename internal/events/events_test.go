package events

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func seqOf(evs []Event) []uint64 {
	out := make([]uint64, 0, len(evs))
	for _, ev := range evs {
		out = append(out, ev.Seq)
	}
	return out
}

func equalSeqs(got, want []uint64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestPublishSequenceAndReplayWindow(t *testing.T) {
	h := NewHub(4)
	if h.SubscriberCount() != 0 {
		t.Fatalf("new hub subscribers = %d, want 0", h.SubscriberCount())
	}
	for i := 1; i <= 6; i++ {
		ev := h.Publish("test.event", map[string]int{"n": i})
		if ev.Seq != uint64(i) {
			t.Fatalf("publish %d: seq = %d, want %d", i, ev.Seq, i)
		}
		if ev.Type != "test.event" {
			t.Fatalf("publish %d: type = %q", i, ev.Type)
		}
		var body map[string]int
		if err := json.Unmarshal(ev.Data, &body); err != nil {
			t.Fatalf("publish %d: decode data: %v", i, err)
		}
		if body["n"] != i {
			t.Fatalf("publish %d: data = %v", i, body)
		}
	}

	cases := []struct {
		name       string
		resume     *uint64
		wantResync bool
		wantSeqs   []uint64
		wantSeq    uint64
	}{
		{name: "fresh", resume: nil, wantSeqs: nil},
		{name: "after oldest-1", resume: u64ptr(2), wantSeqs: []uint64{3, 4, 5, 6}},
		{name: "after middle", resume: u64ptr(3), wantSeqs: []uint64{4, 5, 6}},
		{name: "after latest", resume: u64ptr(6), wantSeqs: nil},
		{name: "evicted", resume: u64ptr(1), wantResync: true, wantSeq: 6},
		{name: "zero evicted", resume: u64ptr(0), wantResync: true, wantSeq: 6},
		{name: "ahead of hub", resume: u64ptr(7), wantResync: true, wantSeq: 6},
	}
	for _, tc := range cases {
		sub, replay, resyncSeq, resync := h.Subscribe(tc.resume)
		if resync != tc.wantResync {
			t.Fatalf("%s: resync = %v, want %v", tc.name, resync, tc.wantResync)
		}
		if resync && (resyncSeq != tc.wantSeq || len(replay) != 0) {
			t.Fatalf("%s: resyncSeq = %d, replay = %v", tc.name, resyncSeq, seqOf(replay))
		}
		if !equalSeqs(seqOf(replay), tc.wantSeqs) {
			t.Fatalf("%s: replay = %v, want %v", tc.name, seqOf(replay), tc.wantSeqs)
		}
		sub.Close()
		sub.Close() // idempotent
	}
	if h.SubscriberCount() != 0 {
		t.Fatalf("subscribers after close = %d, want 0", h.SubscriberCount())
	}
}

func TestSubscribeResumeIncludesConcurrentPublishes(t *testing.T) {
	h := NewHub(256)
	for i := 0; i < 50; i++ {
		h.Publish("seed", i)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			h.Publish("live", i)
		}
	}()
	after := uint64(50)
	sub, replay, _, resync := h.Subscribe(&after)
	if resync {
		t.Fatalf("resume after 50 unexpectedly requested resync")
	}
	defer sub.Close()

	var got []Event
	got = append(got, replay...)
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		if len(got) >= 100 && lastSeq(got) == 150 {
			break
		}
		evs, lagged, _, closed := sub.Poll()
		if lagged || closed {
			t.Fatalf("unexpected lagged=%v closed=%v", lagged, closed)
		}
		got = append(got, evs...)
		if len(got) >= 100 && lastSeq(got) == 150 {
			break
		}
		select {
		case <-sub.Wake():
		case <-deadline.C:
			wg.Wait()
			t.Fatalf("timed out with %d events, last seq %d", len(got), lastSeq(got))
		}
	}
	wg.Wait()
	if len(got) != 100 {
		t.Fatalf("got %d events, want 100", len(got))
	}
	for i, ev := range got {
		want := uint64(51 + i)
		if ev.Seq != want {
			t.Fatalf("event %d: seq = %d, want %d", i, ev.Seq, want)
		}
	}
}

func lastSeq(evs []Event) uint64 {
	if len(evs) == 0 {
		return 0
	}
	return evs[len(evs)-1].Seq
}

func u64ptr(v uint64) *uint64 { return &v }

func TestSlowSubscriberIsLaggedWithoutBlockingPublisher(t *testing.T) {
	h := NewHub(8)
	sub, _, _, _ := h.Subscribe(nil)
	defer sub.Close()
	sub.mu.Lock()
	sub.limit = 2
	sub.mu.Unlock()

	start := time.Now()
	for i := 0; i < 5000; i++ {
		h.Publish("burst", i)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("publishing to a slow subscriber took %s", elapsed)
	}
	if !sub.Lagged() {
		t.Fatalf("slow subscriber was not marked lagged")
	}
	evs, lagged, lagSeq, closed := sub.Poll()
	if !lagged || closed {
		t.Fatalf("poll: lagged=%v closed=%v", lagged, closed)
	}
	// The queue holds two events, so the overflowing events are 3, 6, ... 4998;
	// events 4999 and 5000 arrived after the last overflow and are still queued.
	if lagSeq != 4998 {
		t.Fatalf("lagSeq = %d, want 4998", lagSeq)
	}
	if !equalSeqs(seqOf(evs), []uint64{4999, 5000}) {
		t.Fatalf("lagged poll queued events = %v, want [4999 5000]", seqOf(evs))
	}
	for _, ev := range evs {
		if ev.Seq <= lagSeq {
			t.Fatalf("queued event seq %d is not after resync seq %d", ev.Seq, lagSeq)
		}
	}
	if sub.Lagged() {
		t.Fatalf("lagged flag was not cleared by Poll")
	}

	ev := h.Publish("after", "ok")
	evs, lagged, _, _ = sub.Poll()
	if lagged || len(evs) != 1 || evs[0].Seq != ev.Seq {
		t.Fatalf("after lag: lagged=%v seqs=%v want [%d]", lagged, seqOf(evs), ev.Seq)
	}
}

func TestConcurrentSubscribeUnsubscribeAndPublish(t *testing.T) {
	h := NewHub(64)
	var wg sync.WaitGroup
	for p := 0; p < 3; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				h.Publish("concurrent", i)
			}
		}()
	}
	for s := 0; s < 8; s++ {
		wg.Add(1)
		go func(s int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				after := uint64((s*25 + i) % 10)
				sub, _, _, _ := h.Subscribe(&after)
				sub.Poll()
				sub.Close()
				sub.Close()

				sub2, _, _, _ := h.Subscribe(nil)
				for j := 0; j < 5; j++ {
					h.Publish("sub", j)
					sub2.Poll()
				}
				sub2.Close()
			}
		}(s)
	}
	wg.Wait()
	if n := h.SubscriberCount(); n != 0 {
		t.Fatalf("subscribers after concurrent close = %d, want 0", n)
	}
}

func TestCloseNotifiesSubscribersAndIsIdempotent(t *testing.T) {
	h := NewHub(4)
	sub, _, _, _ := h.Subscribe(nil)
	observer, _, _, _ := h.Subscribe(nil)

	done := make(chan struct{})
	go func() {
		for {
			_, _, _, closed := observer.Poll()
			if closed {
				close(done)
				return
			}
			select {
			case <-observer.Wake():
			case <-time.After(3 * time.Second):
				return
			}
		}
	}()

	h.Close()
	h.Close()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("subscriber was not woken by hub close")
	}
	select {
	case <-h.Done():
	default:
		t.Fatalf("Done channel is not closed")
	}
	ev := h.Publish("after-close", nil)
	if ev.Seq != 0 || ev.Type != "" || ev.Data != nil {
		t.Fatalf("publish after close = %+v, want zero event", ev)
	}
	if _, _, _, closed := sub.Poll(); !closed {
		t.Fatalf("subscriber was not marked closed")
	}

	late, replay, _, resync := h.Subscribe(nil)
	if resync || len(replay) != 0 {
		t.Fatalf("subscribe after close: resync=%v replay=%v", resync, seqOf(replay))
	}
	if _, _, _, closed := late.Poll(); !closed {
		t.Fatalf("late subscriber was not closed")
	}
	late.Close()
	sub.Close()
}
