package product

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Cases are produced from the mold before builder invocation. Builder inputs
// never include them. The examiner receives no model/world credentials.
type Case struct {
	Name        string         `json:"name"`
	Requirement string         `json:"requirement,omitempty"`
	Kind        string         `json:"kind"`
	Input       map[string]any `json:"input"`
	Calls       []ExpectedCall `json:"calls"`
	Output      map[string]any `json:"output"`
	Evidence    []string       `json:"evidence,omitempty"`
}
type ExpectedCall struct {
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args"`
	Result any            `json:"result"`
	// Only the host may install a field comparator after schema validation.
	CheckSummary func(string) bool `json:"-"`
}

func (call ExpectedCall) Differences(args map[string]any) []string {
	var fields []string
	for k, want := range call.Args {
		got, ok := args[k]
		if k == "summary" && call.CheckSummary != nil {
			if s, isString := got.(string); isString && call.CheckSummary(s) {
				continue
			}
		} else if ok && reflect.DeepEqual(got, want) {
			continue
		}
		fields = append(fields, k)
	}
	for k := range args {
		if _, ok := call.Args[k]; !ok {
			fields = append(fields, k)
		}
	}
	sort.Strings(fields)
	return fields
}

func ValidateCases(cases []Case) error {
	if len(cases) < 3 || len(cases) > 40 {
		return errors.New("examiner must supply 3 to 40 cases")
	}
	names := map[string]bool{}

	for _, c := range cases {
		name := strings.TrimSpace(c.Name)
		if name == "" || names[name] {
			return errors.New("examiner cases need unique names")
		}
		names[name] = true
		if strings.TrimSpace(c.Kind) == "" || c.Input == nil {
			return errors.New("examiner needs a delivery kind and input object")
		}
		for _, call := range c.Calls {
			if call.Tool == "" || call.Args == nil {
				return errors.New("examiner needs a tool and args object for each call")
			}
			if _, ok := call.Args["idempotency_key"]; ok {
				return errors.New("omit runtime idempotency keys")
			}
		}
		status, _ := c.Output["status"].(string)
		if status != "handled" && status != "deferred" && status != "rejected" {
			return errors.New("examiner output needs a valid status")
		}
	}
	return nil
}

func Check(ctx context.Context, p Program, cases []Case) error {
	if err := ValidateCases(cases); err != nil {
		return err
	}
	covered := map[string]bool{}
	var failures []string
	first := ""
	for _, c := range cases {
		covered[c.Kind] = true
		if err := checkCase(ctx, p, c); err != nil {
			if len(failures) == 0 {
				first = c.Name
			}
			failures = append(failures, c.Kind+" "+err.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("examiner case %s: %s", first, strings.Join(failures, " | "))
	}
	for kind := range p.Workflows {
		if !covered[kind] {
			return fmt.Errorf("workflow %s has no examiner coverage", kind)
		}
	}
	return nil
}

func checkCase(ctx context.Context, p Program, c Case) error {
	n := 0
	got, err := p.Run(ctx, c.Kind, c.Input, func(_ context.Context, tool string, args map[string]any) (any, error) {
		if n >= len(c.Calls) {
			return nil, fmt.Errorf("unexpected effect %s", tool)
		}
		want := c.Calls[n]
		n++
		if tool != want.Tool {
			return nil, fmt.Errorf("effect %d calls %s; examiner expects %s", n, tool, want.Tool)
		}
		if fields := want.Differences(args); len(fields) > 0 {
			return nil, fmt.Errorf("effect %d arguments differ for %s (fields %s)", n, tool, strings.Join(fields, ", "))
		}
		return want.Result, nil
	})
	if err != nil {
		return err
	}
	matches := true
	for field, want := range c.Output {
		if !reflect.DeepEqual(got[field], want) {
			matches = false
		}
	}
	if n != len(c.Calls) {
		return fmt.Errorf("missing effect %d: %s", n+1, c.Calls[n].Tool)
	}
	if !matches {
		return errors.New("receipt differs on asserted fields")
	}
	return nil
}
