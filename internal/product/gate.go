package product

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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
	for _, c := range cases {
		covered[c.Kind] = true
		n := 0
		got, err := p.Run(ctx, c.Kind, c.Input, func(_ context.Context, tool string, args map[string]any) (any, error) {
			if n >= len(c.Calls) {
				return nil, errors.New("unexpected effect")
			}
			want := c.Calls[n]
			n++
			if tool != want.Tool {
				return nil, fmt.Errorf("effect %d calls %s; examiner expects %s", n, tool, want.Tool)
			}
			if !reflect.DeepEqual(args, want.Args) {
				return nil, fmt.Errorf("effect %d arguments differ for %s", n, tool)
			}
			return want.Result, nil
		})
		if err != nil {
			return fmt.Errorf("examiner case %s: %w", c.Name, err)
		}
		matches := true
		for field, want := range c.Output {
			if !reflect.DeepEqual(got[field], want) {
				matches = false
			}
		}
		if n != len(c.Calls) {
			return fmt.Errorf("examiner case %s: missing effect %d: %s", c.Name, n+1, c.Calls[n].Tool)
		}
		if !matches {
			return fmt.Errorf("examiner case %s: receipt differs on asserted fields", c.Name)
		}
	}
	for kind := range p.Workflows {
		if !covered[kind] {
			return fmt.Errorf("workflow %s has no examiner coverage", kind)
		}
	}
	return nil
}
