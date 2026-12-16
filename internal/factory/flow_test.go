package factory

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type doRequest func(*http.Request) (*http.Response, error)

func (f doRequest) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestHaldenApprovalAndPolicySwitch(t *testing.T) {
	database := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("FACTORY_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := Store{Pool: pool}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	refunds := map[string]int64{}
	approvals := map[string]int64{}
	announced := 0
	properties := map[string][]string{
		"helpdesk_get_ticket": {"ticket_id"}, "helpdesk_reply": {"ticket_id", "text", "idempotency_key"},
		"helpdesk_note": {"ticket_id", "text", "idempotency_key"}, "helpdesk_set_status": {"ticket_id", "status", "idempotency_key"},
		"helpdesk_customer_returns": {"customer", "days"}, "payments_get_order": {"order_id"},
		"teamchat_request_approval": {"idempotency_key", "channel", "subject", "amount"},
		"payments_refund":           {"order_id", "line_id", "amount", "idempotency_key"}, "payments_label": {"order_id", "idempotency_key", "fee"},
	}
	var listed []wire.Tool
	for _, name := range requiredServices {
		fields := map[string]any{}
		for _, property := range properties[name] {
			fields[property] = map[string]any{}
		}
		listed = append(listed, wire.Tool{Name: name, InputSchema: schema(fields, properties[name]...)})
	}
	listed = append(listed,
		wire.Tool{Name: "policy_list", InputSchema: schema(map[string]any{})},
		wire.Tool{Name: "policy_read", InputSchema: schema(map[string]any{"page_id": stringType}, "page_id")},
	)
	client := &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		if req.URL.Host != "simhours.example" {
			return mockResponse(map[string]any{"choices": []any{map[string]any{"message": map[string]string{
				"content": `{"item":"Tent","condition":"unused","intent":"refund"}`,
			}}}}), nil
		}
		var incoming wire.Request
		if err := json.NewDecoder(req.Body).Decode(&incoming); err != nil {
			return nil, err
		}
		var result any
		switch incoming.Method {
		case "initialize":
			result = map[string]string{"protocolVersion": "2025-06-18"}
		case "notifications/initialized":
			return mockResponse(nil), nil
		case "tools/list":
			result = map[string]any{"tools": listed}
		case "tools/call":
			var call wire.Call
			_ = json.Unmarshal(incoming.Params, &call)
			var args map[string]any
			_ = json.Unmarshal(call.Arguments, &args)
			output := map[string]any{}
			switch call.Name {
			case "view":
				output["people"] = []map[string]string{{"id": "rosa"}, {"id": "tomas"}, {"id": "ivy"}, {"id": "sam"}}
			case "ask_person":
				output["answer"] = "Published Halden policy confirmed."
			case "policy_list":
				output["pages"] = []map[string]string{{"page_id": "returns-v1", "title": "Returns policy"}}
			case "policy_read":
				if args["page_id"] != "returns-v1" {
					t.Error("unexpected policy page")
				}
				output["content"] = "Returns policy R1-R12"
			case "mark_build_complete", "report_change_live":
				announced++
			case "helpdesk_get_ticket":
				output = map[string]any{"text": "Unused tent, please refund.", "ticket": map[string]string{"customer_id": "customer-1"}}
			case "payments_get_order":
				price := 42000
				if args["order_id"] == "jacket" {
					price = 18000
				}
				output = map[string]any{"order_id": args["order_id"], "delivered_at": "2026-12-01", "lines": []map[string]any{{"line_id": "line", "name": "Tent", "paid": price, "remaining": price}}}
			case "helpdesk_customer_returns":
				output["count"] = 0
			case "teamchat_request_approval":
				if args["channel"] != "refund-approvals" {
					t.Error("invalid approval channel")
				}
				id := args["subject"].(string)
				approvals[id] = int64(args["amount"].(float64))
				output["approval_id"] = id
			case "payments_refund":
				key := args["idempotency_key"].(string)
				if _, exists := refunds[key]; exists {
					t.Error("repeat refund was dispatched")
				}
				refunds[key] = int64(args["amount"].(float64))
			case "payments_label", "helpdesk_reply", "helpdesk_note", "helpdesk_set_status":
			default:
				t.Errorf("unexpected world call %s", call.Name)
			}
			var payload any = output
			if call.Name != "view" && call.Name != "ask_person" && call.Name != "mark_build_complete" && call.Name != "report_change_live" {
				payload = map[string]any{"tool": call.Name, "status": "ok", "response": output, "replayed": false}
			}
			result = map[string]any{"structuredContent": map[string]any{"ok": true, "data": payload, "error": nil}}
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result}), nil
	})}
	s := &Server{Store: store, WorldHost: "simhours.example", Client: client, PublicURL: "https://factory.example", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Models: []wire.Model{{Provider: "gemini", Name: "fake", Key: "fake", HTTP: client}}}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	initial := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	base := Order{ID: "order-" + suffix, Kind: "new_product", RunID: "run-" + suffix, Client: "Halden Trail", Now: initial, World: World{
		URL: "https://simhours.example/mcp", FactoryToken: "factory", AppToken: "app",
		Secret: "whsec_" + base64.StdEncoding.EncodeToString([]byte("test webhook key")), Expires: time.Now().Add(time.Hour),
	}}
	call := func(name, id string, args any) json.RawMessage {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		result, err := s.call(ctx, id, wire.Call{Name: name, Arguments: raw})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, err = json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	processOrder := func(order Order) {
		t.Helper()
		call("submit_order", order.ID, order)
		for range 2 {
			err := store.Transaction(ctx, func(tx pgx.Tx) error {
				var state OrderState
				stateKey := orderStateKey(order.RunID, order.ID)
				if _, err := get(ctx, tx, "order", stateKey, &state); err != nil {
					return err
				}
				if err := s.advance(ctx, tx, &state); err != nil {
					return err
				}
				return put(ctx, tx, "order", stateKey, state)
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	processOrder(base)
	var built OrderState
	if exists, err := get(ctx, pool, "order", orderStateKey(base.RunID, base.ID), &built); err != nil || !exists || len(built.Evidence) != 5 {
		t.Fatalf("initial release lacks stakeholder evidence: count=%d, err=%v", len(built.Evidence), err)
	}
	delivery := func(id, ticket, order string, at time.Time) Receipt {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"ticket_id": ticket, "order_id": order})
		raw := call("deliver", id, Delivery{ID: id, ProductID: base.ID, Kind: "ticket.created", Now: at, Payload: payload})
		var receipt Receipt
		if err := json.Unmarshal(raw, &receipt); err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	before := delivery("first-"+suffix, "tent", "tent", initial)
	if before.Status != "deferred" || before.Version != "1.0.0" || approvals["tent"] != 41200 || len(refunds) != 0 {
		t.Fatalf("unexpected preapproval: %+v", before)
	}
	approved := event{Type: "approval.decided"}
	approved.Data.ID = "tent"
	approved.Data.Decision = "approved"
	amount := int64(41200)
	approved.Data.Amount = &amount
	body, _ := json.Marshal(approved)
	for i := range 3 {
		message := "approval-" + suffix
		if i == 2 {
			message += "-second-event"
		}
		stamp := strconv.FormatInt(time.Now().Unix()+int64(i), 10)
		mac := hmac.New(sha256.New, []byte("test webhook key"))
		fmt.Fprintf(mac, "%s.%s.", message, stamp)
		mac.Write(body)
		request := httptest.NewRequest(http.MethodPost, "/hooks/"+base.ID, bytes.NewReader(body))
		request.Header.Set("webhook-id", message)
		request.Header.Set("webhook-timestamp", stamp)
		request.Header.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		response := httptest.NewRecorder()
		s.Routes().ServeHTTP(response, request)
		if response.Code != http.StatusAccepted {
			t.Fatalf("webhook response %d", response.Code)
		}
	}
	eventID := key(base.RunID, base.ID, "tent")
	if _, err := pool.Exec(ctx, "UPDATE factory_state SET updated_at=now()-interval '2 seconds' WHERE namespace='event' AND key=$1", eventID); err != nil {
		t.Fatal(err)
	}
	if err := s.nextApproval(ctx); err != nil {
		t.Fatal(err)
	}
	var eventRecord approvalEvent
	if exists, err := get(ctx, pool, "event", eventID, &eventRecord); err != nil || !exists || !eventRecord.Done || eventRecord.Error != "" {
		t.Fatalf("approval event was not completed: %+v, %v", eventRecord, err)
	}
	if len(refunds) != 1 {
		t.Fatalf("refund count is %d", len(refunds))
	}
	change := base
	change.ID, change.ProductID, change.Kind = "change-"+suffix, base.ID, "change"
	change.Now = initial.Add(time.Minute)
	change.Text = "45 days for orders delivered November 15 to December 31, a 10% credit bonus and a $150 approval limit."
	processOrder(change)
	after := delivery("after-"+suffix, "jacket", "jacket", initial.Add(2*time.Minute))
	if after.Status != "deferred" || after.Version != "1.1.0" || approvals["jacket"] != 17200 {
		t.Fatalf("unexpected postchange: %+v", after)
	}
	duplicate := delivery("repeat-"+suffix, "tent", "tent", initial.Add(2*time.Minute))
	if duplicate.Version != "1.0.0" || duplicate.Status != "deferred" || len(refunds) != 1 || announced != 2 {
		t.Fatalf("unexpected duplicate: %+v", duplicate)
	}
	secondRun := base
	secondRun.RunID = "second-run-" + suffix
	secondRun.World.FactoryToken = "factory-second-run"
	secondRun.World.AppToken = "app-second-run"
	processOrder(secondRun)
	secondReceipt := delivery("first-"+suffix, "tent", "tent", initial.Add(3*time.Minute))
	if secondReceipt.Status != "deferred" || secondReceipt.Version != "1.0.0" || announced != 3 {
		t.Fatalf("second run reused first run's state: %+v, releases=%d", secondReceipt, announced)
	}
	var freshPlan plan
	if exists, err := get(ctx, pool, "plan", key(secondRun.RunID, secondRun.ID, "tent"), &freshPlan); err != nil || !exists || freshPlan.Ticket != "tent" {
		t.Fatalf("second run has no independent plan: %+v, %v", freshPlan, err)
	}
}

func mockResponse(body any) *http.Response {
	raw, _ := json.Marshal(body)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(raw)))}
}
