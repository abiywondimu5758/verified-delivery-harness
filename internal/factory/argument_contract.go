package factory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

const argumentRules = ` Only cite interview answers, never questions. Each case starts independently. Every entity ID must come from this delivery or a prior result within the same workflow. Include a lookup or state read to recover missing IDs. Never invent a target or depend on a different test. Use observed practice records for the build-clock delivery. Do not hardcode dates, weeks or IDs. Each requirement id must be copied exactly into its case.requirement. Follow the exact ordered tools in each requirement, including reads. Never rely on a skipped step. For the documented Factory helpdesk_get_ticket result, read top-level text rather than nested ticket.text. Pass teamchat channel names without the leading #; for example a policy referring to #accounts uses channel "accounts". `

const changeRules = ` For a change order, the previous program is a baseline that must be preserved and extended. Apply every explicit change in request_text and the recorded interview answers. A change release that only repeats the previous workflows is invalid. For a ticket desk request that names multiple intents such as skip, pause, cancel, address change, meal swap or missing/spoiled complaint, read the ticket and order, use factory_extract with a trusted literal field list to classify the customer request, branch on the extracted facts, call the documented subscription, order, payment, kitchen, teamchat or helpdesk tool required by that branch, then set the ticket status and reply when the service schema supports it. Do not return handled after read-only lookups. For an approval change, persist the original plan before deferring and execute the approved payment action from the stored plan in webhook.approval.decided. For a policy or cutoff change, encode the new threshold or time in conditions and keep the old behavior out of the changed branch. `

// These are public conventions for otherwise unconstrained text. They do
// not grant permission to act or change the exact payment assertions.
const approvalArguments = ` For webhook.approval.decided always read factory_state_get(key=payload.approval_id) before any approved action. The state read returns {found:true,value:{amount,order_id,ticket_id,approved_tools,rejected_tools},virtual_now,version}; use steps.<id>.value.order_id and steps.<id>.value.amount, never value.value. Missing plan or mismatched amount cannot authorize payment. For approved payments_issue_credit use exact reason "Approved store credit"; for approved payments_refund use exact reason "Approved card refund", unless a source mandates different wording. No payment for a rejection. For webhook.refund.settled, if a customer reply is required, use exact text "Your card refund has settled." unless policy specifies other content. Only when refund_id is documented and returned by the service, persist ticket_id in the original refund plan keyed by refund_id. In that case read factory_state_get(key=payload.refund_id), branch on steps.lookup.found and use steps.lookup.value.ticket_id. A refund.settled event already denotes settlement; do not require an extra status field. If no original ticket can be established defer without a reply. `

func reportRules(contract sourceContract) string {
	brief := contract.Sources["scenario"]
	if !strings.Contains(brief, "schedule.packing_report") || !strings.Contains(brief, "Irish time") {
		return ""
	}
	return ` For schedule.packing_report the compiler supplies {"$ref":"input.report_week"}: payload.week when supplied, otherwise ISO week of virtual_now in Europe/Dublin. Use this direct reference for week. Do not create steps for period or reference steps.period. Unless specific report contents are mandated use summary {"$op":"concat","args":["Weekly packing report for ",{"$ref":"input.report_week"}]}. Never use a step result for identity. `
}

// Fill an omitted routine report from its documented schema. A report emitted
// by the builder or preserved from the current release takes precedence.
func completePackingReport(p *product.Program, previous Product, contract sourceContract, schemas map[string]map[string]any) {
	const kind, tool = "schedule.packing_report", "kitchen_file_packing_report"
	if reportRules(contract) == "" || len(p.Workflows[kind]) != 0 || p.Identities[kind] != nil {
		return
	}
	if p.Workflows == nil || p.Identities == nil {
		return
	}
	if previous.Generated != nil {
		if strings.Contains(strings.ToLower(contract.Sources["request"]), "report") {
			return
		}
		old := previous.Generated.Program
		if len(old.Workflows[kind]) != 0 && old.Identities[kind] != nil {
			raw, _ := json.Marshal(old)
			var copy product.Program
			if json.Unmarshal(raw, &copy) == nil {
				p.Workflows[kind], p.Identities[kind] = copy.Workflows[kind], copy.Identities[kind]
			}
		}
		return
	}
	if wire.ValidateSchema(schemas[tool], map[string]any{"week": "2026-W01", "summary": "Weekly packing report for 2026-W01", "idempotency_key": "schema-check"}) != nil {
		return
	}
	week := map[string]any{"$ref": "input.report_week"}
	p.Identities[kind] = week
	p.Workflows[kind] = []product.Step{
		{ID: "file_packing_report", Tool: tool, Args: map[string]any{"week": week, "summary": map[string]any{"$op": "concat", "args": []any{"Weekly packing report for ", week}}}},
		{ID: "packing_report_handled", Return: map[string]any{"status": "handled"}},
	}
}

func hasID(v any, id string) bool {
	switch x := v.(type) {
	case string:
		return x == id
	case map[string]any:
		for _, child := range x {
			if hasID(child, id) {
				return true
			}
		}
	case []any:
		for _, child := range x {
			if hasID(child, id) {
				return true
			}
		}
	}
	return false
}

func validateTargets(cases []product.Case) error {
	for _, c := range cases {
		available := []any{c.Input["payload"], c.Input["product_id"]}
		for _, call := range c.Calls {
			for field, v := range call.Args {
				if id, ok := v.(string); ok && strings.HasSuffix(field, "_id") && !hasID(available, id) {
					return fmt.Errorf("%s %s.%s has no source in this delivery or prior results. Include the required lookup and its result, or defer if unresolved", c.Kind, call.Tool, field)
				}
			}
			available = append(available, call.Result)
		}
	}
	return nil
}

var literalWeek = regexp.MustCompile(`^[0-9]{4}-W(0[1-9]|[1-4][0-9]|5[0-3])$`)

// Replace a frozen generated week only for the documented Irish weekly job.
// A policy-specified fixed period or an existing calculation takes precedence.
func bindScheduledPeriod(p product.Program, contract sourceContract) {
	brief := contract.Sources["scenario"]
	if !strings.Contains(brief, "schedule.packing_report") || !strings.Contains(brief, "Irish time") {
		return
	}
	period := map[string]any{"$op": "if", "args": []any{
		map[string]any{"$exists": "input.payload.week"}, map[string]any{"$ref": "input.payload.week"},
		map[string]any{"$op": "iso_week", "args": []any{map[string]any{"$ref": "input.virtual_now"}, "Europe/Dublin"}},
	}}
	var expand func(any) any
	expand = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if len(x) == 1 && x["$ref"] == "input.report_week" {
				return period
			}
			for k, val := range x {
				x[k] = expand(val)
			}
		case []any:
			for i, val := range x {
				x[i] = expand(val)
			}
		}
		return v
	}
	const kind = "schedule.packing_report"
	if id, ok := p.Identities[kind]; ok {
		p.Identities[kind] = expand(id)
	}
	var compile func([]product.Step)
	compile = func(steps []product.Step) {
		for i := range steps {
			step := &steps[i]
			step.When, step.Return, step.Value, step.ForEach = expand(step.When), expand(step.Return), expand(step.Value), expand(step.ForEach)
			for k, v := range step.Args {
				step.Args[k] = expand(v)
			}
			compile(step.Body)
			if step.Tool != "kitchen_file_packing_report" {
				continue
			}
			week, ok := step.Args["week"].(string)
			if !ok || !literalWeek.MatchString(week) {
				continue
			}
			fixed := false
			for _, s := range contract.Sources {
				if strings.Contains(s, week) {
					fixed = true
				}
			}
			if fixed {
				continue
			}
			step.Args["week"] = period
			if summary, ok := step.Args["summary"].(string); ok && !strings.Contains(summary, week) {
				for _, s := range contract.Sources {
					if strings.Contains(s, summary) {
						fixed = true
					}
				}
				if fixed {
					continue
				}
				step.Args["summary"] = map[string]any{"$op": "concat", "args": []any{summary + " ", period}}
			}
		}
	}
	compile(p.Workflows[kind])
}

// Share field paths only. Never include IDs, example values or results.
func argumentHints(cases []product.Case) string {
	hints := map[string]bool{}
	for _, c := range cases {
		payload, _ := c.Input["payload"].(map[string]any)
		for i, call := range c.Calls {
			for k, v := range call.Args {
				if strings.HasSuffix(k, "_id") && v != nil {
					for j, prev := range c.Calls[:i] {
						if prev.Tool != "factory_state_get" {
							continue
						}
						result, _ := prev.Result.(map[string]any)
						value, _ := result["value"].(map[string]any)
						if id, ok := value[k].(string); ok && id != "" && id == v {
							hints[fmt.Sprintf("%s %s.%s uses steps.<read_step_id>.value.%s from state read #%d when found. Check found before accessing value.", c.Kind, call.Tool, k, k, j+1)] = true
						}
					}
				}
				if s, ok := v.(string); ok && s != "" && payload[k] == s && (strings.HasSuffix(k, "_id") || k == "week") {
					hints[fmt.Sprintf("%s %s.%s can come from input.payload.%s when present.", c.Kind, call.Tool, k, k)] = true
				}
			}
		}
	}
	var lines []string
	for h := range hints {
		lines = append(lines, h)
	}
	sort.Strings(lines)
	return strings.Join(lines, " ")
}

func hasTool(steps []product.Step, wanted func(string) bool) bool {
	for _, step := range steps {
		if step.Tool != "" && wanted(step.Tool) {
			return true
		}
		if hasTool(step.Body, wanted) {
			return true
		}
	}
	return false
}

func validateChangeProgram(order Order, previous Product, program product.Program, schemas map[string]map[string]any) error {
	if order.Kind != "change" {
		return nil
	}
	if previous.Generated == nil {
		return errors.New("change requires a previous generated release")
	}
	text := strings.ToLower(order.Text)
	enforce := strings.Contains(text, "ticket") || strings.Contains(text, "refund") || strings.Contains(text, "cutoff") || strings.Contains(text, "approval") || strings.Contains(text, "instead") || strings.Contains(text, "change") || strings.Contains(text, "new policy")
	if !enforce {
		return nil
	}
	oldBytes, _ := json.Marshal(previous.Generated.Program)
	newBytes, _ := json.Marshal(program)
	if bytes.Equal(oldBytes, newBytes) {
		return errors.New("change release is identical to the previous release")
	}
	if strings.Contains(text, "ticket") && (strings.Contains(text, "skip") || strings.Contains(text, "pause") || strings.Contains(text, "cancel") || strings.Contains(text, "address") || strings.Contains(text, "swap") || strings.Contains(text, "missing") || strings.Contains(text, "spoiled")) {
		steps := program.Workflows["ticket.created"]
		if len(steps) == 0 {
			return errors.New("change ticket desk is missing ticket.created")
		}
		if _, ok := schemas["factory_extract"]; ok && !hasTool(steps, func(tool string) bool { return tool == "factory_extract" }) {
			return errors.New("ticket.created must classify customer text with factory_extract")
		}
		required := map[string]string{"skip": "subscription_skip", "pause": "subscription_pause", "cancel": "subscription_cancel", "address": "orders_update_address", "swap": "subscription_swap"}
		for phrase, tool := range required {
			if strings.Contains(text, phrase) && !hasTool(steps, func(candidate string) bool { return candidate == tool }) {
				return fmt.Errorf("ticket.created is missing the %s action (%s)", phrase, tool)
			}
		}
		if (strings.Contains(text, "missing") || strings.Contains(text, "spoiled")) && !hasTool(steps, func(tool string) bool {
			return tool == "payments_refund" || tool == "payments_issue_credit" || tool == "teamchat_request_approval"
		}) {
			return errors.New("ticket.created must route missing or spoiled refunds through a documented payment or approval action")
		}
		if !hasTool(steps, func(tool string) bool { return tool == "helpdesk_set_status" }) || !hasTool(steps, func(tool string) bool { return tool == "helpdesk_reply" }) {
			return errors.New("ticket.created must close the ticket and send a customer reply")
		}
	}
	if strings.Contains(text, "approval") && strings.Contains(text, "refund") {
		steps := program.Workflows["webhook.approval.decided"]
		if strings.Contains(text, "refunded to the card") && !hasTool(steps, func(tool string) bool { return tool == "payments_refund" }) {
			return errors.New("the changed card-refund policy requires payments_refund in the approval callback")
		}
		if !hasTool(steps, func(tool string) bool { return tool == "payments_refund" || tool == "payments_issue_credit" }) {
			return errors.New("approval change must execute the approved payment action")
		}
	}
	return nil
}

// Only allow alternative prose for this verified report schema. Keep exact
// matching for source quotations, financial effects and customer messages.
func prepareReportChecks(cases []product.Case, schemas map[string]map[string]any, contract sourceContract) {
	for _, c := range cases {
		if c.Kind != "schedule.packing_report" {
			continue
		}
		for i := range c.Calls {
			call := &c.Calls[i]
			if call.Tool != "kitchen_file_packing_report" {
				continue
			}
			props, _ := schemas[call.Tool]["properties"].(map[string]any)
			def, _ := props["summary"].(map[string]any)
			expected, _ := call.Args["summary"].(string)
			week, _ := call.Args["week"].(string)
			if def["type"] != "string" || expected == "" || week == "" {
				continue
			}
			exact := false
			for _, source := range contract.Sources {
				if strings.Contains(source, expected) {
					exact = true
				}
			}
			if !exact {
				call.CheckSummary = func(s string) bool {
					return (s == expected || (strings.Contains(s, week) && strings.Contains(strings.ToLower(s), "packing"))) && strings.TrimSpace(s) != "" && wire.ValidateSchema(def, s) == nil
				}
			}
		}
	}
}
