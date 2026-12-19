package factory

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
)

type examination struct {
	Cases    []product.Case `json:"cases"`
	MoldHash string         `json:"mold_hash"`
}

// Validate examiner output before caching it or spending a builder call.
// Only fixed diagnostics may go to the examiner. Cases never go to the builder.
func validateExam(cases []product.Case, schemas map[string]map[string]any, practice bool, now time.Time) error {
	if err := product.ValidateCases(cases); err != nil {
		return err
	}
	if practice && practiceCase(now, cases) == nil {
		return errors.New("include an evidenced non-webhook practice case at the exact virtual_now")
	}
	for _, c := range cases {
		for _, call := range c.Calls {
			def, ok := schemas[call.Tool]
			if !ok {
				return errors.New("use only supplied tool names")
			}
			props, ok := def["properties"].(map[string]any)
			if !ok {
				return errors.New("tool needs declared argument properties")
			}
			for k := range call.Args {
				if _, ok := props[k]; !ok {
					return errors.New("use only declared tool arguments")
				}
			}
			required := []string{}
			switch fields := def["required"].(type) {
			case []string:
				required = fields
			case []any:
				for _, v := range fields {
					k, ok := v.(string)
					if !ok {
						return errors.New("invalid required field")
					}
					required = append(required, k)
				}
			}
			for _, k := range required {
				if _, ok := call.Args[k]; !ok && k != "idempotency_key" {
					return errors.New("supply all required arguments except idempotency_key")
				}
			}
		}
	}
	return nil
}

// Accept the documented envelope or the bare program shown in the grammar.
// Never infer workflows from an arbitrary object or merge a partial response.
func decodeProgram(raw json.RawMessage) (product.Program, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return product.Program{}, errors.New("expected program object")
	}
	if inner, ok := fields["program"]; ok {
		if len(fields) != 1 {
			return product.Program{}, errors.New("unexpected builder envelope fields")
		}
		raw = inner
	}
	var p product.Program
	if err := json.Unmarshal(raw, &p); err != nil {
		return product.Program{}, errors.New("invalid program or step syntax")
	}
	if len(p.Workflows) == 0 || len(p.Workflows) > 32 {
		return product.Program{}, errors.New("expected 1 to 32 nonempty workflows inside program.workflows")
	}
	for k := range p.Workflows {
		if p.Identities[k] == nil {
			return product.Program{}, errors.New("provide a stable identity for each workflow")
		}
	}
	return p, nil
}

func decodeCases(raw json.RawMessage) ([]product.Case, error) {
	var reply struct {
		Cases []product.Case `json:"cases"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&reply); err != nil {
		return nil, errors.New("return only the cases object with documented fields")
	}
	return reply.Cases, nil
}

func gateFeedback(err error) string {
	const base = "Repair the previous draft from source evidence only. "
	for _, v := range []string{"effect differs from examiner expectation", "unexpected effect", "incomplete effects or incorrect receipt"} {
		if strings.Contains(err.Error(), v) {
			return base + "Recheck tool sequence and arguments including internal state reads, approval branches, receipt and authority. Avoid speculative reads."
		}
	}
	return base + "Recheck workflow coverage, missing fields, expression types, conditions and receipts."
}
