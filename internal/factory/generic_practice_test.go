package factory

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

func TestGenericPracticeUsesActualMintedIDAndAlwaysResets(t *testing.T) {
	resets, effects := 0, 0
	httpClient := &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		var request wire.Request
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
			return nil, err
		}
		var call wire.Call
		_ = json.Unmarshal(request.Params, &call)
		var args map[string]any
		_ = json.Unmarshal(call.Arguments, &args)
		result := map[string]any{"reset": true}
		if call.Name == "practice_reset" {
			resets++
		} else {
			effects++
			if !strings.HasPrefix(args["idempotency_key"].(string), "practice-") {
				t.Fatal("practice effect shared live key")
			}
			switch call.Name {
			case "approval_request":
				result = map[string]any{"approval_id": "native-minted-42"}
			case "notify":
				if args["approval_id"] != "native-minted-42" {
					t.Fatal("did not use actual service ID", args)
				}
				result = map[string]any{"sent": true}
			default:
				t.Fatal("unexpected tool", call.Name)
			}
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": result}}), nil
	})}
	client := &wire.Client{URL: "https://simhours.example/mcp", Token: "factory-only", AllowedHost: "simhours.example", HTTP: httpClient}
	var program product.Program
	if err := json.Unmarshal([]byte(`{"workflows":{"job":[{"id":"ask","tool":"approval_request","args":{}},{"id":"tell","tool":"notify","args":{"approval_id":{"$ref":"steps.ask.approval_id"}}},{"id":"done","return":{"status":"deferred"}}]}}`), &program); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	state := &OrderState{Order: Order{ID: "order", RunID: "synthetic-run", Now: clock}}
	c := product.Case{Name: "minted", Kind: "job", Input: map[string]any{"virtual_now": clock.Format(time.RFC3339)}, Calls: []product.ExpectedCall{{Tool: "approval_request", Args: map[string]any{}, Result: map[string]any{"approval_id": "fixture-id"}}, {Tool: "notify", Args: map[string]any{"approval_id": "fixture-id"}}}, Output: map[string]any{"status": "deferred"}}
	schemas := map[string]map[string]any{"approval_request": schema(map[string]any{"idempotency_key": stringType}), "notify": schema(map[string]any{"approval_id": stringType, "idempotency_key": stringType}, "approval_id")}
	s := &Server{}
	if err := s.practiceSmoke(context.Background(), client, state, program, schemas, []product.Case{c}); err != nil {
		t.Fatal(err)
	}
	if resets != 2 || effects != 2 {
		t.Fatal("practice lifecycle", resets, effects)
	}
	// The expected-call gate must reject a mismatched mutation before sending
	// it, and restore practice state even on this failed release candidate.
	c.Calls[0].Tool = "wrong_tool"
	if err := s.practiceSmoke(context.Background(), client, state, program, schemas, []product.Case{c}); err == nil {
		t.Fatal("unsafe practice candidate passed")
	}
	if resets != 4 || effects != 2 {
		t.Fatal("failed candidate sent effects or missed cleanup", resets, effects)
	}
}

func TestPracticeDiscoverySkipsUnverifiedSearchAndKeepsOptionalFailuresNonfatal(t *testing.T) {
	client := &wire.Client{URL: "https://fixture.example/mcp", AllowedHost: "fixture.example", Token: "fixture",
		HTTP: &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
			var rpc wire.Request
			var call wire.Call
			if json.NewDecoder(req.Body).Decode(&rpc) != nil || json.Unmarshal(rpc.Params, &call) != nil {
				t.Fatal("unexpected request envelope")
			}
			if call.Name != "kitchen_get_cutoffs" || string(call.Arguments) != "{}" {
				t.Fatalf("unexpected optional practice call: %s %s", call.Name, call.Arguments)
			}
			return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"isError": true}}), nil
		})}}
	var schemas map[string]map[string]any
	// Search schemas match the existing Larkspur run tools/list response.
	// The cutoff response is synthetic.
	if err := json.Unmarshal([]byte(`{
		"helpdesk_search":{"type":"object","properties":{"query":{"type":"string","minLength":1,"maxLength":200}},"required":["query"],"additionalProperties":false},
		"orders_search":{"type":"object","properties":{"customer":{"type":"string","minLength":1,"maxLength":200}},"required":["customer"],"additionalProperties":false},
		"kitchen_get_cutoffs":{"type":"object","properties":{}}
	}`), &schemas); err != nil {
		t.Fatal(err)
	}
	observed, err := observePractice(context.Background(), client, schemas)
	if err != nil {
		t.Fatal(err)
	}
	missing, ok := observed["unavailable"].(map[string]string)
	if !ok || len(missing) != 3 || missing["kitchen_get_cutoffs"] != "optional practice read failed" ||
		missing["helpdesk_search"] != "skipped: no verified practice search query" {
		t.Fatalf("missing observations not reported: %+v", observed)
	}
	if _, ok := observed["kitchen_get_cutoffs"]; ok {
		t.Fatal("tool error was recorded as an observation")
	}
}

func TestPracticeDiscoveryChecksEmptyObjectAgainstSchema(t *testing.T) {
	for _, tc := range []struct {
		schema string
		want   bool
	}{
		{`{"type":"object","properties":{},"required":[]}`, true},
		{`{"type":"object","required":["date"]}`, false},
		{`{"type":"object","minProperties":1}`, false},
		{`{"type":"object","oneOf":[{"required":["query"]}]}`, false},
		{`{"required":[]}`, false},
	} {
		var schema map[string]any
		if err := json.Unmarshal([]byte(tc.schema), &schema); err != nil {
			t.Fatal(err)
		}
		if got := supportsEmptyPracticeArgs(schema); got != tc.want {
			t.Errorf("supportsEmptyPracticeArgs(%s) = %v, want %v", tc.schema, got, tc.want)
		}
	}
}
