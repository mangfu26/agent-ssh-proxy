package store

import (
	"context"
	"encoding/json"
	"testing"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

func TestAddAuditPublishesAuditCreated(t *testing.T) {
	st := newTestStore(t)
	hub := events.NewHub(8)
	t.Cleanup(hub.Close)
	st.SetEventHub(hub)
	sub, _, _, _ := hub.Subscribe(nil)
	defer sub.Close()

	ctx := context.Background()
	entry := core.AuditEntry{Type: "host.created", ActorID: "web", Message: "host demo created"}
	if err := st.AddAudit(ctx, &entry); err != nil {
		t.Fatalf("add audit: %v", err)
	}
	if entry.ID == 0 || entry.CreatedAt == "" {
		t.Fatalf("audit entry not populated: %+v", entry)
	}
	evs, lagged, _, closed := sub.Poll()
	if lagged || closed {
		t.Fatalf("poll: lagged=%v closed=%v", lagged, closed)
	}
	if len(evs) != 1 || evs[0].Type != events.TypeAuditCreated {
		t.Fatalf("events = %v, want one audit.created", evs)
	}
	var got core.AuditEntry
	if err := json.Unmarshal(evs[0].Data, &got); err != nil {
		t.Fatalf("decode audit.created: %v", err)
	}
	if got.ID != entry.ID || got.Type != entry.Type || got.ActorID != entry.ActorID ||
		got.Message != entry.Message || got.CreatedAt != entry.CreatedAt {
		t.Fatalf("audit.created payload = %+v, want %+v", got, entry)
	}

	// A failed audit write keeps its error semantics and publishes nothing.
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	bad := core.AuditEntry{Type: "host.created", ActorID: "web", Message: "should fail"}
	if err := st.AddAudit(cancelCtx, &bad); err == nil {
		t.Fatalf("AddAudit with a cancelled context succeeded")
	}
	if evs, _, _, _ := sub.Poll(); len(evs) != 0 {
		t.Fatalf("failed audit write published events: %v", evs)
	}
}
