package query

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCatalogDisplay(t *testing.T) {
	event := Event{CatalogID: 41, ActorAccount: "alice", ActorID: "21", BeforeSnapshot: json.RawMessage(`{"agent":{"status":1}}`), AfterSnapshot: json.RawMessage(`{"agent":{"status":27}}`)}
	rules := json.RawMessage(`{"status":{"path":"agent.status","values":{"1":"agent.enabled"},"changeKey":"audit.changed","setKey":"audit.set"}}`)
	display := buildDisplay(event, "audit.operation", rules)
	want := &Display{Key: "audit.changed", Args: map[string]any{"actor": "alice", "oldStatus": "agent.enabled", "newStatus": float64(27)}}
	if !reflect.DeepEqual(display, want) {
		t.Fatalf("display = %+v", display)
	}
	event.BeforeSnapshot = json.RawMessage(`{"agent":{"status":null}}`)
	event.Display = buildDisplay(event, "audit.operation", rules)
	want = &Display{Key: "audit.set", Args: map[string]any{"actor": "alice", "newStatus": float64(27)}}
	response := ToListEventsResponse(Page{Items: []Event{event}})
	if got := FromListEventsResponse(response).Items[0].Display; !reflect.DeepEqual(got, want) {
		t.Fatalf("RPC display = %+v", got)
	}
}
