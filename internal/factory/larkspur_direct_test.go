package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestLarkspurDirectRecordedReplay(t *testing.T) {
	if os.Getenv("FACTORY_LARKSPUR_DIRECT") != "true" {
		t.Skip("requires the two redacted recorded artifacts on stdin")
	}
	d := json.NewDecoder(os.Stdin)
	for _, change := range []bool{false, true} {
		var saved generatedProduct
		if err := d.Decode(&saved); err != nil {
			t.Fatal(err)
		}
		label := "initial"
		if change {
			label = "change"
		}
		t.Run(label, func(t *testing.T) {
			var mold struct {
				View map[string]any `json:"view"`
			}
			if err := json.Unmarshal(saved.Mold, &mold); err != nil {
				t.Fatal(err)
			}
			contract := makeSourceContract(mold.View, nil, Order{}, Product{})
			p := larkspurDirect(change, contract, saved.Schemas)
			if err := p.Validate(saved.Schemas); err != nil {
				t.Fatal(err)
			}
			if err := validateProgramKinds(p, contract.Kinds); err != nil {
				t.Fatal(err)
			}
			t.Run("outgoing_actions", func(t *testing.T) {
				if err := checkLarkspurActions(t.Context(), p, saved.Schemas, change); err != nil {
					t.Fatal(err)
				}
			})
			t.Run("packing_report_complete", func(t *testing.T) {
				calls := 0
				out, err := p.Run(t.Context(), "schedule.packing_report", map[string]any{"payload": map[string]any{"week": "2026-W11"}}, func(_ context.Context, tool string, args map[string]any) (any, error) {
					calls++
					if tool != "kitchen_file_packing_report" || args["week"] != "2026-W11" || args["summary"] != "Weekly packing report for 2026-W11" {
						return nil, fmt.Errorf("unexpected report call: %s %v", tool, args)
					}
					// Recorded successful practice result, event #31.
					return map[string]any{"ok": true, "week": "2026-W11"}, nil
				})
				if err != nil || calls != 1 || out["status"] != "handled" {
					t.Fatalf("got %v after %d calls, %v", out, calls, err)
				}
			})
			t.Run("subscription_without_verified_id", func(t *testing.T) {
				out, err := p.Run(t.Context(), "ticket.created", map[string]any{"payload": map[string]any{"ticket_id": "audit-ticket", "order_id": "audit-order"}}, func(_ context.Context, tool string, _ map[string]any) (any, error) {
					switch tool {
					case "helpdesk_get_ticket":
						return map[string]any{"text": "Please skip next week's box.", "merged_into": "", "ticket": map[string]any{"status": "open", "order_id": "audit-order"}}, nil
					case "factory_extract":
						return map[string]any{"intent": "skip", "timing": "next week"}, nil
					default:
						return nil, fmt.Errorf("unexpected subscription call: %s", tool)
					}
				})
				if err != nil || out["status"] != "deferred" {
					t.Fatalf("got %v, %v; want deferred", out, err)
				}
			})
			t.Run("approval_denied_or_mismatched", func(t *testing.T) {
				for _, c := range []struct {
					decision, want string
					amount         float64
				}{{"rejected", "rejected", 2001}, {"approved", "deferred", 2000}} {
					out, err := p.Run(t.Context(), "webhook.approval.decided", map[string]any{"payload": map[string]any{
						"decision": c.decision, "amount": c.amount, "approval_id": "audit",
					}}, func(_ context.Context, tool string, _ map[string]any) (any, error) {
						if tool != "factory_state_get" {
							return nil, fmt.Errorf("unexpected mutation: %s", tool)
						}
						return map[string]any{"found": true, "value": map[string]any{"amount": float64(2001), "method": "card"}}, nil
					})
					if err != nil || out["status"] != c.want {
						t.Fatalf("got %v, %v; want %s", out, err, c.want)
					}
				}
			})
		})
	}
}

func TestRecordedMealReads(t *testing.T) {
	if os.Getenv("NATIVE_READ_REPLAY") != "1" {
		t.Skip("requires saved reads")
	}
	d := json.NewDecoder(os.Stdin)
	var reads map[string]map[string]any
	if err := d.Decode(&reads); err != nil {
		t.Fatal(err)
	}
	for _, changed := range []bool{false, true} {
		var a generatedProduct
		if err := d.Decode(&a); err != nil {
			t.Fatal(err)
		}
		var mold struct{ View map[string]any }
		if err := json.Unmarshal(a.Mold, &mold); err != nil {
			t.Fatal(err)
		}
		p := larkspurDirect(changed, makeSourceContract(mold.View, nil, Order{}, Product{}), a.Schemas)
		for _, id := range []string{"LK-1", "LK-2"} {
			ticket := reads[id]
			orderID := ticket["ticket"].(map[string]any)["order_id"].(string)
			method, amount, intent, item := "payments_refund", 1250.0, "missing", "chicken tagine"
			if id == "LK-2" {
				amount, intent, item = 1400, "spoiled", "fish"
				if !changed {
					method = "payments_issue_credit"
				}
			}
			n := 0
			stop := fmt.Errorf("stop before mutation")
			_, err := p.Run(t.Context(), "ticket.created", map[string]any{"payload": map[string]any{"ticket_id": id, "order_id": orderID}, "virtual_now": "2026-03-09T12:00:00Z"}, func(_ context.Context, name string, args map[string]any) (any, error) {
				n++
				switch {
				case n == 1 && name == "helpdesk_get_ticket" && args["ticket_id"] == id:
					return ticket, nil
				case n == 2 && name == "factory_extract" && args["text"] == ticket["text"]:
					return map[string]any{"intent": intent, "item": item, "photo": id == "LK-2"}, nil
				case n == 3 && name == "orders_get" && args["order_id"] == orderID:
					return reads[orderID], nil
				case n == 4 && name == method && args["order_id"] == orderID && args["amount"] == amount:
					return nil, stop
				}
				return nil, fmt.Errorf("unexpected step %d %s", n, name)
			})
			if !errors.Is(err, stop) {
				t.Fatalf("%s %v", id, err)
			}
			t.Log(a.ProductID, changed, id, method, amount)
		}
	}
}
