package factory

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
)

func TestCaseEvidenceRequiresRecordedSource(t *testing.T) {
	contract := makeSourceContract(map[string]any{"scenario": map[string]any{"instruction_md": "Tickets arrive as `ticket.created`. Ask for approval before a refund."}}, map[string]json.RawMessage{
		"interview:care": json.RawMessage(`{"answer":"A skipped box must update the kitchen before the ticket is solved."}`),
	}, Order{}, Product{})
	caseWith := func(quote string) []product.Case {
		return []product.Case{{Name: "skip", Evidence: []string{quote}}}
	}
	if err := validateCaseEvidence(caseWith("A skipped box must update the kitchen"), contract); err != nil {
		t.Fatal(err)
	}
	for _, quote := range []string{"", "solve every skip immediately", "ticket"} {
		if err := validateCaseEvidence(caseWith(quote), contract); err == nil {
			t.Fatalf("accepted unsupported source quote %q", quote)
		}
	}
	if len(contract.Kinds) != 1 || contract.Kinds[0] != "ticket.created" {
		t.Fatal("contract lost documented delivery kind", contract.Kinds)
	}
}

func TestMissingEffectNamesTheActualGap(t *testing.T) {
	p := product.Program{Identities: map[string]any{"ticket.created": map[string]any{"$ref": "input.payload.ticket_id"}}, Workflows: map[string][]product.Step{"ticket.created": {
		{ID: "read", Tool: "helpdesk_get_ticket", Args: map[string]any{"ticket_id": map[string]any{"$ref": "input.payload.ticket_id"}}},
		{ID: "done", Return: map[string]any{"status": "handled"}},
	}}}
	caseInput := product.Case{Name: "ticket", Kind: "ticket.created", Input: map[string]any{"payload": map[string]any{"ticket_id": "t1"}}, Calls: []product.ExpectedCall{
		{Tool: "helpdesk_get_ticket", Args: map[string]any{"ticket_id": "t1"}, Result: map[string]any{"ticket_id": "t1"}},
		{Tool: "orders_get", Args: map[string]any{"order_id": "o1"}},
	}, Output: map[string]any{"status": "handled"}}
	cases := []product.Case{caseInput, caseInput, caseInput}
	for i := range cases {
		cases[i].Name += string(rune('a' + i))
	}
	err := product.Check(t.Context(), p, cases)
	if err == nil || !strings.Contains(err.Error(), "missing effect 2: orders_get") {
		t.Fatal("missing effect was hidden", err)
	}
}

func TestRequirementsAreSharedWithoutPrivateCases(t *testing.T) {
	contract := sourceContract{Kinds: []string{"ticket.created"}, Sources: map[string]string{"policy": "A skipped box must update the kitchen before the ticket is solved."}}
	caseInput := product.Case{Name: "private-case-name", Requirement: "skip", Kind: "ticket.created", Evidence: []string{"A skipped box must update the kitchen"}, Input: map[string]any{"payload": map[string]any{"ticket_id": "private-ticket"}}, Calls: []product.ExpectedCall{{Tool: "kitchen_update", Args: map[string]any{"ticket_id": "private-ticket"}}}, Output: map[string]any{"status": "handled"}}
	exam := examination{Requirements: []requirement{{ID: "skip", Kind: "ticket.created", Source: "A skipped box must update the kitchen", Tools: []string{"kitchen_update"}, Status: "handled"}}, Cases: []product.Case{caseInput}}
	if err := validateRequirements(exam, contract); err != nil {
		t.Fatal(err)
	}
	payload := builderPayloadWithRequirements(json.RawMessage(`{"request":"Build the desk"}`), nil, "", exam.Requirements)
	if strings.Contains(payload, caseInput.Name) || strings.Contains(payload, "private-ticket") || !strings.Contains(payload, "kitchen_update") {
		t.Fatal("builder payload did not preserve contract privacy", payload)
	}
	bad := exam
	bad.Cases = []product.Case{caseInput}
	bad.Cases[0].Calls = []product.ExpectedCall{{Tool: "helpdesk_set_status", Args: map[string]any{}}}
	if validateRequirements(bad, contract) == nil {
		t.Fatal("case contradicted required tool sequence")
	}
	bad.Cases[0].Calls = exam.Cases[0].Calls
	bad.Cases[0].Output = map[string]any{"status": "rejected"}
	if validateRequirements(bad, contract) == nil {
		t.Fatal("case contradicted required receipt")
	}
}
