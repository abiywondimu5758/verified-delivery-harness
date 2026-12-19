package factory

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

// Discovery probes add optional observations to the brief and interviews.
// A search needs an evidenced query; missing samples must never become facts.
func observePractice(ctx context.Context, client *wire.Client, schemas map[string]map[string]any) (map[string]any, error) {
	observed := map[string]any{}
	unavailable := map[string]string{}
	for _, name := range []string{"helpdesk_search", "orders_search"} {
		if _, exists := schemas[name]; exists {
			unavailable[name] = "skipped: no verified practice search query"
		}
	}
	const cutoffTool = "kitchen_get_cutoffs"
	if def, exists := schemas[cutoffTool]; exists {
		if supportsEmptyPracticeArgs(def) {
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			var result any
			err := client.Call(probeCtx, cutoffTool, map[string]any{}, &result)
			cancel()
			if err == nil {
				observed[cutoffTool] = result
			} else {
				unavailable[cutoffTool] = "optional practice read failed"
			}
		} else {
			unavailable[cutoffTool] = "skipped: schema does not explicitly support an empty object"
		}
	}
	if len(unavailable) != 0 {
		observed["unavailable"] = unavailable
	}
	return observed, ctx.Err()
}

func supportsEmptyPracticeArgs(schema map[string]any) bool {
	if schema["type"] != "object" {
		return false
	}
	// Accept only the simple object schema whose constraints we can evaluate.
	for key := range schema {
		switch key {
		case "$schema", "type", "title", "description", "properties", "required", "additionalProperties":
		default:
			return false
		}
	}
	switch required := schema["required"].(type) {
	case nil:
		return true
	case []any:
		return len(required) == 0
	case []string:
		return len(required) == 0
	default:
		return false
	}
}

func practiceCase(now time.Time, cases []product.Case) *product.Case {
	var selected *product.Case
	for i := range cases {
		c := &cases[i]
		clock, _ := c.Input["virtual_now"].(string)
		at, err := time.Parse(time.RFC3339Nano, clock)
		if err == nil && at.Equal(now) && c.Kind != "webhook" && !strings.HasPrefix(c.Kind, "webhook.") {
			selected = c
			break
		}
	}
	return selected
}

// Smoke at the actual frozen build clock against the factory-token practice
// copy, with separate keys and ephemeral app state. Never touch the live copy.
func (s *Server) practiceSmoke(ctx context.Context, client *wire.Client, state *OrderState, program product.Program, schemas map[string]map[string]any, cases []product.Case) error {
	selected := practiceCase(state.Order.Now, cases)
	if selected == nil {
		return errors.New("examiner provided no practice case at the actual build clock")
	}
	if err := client.Call(ctx, "practice_reset", map[string]any{}, nil); err != nil {
		return err
	}
	resultErr := s.executePracticeCase(ctx, client, state, program, schemas, *selected)
	if err := client.Call(ctx, "practice_reset", map[string]any{}, nil); err != nil {
		return err
	}
	return resultErr
}

func (s *Server) executePracticeCase(ctx context.Context, client *wire.Client, state *OrderState, program product.Program, schemas map[string]map[string]any, c product.Case) error {
	n := 0
	memory := map[string]any{}
	bindings := map[string]string{}
	var replace func(any) any
	replace = func(v any) any {
		switch x := v.(type) {
		case string:
			if actual, ok := bindings[x]; ok {
				return actual
			}
			return x
		case map[string]any:
			out := map[string]any{}
			for k, v := range x {
				out[k] = replace(v)
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, v := range x {
				out[i] = replace(v)
			}
			return out
		default:
			return v
		}
	}
	svc := services{client: client, schemas: schemas}
	out, err := program.Run(ctx, c.Kind, c.Input, func(ctx context.Context, name string, args map[string]any) (any, error) {
		if n >= len(c.Calls) {
			return nil, errors.New("unexpected practice effect")
		}
		want := c.Calls[n]
		n++
		want.Args = replace(want.Args).(map[string]any)
		if name != want.Tool || len(want.Differences(args)) != 0 {
			return nil, fmt.Errorf("practice step %s differs from examiner expectations", name)
		}
		switch name {
		case "factory_state_put":
			k, ok := args["key"].(string)
			if !ok {
				return nil, errInvalid
			}
			memory[k] = args["value"]
			return map[string]any{"stored": true}, nil
		case "factory_state_get":
			k, ok := args["key"].(string)
			if !ok {
				return nil, errInvalid
			}
			v, found := memory[k]
			return map[string]any{"found": found, "value": v, "virtual_now": c.Input["virtual_now"], "version": "practice"}, nil
		case "factory_extract":
			if len(s.Models) == 0 {
				return nil, errors.New("practice extraction model unavailable")
			}
			text, ok := args["text"].(string)
			fields, ok2 := args["fields"].(string)
			if !ok || !ok2 {
				return nil, errInvalid
			}
			if err := s.Store.consumeExtractionBudget(ctx, state.Order.RunID); err != nil {
				return nil, err
			}
			var value any
			err := s.Models[0].Extract(ctx, text, fields, &value)
			return value, err
		}
		props, _ := schemas[name]["properties"].(map[string]any)
		_, mutation := props["idempotency_key"]
		if mutation {
			args["idempotency_key"] = "practice-" + key(state.Order.RunID, state.Order.ID, c.Name, product.StepIdentity(ctx))
		}
		var value any
		if err := svc.call(ctx, name, args, &value); err != nil {
			return nil, err
		}
		if mutation {
			bindCreatedIDs(want.Result, value, bindings)
		}
		return value, nil
	})
	if err != nil {
		return err
	}
	if n != len(c.Calls) {
		return errors.New("practice smoke missed expected calls")
	}
	for field, want := range c.Output {
		if !reflect.DeepEqual(out[field], replace(want)) {
			return errors.New("practice receipt differs from examiner expectation")
		}
	}
	return nil
}

func bindCreatedIDs(want, actual any, bindings map[string]string) {
	w, ok := want.(map[string]any)
	a, ok2 := actual.(map[string]any)
	if !ok || !ok2 {
		return
	}
	for _, field := range []string{"approval_id", "refund_id", "credit_id", "exchange_id", "label_id", "reply_id", "payment_id"} {
		from, f := w[field].(string)
		to, t := a[field].(string)
		if f && t && from != "" {
			bindings[from] = to
		}
	}
}
