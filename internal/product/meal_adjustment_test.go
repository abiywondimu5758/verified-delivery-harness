package product

import (
	"testing"
)

func TestPlanMealAdjustmentsFromRecordedOrderLines(t *testing.T) {
	line := func(name, price string, qty float64) map[string]any {
		return map[string]any{"item": name, "kind": "meal", "price": price, "qty": qty}
	}
	tagine := []any{line("chicken tagine", "12.50", 1), line("meal", "12.50", 3)}
	fish := []any{line("fish pie", "14.00", 1), line("meal", "12.50", 4)}
	initial := map[string]any{"missing_method": "card", "spoiled_method": "credit", "missing_approval_above": float64(30000), "missing_approval_channel": "accounts"}
	changed := map[string]any{"missing_method": "card", "spoiled_method": "card", "missing_approval_above": float64(2000), "missing_approval_channel": "accounts"}
	for _, c := range []struct {
		name, intent, item, office, action string
		lines                              []any
		policy                             map[string]any
		photo                              bool
		qty, cents                         float64
	}{
		{"missing named meal", "missing", "chicken tagine", "", "refund", tagine, initial, false, 1, 1250},
		{"spoiled original", "spoiled", "fish", "", "credit", fish, initial, true, 1, 1400},
		{"spoiled changed", "spoiled", "fish", "", "refund", fish, changed, true, 1, 1400},
		{"spoiled without photo", "spoiled", "fish", "", "request_photo", fish, changed, false, 1, 0},
		{"unnamed meal", "missing", "meal", "", "review", tagine, initial, false, 1, 0},
		{"quantity exceeds order", "missing", "chicken tagine", "", "review", tagine, initial, false, 2, 0},
		{"office approval below cap", "missing", "chicken tagine", "office-orders", "approval", tagine, changed, false, 1, 1250},
		{"exactly twenty euros", "missing", "stew", "", "refund", []any{line("stew", "20.00", 1)}, changed, false, 1, 2000},
		{"one cent over", "missing", "stew", "", "approval", []any{line("stew", "20.01", 1)}, changed, false, 1, 2001},
		{"two matched lunches", "missing", "lunch", "office-orders", "approval", []any{line("lunch", "9.50", 2)}, changed, false, 2, 1900},
	} {
		t.Run(c.name, func(t *testing.T) {
			expr := map[string]any{"$op": "plan_meal_adjustment", "args": []any{map[string]any{"$ref": "input.facts"}, c.policy}}
			p := Program{Workflows: map[string][]Step{"ticket.created": {{ID: "decide", Return: expr}}}}
			facts := map[string]any{"intent": c.intent, "item": c.item, "photo": c.photo, "quantity": c.qty, "lines": c.lines,
				"required_approval_channel": c.office, "claimed_total": float64(123456)}
			got, err := p.Run(t.Context(), "ticket.created", map[string]any{"facts": facts}, nil)
			if err != nil || got["action"] != c.action {
				t.Fatalf("got %v, %v; want %s", got, err, c.action)
			}
			if c.cents > 0 && got["amount"] != c.cents || c.cents == 0 && got["amount"] != nil {
				t.Fatalf("unexpected amount: %v", got)
			}
			if c.action == "approval" {
				channel := c.office
				if channel == "" {
					channel = "accounts"
				}
				if got["channel"] != channel {
					t.Fatalf("wrong approval channel: %v", got)
				}
			}
		})
	}
}
