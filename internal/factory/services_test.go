package factory

import (
	"encoding/json"
	"testing"
)

func TestTicketDataAcceptsNestedCustomerMessageShapes(t *testing.T) {
	var result ticketData
	raw := []byte(`{"ticket":{"customer_id":"customer-7","conversation":[{"role":"agent","text":"internal note"},{"role":"customer","body":"I want a refund for the unused tent"}]}}`)
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if got := customerMessageText(result.Ticket.Conversation...); got != "I want a refund for the unused tent" {
		t.Fatalf("customer message = %q", got)
	}
}
