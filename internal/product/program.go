// Package product runs generated declarative application code. Programs have
// no filesystem, network, process, or model access; all effects cross Caller.
package product

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"
)

type Program struct {
	Workflows  map[string][]Step `json:"workflows"`
	Identities map[string]any    `json:"identities,omitempty"`
}

func (p *Program) UnmarshalJSON(data []byte) error {
	type plain Program
	var v plain
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&v); err != nil {
		return err
	}
	*p = Program(v)
	return nil
}

type stepContextKey struct{}

func StepIdentity(ctx context.Context) string { v, _ := ctx.Value(stepContextKey{}).(string); return v }
func (p Program) Identity(kind string, input map[string]any) (string, error) {
	expr, ok := p.Identities[kind]
	if !ok {
		return "", errors.New("workflow missing logical identity")
	}
	v, err := eval(expr, map[string]any{"input": input}, 0)
	if err != nil {
		return "", err
	}
	s, ok := v.(string)
	if !ok || s == "" || len(s) > 512 {
		return "", errors.New("logical identity must be a nonempty bounded string")
	}
	return s, nil
}

type Step struct {
	ID      string         `json:"id"`
	When    any            `json:"when,omitempty"`
	Tool    string         `json:"tool,omitempty"`
	Args    map[string]any `json:"args,omitempty"`
	Value   any            `json:"value,omitempty"`
	Return  any            `json:"return,omitempty"`
	ForEach any            `json:"for_each,omitempty"`
	Body    []Step         `json:"body,omitempty"`
}
type Caller func(context.Context, string, map[string]any) (any, error)

var stepName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func (p Program) Validate(tools map[string]map[string]any) error {
	if len(p.Workflows) == 0 || len(p.Workflows) > 32 {
		return errors.New("invalid workflow count")
	}
	for kind, steps := range p.Workflows {
		if kind == "" || len(steps) == 0 || len(steps) > 128 {
			return errors.New("invalid workflow")
		}
		seen := map[string]bool{}
		var err error
		steps, err = flatten(steps, 0)
		if err != nil {
			return err
		}
		for _, step := range steps {
			actions := 0
			if step.Tool != "" {
				actions++
			}
			if step.Return != nil {
				actions++
			}
			if step.ForEach != nil {
				actions++
			}
			if step.Value != nil {
				actions++
			}
			if actions != 1 {
				return errors.New("step must declare exactly one action")
			}
			if !stepName.MatchString(step.ID) || seen[step.ID] {
				return errors.New("step IDs must be unique")
			}
			seen[step.ID] = true
			if step.Tool != "" {
				if step.Tool == "factory_extract" {
					fields, ok := step.Args["fields"].(string)
					if !ok || len(fields) == 0 || len(fields) > 4000 {
						return errors.New("extraction fields must be trusted literal code")
					}
				}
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

func flatten(steps []Step, depth int) ([]Step, error) {
	if depth > 8 {
		return nil, errors.New("workflow nesting exceeded")
	}
	out := []Step{}
	for _, step := range steps {
		out = append(out, step)
		if step.ForEach != nil {
			if len(step.Body) == 0 {
				return nil, errors.New("loop body missing")
			}
			nested, err := flatten(step.Body, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, nested...)
		} else if len(step.Body) > 0 {
			return nil, errors.New("body without loop")
		}
		if len(out) > 128 {
			return nil, errors.New("workflow step budget exceeded")
		}
	}
	return out, nil
}

func (p Program) Run(ctx context.Context, kind string, input map[string]any, call Caller) (map[string]any, error) {
	steps, ok := p.Workflows[kind]
	if !ok {
		return nil, fmt.Errorf("unsupported delivery kind %s", kind)
	}
	env := map[string]any{"input": input, "steps": map[string]any{}}
	budget := 4096
	out, err := runSteps(ctx, steps, env, call, &budget, 0)
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("workflow did not return a receipt")
	}
	return out, nil
}

func runSteps(ctx context.Context, steps []Step, env map[string]any, call Caller, budget *int, depth int) (map[string]any, error) {
	if depth > 8 {
		return nil, errors.New("workflow nesting exceeded")
	}
	for _, step := range steps {
		*budget = *budget - 1
		if *budget < 0 {
			return nil, errors.New("workflow execution budget exhausted")
		}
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
		if step.ForEach != nil {
			value, err := eval(step.ForEach, env, 0)
			if err != nil {
				return nil, err
			}
			items, ok := value.([]any)
			if !ok || len(items) > 100 {
				return nil, errors.New("loop needs an array of at most 100 records")
			}
			oldItem, hadItem := env["item"]
			oldIndex, hadIndex := env["index"]
			oldPath, hadPath := env["loop_path"]
			for i, item := range items {
				env["item"] = item
				env["index"] = float64(i)
				env["loop_path"] = fmt.Sprintf("%v/%s:%d", oldPath, step.ID, i)
				out, err := runSteps(ctx, step.Body, env, call, budget, depth+1)
				if err != nil || out != nil {
					return out, err
				}
			}
			if hadItem {
				env["item"] = oldItem
			} else {
				delete(env, "item")
			}
			if hadIndex {
				env["index"] = oldIndex
			} else {
				delete(env, "index")
			}
			if hadPath {
				env["loop_path"] = oldPath
			} else {
				delete(env, "loop_path")
			}
			continue
		}
		var value any
		var err error
		if step.Tool != "" {
			arguments := step.Args
			if arguments == nil {
				arguments = map[string]any{}
			}
			args, e := eval(arguments, env, 0)
			if e != nil {
				return nil, e
			}
			identity := step.ID
			if path, ok := env["loop_path"]; ok {
				identity = fmt.Sprintf("%s/%v", identity, path)
			}
			value, err = call(context.WithValue(ctx, stepContextKey{}, identity), step.Tool, args.(map[string]any))
		} else {
			value, err = eval(step.Value, env, 0)
		}
		if err != nil {
			return nil, fmt.Errorf("step %s: %w", step.ID, err)
		}
		env["steps"].(map[string]any)[step.ID] = value
	}
	return nil, nil
}

func eval(v any, env map[string]any, depth int) (any, error) {
	if depth > 32 {
		return nil, errors.New("expression depth exceeded")
	}
	switch x := v.(type) {
	case map[string]any:
		if raw, ok := x["$exists"]; ok {
			path, ok := raw.(string)
			if !ok || len(x) != 1 {
				return nil, errors.New("invalid existence check")
			}
			var value any = env
			for _, part := range strings.Split(path, ".") {
				object, ok := value.(map[string]any)
				if !ok {
					return false, nil
				}
				value, ok = object[part]
				if !ok {
					return false, nil
				}
			}
			return value != nil, nil
		}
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
			if op == "if" {
				if len(args) != 3 {
					return nil, errors.New("if requires a condition and two branches")
				}
				v, err := eval(args[0], env, depth+1)
				if err != nil {
					return nil, err
				}
				yes, ok := v.(bool)
				if !ok {
					return nil, errors.New("if condition must be boolean")
				}
				if yes {
					return eval(args[1], env, depth+1)
				}
				return eval(args[2], env, depth+1)
			}
			if op == "and" || op == "or" {
				if len(args) != 2 {
					return nil, errors.New("boolean operator needs two arguments")
				}
				first, err := eval(args[0], env, depth+1)
				if err != nil {
					return nil, err
				}
				b, ok := first.(bool)
				if !ok {
					return nil, errors.New("boolean operand required")
				}
				if (op == "and" && !b) || (op == "or" && b) {
					return b, nil
				}
				second, err := eval(args[1], env, depth+1)
				if err != nil {
					return nil, err
				}
				value, ok := second.(bool)
				if !ok {
					return nil, errors.New("boolean operand required")
				}
				return value, nil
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
	if len(a) == 1 {
		switch op {
		case "cutoff_week_minute":
			value, ok := a[0].(string)
			if !ok {
				return nil, errors.New("cutoff_week_minute requires a weekday and local time")
			}
			day, clock, ok := strings.Cut(value, " ")
			weekday := -1
			for i, name := range []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} {
				if day == name {
					weekday = i
					break
				}
			}
			when, err := time.Parse("15:04", clock)
			if !ok || weekday < 0 || err != nil || when.Format("15:04") != clock {
				return nil, errors.New("invalid cutoff weekday or time")
			}
			return float64(weekday*1440 + when.Hour()*60 + when.Minute()), nil
		case "decimal_cents":
			value, ok := a[0].(string)
			if !ok || !decimalPrice.MatchString(value) {
				return nil, errors.New("decimal_cents requires a nonnegative decimal price with two fractional digits")
			}
			whole, fraction, _ := strings.Cut(value, ".")
			cents, err := strconv.ParseUint(whole+fraction, 10, 53)
			if err != nil {
				return nil, errors.New("decimal price exceeds exact integer range")
			}
			return float64(cents), nil
		case "len":
			switch v := a[0].(type) {
			case []any:
				return float64(len(v)), nil
			case string:
				return float64(len([]rune(v))), nil
			}
		case "round":
			if v, ok := a[0].(float64); ok {
				return math.Round(v), nil
			}
		case "sum":
			if values, ok := a[0].([]any); ok {
				total := float64(0)
				for _, value := range values {
					n, ok := value.(float64)
					if !ok {
						return nil, errors.New("sum requires numbers")
					}
					total += n
				}
				if math.IsInf(total, 0) || math.IsNaN(total) {
					return nil, errors.New("nonfinite sum")
				}
				return total, nil
			}
		}
	}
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
	if op == "plan_meal_adjustment" {
		facts, ok := a[0].(map[string]any)
		policy, valid := a[1].(map[string]any)
		if !ok || !valid {
			return nil, errors.New("plan_meal_adjustment requires facts and policy objects")
		}
		return planMealAdjustment(facts, policy)
	}
	if op == "find_meal_line" {
		lines, ok := a[0].([]any)
		item, named := a[1].(string)
		if !ok || !named {
			return nil, errors.New("find_meal_line requires order lines and an item name")
		}
		if line := findMealLine(lines, item); line != nil {
			return line, nil
		}
		return nil, nil
	}
	if op == "concat" || op == "contains" || op == "date_days" || op == "date_in_zone" || op == "iso_week" || op == "local_week_minute" || op == "next_iso_week" {
		l, ok := a[0].(string)
		r, ok2 := a[1].(string)
		if !ok || !ok2 {
			return nil, errors.New("string operands required")
		}
		switch op {
		case "date_in_zone", "iso_week", "local_week_minute", "next_iso_week":
			v, err := time.Parse(time.RFC3339, l)
			if err != nil {
				return nil, errors.New("invalid timestamp")
			}
			zone, err := time.LoadLocation(r)
			if err != nil {
				return nil, errors.New("invalid timezone")
			}
			local := v.In(zone)
			if op == "local_week_minute" {
				days := (int(local.Weekday()) + 6) % 7
				return float64(days*1440+local.Hour()*60+local.Minute()) +
					(float64(local.Second())+float64(local.Nanosecond())/1e9)/60, nil
			}
			if op == "next_iso_week" {
				local = local.AddDate(0, 0, 7)
			}
			if op == "iso_week" || op == "next_iso_week" {
				year, week := local.ISOWeek()
				return fmt.Sprintf("%04d-W%02d", year, week), nil
			}
			return local.Format("2006-01-02"), nil
		case "concat":
			return l + r, nil
		case "contains":
			return strings.Contains(l, r), nil
		case "date_days":
			parse := func(s string) (time.Time, error) {
				// This operator compares stated calendar dates without assigning
				// a timezone to an offset-free delivery timestamp.
				for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02"} {
					if v, err := time.Parse(layout, s); err == nil {
						return time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, time.UTC), nil
					}
				}
				return time.Time{}, errors.New("invalid civil date or timestamp")
			}
			start, err := parse(l)
			if err != nil {
				return nil, errors.New("invalid start date")
			}
			end, err := parse(r)
			if err != nil {
				return nil, errors.New("invalid end date")
			}
			return end.Sub(start).Hours() / 24, nil
		}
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

var decimalPrice = regexp.MustCompile(`^[0-9]{1,14}\.[0-9]{2}$`)

func findMealLine(lines []any, item string) map[string]any {
	normalize := func(s string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r)
		}), " ")
	}
	query := normalize(item)
	if query == "" || query == "meal" || query == "item" || len(lines) > 100 {
		return nil
	}
	var exact, partial map[string]any
	exactCount, partialCount := 0, 0
	for _, entry := range lines {
		line, _ := entry.(map[string]any)
		name, _ := line["item"].(string)
		if line["kind"] != "meal" {
			continue
		}
		name = normalize(name)
		if name == query {
			exact, exactCount = line, exactCount+1
		} else if strings.Contains(" "+name+" ", " "+query+" ") {
			partial, partialCount = line, partialCount+1
		}
	}
	if exactCount == 1 {
		return exact
	}
	if exactCount == 0 && partialCount == 1 {
		return partial
	}
	return nil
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
