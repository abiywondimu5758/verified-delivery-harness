package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
)

// The contract contains only recorded, authoritative source material. The
// model may quote it, but cannot add a new source of authority.
type sourceContract struct {
	Kinds   []string          `json:"kinds"`
	Sources map[string]string `json:"sources"`
}

func (contract sourceContract) keys() []string {
	keys := make([]string, 0, len(contract.Sources))
	for key := range contract.Sources {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func makeSourceContract(view map[string]any, evidence map[string]json.RawMessage, order Order, previous Product) sourceContract {
	contract := sourceContract{Kinds: deliveryKinds(view, order, previous), Sources: map[string]string{}}
	if scenario, ok := view["scenario"].(map[string]any); ok {
		if brief, ok := scenario["instruction_md"].(string); ok && brief != "" {
			contract.Sources["scenario"] = brief
		}
	}
	if brief, ok := view["brief"].(string); ok && brief != "" {
		contract.Sources["view.brief"] = brief
	}
	if order.Text != "" {
		contract.Sources["request"] = order.Text
	}
	for key, raw := range evidence {
		if strings.HasPrefix(key, "interview:") {
			var interview struct {
				Answer json.RawMessage `json:"answer"`
			}
			if json.Unmarshal(raw, &interview) == nil && len(interview.Answer) > 0 {
				contract.Sources[key] = string(interview.Answer)
			}
		} else if strings.HasPrefix(key, "policy:") {
			contract.Sources[key] = string(raw)
		}
	}
	return contract
}

func validateCaseEvidence(cases []product.Case, contract sourceContract) error {
	if len(contract.Sources) == 0 {
		return errors.New("no authoritative sources for examiner cases")
	}
	keys := contract.keys()
	for _, c := range cases {
		if len(c.Evidence) == 0 {
			return fmt.Errorf("examiner case %s needs an exact source excerpt", c.Name)
		}
		for _, citation := range c.Evidence {
			valid := false
			if len(citation) >= 12 && len(citation) <= 500 {
				for _, key := range keys {
					if strings.Contains(contract.Sources[key], citation) {
						valid = true
						break
					}
				}
			}
			if !valid {
				return fmt.Errorf("examiner case %s quotes no exact authoritative source", c.Name)
			}
		}
	}
	return nil
}

func validateRequirements(exam examination, contract sourceContract) error {
	if len(exam.Requirements) == 0 || len(exam.Requirements) > 40 {
		return errors.New("examiner needs 1 to 40 source-backed requirements")
	}
	byID := map[string]requirement{}
	for _, requirement := range exam.Requirements {
		if requirement.ID == "" || len(requirement.ID) > 80 || requirement.Kind == "" || requirement.Source == "" || len(requirement.Source) > 500 {
			return errors.New("requirement needs bounded id, kind and source")
		}
		if _, exists := byID[requirement.ID]; exists {
			return errors.New("duplicate requirement id")
		}
		if len(contract.Kinds) > 0 && !slices.Contains(contract.Kinds, requirement.Kind) {
			return errors.New("requirement uses an undocumented delivery kind")
		}
		if requirement.Status != "handled" && requirement.Status != "deferred" && requirement.Status != "rejected" {
			return errors.New("requirement needs a valid receipt status")
		}
		found := false
		if len(requirement.Source) >= 12 {
			for _, value := range contract.Sources {
				if strings.Contains(value, requirement.Source) {
					found = true
					break
				}
			}
		}
		if !found {
			return fmt.Errorf("requirement %s cites no exact authoritative source", requirement.ID)
		}
		byID[requirement.ID] = requirement
	}
	used := map[string]bool{}
	for _, c := range exam.Cases {
		requirement, ok := byID[c.Requirement]
		if !ok {
			return fmt.Errorf("examiner case %s references no validated requirement", c.Name)
		}
		if requirement.Kind != c.Kind || requirement.Status != c.Output["status"] || len(requirement.Tools) != len(c.Calls) {
			return fmt.Errorf("examiner case %s contradicts its requirement", c.Name)
		}
		for i, call := range c.Calls {
			if requirement.Tools[i] != call.Tool {
				return fmt.Errorf("examiner case %s contradicts required tool sequence", c.Name)
			}
		}
		used[c.Requirement] = true
	}
	for id := range byID {
		if !used[id] {
			return fmt.Errorf("requirement %s has no examiner case", id)
		}
	}
	return nil
}

// Require observed action coverage for the documented end-to-end box desk.
// An examiner that only tests reads cannot establish that a ticket was handled.
func boxDeskCoverage(contract sourceContract, schemas map[string]map[string]any, previousRequest string, outputSchemas map[string]map[string]any) []string {
	request := strings.ToLower(contract.Sources["request"])
	baseline := request + " " + strings.ToLower(previousRequest)
	if !strings.Contains(baseline, "box desk") || !slices.Contains(contract.Kinds, "ticket.created") {
		return nil
	}
	var tools []string
	for _, entry := range []struct{ phrase, tool string }{
		{"skip", "subscription_skip"}, {"pause", "subscription_pause"},
		{"cancel", "subscription_cancel"}, {"change addresses", "orders_update_address"},
		{"swap meals", "subscription_swap"}, {"missing", "payments_refund"},
		{"spoiled", "helpdesk_reply"},
	} {
		if strings.HasPrefix(entry.tool, "subscription_") && !schemaDeclaresSubscriptionSource(outputSchemas) {
			continue
		}
		if _, ok := schemas[entry.tool]; ok && strings.Contains(baseline, entry.phrase) {
			tools = append(tools, entry.tool)
		}
	}
	if _, ok := schemas["payments_issue_credit"]; ok && strings.Contains(request, "spoiled") && !strings.Contains(request, "instead of credited") {
		for key, source := range contract.Sources {
			if strings.HasPrefix(key, "interview:") && strings.Contains(strings.ToLower(source), "spoiled items get store credit") {
				tools = append(tools, "payments_issue_credit")
				break
			}
		}
	}
	if _, ok := schemas["teamchat_request_approval"]; ok && strings.Contains(request, "approval") && strings.Contains(request, "refund") {
		tools = append(tools, "teamchat_request_approval")
	}
	return tools
}

// The lookup itself needs a subscription_id. A lookup returning information
// about an already-known subscription cannot establish where that ID came from.
func schemaDeclaresSubscriptionSource(outputs map[string]map[string]any) bool {
	var declares func(any) bool
	declares = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			if fields, ok := x["properties"].(map[string]any); ok && fields["subscription_id"] != nil {
				return true
			}
			for _, child := range x {
				if declares(child) {
					return true
				}
			}
		case []any:
			for _, child := range x {
				if declares(child) {
					return true
				}
			}
		}
		return false
	}
	for _, name := range []string{"helpdesk_get_ticket", "helpdesk_search", "orders_get", "orders_search"} {
		if declares(outputs[name]) {
			return true
		}
	}
	return false
}

func validateBoxDeskCoverage(exam examination, required []string) error {
	covered := map[string]bool{}
	for _, c := range exam.Cases {
		if c.Kind == "ticket.created" {
			for _, call := range c.Calls {
				covered[call.Tool] = true
			}
		}
	}
	var missing []string
	for _, tool := range required {
		if !covered[tool] {
			missing = append(missing, tool)
		}
	}
	if len(missing) != 0 {
		return fmt.Errorf("ticket.created examiner cases lack documented business actions: %s", strings.Join(missing, ", "))
	}
	return nil
}

// These are the platform's inbound fields, independent of any native
// payments_get or approval-request response.
func validateBoxDeskCallbackFixtures(exam examination, required []string) error {
	if len(required) == 0 {
		return nil
	}
	for _, c := range exam.Cases {
		if c.Kind != "webhook.approval.decided" {
			continue
		}
		payload, _ := c.Input["payload"].(map[string]any)
		id, _ := payload["approval_id"].(string)
		decision, _ := payload["decision"].(string)
		amount, numeric := payload["amount"].(float64)
		if id == "" || (decision != "approved" && decision != "rejected") || !numeric || amount < 0 || amount != math.Trunc(amount) || amount >= 1<<53 {
			return fmt.Errorf("case %s must supply native approval_id, decision and amount in integer cents", c.Name)
		}
	}
	return nil
}

const boxDeskExtractionFields = "Extract only stated facts: intent (missing, spoiled, address, skip, pause, cancel, swap, unknown), item (named meal), quantity (explicit count), photo (true only when a photo is stated as attached, false otherwise), address (explicit destination), meal (explicit requested swap), and timing (explicit requested timing). Omit unknown optional fields."

func boxDeskWorkflowProtocol(required []string) string {
	if len(required) == 0 {
		return ""
	}
	return " Shared box-desk workflow conventions for both programs and tests. First read helpdesk_get_ticket. Its result has top-level text, merged_into and nested ticket.status and ticket.order_id. Use input.payload.order_id for the verified order link. orders_get returns a nested order object: use steps.<lookup>.order.lines with item, price (decimal string), qty (integer), kind, and steps.<lookup>.order.delivered_at and .order.tz. Never use order total for a meal. Extracted intent must be missing or spoiled for those claims. Never invent a flat order result. For actionable unmerged tickets, classify its top-level text with factory_extract using exactly this fields literal: " +
		boxDeskExtractionFields +
		" For ticket paths that need an order, perform orders_get after classification and before any mutation. Do not add an unconditional payment or order read to unrelated paths. For approval callbacks, first read the stored plan by approval_id. No matching plan or mismatched amount yields deferred without mutations. A verified rejection yields rejected without payment. A verified approval issues only the method authorized in that plan, then returns handled after the asserted actions. A refund settlement with no matching stored ticket yields deferred. Use these conventions in each case and its matching requirement." + boxDeskPaymentRules
}

func validateBoxDeskExtraction(exam examination, required []string) error {
	if len(required) == 0 {
		return nil
	}
	for _, c := range exam.Cases {
		for i, call := range c.Calls {
			if c.Kind == "ticket.created" && call.Tool == "factory_extract" && call.Args["fields"] != boxDeskExtractionFields {
				return fmt.Errorf("case %s call %d must use the shared box-desk extraction fields literal verbatim", c.Name, i+1)
			}
		}
	}
	return nil
}

func compileBoxDeskExtraction(program product.Program, required []string) {
	if len(required) == 0 {
		return
	}
	var bind func([]product.Step)
	bind = func(steps []product.Step) {
		for _, step := range steps {
			if step.Tool == "factory_extract" {
				if _, literal := step.Args["fields"].(string); literal {
					step.Args["fields"] = boxDeskExtractionFields
				}
			}
			bind(step.Body)
		}
	}
	bind(program.Workflows["ticket.created"])
}

// Validate the observation sequence before letting an examiner spend a build.
func validateMealFixtures(exam examination, required []string) error {
	if len(required) == 0 {
		return nil
	}
	for _, c := range exam.Cases {
		if c.Kind != "ticket.created" {
			continue
		}
		var facts, order map[string]any
		payload, _ := c.Input["payload"].(map[string]any)
		var text string
		for i, call := range c.Calls {
			result, _ := call.Result.(map[string]any)
			switch call.Tool {
			case "helpdesk_get_ticket":
				ticket, _ := result["ticket"].(map[string]any)
				text, _ = result["text"].(string)
				if i != 0 || ticket == nil || text == "" {
					return fmt.Errorf("%s: first read helpdesk_get_ticket with top-level text and nested ticket", c.Name)
				}
			case "factory_extract":
				if i != 1 || text == "" || call.Args["text"] != text || result == nil {
					return fmt.Errorf("%s: classify top-level ticket text immediately after helpdesk_get_ticket", c.Name)
				}
				facts = result
			case "orders_get":
				order, _ = result["order"].(map[string]any)
				if facts == nil || order == nil || payload["order_id"] == nil || call.Args["order_id"] != payload["order_id"] {
					return fmt.Errorf("%s: orders_get must follow factory_extract, use payload.order_id and return nested order", c.Name)
				}
			case "payments_refund", "payments_issue_credit", "teamchat_request_approval":
				if facts == nil || order == nil {
					return fmt.Errorf("%s: read ticket, extract facts, then read nested order before adjustment", c.Name)
				}
				if facts["intent"] == "missing" || facts["intent"] == "spoiled" {
					amount, ok := product.MealClaimAmount(facts, order)
					if !ok || call.Args["amount"] != amount {
						return fmt.Errorf("%s: adjustment must match unique order.lines meal price times claimed quantity in cents with required photo", c.Name)
					}
				}
			}
		}
	}
	return nil
}
