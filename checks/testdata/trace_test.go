package product

import (
	"encoding/json"
	"os"
	"testing"
)

// A retrospective control experiment. No network and no simulated payment success.
func TestRecordedTicketContrast(t *testing.T) {
	data, err := os.ReadFile(os.Getenv("TICKET_PROGRAM"))
	if err != nil {
		t.Fatal(err)
	}
	var p Program
	if err = json.Unmarshal(data, &p); err != nil {
		t.Fatal(err)
	}
	c := Case{Name: "one missing meal", Kind: "ticket.created", Input: map[string]any{"payload": map[string]any{"ticket_id": "LK-1", "order_id": "LKO-1"}}, Output: map[string]any{"status": "handled"}, Calls: []ExpectedCall{
		{Tool: "helpdesk_get_ticket", Args: map[string]any{"ticket_id": "LK-1"}, Result: map[string]any{"text": "One meal (the chicken tagine) was missing from my box LKO-1. 12.50 please.", "ticket": map[string]any{"order_id": "LKO-1", "status": "open"}}},
		{Tool: "orders_get", Args: map[string]any{"order_id": "LKO-1"}, Result: map[string]any{"order": map[string]any{"total": 5900.0, "lines": []any{map[string]any{"kind": "meal", "item": "chicken tagine", "price": "12.50", "qty": 1.0}}}}},
	}}
	if err := checkCase(t.Context(), p, c); err != nil {
		t.Fatal(err)
	}
	t.Log("Two lookups and handled passed")
	c.Calls = append(c.Calls, ExpectedCall{Tool: "payments_refund", Args: map[string]any{"order_id": "LKO-1", "amount": 1250.0}})
	err = checkCase(t.Context(), p, c)
	if err == nil || err.Error() != "missing effect 3: payments_refund" {
		t.Fatalf("unexpected result %v", err)
	}
	t.Log("Stronger expectation caught", err)
}
