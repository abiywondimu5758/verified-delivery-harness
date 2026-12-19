package product

import (
	"errors"
	"fmt"
	"math"
)

// A policy chooses the disposition. The order line supplies the amount.
// Returning a plan has no effects and grants no permission to move money.
func planMealAdjustment(facts, policy map[string]any) (map[string]any, error) {
	intent, _ := facts["intent"].(string)
	if intent != "missing" && intent != "spoiled" {
		return map[string]any{"action": "review"}, nil
	}
	if intent == "spoiled" && facts["photo"] != true {
		return map[string]any{"action": "request_photo"}, nil
	}
	method, _ := policy[intent+"_method"].(string)
	if method != "card" && method != "credit" {
		return nil, errors.New("adjustment policy requires a card or credit method")
	}
	lines, _ := facts["lines"].([]any)
	item, _ := facts["item"].(string)
	line := findMealLine(lines, item)
	if line == nil {
		return map[string]any{"action": "review"}, nil
	}
	requested, _ := facts["quantity"].(float64)
	ordered, _ := line["qty"].(float64)
	if requested < 1 || requested > ordered || requested != math.Trunc(requested) ||
		ordered != math.Trunc(ordered) || ordered > 10000 || math.IsNaN(requested) {
		return map[string]any{"action": "review"}, nil
	}
	price, err := operation("decimal_cents", []any{line["price"]})
	if err != nil {
		return nil, fmt.Errorf("adjustment line price: %w", err)
	}
	amount := price.(float64) * requested
	if amount <= 0 || amount >= 1<<53 {
		return map[string]any{"action": "review"}, nil
	}
	action := "refund"
	if method == "credit" {
		action = "credit"
	}
	approvalChannel, _ := facts["required_approval_channel"].(string)
	if raw, present := policy[intent+"_approval_above"]; present {
		threshold, ok := raw.(float64)
		if !ok || threshold < 0 || threshold != math.Trunc(threshold) || threshold >= 1<<53 {
			return nil, errors.New("approval threshold must be nonnegative integer cents")
		}
		if amount > threshold && approvalChannel == "" {
			approvalChannel, _ = policy[intent+"_approval_channel"].(string)
			if approvalChannel == "" {
				return nil, errors.New("approval policy lacks a channel")
			}
		}
	}
	if approvalChannel != "" {
		return map[string]any{"action": "approval", "channel": approvalChannel, "method": method, "amount": amount}, nil
	}
	return map[string]any{"action": action, "method": method, "amount": amount}, nil
}

// MealClaimAmount independently checks an examiner's proposed adjustment.
func MealClaimAmount(facts, order map[string]any) (float64, bool) {
	f := map[string]any{"intent": facts["intent"], "item": facts["item"], "photo": facts["photo"], "quantity": float64(1), "lines": order["lines"]}
	if q, ok := facts["quantity"]; ok {
		f["quantity"] = q
	}
	plan, err := planMealAdjustment(f, map[string]any{"missing_method": "card", "spoiled_method": "credit"})
	amount, ok := plan["amount"].(float64)
	return amount, ok && err == nil
}
