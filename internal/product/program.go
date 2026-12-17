// Package product runs generated declarative application code. Programs have
// no filesystem, network, process, or model access; all effects cross Caller.
package product

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
)

type Program struct {
	Workflows map[string][]Step `json:"workflows"`
}
type Step struct {
	ID     string         `json:"id"`
	When   any            `json:"when,omitempty"`
	Tool   string         `json:"tool,omitempty"`
	Args   map[string]any `json:"args,omitempty"`
	Value  any            `json:"value,omitempty"`
	Return any            `json:"return,omitempty"`
}
type Caller func(context.Context, string, map[string]any) (any, error)

func (p Program) Validate(tools map[string]map[string]any) error {
	if len(p.Workflows) == 0 || len(p.Workflows) > 32 {
		return errors.New("invalid workflow count")
	}
	for kind, steps := range p.Workflows {
		if kind == "" || len(steps) == 0 || len(steps) > 128 {
			return errors.New("invalid workflow")
		}
		seen := map[string]bool{}
		for _, step := range steps {
			if step.ID == "" || seen[step.ID] {
				return errors.New("step IDs must be unique")
			}
			seen[step.ID] = true
			if step.Tool != "" {
				schema, ok := tools[step.Tool]
				if !ok {
					return fmt.Errorf("undeclared tool %s", step.Tool)
				}
				if props, ok := schema["properties"].(map[string]any); ok {
					for field := range step.Args {
						if _, exists := props[field]; !exists {
							return fmt.Errorf("undeclared argument %s.%s", step.Tool, field)
						}
					}
				}
				var required []string
				switch fields := schema["required"].(type) {
				case []string:
					required = fields
				case []any:
					for _, field := range fields {
						if name, ok := field.(string); ok {
							required = append(required, name)
						}
					}
				}
				for _, field := range required {
					if field == "idempotency_key" {
						continue
					}
					if _, ok := step.Args[field]; !ok {
						return fmt.Errorf("missing argument %s.%s", step.Tool, field)
					}
				}
			}
		}
	}
	return nil
}

func (p Program) Run(ctx context.Context, kind string, input map[string]any, call Caller) (map[string]any, error) {
	steps, ok := p.Workflows[kind]
	if !ok {
		return nil, fmt.Errorf("unsupported delivery kind %s", kind)
	}
	env := map[string]any{"input": input, "steps": map[string]any{}}
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if step.When != nil {
			v, err := eval(step.When, env, 0)
			if err != nil {
				return nil, err
			}
			b, ok := v.(bool)
			if !ok {
				return nil, errors.New("condition must be boolean")
			}
			if !b {
				continue
			}
		}
		if step.Return != nil {
			v, err := eval(step.Return, env, 0)
			if err != nil {
				return nil, err
			}
			out, ok := v.(map[string]any)
			if !ok {
				return nil, errors.New("return must be an object")
			}
			return out, nil
		}
		var value any
		var err error
		if step.Tool != "" {
			args, e := eval(step.Args, env, 0)
			if e != nil {
				return nil, e
			}
			value, err = call(ctx, step.Tool, args.(map[string]any))
		} else {
			value, err = eval(step.Value, env, 0)
		}
		if err != nil {
			return nil, fmt.Errorf("step %s: %w", step.ID, err)
		}
		env["steps"].(map[string]any)[step.ID] = value
	}
	return nil, errors.New("workflow did not return a receipt")
}

func eval(v any, env map[string]any, depth int) (any, error) {
	if depth > 32 {
		return nil, errors.New("expression depth exceeded")
	}
	switch x := v.(type) {
	case map[string]any:
		if raw, ok := x["$ref"]; ok {
			path, ok := raw.(string)
			if !ok || len(x) != 1 {
				return nil, errors.New("invalid reference")
			}
			var value any = env
			for _, part := range strings.Split(path, ".") {
				object, ok := value.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("missing reference %s", path)
				}
				value, ok = object[part]
				if !ok {
					return nil, fmt.Errorf("missing reference %s", path)
				}
			}
			return value, nil
		}
		if raw, ok := x["$op"]; ok {
			op, ok := raw.(string)
			if !ok {
				return nil, errors.New("invalid operator")
			}
			args, ok := x["args"].([]any)
			if !ok {
				return nil, errors.New("operator args must be array")
			}
			values := make([]any, len(args))
			for i, a := range args {
				var err error
				values[i], err = eval(a, env, depth+1)
				if err != nil {
					return nil, err
				}
			}
			return operation(op, values)
		}
		out := map[string]any{}
		for k, a := range x {
			value, err := eval(a, env, depth+1)
			if err != nil {
				return nil, err
			}
			out[k] = value
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, a := range x {
			var err error
			out[i], err = eval(a, env, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	default:
		return v, nil
	}
}
func operation(op string, a []any) (any, error) {
	if op == "not" && len(a) == 1 {
		b, ok := a[0].(bool)
		if ok {
			return !b, nil
		}
	}
	if len(a) != 2 {
		return nil, errors.New("operator requires two arguments")
	}
	if op == "eq" {
		return reflect.DeepEqual(a[0], a[1]), nil
	}
	if op == "and" || op == "or" {
		l, ok := a[0].(bool)
		r, ok2 := a[1].(bool)
		if ok && ok2 {
			if op == "and" {
				return l && r, nil
			}
			return l || r, nil
		}
	}
	l, ok := a[0].(float64)
	r, ok2 := a[1].(float64)
	if !ok || !ok2 {
		return nil, errors.New("numeric operator requires numbers")
	}
	var n float64
	switch op {
	case "gt":
		return l > r, nil
	case "gte":
		return l >= r, nil
	case "lt":
		return l < r, nil
	case "lte":
		return l <= r, nil
	case "add":
		n = l + r
	case "sub":
		n = l - r
	case "mul":
		n = l * r
	case "div":
		if r == 0 {
			return nil, errors.New("division by zero")
		}
		n = l / r
	case "min":
		n = math.Min(l, r)
	case "max":
		n = math.Max(l, r)
	default:
		return nil, errors.New("unknown operator")
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return nil, errors.New("nonfinite arithmetic")
	}
	return n, nil
}

// Normalize converts persisted/program input to uniform JSON number types.
func Normalize(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = json.Unmarshal(b, &out)
	return out, err
}
