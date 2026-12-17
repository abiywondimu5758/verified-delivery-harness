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
	var examiner struct {
		Cases []product.Case `json:"cases"`
	}
	if err := m.GenerateJSON(ctx, examinerInstruction, mold, 4000, &examiner); err != nil {
		t.Fatal("real examiner:", err)
	}
	var builder struct {
		Program product.Program `json:"program"`
	}
	var raw json.RawMessage
	if err := m.GenerateJSON(ctx, builderInstruction, mold, 4000, &raw); err != nil {
		t.Fatal("real builder:", err)
	}
	if err := json.Unmarshal(raw, &builder); err != nil {
		t.Fatalf("builder syntax: %v; synthetic program=%s", err, raw)
	}
	if err := builder.Program.Validate(map[string]map[string]any{}); err != nil {
		t.Fatalf("builder validation: %v; synthetic program=%s", err, raw)
	}
	if err := product.Check(ctx, builder.Program, examiner.Cases); err != nil {
		t.Fatal("real generated application gate:", err)
	}
	// Also verify an independently specified expected outcome, so a mutually
	// mistaken examiner/builder response cannot pass this smoke audit.
	input := map[string]any{"virtual_now": "2026-12-17T12:00:00Z", "payload": map[string]any{}}
	out, err := builder.Program.Run(ctx, "schedule.daily", input, func(context.Context, string, map[string]any) (any, error) {
		t.Fatal("unexpected tool call")
		return nil, nil
	})
	if err != nil || out["status"] != "handled" || out["summary"] != "Clock checked" {
		t.Fatal("fixed audit oracle failed", err, out)
	}
	if b, _ := json.Marshal(builder.Program); len(b) > 100000 {
		t.Fatal("unbounded generated application")
	}
}
