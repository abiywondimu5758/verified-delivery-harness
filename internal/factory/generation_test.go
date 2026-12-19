package factory

import (
	"context"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
)

func TestGenericExamPreflight(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	defs := map[string]map[string]any{"send": schema(map[string]any{"id": stringType, "idempotency_key": stringType}, "id", "idempotency_key")}
	for _, scenario := range []string{"valid", "few", "many", "duplicate", "blank", "input", "status", "unknown", "argument", "missing", "injected", "clock", "only-webhooks"} {
		t.Run(scenario, func(t *testing.T) {
			cases := []product.Case{}
			for _, name := range []string{"a", "b", "c"} {
				cases = append(cases, product.Case{Name: name, Kind: "schedule.daily", Input: map[string]any{"virtual_now": now.Format(time.RFC3339)}, Calls: []product.ExpectedCall{{Tool: "send", Args: map[string]any{"id": name}}}, Output: map[string]any{"status": "handled"}})
			}
			switch scenario {
			case "few":
				cases = cases[:2]
			case "many":
				cases = make([]product.Case, 41)
			case "duplicate":
				cases[1].Name = " a "
			case "blank":
				cases[1].Kind = " "
			case "input":
				cases[1].Input = nil
			case "status":
				cases[1].Output = nil
			case "unknown":
				cases[1].Calls[0].Tool = "fake"
			case "argument":
				cases[1].Calls[0].Args["extra"] = 1
			case "missing":
				cases[1].Calls[0].Args = map[string]any{}
			case "injected":
				cases[1].Calls[0].Args["idempotency_key"] = "override"
			case "clock":
				for i := range cases {
					cases[i].Input["virtual_now"] = "2026-12-17T00:00:00Z"
				}
			case "only-webhooks":
				for i := range cases {
					cases[i].Kind = "webhook.ticket.created"
				}
			}
			if err := validateExam(cases, defs, true, now); (err == nil) != (scenario == "valid") {
				t.Fatal(scenario, err)
			}
		})
	}
	if _, err := decodeCases([]byte(`{"cases":[],"mold_hash":"untrusted"}`)); err == nil {
		t.Fatal("accepted model-provided metadata")
	}
}

func TestGenericBuilderEnvelope(t *testing.T) {
	const bare = `{"workflows":{"job":[{"id":"end","return":{"status":"handled"}}]},"identities":{"job":{"$ref":"input.payload.id"}}}`
	for _, raw := range []string{bare, `{"program":` + bare + `}`} {
		p, err := decodeProgram([]byte(raw))
		if err != nil || p.Validate(nil) != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{`null`, `{}`, `{"program":null}`, `{"program":{"workflows":{}}}`, `{"workflows":{"job":[]}}`, `{"program":` + bare + `,"extra":true}`, `{"program":{"workflows":null}}`, `{"program":{"workflows":{"job":[{"bad":1}]}}}`} {
		if _, err := decodeProgram([]byte(raw)); err == nil {
			t.Fatal("invalid response accepted", raw)
		}
	}
}

func TestGenericRejectsAmbiguousJSON(t *testing.T) {
	for _, raw := range []string{
		`{"program":{"workflows":{},"workflows":{"job":[]},"identities":{}}}`,
		`{"program":{},"program":{}}`,
	} {
		if _, err := decodeProgram([]byte(raw)); err == nil {
			t.Fatal("duplicate JSON accepted")
		}
	}
	if _, err := decodeCases([]byte(`{"cases":[],"cases":[]}`)); err == nil {
		t.Fatal("duplicate examiner fields accepted")
	}
	if _, err := decodeCases([]byte(`{"cases":[]} {"cases":[]}`)); err == nil {
		t.Fatal("multiple examiner objects accepted")
	}
}

func TestGenericIncompleteViewCanRefresh(t *testing.T) {
	state := OrderState{DiscoveryView: []byte(`{"progress":"waiting"}`)}
	server := Server{}
	if err := server.discoverGeneric(context.Background(), nil, &state, nil, Product{}, nil); err == nil {
		t.Fatal("missing stakeholders accepted")
	}
	if state.DiscoveryView != nil {
		t.Fatal("incomplete view permanently cached")
	}
}
