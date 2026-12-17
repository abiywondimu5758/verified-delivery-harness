package relay

import (
	"encoding/json"
	"testing"
)

func TestNativeWebhookBodyFromAdvertisedContract(t *testing.T) {
	var i Item
	if err := json.Unmarshal([]byte(`{"message_id":"m1","run_id":"r1","kind":"webhook","type":"approval.decided","webhook_id":"w1","body":{"type":"approval.decided","timestamp":"2026-12-17T12:00:00Z","data":{"approval_id":"a1","amount":100,"decision":"approved"}}}`), &i); err != nil {
		t.Fatal(err)
	}
	n, err := NormalizeWebhook(i)
	if err != nil || n.Type != "approval.decided" || len(n.Data) == 0 {
		t.Fatal(n, err)
	}
	if !n.VirtualNow.IsZero() {
		t.Fatal("wall timestamp was guessed as virtual time")
	}
	i.Type = "refund.settled"
	if _, err := NormalizeWebhook(i); err == nil {
		t.Fatal("conflicting native type accepted")
	}
}
