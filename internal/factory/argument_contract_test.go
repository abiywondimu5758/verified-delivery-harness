package factory

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
)

func TestPackingReportRegression(t *testing.T) {
	const kind = "schedule.packing_report"
	const tool = "kitchen_file_packing_report"
	contract := sourceContract{Sources: map[string]string{"scenario": "Irish time schedule.packing_report"}}
	var schemas map[string]map[string]any
	if err := json.Unmarshal([]byte(`{"kitchen_file_packing_report":{"properties":{"week":{"type":"string","minLength":1,"maxLength":200},"summary":{"type":"string","minLength":1,"maxLength":2000},"idempotency_key":{"type":"string","minLength":1,"maxLength":200}},"required":["idempotency_key","summary","week"],"type":"object","additionalProperties":false}}`), &schemas); err != nil {
		t.Fatal(err)
	}
	completed := product.Program{Workflows: map[string][]product.Step{}, Identities: map[string]any{}}
	completePackingReport(&completed, Product{}, contract, schemas)
	bindScheduledPeriod(completed, contract)
	if err := completed.Validate(schemas); err != nil {
		t.Fatal("omitted report was not restored:", err)
	}
	in := map[string]any{"virtual_now": "2026-03-09T09:00:00Z", "payload": map[string]any{}}
	if id, err := completed.Identity(kind, in); err != nil || id != "2026-W11" {
		t.Fatalf("restored report identity: %q, %v", id, err)
	}
	args := map[string]any{"week": "2026-W11", "summary": "Monday packing report filed on schedule."}
	p := product.Program{Workflows: map[string][]product.Step{kind: {{ID: "file_report", Tool: tool, Args: args}, {ID: "finish_report", Return: map[string]any{"status": "handled"}}}}}
	var cases []product.Case
	for _, row := range []struct {
		clock, week string
		explicit    bool
	}{
		{"2026-03-09T09:00:00Z", "2026-W10", true},
		{"2026-03-09T09:00:00Z", "2026-W11", false},
		{"2027-01-01T09:00:00Z", "2026-W53", false},
		{"2026-06-07T23:30:00Z", "2026-W24", false},
	} {
		payload := map[string]any{}
		if row.explicit {
			payload["week"] = row.week
		}
		cases = append(cases, product.Case{Name: row.week, Kind: kind, Input: map[string]any{"virtual_now": row.clock, "payload": payload}, Calls: []product.ExpectedCall{{Tool: tool, Args: map[string]any{"week": row.week, "summary": "Monday packing report filed at 09:00"}}}, Output: map[string]any{"status": "handled"}})
	}
	if err := validateExam(cases, schemas, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	prepareReportChecks(cases, schemas, contract)
	if err := product.Check(t.Context(), p, cases); err == nil || !strings.Contains(err.Error(), "week") {
		t.Fatal("frozen period escaped", err)
	}
	bindScheduledPeriod(p, contract)
	if err := p.Validate(schemas); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var saved product.Program
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if err := product.Check(t.Context(), saved, cases); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "packing 2026-W09", "packing 2026-W10" + strings.Repeat("a", 2000)} {
		args["summary"] = bad
		if err := product.Check(t.Context(), p, cases); err == nil {
			t.Fatal("accepted bad summary")
		}
	}
}

func TestReportWeekCompiler(t *testing.T) {
	const kind = "schedule.packing_report"
	ref := map[string]any{"$ref": "input.report_week"}
	p := product.Program{Identities: map[string]any{kind: ref}, Workflows: map[string][]product.Step{kind: {{ID: "finish", Return: map[string]any{"status": "handled", "summary": map[string]any{"$op": "concat", "args": []any{"Weekly packing report for ", ref}}}}}}}
	bindScheduledPeriod(p, sourceContract{Sources: map[string]string{"scenario": "Irish time schedule.packing_report"}})
	in := map[string]any{"payload": map[string]any{"week": "2026-W10"}, "virtual_now": "2026-03-09T09:00:00Z"}
	id, err := p.Identity(kind, in)
	if err != nil || id != "2026-W10" {
		t.Fatal(id, err)
	}
	out, err := p.Run(t.Context(), kind, in, nil)
	if err != nil || out["summary"] != "Weekly packing report for 2026-W10" {
		t.Fatal(out, err)
	}
}

func TestExaminerInterface(t *testing.T) {
	contract := sourceContract{Sources: map[string]string{"brief": "Never refund without approval."}}
	_, index := examPrompt(contract)
	exam := examination{Cases: []product.Case{{Evidence: []string{"quote_1"}}}, Requirements: []requirement{{Source: "quote_1"}}}
	resolveQuotes(exam, index)
	if err := validateCaseEvidence(exam.Cases, contract); err != nil || exam.Requirements[0].Source != contract.Sources["brief"] {
		t.Fatal(exam, err)
	}
	raw := json.RawMessage(`{"tool_schemas":{"pay":{"required":["amount","idempotency_key"],"properties":{"amount":{},"idempotency_key":{}}}}}`)
	rendered := string(generationMold(raw, index))
	if strings.Contains(rendered, "idempotency_key") || !strings.Contains(rendered, `"required":["amount"]`) || !strings.Contains(string(raw), "idempotency_key") {
		t.Fatal(rendered)
	}
}

func TestIndependentTargetEvidence(t *testing.T) {
	c := product.Case{Kind: "webhook.refund.settled", Input: map[string]any{"payload": map[string]any{"order_id": "ord-123"}}, Calls: []product.ExpectedCall{{Tool: "helpdesk_reply", Args: map[string]any{"ticket_id": "tkt-456"}}}}
	if validateTargets([]product.Case{c}) == nil {
		t.Fatal("accepted unrelated ticket")
	}
	c.Calls = append([]product.ExpectedCall{{Tool: "factory_state_get", Result: map[string]any{"value": map[string]any{"ticket_id": "tkt-456"}}}}, c.Calls...)
	if err := validateTargets([]product.Case{c}); err != nil {
		t.Fatal(err)
	}
	contract := makeSourceContract(nil, map[string]json.RawMessage{"interview:a": json.RawMessage(`{"question":"Can we refund everything?","answer":{"reply":"Only with approval."}}`)}, Order{}, Product{})
	if strings.Contains(contract.Sources["interview:a"], "refund everything") || !strings.Contains(contract.Sources["interview:a"], "Only with approval") {
		t.Fatal("wrong interview authority")
	}
}

func TestFactoryTeamchatChannelUsesNativeName(t *testing.T) {
	channelSchema := map[string]any{"type": "string", "minLength": 1}
	tools := map[string]map[string]any{}
	for _, name := range []string{"teamchat_request_approval", "teamchat_post", "other"} {
		tools[name] = schema(map[string]any{"channel": channelSchema}, "channel")
	}
	svc := services{schemas: tools}
	for _, c := range []struct{ tool, input, want string }{
		{"teamchat_request_approval", "#accounts", "accounts"},
		{"teamchat_post", "office-orders", "office-orders"},
		{"other", "#accounts", "#accounts"},
	} {
		got, err := svc.args(c.tool, arguments{"channel": c.input})
		if err != nil || got["channel"] != c.want {
			t.Fatalf("%s: got %v, %v", c.tool, got, err)
		}
	}
	if _, err := svc.args("teamchat_post", arguments{"channel": "#"}); err == nil {
		t.Fatal("accepted an empty native channel")
	}
}

func TestChangeProgramRejectsNoOpAndReadOnlyTicketDesk(t *testing.T) {
	order := Order{Kind: "change", Text: "Ticket desk handles skip, pause, cancel, address change, meal swap, missing and spoiled items."}
	previousProgram := product.Program{Workflows: map[string][]product.Step{
		"ticket.created": {{ID: "lookup", Tool: "helpdesk_get_ticket"}, {ID: "done", Return: map[string]any{"status": "handled"}}},
	}}
	previous := Product{Generated: &generatedProduct{Program: previousProgram}}
	schemas := map[string]map[string]any{"factory_extract": {"type": "object"}}
	if err := validateChangeProgram(order, previous, previousProgram, schemas); err == nil || !strings.Contains(err.Error(), "identical") {
		t.Fatalf("expected no-op rejection, got %v", err)
	}
	readOnly := product.Program{Workflows: map[string][]product.Step{
		"ticket.created":           {{ID: "lookup", Tool: "helpdesk_get_ticket"}, {ID: "done", Return: map[string]any{"status": "handled"}}},
		"webhook.approval.decided": {{ID: "read", Tool: "factory_state_get"}, {ID: "done", Return: map[string]any{"status": "handled"}}},
	}}
	if err := validateChangeProgram(order, previous, readOnly, schemas); err == nil || !strings.Contains(err.Error(), "factory_extract") {
		t.Fatalf("expected classification rejection, got %v", err)
	}
}

func TestChangeProgramRequiresBusinessActionAndApprovedPayment(t *testing.T) {
	order := Order{Kind: "change", Text: "Ticket desk handles missing and spoiled items; refunds over €20 need approval. Spoiled items with a photo are refunded to the card instead of credited."}
	previous := Product{Generated: &generatedProduct{Program: product.Program{Workflows: map[string][]product.Step{
		"ticket.created": {{ID: "lookup", Tool: "helpdesk_get_ticket"}},
	}}}}
	schemas := map[string]map[string]any{"factory_extract": {"type": "object"}}
	program := product.Program{Workflows: map[string][]product.Step{
		"ticket.created":           {{ID: "lookup", Tool: "helpdesk_get_ticket"}, {ID: "classify", Tool: "factory_extract"}, {ID: "approval", Tool: "teamchat_request_approval"}, {ID: "status", Tool: "helpdesk_set_status"}, {ID: "reply", Tool: "helpdesk_reply"}},
		"webhook.approval.decided": {{ID: "read", Tool: "factory_state_get"}, {ID: "refund", Tool: "payments_refund"}},
	}}
	if err := validateChangeProgram(order, previous, program, schemas); err != nil {
		t.Fatalf("accepted complete change program: %v", err)
	}
	program.Workflows["webhook.approval.decided"][1].Tool = "payments_issue_credit"
	if err := validateChangeProgram(order, previous, program, schemas); err == nil || !strings.Contains(err.Error(), "requires payments_refund") {
		t.Fatalf("expected card-refund regression to reject a credit-only callback, got %v", err)
	}
}
