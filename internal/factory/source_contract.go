package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
		if strings.HasPrefix(key, "interview:") {
			var interview struct {
				Answer json.RawMessage `json:"answer"`
			}
			if json.Unmarshal(raw, &interview) == nil && len(interview.Answer) > 0 {
				contract.Sources[key] = string(interview.Answer)
			}
		} else if strings.HasPrefix(key, "policy:") {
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

func validateRequirements(exam examination, contract sourceContract) error {
	if len(exam.Requirements) == 0 || len(exam.Requirements) > 40 {
		return errors.New("examiner needs 1 to 40 source-backed requirements")
	}
	byID := map[string]requirement{}
	for _, requirement := range exam.Requirements {
		if requirement.ID == "" || len(requirement.ID) > 80 || requirement.Kind == "" || requirement.Source == "" || len(requirement.Source) > 500 {
			return errors.New("requirement needs bounded id, kind and source")
		}
		if _, exists := byID[requirement.ID]; exists {
			return errors.New("duplicate requirement id")
		}
		if len(contract.Kinds) > 0 && !slices.Contains(contract.Kinds, requirement.Kind) {
			return errors.New("requirement uses an undocumented delivery kind")
		}
		if requirement.Status != "handled" && requirement.Status != "deferred" && requirement.Status != "rejected" {
			return errors.New("requirement needs a valid receipt status")
		}
		found := false
		if len(requirement.Source) >= 12 {
			for _, value := range contract.Sources {
				if strings.Contains(value, requirement.Source) {
					found = true
					break
				}
			}
		}
		if !found {
			return fmt.Errorf("requirement %s cites no exact authoritative source", requirement.ID)
		}
		byID[requirement.ID] = requirement
	}
	used := map[string]bool{}
	for _, c := range exam.Cases {
		requirement, ok := byID[c.Requirement]
		if !ok {
			return fmt.Errorf("examiner case %s references no validated requirement", c.Name)
		}
		if requirement.Kind != c.Kind || requirement.Status != c.Output["status"] || len(requirement.Tools) != len(c.Calls) {
			return fmt.Errorf("examiner case %s contradicts its requirement", c.Name)
		}
		for i, call := range c.Calls {
			if requirement.Tools[i] != call.Tool {
				return fmt.Errorf("examiner case %s contradicts required tool sequence", c.Name)
			}
		}
		used[c.Requirement] = true
	}
	for id := range byID {
		if !used[id] {
			return fmt.Errorf("requirement %s has no examiner case", id)
		}
	}
	return nil
}
