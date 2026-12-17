package factory

import (
	"encoding/json"
	"testing"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
)

func TestRelayCallNativeEnvelope(t *testing.T) {
	item := relay.Item{Tool: "submit_order", Arguments: json.RawMessage(`{"run_id":"r1"}`)}
	method, call, err := relayCall(item)
	if err != nil || method != "tools/call" || call.Name != "submit_order" || string(call.Arguments) != `{"run_id":"r1"}` {
		t.Fatalf("native relay call = %q %#v, %v", method, call, err)
	}
}

func TestRelayCallMCPWrappedEnvelope(t *testing.T) {
	item := relay.Item{Payload: json.RawMessage(`{"method":"tools/call","params":{"name":"describe","arguments":{}}}`)}
	method, call, err := relayCall(item)
	if err != nil || method != "tools/call" || call.Name != "describe" {
		t.Fatalf("wrapped relay call = %q %#v, %v", method, call, err)
	}
}

func TestRelayCallNativeArgsEnvelope(t *testing.T) {
	item := relay.Item{Tool: "order_status", Args: json.RawMessage(`{"order_id":"o1"}`)}
	_, call, err := relayCall(item)
	if err != nil || call.Name != "order_status" || string(call.Arguments) != `{"order_id":"o1"}` {
		t.Fatalf("native args relay call = %#v, %v", call, err)
	}
}

func TestRelayCallRejectsAmbiguousOrMalformedArguments(t *testing.T) {
	for _, item := range []relay.Item{
		{Tool: "deliver"},
		{Tool: "deliver", Args: json.RawMessage(`[]`)},
		{Tool: "deliver", Args: json.RawMessage(`null`)},
		{Tool: "deliver", Args: json.RawMessage(`{"request_id":"one"}`), Arguments: json.RawMessage(`{"request_id":"two"}`)},
	} {
		if _, _, err := relayCall(item); err == nil {
			t.Fatalf("accepted ambiguous or malformed item: %#v", item)
		}
	}
}
