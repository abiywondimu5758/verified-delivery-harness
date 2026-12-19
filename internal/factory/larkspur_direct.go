package factory

import "github.com/abiywondimu5758/verified-delivery-harness/internal/product"

// Initial draft only. The builder must adapt it to current policy and pass all gates.
func larkspurDirect(changed bool, contract sourceContract, schemas map[string]map[string]any) product.Program {
	ref := func(path string) map[string]any { return map[string]any{"$ref": path} }
	exists := func(path string) map[string]any { return map[string]any{"$exists": path} }
	op := func(name string, args ...any) map[string]any {
		return map[string]any{"$op": name, "args": args}
	}
	fallback := func(path string, value any) any { return op("if", exists(path), ref(path), value) }
	is := func(path string, value any) any { return op("eq", fallback(path, nil), value) }
	receipt := func(id, status string, when any) product.Step {
		return product.Step{ID: id, When: when, Return: map[string]any{"status": status}}
	}
	const ticket, approval, settled = "ticket.created", "webhook.approval.decided", "webhook.refund.settled"
	p := product.Program{Identities: map[string]any{
		ticket: ref("input.payload.ticket_id"), approval: ref("input.payload.approval_id"), settled: ref("input.payload.refund_id"),
	}, Workflows: map[string][]product.Step{}}
	spoiledMethod, limit := "credit", float64(30000)
	if changed {
		spoiledMethod, limit = "card", 2000
	}
	ticketID := ref("input.payload.ticket_id")
	orderID := ref("input.payload.order_id")
	reply := func(id string, target any, message string, when any) product.Step {
		return product.Step{ID: id, Tool: "helpdesk_reply", When: when, Args: map[string]any{"ticket_id": target, "text": message}}
	}
	photoNeeded := op("and", is("steps.facts.intent", "spoiled"), op("not", is("steps.facts.photo", true)))
	addressReady := op("and", is("steps.facts.intent", "address"), op("not", is("steps.facts.address", "")))
	addressReady = op("and", addressReady, exists("steps.facts.address"))
	mealIssue := op("or", is("steps.facts.intent", "missing"), is("steps.facts.intent", "spoiled"))
	office := op("contains", fallback("steps.order.order.customer", ""), "office-")
	inWindow := op("gte", ref("steps.days"), float64(0))
	inWindow = op("and", inWindow, op("lte", ref("steps.days"), float64(7)))
	needsApproval := is("steps.plan.action", "approval")
	refund := is("steps.plan.action", "refund")
	credit := is("steps.plan.action", "credit")
	p.Workflows[ticket] = []product.Step{
		{ID: "ticket", Tool: "helpdesk_get_ticket", Args: map[string]any{"ticket_id": ticketID}},
		receipt("ignore_closed_or_merged", "deferred", op("or", op("not", is("steps.ticket.merged_into", "")), op("not", is("steps.ticket.ticket.status", "open")))),
		receipt("verify_order_link", "deferred", op("not", op("eq", fallback("steps.ticket.ticket.order_id", ""), orderID))),
		{ID: "facts", Tool: "factory_extract", Args: map[string]any{"text": ref("steps.ticket.text"), "fields": boxDeskExtractionFields}},
		reply("request_photo", ticketID, "Please send a photo of the spoiled item so we can help.", photoNeeded),
		receipt("await_photo", "deferred", photoNeeded),
		{ID: "order", Tool: "orders_get", When: op("or", addressReady, mealIssue), Args: map[string]any{"order_id": orderID}},
		receipt("unknown_target_or_intent", "deferred", op("not", op("or", addressReady, mealIssue))),
		receipt("office_address_review", "deferred", op("and", addressReady, office)),
		{ID: "address", Tool: "orders_update_address", When: addressReady, Args: map[string]any{"order_id": orderID, "address": ref("steps.facts.address")}},
		reply("reply_address", ticketID, "We updated the address for your order.", addressReady),
		receipt("address_handled", "handled", addressReady),
		receipt("need_delivery_evidence", "deferred", op("not", op("and", exists("steps.order.order.delivered_at"), exists("steps.order.order.tz")))),
		{ID: "days", Value: op("date_days", ref("steps.order.order.delivered_at"), op("date_in_zone", ref("input.virtual_now"), ref("steps.order.order.tz")))},
		receipt("outside_report_window", "deferred", op("not", inWindow)),
		{ID: "plan", Value: op("plan_meal_adjustment", map[string]any{
			"intent": ref("steps.facts.intent"), "item": fallback("steps.facts.item", ""), "quantity": fallback("steps.facts.quantity", float64(1)),
			"photo": fallback("steps.facts.photo", false), "lines": fallback("steps.order.order.lines", []any{}),
			"required_approval_channel": op("if", office, "office-orders", ""),
		}, map[string]any{"missing_method": "card", "spoiled_method": spoiledMethod, "missing_approval_above": limit, "missing_approval_channel": "accounts"})},
		receipt("review_missing_meal_data", "deferred", is("steps.plan.action", "review")),
		{ID: "request_approval", Tool: "teamchat_request_approval", When: needsApproval, Args: map[string]any{
			"subject": ticketID, "channel": ref("steps.plan.channel"), "amount": ref("steps.plan.amount"), "reason": "Meal adjustment requires approval.",
		}},
		receipt("approval_response_unresolved", "deferred", op("and", needsApproval, op("or", op("not", exists("steps.request_approval.approval_id")), is("steps.request_approval.approval_id", "")))),
		{ID: "persist_approval", Tool: "factory_state_put", When: needsApproval, Args: map[string]any{
			"key": ref("steps.request_approval.approval_id"),
			"value": map[string]any{"amount": ref("steps.plan.amount"), "order_id": orderID, "ticket_id": ticketID,
				"method": ref("steps.plan.method"), "approved_tools": []any{op("if", is("steps.plan.method", "card"), "payments_refund", "payments_issue_credit")}, "rejected_tools": []any{}},
		}},
		receipt("approval_pending", "deferred", needsApproval),
		{ID: "refund", Tool: "payments_refund", When: refund, Args: map[string]any{"order_id": orderID, "amount": ref("steps.plan.amount"), "reason": "Meal complaint card refund"}},
		{ID: "credit", Tool: "payments_issue_credit", When: credit, Args: map[string]any{"order_id": orderID, "amount": ref("steps.plan.amount"), "reason": "Spoiled meal store credit"}},
	}
	p.Workflows[ticket] = append(p.Workflows[ticket], larkspurRefundReceipt(ref, exists, op, receipt, "refund", refund, ticketID, orderID, ref("steps.plan.amount"))...)
	p.Workflows[ticket] = append(p.Workflows[ticket], reply("credit_reply", ticketID, "We issued store credit for the spoiled meal.", credit), receipt("credit_handled", "handled", credit), receipt("manual_review", "deferred", nil))
	p.Workflows[approval] = []product.Step{
		{ID: "saved", Tool: "factory_state_get", Args: map[string]any{"key": ref("input.payload.approval_id")}},
		receipt("unmatched_approval", "deferred", op("not", op("and", is("steps.saved.found", true), op("and", exists("input.payload.amount"), op("eq", ref("input.payload.amount"), fallback("steps.saved.value.amount", nil)))))),
		receipt("approval_rejected", "rejected", is("input.payload.decision", "rejected")),
		receipt("approval_not_granted", "deferred", op("not", is("input.payload.decision", "approved"))),
		{ID: "approved_refund", Tool: "payments_refund", When: is("steps.saved.value.method", "card"), Args: map[string]any{"order_id": ref("steps.saved.value.order_id"), "amount": ref("steps.saved.value.amount"), "reason": "Approved card refund"}},
		{ID: "approved_credit", Tool: "payments_issue_credit", When: is("steps.saved.value.method", "credit"), Args: map[string]any{"order_id": ref("steps.saved.value.order_id"), "amount": ref("steps.saved.value.amount"), "reason": "Approved store credit"}},
	}
	p.Workflows[approval] = append(p.Workflows[approval], larkspurRefundReceipt(ref, exists, op, receipt, "approved_refund", is("steps.saved.value.method", "card"), ref("steps.saved.value.ticket_id"), ref("steps.saved.value.order_id"), ref("steps.saved.value.amount"))...)
	p.Workflows[approval] = append(p.Workflows[approval], receipt("approved_credit_handled", "handled", is("steps.saved.value.method", "credit")), receipt("unknown_approval_method", "deferred", nil))
	p.Workflows[settled] = []product.Step{
		{ID: "refund_state", Tool: "factory_state_get", Args: map[string]any{"key": ref("input.payload.refund_id")}},
		receipt("unmatched_refund", "deferred", op("not", op("and", is("steps.refund_state.found", true), op("and", exists("steps.refund_state.value.ticket_id"), op("and",
			op("eq", fallback("steps.refund_state.value.order_id", nil), fallback("input.payload.order_id", "")),
			op("eq", fallback("steps.refund_state.value.amount", nil), fallback("input.payload.amount", ""))))))),
		receipt("not_settled", "deferred", op("not", is("input.payload.status", "settled"))),
		reply("settled_reply", ref("steps.refund_state.value.ticket_id"), "Your card refund has settled.", nil),
		receipt("settlement_handled", "handled", nil),
	}
	completePackingReport(&p, Product{}, contract, schemas)
	bindScheduledPeriod(p, contract)
	return p
}

func larkspurRefundReceipt(ref func(string) map[string]any, exists func(string) map[string]any, op func(string, ...any) map[string]any,
	receipt func(string, string, any) product.Step, step string, condition, ticket, order, amount any) []product.Step {
	path := "steps." + step + ".refund_id"
	foundID := op("and", exists(path), op("not", op("eq", ref(path), "")))
	return []product.Step{
		{ID: "persist_" + step, Tool: "factory_state_put", When: op("and", condition, foundID), Args: map[string]any{
			"key": ref(path), "value": map[string]any{"ticket_id": ticket, "order_id": order, "amount": amount},
		}},
		receipt(step+"_handled", "handled", op("and", condition, foundID)),
		receipt(step+"_unresolved", "deferred", condition),
	}
}
