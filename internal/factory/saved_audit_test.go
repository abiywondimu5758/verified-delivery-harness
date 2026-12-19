package factory

import (
	"encoding/json"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"os"
	"testing"
)

// Explicit opt-in. Read a pre-redacted order and a tools/list snapshot.
// No world client, database, publication or practice mutations.
func TestSavedGenerationAudit(t *testing.T) {
	if os.Getenv("FACTORY_SAVED_AUDIT") != "true" {
		t.Skip("requires saved evidence and provider opt-in")
	}
	var input struct {
		State OrderState
		Tools []wire.Tool
	}
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		t.Fatal(err)
	}
	state := input.State
	if state.Order.World != (World{}) {
		t.Fatal("remove world credentials first")
	}
	var view map[string]any
	if err := json.Unmarshal(state.DiscoveryView, &view); err != nil {
		t.Fatal(err)
	}
	schemas := map[string]map[string]any{}
	descriptions := map[string]string{}
	outputs := map[string]map[string]any{}
	for _, tool := range input.Tools {
		switch tool.Name {
		case "view", "ask_person", "mark_build_complete", "report_change_live", "practice_reset":
			continue
		}
		schemas[tool.Name] = tool.InputSchema
		descriptions[tool.Name] = tool.Description
		if tool.OutputSchema != nil {
			outputs[tool.Name] = tool.OutputSchema
		}
	}
	schemas["factory_state_get"] = schema(map[string]any{"key": stringType}, "key")
	schemas["factory_state_put"] = schema(map[string]any{"key": stringType, "value": map[string]any{}, "idempotency_key": stringType}, "key", "value")
	schemas["factory_extract"] = schema(map[string]any{"text": stringType, "fields": stringType}, "text", "fields")
	contract := makeSourceContract(view, state.Evidence, state.Order, Product{})
	kinds := contract.Kinds
	mold, err := json.Marshal(map[string]any{"contract": map[string]any{"kinds": kinds, "source_keys": contract.keys()}, "delivery_kinds": kinds, "request": state.Order.Text, "client": state.Order.Client, "kind": state.Order.Kind, "virtual_now": state.Order.Now, "view": view, "evidence": state.Evidence, "tool_schemas": schemas, "tool_output_schemas": outputs, "tool_descriptions": descriptions, "previous_program": nil, "previous_version": ""})
	if err != nil {
		t.Fatal(err)
	}
	m := generationModel(wire.Model{Provider: "gemini", Name: os.Getenv("GEMINI_MODEL"), Key: os.Getenv("GEMINI_API_KEY")})
	var exam examination
	var draft json.RawMessage
	feedback := ""
	for i := 1; i <= 5; i++ {
		var raw json.RawMessage
		if len(exam.Cases) == 0 {
			instruction, index := examPrompt(contract)
			instruction += practiceInstruction(state.Order.Now) + feedback
			if err = m.GenerateJSON(t.Context(), instruction, string(generationMold(mold, index)), 10000, &raw); err != nil {
				t.Log("exam generation", i, err)
				continue
			}
			candidate, e := decodeExamination(raw)
			resolveQuotes(candidate, index)
			if e == nil {
				e = validateExam(candidate.Cases, schemas, true, state.Order.Now)
			}
			if e == nil {
				e = validateExamKinds(candidate.Cases, kinds)
			}
			if e == nil {
				e = validateCaseEvidence(candidate.Cases, contract)
			}
			if e == nil {
				e = validateRequirements(candidate, contract)
			}
			if e == nil {
				e = validateTargets(candidate.Cases)
			}
			if e != nil {
				t.Log("exam", i, e)
				feedback = " Correct the prior validation failure: " + e.Error()
				continue
			}
			exam = candidate
			feedback = ""
			prepareReportChecks(exam.Cases, schemas, contract)
			t.Log("validated cases", len(exam.Cases))
		}
		if err = m.GenerateJSON(t.Context(), builderInstruction+argumentRules+approvalArguments+reportRules(contract)+argumentHints(exam.Cases), builderPayloadWithRequirements(generationMold(mold, nil), draft, feedback, exam.Requirements), 12000, &raw); err != nil {
			t.Log("builder generation", i, err)
			feedback = "Previous generation failed. Emit only the exact documented program and step keys, with valid JSON types."
			continue
		}
		p, e := decodeProgram(raw)
		if e == nil {
			e = validateProgramKinds(p, kinds)
		}
		if e == nil {
			bindScheduledPeriod(p, contract)
			e = p.Validate(schemas)
		}
		if e == nil {
			draft, _ = json.Marshal(p)
			for _, c := range exam.Cases {
				if _, e = p.Identity(c.Kind, c.Input); e != nil {
					break
				}
			}
		}
		if e == nil {
			e = product.Check(t.Context(), p, exam.Cases)
		}
		if e == nil {
			return
		}
		t.Log("build", i, e)
		feedback = gateFeedback(e)
	}
	t.Fatal("generation did not pass in five cycles")
}
