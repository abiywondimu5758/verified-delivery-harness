package product

import (
	"context"
	"errors"
	"fmt"
	"reflect"
)

// Cases are produced from the mold before builder invocation. Builder inputs
// never include them. The examiner receives no model/world credentials.
type Case struct {
	Name   string         `json:"name"`
	Kind   string         `json:"kind"`
	Input  map[string]any `json:"input"`
	Calls  []ExpectedCall `json:"calls"`
	Output map[string]any `json:"output"`
}
type ExpectedCall struct {
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args"`
	Result any            `json:"result"`
}

func Check(ctx context.Context, p Program, cases []Case) error {
	if len(cases) < 3 || len(cases) > 40 {
		return errors.New("examiner must supply 3 to 40 cases")
	}
	names := map[string]bool{}
	covered := map[string]bool{}
	for _, c := range cases {
		if c.Name == "" || names[c.Name] {
			return errors.New("examiner cases need unique names")
		}
		names[c.Name] = true
		covered[c.Kind] = true
		status, _ := c.Output["status"].(string)
		if status != "handled" && status != "deferred" && status != "rejected" {
			return errors.New("examiner output needs a valid status")
		}
		n := 0
		got, err := p.Run(ctx, c.Kind, c.Input, func(_ context.Context, tool string, args map[string]any) (any, error) {
			if n >= len(c.Calls) {
				return nil, errors.New("unexpected effect")
			}
			want := c.Calls[n]
			n++
			if tool != want.Tool || !reflect.DeepEqual(args, want.Args) {
				return nil, errors.New("effect differs from examiner expectation")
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
		if n != len(c.Calls) || !matches {
			return fmt.Errorf("examiner case %s: incomplete effects or incorrect receipt", c.Name)
		}
	}
	for kind := range p.Workflows {
		if !covered[kind] {
			return fmt.Errorf("workflow %s has no examiner coverage", kind)
		}
	}
	return nil
}
