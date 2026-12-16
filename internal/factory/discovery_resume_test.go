package factory

import (
	"context"
	"encoding/json"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"net/http"
	"strings"
	"testing"
)

func TestDiscoveryResumesCompletedQuestions(t *testing.T) {
	calls := map[string]int{}
	failed := false
	client := &wire.Client{URL: "https://simhours.example/mcp", AllowedHost: "simhours.example", HTTP: &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		var incoming wire.Request
		if err := json.NewDecoder(req.Body).Decode(&incoming); err != nil {
			return nil, err
		}
		var call wire.Call
		_ = json.Unmarshal(incoming.Params, &call)
		var args map[string]string
		_ = json.Unmarshal(call.Arguments, &args)
		var result any
		switch call.Name {
		case "view":
			result = map[string]any{"people": []map[string]any{{"id": "guest", "suggested_questions": []string{"first", "second"}}}}
		case "ask_person":
			q := args["question"]
			calls[q]++
			if q == "second" && !failed {
				failed = true
				return nil, context.DeadlineExceeded
			}
			result = map[string]string{"reply": "Specific policy answer"}
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": result}}), nil
	})}}
	evidence, err := discover(context.Background(), client, true, nil)
	if err == nil || len(evidence["guest"]) == 0 {
		t.Fatal("partial interview was lost", err)
	}
	_, err = discover(context.Background(), client, true, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if calls["first"] != 1 || calls["second"] != 2 {
		t.Fatalf("questions repeated: %v", calls)
	}
}

func TestDiscoveryDoesNotDropLaterPolicyQuestions(t *testing.T) {
	asked := map[string]bool{}
	client := &wire.Client{URL: "https://simhours.example/mcp", AllowedHost: "simhours.example", HTTP: &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		var incoming wire.Request
		_ = json.NewDecoder(req.Body).Decode(&incoming)
		var call wire.Call
		_ = json.Unmarshal(incoming.Params, &call)
		var args map[string]string
		_ = json.Unmarshal(call.Arguments, &args)
		var result any = map[string]string{"reply": "The requested policy is confirmed."}
		if call.Name == "view" {
			result = map[string]any{"people": []map[string]string{{"id": "ivy"}, {"id": "tomas"}, {"id": "rosa"}, {"id": "sam"}}}
		} else {
			asked[args["question"]] = true
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": result}}), nil
	})}}
	evidence, err := discover(context.Background(), client, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, topic := range []string{"R1 ", "R2", "R3 ", "R4 ", "R5 ", "R6 ", "R7 ", "R8 ", "R9 ", "R12 ", "approval", "duplicate", "replies", "success"} {
		found := false
		for q := range asked {
			if strings.Contains(q, topic) {
				found = true
			}
		}
		if !found {
			t.Errorf("discovery omitted topic %s", topic)
		}
	}
	before := len(asked)
	_, err = discover(context.Background(), client, true, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != before {
		t.Fatal("resume added unexpected questions")
	}
}

func TestUnansweredInterviewContinuesAndIsCheckpointed(t *testing.T) {
	calls := 0
	client := &wire.Client{URL: "https://simhours.example/mcp", AllowedHost: "simhours.example", HTTP: &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		var incoming wire.Request
		_ = json.NewDecoder(req.Body).Decode(&incoming)
		var call wire.Call
		_ = json.Unmarshal(incoming.Params, &call)
		var result any
		if call.Name == "view" {
			result = map[string]any{"people": []map[string]any{{"id": "guest", "suggested_questions": []string{"unanswerable", "next question"}}}}
		} else {
			calls++
			result = map[string]string{"reply": "Ask me about success or what comes to a person."}
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": result}}), nil
	})}}
	evidence, err := discover(context.Background(), client, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("did not continue to second question: %d", calls)
	}
	if !strings.Contains(string(evidence["guest"]), `"unresolved":true`) {
		t.Fatal("unresolved answer not recorded")
	}
	_, err = discover(context.Background(), client, true, evidence)
	if err != nil || calls != 4 {
		t.Fatalf("retried unresolved interview: %v calls=%d", err, calls)
	}
}

func TestGenericInterviewFollowup(t *testing.T) {
	if relevantInterviewAnswer("What is the R12 kit part refund formula?", json.RawMessage(`{"reply":"R6 Cap. Never exceed the amount paid."}`)) {
		t.Fatal("wrong-clause answer accepted")
	}
	if !genericInterviewAnswer(json.RawMessage(`{"reply":"Ask me about our systems, errors, approvals or retries."}`)) {
		t.Fatal("generic response accepted")
	}
	if genericInterviewAnswer(json.RawMessage(`{"reply":"R12 kits use proportional list prices."}`)) {
		t.Fatal("substantive response rejected")
	}
	if !strings.Contains(focusedFollowup("What is the R12 kit part refund formula?"), "R12 only") {
		t.Fatal("followup lost its topic")
	}
}

func TestServiceUnavailableRetryKeepsIdempotencyKey(t *testing.T) {
	attempts := 0
	client := &wire.Client{URL: "https://simhours.example/mcp", AllowedHost: "simhours.example", HTTP: &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		var incoming wire.Request
		_ = json.NewDecoder(req.Body).Decode(&incoming)
		var call wire.Call
		_ = json.Unmarshal(incoming.Params, &call)
		var args map[string]string
		_ = json.Unmarshal(call.Arguments, &args)
		if args["idempotency_key"] != "unchanged" {
			t.Error("idempotency key changed")
		}
		attempts++
		status := "ok"
		response := map[string]string{}
		if attempts == 1 {
			status = "error"
			response["error"] = "service_unavailable"
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": map[string]any{"ok": true, "data": map[string]any{"tool": "helpdesk_reply", "status": status, "response": response}}}}), nil
	})}}
	svc := services{client: client, schemas: map[string]map[string]any{"helpdesk_reply": schema(map[string]any{"idempotency_key": stringType}, "idempotency_key")}}
	if err := svc.call(context.Background(), "helpdesk_reply", arguments{"idempotency_key": "unchanged"}, nil); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("attempts=%d", attempts)
	}
}
