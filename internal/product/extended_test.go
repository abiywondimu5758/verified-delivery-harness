package product

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCompilerRejectsMisspelledSafetyCondition(t *testing.T) {
	var p Program
	if err := json.Unmarshal([]byte(`{"workflows":{"job":[{"id":"pay","condition":false,"tool":"pay","args":{}}]}}`), &p); err == nil {
		t.Fatal("unknown condition key silently became unconditional")
	}
	p = Program{Workflows: map[string][]Step{"job": {{ID: "ambiguous", Tool: "pay", Return: map[string]any{"status": "handled"}}}}}
	if p.Validate(map[string]map[string]any{"pay": {}}) == nil {
		t.Fatal("ambiguous step accepted")
	}
}

func TestBooleanGuardsDoNotReadMissingFields(t *testing.T) {
	for _, c := range []struct {
		op          string
		first, want bool
	}{{"and", false, false}, {"or", true, true}} {
		got, err := eval(map[string]any{"$op": c.op, "args": []any{c.first, map[string]any{"$ref": "missing.amount"}}}, map[string]any{}, 0)
		if err != nil || got != c.want {
			t.Fatal("guard did not short circuit", c, got, err)
		}
	}
}

func TestCalendarDaysRespectStatedCivilDates(t *testing.T) {
	local, err := operation("date_in_zone", []any{"2026-12-18T02:00:00Z", "America/Denver"})
	if err != nil || local != "2026-12-17" {
		t.Fatal("timezone conversion", local, err)
	}
	for _, c := range []struct {
		start, end string
		days       float64
	}{
		{"2026-03-07T12:00:00-07:00", "2026-03-09T12:00:00-06:00", 2},
		{"2024-02-28", "2024-03-01", 2},
		{"2026-12-17", "2026-12-17", 0},
	} {
		got, err := operation("date_days", []any{c.start, c.end})
		if err != nil || got != c.days {
			t.Fatal(c, got, err)
		}
	}
	if _, err := operation("date_days", []any{"missing", "2026-12-17"}); err == nil {
		t.Fatal("invented missing date")
	}
}

func TestBoundedLoopUsesRecordValues(t *testing.T) {
	p := Program{Workflows: map[string][]Step{"schedule.batch": {
		{ID: "batch", ForEach: map[string]any{"$ref": "input.payload.records"}, Body: []Step{{ID: "send", Tool: "notify", Args: map[string]any{"id": map[string]any{"$ref": "item.id"}}}}},
		{ID: "done", Return: map[string]any{"status": "handled"}},
	}}}
	if err := p.Validate(map[string]map[string]any{"notify": {}}); err != nil {
		t.Fatal(err)
	}
	calls := []string{}
	input := map[string]any{"payload": map[string]any{"records": []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}}}
	call := func(_ context.Context, _ string, args map[string]any) (any, error) {
		calls = append(calls, args["id"].(string))
		return map[string]any{"sent": true}, nil
	}
	if _, err := p.Run(context.Background(), "schedule.batch", input, call); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0] != "a" || calls[1] != "b" {
		t.Fatal(calls)
	}
	input["payload"].(map[string]any)["records"] = make([]any, 101)
	if _, err := p.Run(context.Background(), "schedule.batch", input, call); err == nil {
		t.Fatal("unbounded loop accepted")
	}
}
