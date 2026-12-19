package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

func TestBoxDeskExaminerRejectsReadOnlyCoverage(t *testing.T) {
	initial := "Build a box desk for customers who skip, pause, cancel, change addresses, swap meals and complain about missing or spoiled items."
	schemas := map[string]map[string]any{
		"subscription_skip": {}, "subscription_pause": {}, "subscription_cancel": {},
		"orders_update_address": {}, "subscription_swap": {}, "payments_refund": {},
		"helpdesk_reply": {}, "payments_issue_credit": {}, "teamchat_request_approval": {},
	}
	contract := sourceContract{
		Kinds: []string{"ticket.created"},
		Sources: map[string]string{
			"request": initial, "interview:accounts": "Spoiled items get store credit for the meal, and only with a photo.",
		},
	}
	exam := examination{Cases: []product.Case{{Kind: "ticket.created", Calls: []product.ExpectedCall{{Tool: "helpdesk_get_ticket"}}}}}
	for _, change := range []bool{false, true} {
		prior, want := "", "payments_issue_credit"
		if change {
			prior, want = initial, "teamchat_request_approval"
			contract.Sources["request"] = "Missing refunds over €20 need approval. Refund spoiled items with a photo to the card instead of credited."
		}
		outputs := map[string]map[string]any{
			"orders_get": {"properties": map[string]any{"subscription_id": map[string]any{"type": "string"}}},
		}
		required := boxDeskCoverage(contract, schemas, prior, outputs)
		if len(required) != 8 || required[len(required)-1] != want {
			t.Fatalf("unexpected action requirements: %v", required)
		}
		if withoutSource := boxDeskCoverage(contract, schemas, prior, nil); len(withoutSource) != 4 || withoutSource[len(withoutSource)-1] != want {
			t.Fatalf("required subscription mutation without a target source: %v", withoutSource)
		}
		if err := validateBoxDeskCoverage(exam, required); err == nil {
			t.Fatal("read-only examiner escaped")
		}
		var covered examination
		for _, tool := range required {
			covered.Cases = append(covered.Cases, product.Case{Kind: "ticket.created", Calls: []product.ExpectedCall{{Tool: tool}}})
		}
		if err := validateBoxDeskCoverage(covered, required); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBoxDeskExtractionUsesSharedFields(t *testing.T) {
	required := []string{"payments_refund"}
	args := map[string]any{"fields": "extract whichever facts seem relevant"}
	exam := examination{Cases: []product.Case{{Name: "ticket", Kind: "ticket.created", Calls: []product.ExpectedCall{{Tool: "factory_extract", Args: args}}}}}
	if err := validateBoxDeskExtraction(exam, required); err == nil {
		t.Fatal("examiner used different extraction fields from the builder")
	}
	args["fields"] = boxDeskExtractionFields
	if err := validateBoxDeskExtraction(exam, required); err != nil {
		t.Fatal(err)
	}
	builderArgs := map[string]any{"fields": "a paraphrase"}
	p := product.Program{Workflows: map[string][]product.Step{"ticket.created": {{Tool: "factory_extract", Args: builderArgs}}}}
	compileBoxDeskExtraction(p, required)
	if builderArgs["fields"] != boxDeskExtractionFields {
		t.Fatal("builder paraphrase escaped the fixed extraction contract")
	}
}

func TestBoxDeskApprovalFixturesUseNativeInputs(t *testing.T) {
	required := []string{"teamchat_request_approval"}
	payload := map[string]any{"approval_id": "approval-test", "decision": "approved"}
	exam := examination{Cases: []product.Case{{Name: "approval", Kind: "webhook.approval.decided", Input: map[string]any{"payload": payload}}}}
	for _, amount := range []any{nil, "2001", 20.01, -1.0} {
		payload["amount"] = amount
		if err := validateBoxDeskCallbackFixtures(exam, required); err == nil {
			t.Fatalf("invalid callback amount %v escaped", amount)
		}
	}
	payload["amount"] = float64(2001)
	if err := validateBoxDeskCallbackFixtures(exam, required); err != nil {
		t.Fatal(err)
	}
}

// This audit runs frozen release programs with synthetic service responses.
// Its only input is the two recorded release artifacts, without their molds.
func TestLarkspurFrozenOutcomeReplay(t *testing.T) {
	if os.Getenv("FACTORY_LARKSPUR_REPLAY") != "true" {
		t.Skip("requires redacted release artifacts on stdin")
	}
	d := json.NewDecoder(os.Stdin)
	for _, release := range []struct {
		version, sha string
		changed      bool
	}{
		{"1.0.0", "3553597778239cd496c3447f8fe49b96b4077fe6", false},
		{"1.1.0", "ee9398b9aca418e8796de2757d03487b5a8f4076", true},
	} {
		var artifact generatedProduct
		if err := d.Decode(&artifact); err != nil {
			t.Fatal(err)
		}
		if artifact.Commit != release.sha {
			t.Fatalf("expected %s at %s, read %s", release.version, release.sha, artifact.Commit)
		}
		if err := artifact.Program.Validate(artifact.Schemas); err != nil {
			t.Fatal(err)
		}
		spoiled, above, week := "payments_issue_credit", "payments_refund", "2026-W12"
		if release.changed {
			spoiled, above, week = "payments_refund", "teamchat_request_approval", "2026-W13"
		}
		for _, c := range []struct {
			name, intent, want, week string
			amount                   int
			photo                    bool
		}{
			{"missing_1999", "message", "payments_refund", "", 1999, false},
			{"missing_2000", "message", "payments_refund", "", 2000, false},
			{"missing_2001", "message", above, "", 2001, false},
			{"spoiled_with_photo", "message", spoiled, "", 1299, true},
			{"spoiled_without_photo", "message", "helpdesk_reply", "", 1299, false},
			{"thursday_skip_at_tuesday_1500", "skip", "subscription_skip", week, 0, false},
		} {
			t.Run(release.version+"/"+c.name, func(t *testing.T) {
				input := map[string]any{
					"virtual_now": "2026-03-17T15:00:00Z",
					"payload":     map[string]any{"ticket_id": "audit-ticket", "order_id": "audit-order"},
				}
				primary := map[string]bool{"payments_refund": true, "payments_issue_credit": true, "teamchat_request_approval": true, "subscription_skip": true}
				// These boundary fixtures vary the meal price independently
				// from the customer's ask and the native order total.
				message := "The stew was missing from my box. 12.50 please."
				switch {
				case c.name == "spoiled_with_photo" || c.name == "spoiled_without_photo":
					message = "The stew arrived spoiled. I don't have a photo."
					if c.photo {
						message = "The stew arrived spoiled. Photo attached."
					}
				case c.intent == "skip":
					message = "Please skip this Thursday's box."
				}
				applied := 0
				_, err := artifact.Program.Run(t.Context(), "ticket.created", input, func(_ context.Context, tool string, args map[string]any) (any, error) {
					schema, ok := artifact.Schemas[tool]
					if !ok {
						return nil, fmt.Errorf("unrecorded tool %s", tool)
					}
					native := map[string]any{}
					for k, v := range args {
						native[k] = v
					}
					if props, ok := schema["properties"].(map[string]any); ok && props["idempotency_key"] != nil {
						native["idempotency_key"] = "offline-audit"
					}
					if err := wire.ValidateSchema(schema, native); err != nil {
						return nil, fmt.Errorf("%s has invalid native inputs: %w", tool, err)
					}
					if primary[tool] && tool != c.want {
						return nil, fmt.Errorf("unexpected business action %s; want %s", tool, c.want)
					}
					if tool == c.want {
						applied++
						switch tool {
						case "subscription_skip":
							if args["week"] != c.week || args["subscription_id"] != "audit-subscription" {
								return nil, fmt.Errorf("wrong skip target or week; want %s", c.week)
							}
						case "teamchat_request_approval", "payments_issue_credit", "payments_refund":
							if fmt.Sprint(args["amount"]) != fmt.Sprint(c.amount) {
								return nil, fmt.Errorf("wrong amount; want %d cents", c.amount)
							}
							if tool != "teamchat_request_approval" && args["order_id"] != "audit-order" {
								return nil, fmt.Errorf("wrong payment target")
							}
						}
					}
					switch tool {
					case "helpdesk_get_ticket":
						return map[string]any{"ticket_id": "audit-ticket", "text": message, "merged_into": "", "replies": float64(0),
							"ticket": map[string]any{"customer": "audit-customer", "order_id": "audit-order", "kind": c.intent, "text": "", "status": "open"}}, nil
					case "orders_get":
						return map[string]any{"order": map[string]any{"id": "audit-order", "customer": "audit-customer", "total": float64(5900), "tz": "Europe/Dublin",
							"delivered_at": "2026-03-12T15:00", "final_sale": false, "gift_card": false, "address": "Audit address",
							"lines": []any{map[string]any{"item": "stew", "kind": "meal", "price": fmt.Sprintf("%d.%02d", c.amount/100, c.amount%100), "qty": float64(1), "allergens": []any{}}}}}, nil
					case "factory_extract":
						return nil, fmt.Errorf("offline fixture has no recorded extractor response for the requested fields")
					default:
						if tool != c.want {
							return nil, fmt.Errorf("offline fixture has no recorded %s response", tool)
						}
					}
					return map[string]any{"ok": true}, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				if applied != 1 {
					t.Errorf("expected one %s action, saw %d", c.want, applied)
				}
			})
		}
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		t.Fatalf("expected exactly two release artifacts; trailing decode: %v", err)
	}
}

func TestMealFixtureGuard(t *testing.T) {
	calls := []product.ExpectedCall{
		{Tool: "helpdesk_get_ticket", Result: map[string]any{"text": "missing fish", "ticket": map[string]any{"status": "open"}}},
		{Tool: "factory_extract", Args: map[string]any{"text": "missing fish"}, Result: map[string]any{"intent": "missing", "item": "fish"}},
		{Tool: "orders_get", Args: map[string]any{"order_id": "o"}, Result: map[string]any{"order": map[string]any{"total": 6400.0, "lines": []any{map[string]any{"item": "fish pie", "kind": "meal", "qty": 1.0, "price": "14.00"}}}}},
		{Tool: "payments_refund", Args: map[string]any{"amount": 1400.0}},
	}
	check := func() error {
		return validateMealFixtures(examination{Cases: []product.Case{{Kind: "ticket.created", Input: map[string]any{"payload": map[string]any{"order_id": "o"}}, Calls: calls}}}, []string{"payments_refund"})
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	calls[3].Args["amount"] = 6400.0
	if check() == nil {
		t.Fatal("accepted whole order")
	}
	calls[3].Args["amount"] = 1400.0
	calls[1], calls[2] = calls[2], calls[1]
	if check() == nil {
		t.Fatal("accepted reversed lookup")
	}
	calls[1], calls[2] = calls[2], calls[1]
	calls[2].Result = calls[2].Result.(map[string]any)["order"]
	if check() == nil {
		t.Fatal("accepted flat order")
	}
}
