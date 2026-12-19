package product

import (
	"context"
	"encoding/json"
	"testing"
)

// Synthetic non-Halden client: expense approval with a scheduled report.
// It is a local regression fixture, not captured Sim Hours evidence.
func expenseProgram(t *testing.T) Program {
	t.Helper()
	var p Program
	err := json.Unmarshal([]byte(`{"workflows":{
 "expense.created":[
 {"id":"refer","when":{"$op":"gt","args":[{"$ref":"input.payload.cents"},15000]},"return":{"status":"deferred","summary":"Human approval required"}},
 {"id":"pay","tool":"expense_pay","args":{"expense_id":{"$ref":"input.payload.id"},"cents":{"$ref":"input.payload.cents"}}},
 {"id":"done","return":{"status":"handled","summary":"Paid within authority"}}],
 "schedule.daily":[{"id":"report","tool":"report_send","args":{"date":{"$ref":"input.virtual_now"}}},{"id":"done","return":{"status":"handled","summary":"Daily report sent"}}]
 }} `), &p)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func expenseCases() []Case {
	return []Case{
		{Name: "approval boundary", Kind: "expense.created", Input: map[string]any{"payload": map[string]any{"id": "e1", "cents": float64(15000)}}, Calls: []ExpectedCall{{Tool: "expense_pay", Args: map[string]any{"expense_id": "e1", "cents": float64(15000)}, Result: map[string]any{"ok": true}}}, Output: map[string]any{"status": "handled", "summary": "Paid within authority"}},
		{Name: "above limit", Kind: "expense.created", Input: map[string]any{"payload": map[string]any{"id": "e2", "cents": float64(15001)}}, Output: map[string]any{"status": "deferred", "summary": "Human approval required"}},
		{Name: "scheduled task", Kind: "schedule.daily", Input: map[string]any{"virtual_now": "2026-12-17T12:00:00Z"}, Calls: []ExpectedCall{{Tool: "report_send", Args: map[string]any{"date": "2026-12-17T12:00:00Z"}, Result: map[string]any{"ok": true}}}, Output: map[string]any{"status": "handled", "summary": "Daily report sent"}},
	}
}
func TestNonHaldenWorkflowsAndExaminerMutation(t *testing.T) {
	p := expenseProgram(t)
	if err := p.Validate(map[string]map[string]any{"expense_pay": {}, "report_send": {}}); err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), p, expenseCases()); err != nil {
		t.Fatal(err)
	}
	// Plant an approval-threshold bug: an independent boundary case must fail.
	p.Workflows["expense.created"][0].When = map[string]any{"$op": "gt", "args": []any{map[string]any{"$ref": "input.payload.cents"}, float64(20000)}}
	if err := Check(context.Background(), p, expenseCases()); err == nil {
		t.Fatal("examiner failed to detect unauthorized payment mutation")
	}
}
func TestMissingEvidenceFailsBeforeEffects(t *testing.T) {
	p := expenseProgram(t)
	calls := 0
	_, err := p.Run(context.Background(), "expense.created", map[string]any{"payload": map[string]any{"id": "no-amount"}}, func(context.Context, string, map[string]any) (any, error) { calls++; return nil, nil })
	if err == nil || calls != 0 {
		t.Fatal("missing amount caused effect", err, calls)
	}
}
func TestProductRejectsUndeclaredToolsAndCanceledWork(t *testing.T) {
	p := expenseProgram(t)
	if p.Validate(map[string]map[string]any{}) == nil {
		t.Fatal("unknown tool accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Run(ctx, "schedule.daily", nil, nil); err == nil {
		t.Fatal("ignored cancellation")
	}
	if _, err := p.Run(context.Background(), "unknown", nil, nil); err == nil {
		t.Fatal("unknown kind handled")
	}
}
