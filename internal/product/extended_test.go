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
		{"2026-03-02T10:00", "2026-03-09T18:00:00Z", 7},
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

func TestRecordedDecimalPricesAndIrishCutoffs(t *testing.T) {
	for _, c := range []struct {
		native string
		minute float64
	}{
		{"tue 18:00", 2520}, {"thu 18:00", 5400}, {"sun 18:00", 9720},
		{"tue 12:00", 2160},
	} {
		got, err := operation("cutoff_week_minute", []any{c.native})
		if err != nil || got != c.minute {
			t.Fatalf("%s: got %v, %v", c.native, got, err)
		}
	}
	for _, bad := range []string{"Tuesday 18:00", "tue 24:00", "tue 8:00", "tue 18:00Z"} {
		if _, err := operation("cutoff_week_minute", []any{bad}); err == nil {
			t.Fatalf("accepted malformed native cutoff %q", bad)
		}
	}
	for _, c := range []struct {
		price string
		cents float64
	}{
		{"19.99", 1999}, {"20.00", 2000}, {"20.01", 2001},
	} {
		got, err := operation("decimal_cents", []any{c.price})
		if err != nil || got != c.cents {
			t.Fatalf("%s: got %v, %v", c.price, got, err)
		}
	}
	for _, invalid := range []string{"20.001", "-1.00", "€20.00", "99999999999999.99"} {
		if _, err := operation("decimal_cents", []any{invalid}); err == nil {
			t.Fatalf("accepted unsupported price %q", invalid)
		}
	}
	for _, c := range []struct {
		clock    string
		changed  bool
		original bool
	}{
		{"2026-03-17T11:59:59Z", false, false},
		{"2026-03-17T12:00:00Z", false, false},
		{"2026-03-17T12:00:01Z", true, false},
		{"2026-03-17T18:00:01Z", true, true},
		{"2026-07-07T11:00:00Z", false, false},
		{"2026-07-07T11:00:01Z", true, false},
	} {
		got, err := operation("local_week_minute", []any{c.clock, "Europe/Dublin"})
		if err != nil {
			t.Fatal(err)
		}
		minute := got.(float64)
		if (minute > 2160) != c.changed || (minute > 2520) != c.original {
			t.Fatalf("%s: unexpected cutoff comparisons for local minute %v", c.clock, minute)
		}
	}
	got, err := operation("next_iso_week", []any{"2026-12-31T12:00:00Z", "Europe/Dublin"})
	if err != nil || got != "2027-W01" {
		t.Fatalf("next ISO week across year boundary: %v, %v", got, err)
	}
}

func TestRecordedMealLinesDetermineAdjustmentAmount(t *testing.T) {
	line := func(item, kind, price string, qty float64) map[string]any {
		return map[string]any{"item": item, "kind": kind, "price": price, "qty": qty}
	}
	tagine := []any{line("chicken tagine", "meal", "12.50", 1), line("meal", "meal", "12.50", 3), line("delivery and packing", "fee", "9.00", 1)}
	fish := []any{line("fish pie", "meal", "14.00", 1), line("meal", "meal", "12.50", 4)}
	for _, c := range []struct {
		lines []any
		name  string
		want  float64
	}{
		{tagine, "chicken tagine", 1250},
		{fish, "fish", 1400},
	} {
		match, err := operation("find_meal_line", []any{c.lines, c.name})
		if err != nil || match == nil {
			t.Fatalf("could not resolve %q: %v", c.name, err)
		}
		cents, err := operation("decimal_cents", []any{match.(map[string]any)["price"]})
		if err != nil || cents != c.want {
			t.Fatalf("%q: got %v, %v", c.name, cents, err)
		}
	}
	for _, c := range []struct {
		lines []any
		name  string
	}{
		{tagine, "meal"}, {tagine, "delivery and packing"}, {fish, "ish"},
		{append(fish, line("fish soup", "meal", "16.00", 1)), "fish"},
	} {
		if match, err := operation("find_meal_line", []any{c.lines, c.name}); err != nil || match != nil {
			t.Fatalf("resolved ambiguous or invalid %q: %v, %v", c.name, match, err)
		}
	}
}
