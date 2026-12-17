package factory

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

// Only documented read operations are probed. Values are observations, never
// assumed fixtures; failed probes are not silently treated as business facts.
func observePractice(ctx context.Context, client *wire.Client, schemas map[string]map[string]any) (map[string]any, error) {
	observed := map[string]any{}
	svc := services{client: client, schemas: schemas}
	for _, name := range []string{"helpdesk_search", "orders_search", "kitchen_get_cutoffs"} {
		def, ok := schemas[name]
		if !ok {
			continue
		}
		args := map[string]any{}
		supported := true
		if required, ok := def["required"].([]any); ok {
			for _, raw := range required {
				field, ok := raw.(string)
				if !ok || field != "query" {
					supported = false
					break
				}
				props, _ := def["properties"].(map[string]any)
				p, _ := props[field].(map[string]any)
				if p["type"] != "string" {
					supported = false
					break
				}
				args[field] = ""
			}
		}
		if !supported {
			continue
		}
		var result any
		if err := svc.call(ctx, name, args, &result); err != nil {
			return nil, err
		}
		observed[name] = result
	}
	// Read a bounded sample of tickets using IDs actually returned by search.
	if results, ok := observed["helpdesk_search"]; ok {
		ids := collectSampleIDs(results)
		if len(ids) > 3 {
			ids = ids[:3]
		}
		props, _ := schemas["helpdesk_get_ticket"]["properties"].(map[string]any)
		if _, ok := props["ticket_id"]; ok {
			for _, id := range ids {
				var result any
				if err := svc.call(ctx, "helpdesk_get_ticket", map[string]any{"ticket_id": id}, &result); err != nil {
					return nil, err
				}
				observed["ticket:"+id] = result
			}
		}
	}
	return observed, nil
}

func collectSampleIDs(v any) []string {
	ids := map[string]bool{}
	var visit func(any)
	visit = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, value := range x {
				if k == "ticket_id" {
					if id, ok := value.(string); ok && safeID.MatchString(id) {
						ids[id] = true
					}
				}
				visit(value)
			}
		case []any:
			for _, value := range x {
				visit(value)
			}
		}
	}
	visit(v)
	out := []string{}
	for id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Smoke at the actual frozen build clock against the factory-token practice
// copy, with separate keys and ephemeral app state. Never touch the live copy.
func (s *Server) practiceSmoke(ctx context.Context, client *wire.Client, state *OrderState, program product.Program, schemas map[string]map[string]any, cases []product.Case) error {
	var selected *product.Case
	for i := range cases {
		c := &cases[i]
		clock, _ := c.Input["virtual_now"].(string)
		at, err := time.Parse(time.RFC3339Nano, clock)
		if err == nil && at.Equal(state.Order.Now) && !strings.HasPrefix(c.Kind, "webhook.") {
			selected = c
			break
		}
	}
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
		if name != want.Tool || !reflect.DeepEqual(args, replace(want.Args)) {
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
