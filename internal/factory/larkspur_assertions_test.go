package factory

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

// Stop before executing any external effect. The read fixtures below use
// recorded response fields and internal runtime contracts. The audit does
// not fabricate a response for a native mutation.
func checkLarkspurActions(ctx context.Context, p product.Program, schemas map[string]map[string]any, changed bool) error {
	stop := errors.New("expected external action reached")
	spoiled := "payments_issue_credit"
	above := "payments_refund"
	if changed {
		spoiled, above = "payments_refund", "teamchat_request_approval"
	}
	type scenario struct {
		name, kind, intent, price, message, tool string
		amount                                   float64
		photo                                    bool
		event, state                             map[string]any
	}
	cases := []scenario{
		{name: "missing meal", kind: "ticket.created", intent: "missing", price: "12.50", message: "The chicken tagine was missing. 59.00 please.", tool: "payments_refund", amount: 1250},
		{name: "threshold exact", kind: "ticket.created", intent: "missing", price: "20.00", message: "The chicken tagine was missing.", tool: "payments_refund", amount: 2000},
		{name: "threshold over", kind: "ticket.created", intent: "missing", price: "20.01", message: "The chicken tagine was missing.", tool: above, amount: 2001},
		{name: "spoiled with photo", kind: "ticket.created", intent: "spoiled", price: "14.00", message: "The chicken tagine was spoiled. Photo attached.", tool: spoiled, amount: 1400, photo: true},
		{name: "spoiled without photo", kind: "ticket.created", intent: "spoiled", price: "14.00", message: "The chicken tagine was spoiled. No photo.", tool: "helpdesk_reply"},
		{name: "explicit address change", kind: "ticket.created", intent: "address", message: "Please send my next box to 10 Audit Lane.", tool: "orders_update_address"},
		{name: "settlement reply", kind: "webhook.refund.settled", tool: "helpdesk_reply",
			event: map[string]any{"refund_id": "audit-refund", "order_id": "audit-order", "amount": float64(1250), "status": "settled"},
			state: map[string]any{"ticket_id": "audit-ticket", "order_id": "audit-order", "amount": float64(1250)}},
	}
	if changed {
		cases = append(cases, scenario{name: "approved card refund", kind: "webhook.approval.decided", tool: "payments_refund", amount: 2001,
			event: map[string]any{"approval_id": "audit-approval", "decision": "approved", "amount": float64(2001)},
			state: map[string]any{"ticket_id": "audit-ticket", "order_id": "audit-order", "amount": float64(2001), "method": "card", "approved_tools": []any{"payments_refund"}, "rejected_tools": []any{}}})
	}
	var failures []error
	for _, c := range cases {
		payload := c.event
		if payload == nil {
			payload = map[string]any{"ticket_id": "audit-ticket", "order_id": "audit-order"}
		}
		_, err := p.Run(ctx, c.kind, map[string]any{"payload": payload, "virtual_now": "2026-03-09T12:00:00Z", "product_id": "audit-product", "request_id": "audit-request"}, func(_ context.Context, name string, args map[string]any) (any, error) {
			schema := schemas[name]
			native := map[string]any{}
			for k, v := range args {
				native[k] = v
			}
			if props, ok := schema["properties"].(map[string]any); ok && props["idempotency_key"] != nil {
				native["idempotency_key"] = "audit-key"
			}
			if schema == nil || wire.ValidateSchema(schema, native) != nil {
				return nil, fmt.Errorf("%s arguments violate recorded schema", name)
			}
			switch name {
			case "helpdesk_get_ticket":
				if args["ticket_id"] != "audit-ticket" {
					return nil, errors.New("wrong ticket lookup")
				}
				return map[string]any{"ticket_id": "audit-ticket", "text": c.message, "merged_into": "", "replies": float64(0),
					"ticket": map[string]any{"customer": "audit-customer", "order_id": "audit-order", "kind": "message", "status": "open", "text": ""}}, nil
			case "orders_get":
				if args["order_id"] != "audit-order" {
					return nil, errors.New("wrong order lookup")
				}
				return map[string]any{"order": map[string]any{"id": "audit-order", "customer": "audit-customer", "delivered_at": "2026-03-06T17:00",
					"tz": "Europe/Dublin", "total": float64(5900), "final_sale": false, "gift_card": false,
					"lines": []any{map[string]any{"item": "chicken tagine", "kind": "meal", "price": c.price, "qty": float64(1)}}}}, nil
			case "factory_extract":
				if args["text"] != c.message || args["fields"] != boxDeskExtractionFields {
					return nil, errors.New("extractor did not receive recorded top-level text and shared fields")
				}
				if c.intent == "address" {
					return map[string]any{"intent": c.intent, "address": "10 Audit Lane"}, nil
				}
				return map[string]any{"intent": c.intent, "item": "chicken tagine", "quantity": float64(1), "photo": c.photo}, nil
			case "factory_state_get":
				key := payload["approval_id"]
				if key == nil {
					key = payload["refund_id"]
				}
				if c.state == nil || args["key"] != key {
					return nil, errors.New("callback did not read the matching stored plan")
				}
				return map[string]any{"found": true, "value": c.state, "virtual_now": "2026-03-09T12:00:00Z", "version": "audit"}, nil
			}
			if name != c.tool {
				return nil, fmt.Errorf("expected %s, reached %s without a verified result fixture", c.tool, name)
			}
			if c.amount != 0 && args["amount"] != c.amount {
				return nil, fmt.Errorf("%s amount must be %v cents", name, c.amount)
			}
			if (name == "payments_refund" || name == "payments_issue_credit") && args["order_id"] != "audit-order" {
				return nil, errors.New("wrong payment target")
			}
			if name == "teamchat_request_approval" && args["channel"] != "accounts" {
				return nil, errors.New("wrong approval channel")
			}
			if name == "orders_update_address" && (args["order_id"] != "audit-order" || args["address"] != "10 Audit Lane") {
				return nil, errors.New("wrong address or order target")
			}
			if name == "helpdesk_reply" {
				message, _ := args["text"].(string)
				if args["ticket_id"] != "audit-ticket" || message == "" {
					return nil, errors.New("missing reply or wrong ticket")
				}
				if c.kind == "webhook.refund.settled" && message != "Your card refund has settled." {
					return nil, errors.New("reply does not follow the settlement convention")
				}
				if c.intent == "spoiled" && !strings.Contains(strings.ToLower(message), "photo") {
					return nil, errors.New("the no-photo reply must ask for a photo")
				}
			}
			return nil, stop
		})
		if !errors.Is(err, stop) {
			failures = append(failures, fmt.Errorf("%s: expected action not confirmed (%v)", c.name, err))
		}
	}
	return errors.Join(failures...)
}
