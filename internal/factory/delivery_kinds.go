package factory

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
)

// Read the scenario author's brief, never customer messages, private exams or
// generated drafts. The Week 2 contract defines ticket.created, named schedule
// jobs and the two native webhook types. The relay envelope is not a workflow.
var documentedKind = regexp.MustCompile("\x60(ticket\\.created|schedule\\.[a-zA-Z0-9_-]+|approval\\.decided|refund\\.settled)\x60")

func callbackKind(event string) string { return "webhook." + event }

func deliveryKinds(view map[string]any, order Order, previous Product) []string {
	scenario, _ := view["scenario"].(map[string]any)
	brief, _ := scenario["instruction_md"].(string)
	text := brief + "\n" + order.Text
	var kinds []string
	for _, m := range documentedKind.FindAllStringSubmatch(text, -1) {
		k := m[1]
		if k == "approval.decided" || k == "refund.settled" {
			k = callbackKind(k)
		}
		kinds = append(kinds, k)
	}
	for _, sentence := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r == '.' || r == '\n' }) {
		if strings.Contains(sentence, "webhooks") {
			if strings.Contains(sentence, "approval decisions") {
				kinds = append(kinds, callbackKind("approval.decided"))
			}
			if strings.Contains(sentence, "refund settlements") {
				kinds = append(kinds, callbackKind("refund.settled"))
			}
		}
	}
	if len(kinds) > 0 && previous.Generated != nil {
		for k := range previous.Generated.Program.Workflows {
			kinds = append(kinds, k)
		}
	}
	slices.Sort(kinds)
	return slices.Compact(kinds)
}

func validateExamKinds(cases []product.Case, kinds []string) error {
	seen := map[string]bool{}
	for _, c := range cases {
		if c.Kind == "webhook" {
			return errors.New("webhook is a transport category; use the exact workflow key from the delivery contract")
		}
		if len(kinds) > 0 && !slices.Contains(kinds, c.Kind) {
			return fmt.Errorf("use only the exact delivery kinds %v", kinds)
		}
		seen[c.Kind] = true
	}
	for _, k := range kinds {
		if !seen[k] {
			return fmt.Errorf("include a separate case for required delivery kind %s", k)
		}
	}
	return nil
}

func validateProgramKinds(p product.Program, kinds []string) error {
	for _, k := range kinds {
		if len(p.Workflows[k]) == 0 || p.Identities[k] == nil {
			return fmt.Errorf("supply both workflow and identity for required delivery kind %s", k)
		}
	}
	if len(kinds) > 0 && (len(p.Workflows) != len(kinds) || len(p.Identities) != len(kinds)) {
		return fmt.Errorf("use exactly these workflow and identity keys: %v", kinds)
	}
	return nil
}
