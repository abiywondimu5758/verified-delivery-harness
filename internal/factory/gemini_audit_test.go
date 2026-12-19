package factory

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

// Explicit opt-in because this makes billable provider calls. It never uses
// world credentials, a world endpoint, or a Sim Hours attempt.
func TestGeminiGeneratedProgramAudit(t *testing.T) {
	if os.Getenv("FACTORY_REAL_MODEL_AUDIT") != "true" {
		t.Skip("real provider audit requires opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	m := wire.Model{Provider: "gemini", Name: os.Getenv("GEMINI_MODEL"), Key: os.Getenv("GEMINI_API_KEY"), HTTP: &http.Client{Timeout: 70 * time.Second}}
	mold := `{"request":"Synthetic clock app. The only delivery kind is schedule.daily. It must return exactly status handled and summary Clock checked, with no tool calls. Test three distinct virtual dates.","tool_schemas":{},"evidence":{"owner":"No financial actions or network calls are permitted."}}`
	var examRaw json.RawMessage
	if err := m.GenerateJSON(ctx, examinerInstruction, mold, 4000, &examRaw); err != nil {
		t.Fatal("real examiner:", err)
	}
	cases, err := decodeCases(examRaw)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateExam(cases, map[string]map[string]any{}, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	var raw json.RawMessage
	if err := m.GenerateJSON(ctx, builderInstruction, builderPayload(json.RawMessage(mold), nil, ""), 4000, &raw); err != nil {
		t.Fatal("real builder:", err)
	}
	program, err := decodeProgram(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := program.Validate(map[string]map[string]any{}); err != nil {
		t.Fatalf("builder validation: %v; synthetic program=%s", err, raw)
	}
	if err := product.Check(ctx, program, cases); err != nil {
		t.Fatal("real generated application gate:", err)
	}
	// Also verify an independently specified expected outcome, so a mutually
	// mistaken examiner/builder response cannot pass this smoke audit.
	input := map[string]any{"virtual_now": "2026-12-17T12:00:00Z", "payload": map[string]any{}}
	out, err := program.Run(ctx, "schedule.daily", input, func(context.Context, string, map[string]any) (any, error) {
		t.Fatal("unexpected tool call")
		return nil, nil
	})
	if err != nil || out["status"] != "handled" || out["summary"] != "Clock checked" {
		t.Fatal("fixed audit oracle failed", err, out)
	}
	if b, _ := json.Marshal(program); len(b) > 100000 {
		t.Fatal("unbounded generated application")
	}
}

// Exercise the actual provider across the two independent prompts. This is an
// interface audit with a deliberately simple business rule and no world client.
func TestGeminiFourKindInterface(t *testing.T) {
	if os.Getenv("FACTORY_REAL_MODEL_AUDIT") != "true" {
		t.Skip("requires real provider opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	m := generationModel(wire.Model{Provider: "gemini", Name: os.Getenv("GEMINI_MODEL"), Key: os.Getenv("GEMINI_API_KEY")})
	now := time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC)
	view := map[string]any{"scenario": map[string]any{"instruction_md": "Deliveries use `ticket.created` and `schedule.packing_report`. Approval decisions and refund settlements reach your app as signed webhooks."}}
	kinds := deliveryKinds(view, Order{}, Product{})
	order := Order{Text: "Synthetic routing-only audit. For every kind acknowledge with status handled and no other actions. No monetary decisions or state changes. Stable identity is payload.ticket_id, virtual_now for the scheduled period, payload.approval_id or payload.refund_id respectively. Use the supplied IDs and build clock for the practice case."}
	contract := makeSourceContract(view, nil, order, Product{})
	mold, err := json.Marshal(map[string]any{"request": order.Text, "virtual_now": now, "view": view, "contract": map[string]any{"kinds": kinds, "source_keys": contract.keys()}, "delivery_kinds": kinds, "tool_schemas": map[string]any{}, "evidence": map[string]string{"ticket_id": "t1", "approval_id": "a1", "refund_id": "r1"}})
	if err != nil {
		t.Fatal(err)
	}
	var raw json.RawMessage
	if err := m.GenerateJSON(ctx, examinerInstruction+examinerRequirementsInstruction, string(mold), 10000, &raw); err != nil {
		t.Fatal(err)
	}
	exam, err := decodeExamination(raw)
	if err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	cases := exam.Cases
	if err := validateExam(cases, nil, true, now); err != nil {
		t.Fatal(err)
	}
	if err := validateExamKinds(cases, kinds); err != nil {
		t.Fatal(err)
	}
	if err := validateCaseEvidence(cases, contract); err != nil {
		t.Fatal(err)
	}
	if err := validateRequirements(exam, contract); err != nil {
		t.Fatal(err)
	}
	if err := m.GenerateJSON(ctx, builderInstruction, builderPayloadWithRequirements(mold, nil, "", exam.Requirements), 12000, &raw); err != nil {
		t.Fatal(err)
	}
	p, err := decodeProgram(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateProgramKinds(p, kinds); err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if _, err := p.Identity(c.Kind, c.Input); err != nil {
			t.Fatal(err)
		}
	}
	if err := product.Check(ctx, p, cases); err != nil {
		t.Fatal(err)
	}
	t.Logf("real examiner and builder passed %d cases over %v", len(cases), kinds)
}
