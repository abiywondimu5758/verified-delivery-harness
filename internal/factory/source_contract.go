package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
)

// The contract contains only recorded, authoritative source material. The
// model may quote it, but cannot add a new source of authority.
type sourceContract struct {
	Kinds   []string          `json:"kinds"`
	Sources map[string]string `json:"sources"`
}

func (contract sourceContract) keys() []string {
	keys := make([]string, 0, len(contract.Sources))
	for key := range contract.Sources {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func makeSourceContract(view map[string]any, evidence map[string]json.RawMessage, order Order, previous Product) sourceContract {
	contract := sourceContract{Kinds: deliveryKinds(view, order, previous), Sources: map[string]string{}}
	if scenario, ok := view["scenario"].(map[string]any); ok {
		if brief, ok := scenario["instruction_md"].(string); ok && brief != "" {
			contract.Sources["scenario"] = brief
		}
	}
	if brief, ok := view["brief"].(string); ok && brief != "" {
		contract.Sources["view.brief"] = brief
	}
	if order.Text != "" {
		contract.Sources["request"] = order.Text
	}
	for key, raw := range evidence {
		if strings.HasPrefix(key, "interview:") || strings.HasPrefix(key, "policy:") {
			contract.Sources[key] = string(raw)
		}
	}
	return contract
}

func validateCaseEvidence(cases []product.Case, contract sourceContract) error {
	if len(contract.Sources) == 0 {
		return errors.New("no authoritative sources for examiner cases")
	}
	keys := contract.keys()
	for _, c := range cases {
		if len(c.Evidence) == 0 {
			return fmt.Errorf("examiner case %s needs an exact source excerpt", c.Name)
		}
		for _, citation := range c.Evidence {
			valid := false
			if len(citation) >= 12 && len(citation) <= 500 {
				for _, key := range keys {
					if strings.Contains(contract.Sources[key], citation) {
						valid = true
						break
					}
				}
			}
			if !valid {
				return fmt.Errorf("examiner case %s quotes no exact authoritative source", c.Name)
			}
		}
	}
	return nil
}
