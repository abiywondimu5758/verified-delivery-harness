package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGeneratedNativeApprovalWaitsForPlanAndPinsVersion(t *testing.T) {
	database := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("FACTORY_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := &Server{Store: Store{Pool: pool}, WorldHost: "simhours.example", GeneratedProducts: true}
	if err := s.Store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	count := 0
	s.Client = &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		var r wire.Request
		_ = json.NewDecoder(req.Body).Decode(&r)
		if r.Method == "initialize" {
			return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"protocolVersion": "2025-06-18"}}), nil
		}
		if r.Method == "notifications/initialized" {
			return mockResponse(map[string]any{}), nil
		}
		var call wire.Call
		_ = json.Unmarshal(r.Params, &call)
		if call.Name != "pay" {
			t.Fatal("unexpected tool", call.Name)
		}
		var args map[string]any
		_ = json.Unmarshal(call.Arguments, &args)
		if args["amount"] != float64(100) {
			t.Fatal("approval used changed policy amount", args)
		}
		count++
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": map[string]any{"payment_id": "p1"}}}), nil
	})}
	var program product.Program
	if err := json.Unmarshal([]byte(`{"identities":{"webhook.approval.decided":{"$ref":"input.payload.approval_id"}},"workflows":{"webhook.approval.decided":[{"id":"pay","tool":"pay","args":{"amount":100}},{"id":"done","return":{"status":"handled"}}]}}`), &program); err != nil {
		t.Fatal(err)
	}
	program.Identities["ticket.created"] = map[string]any{"$ref": "input.payload.ticket_id"}
	program.Workflows["ticket.created"] = []product.Step{
		{ID: "save", Tool: "factory_state_put", Args: map[string]any{"key": "a1", "value": map[string]any{"amount": float64(100), "approved_tools": []any{"pay"}, "rejected_tools": []any{}}}},
		{ID: "wait", Return: map[string]any{"status": "deferred"}},
	}
	program.Workflows["webhook.approval.decided"] = []product.Step{
		{ID: "plan", Tool: "factory_state_get", Args: map[string]any{"key": map[string]any{"$ref": "input.payload.approval_id"}}},
		{ID: "pay", Tool: "pay", Args: map[string]any{"amount": map[string]any{"$ref": "steps.plan.value.amount"}}},
		{ID: "done", Return: map[string]any{"status": "handled"}},
	}
	run := fmt.Sprintf("native-event-%d", time.Now().UnixNano())
	pid := "product-" + run
	p := Product{RunID: run, Version: "1.0.0", World: World{URL: "https://simhours.example/mcp", AppToken: "fixture", Expires: time.Now().Add(time.Hour)}, Generated: &generatedProduct{Program: program, ProductID: pid, Schemas: map[string]map[string]any{"pay": schema(map[string]any{"amount": map[string]any{"type": "number"}, "idempotency_key": stringType}, "amount", "idempotency_key")}}}
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		if err := putProduct(ctx, tx, pid, p); err != nil {
			return err
		}
		return put(ctx, tx, "artifact", key(run, pid, p.Version), p.Generated)
	}); err != nil {
		t.Fatal(err)
	}
	item := relay.Item{Kind: "webhook", RunID: run, WebhookID: "w1", MessageID: "m1", Type: "approval.decided", Body: json.RawMessage(`{"type":"approval.decided","timestamp":"2099-01-01T00:00:00Z","data":{"approval_id":"a1","amount":100,"decision":"approved"}}`)}
	if _, err := s.HandleRelay(ctx, item); err != nil {
		t.Fatal(err)
	}
	item, err = relay.NormalizeWebhook(item)
	if err != nil {
		t.Fatal(err)
	}
	item.ProductID = pid
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return s.applyGeneratedEvent(ctx, tx, item) }); !errors.Is(err, errInFlight) {
		t.Fatal("early event did not wait for its plan", err)
	}
	if count != 0 {
		t.Fatal("early event caused effect")
	}
	// Persist an original decision context, then install a different live app.
	originTime := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	args, _ := json.Marshal(Delivery{ID: "initial-ticket", ProductID: pid, Kind: "ticket.created", Now: originTime, Payload: json.RawMessage(`{"ticket_id":"t1"}`)})
	if _, err := s.call(ctx, "initial-message", wire.Call{Name: "deliver", Arguments: args}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		bytes, _ := json.Marshal(p.Generated)
		var replacement generatedProduct
		_ = json.Unmarshal(bytes, &replacement)
		replacement.Program.Workflows["webhook.approval.decided"][1].Args["amount"] = float64(300)
		p.Generated = &replacement
		p.Version = "1.1.0"
		return putProduct(ctx, tx, pid, p)
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		item.WebhookID = fmt.Sprintf("w%d", i+1)
		if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return s.applyGeneratedEvent(ctx, tx, item) }); err != nil {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatal("duplicate approval paid twice", count)
	}
	for _, test := range []struct {
		id, decision string
		amount       int
	}{{"denied", "rejected", 100}, {"mismatch", "approved", 101}} {
		if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error {
			return put(ctx, tx, "product-data", key(run, pid, test.id), map[string]any{"Value": map[string]any{"amount": 100, "approved_tools": []string{"pay"}, "rejected_tools": []string{}}, "VirtualNow": originTime, "Version": "1.0.0"})
		}); err != nil {
			t.Fatal(err)
		}
		item.WebhookID = test.id
		item.Data, _ = json.Marshal(map[string]any{"approval_id": test.id, "decision": test.decision, "amount": test.amount})
		if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return s.applyGeneratedEvent(ctx, tx, item) }); err == nil {
			t.Fatal("unsafe approval was accepted", test.id)
		}
	}
	if count != 1 {
		t.Fatal("rejected or mismatched approval moved money", count)
	}
	queueKey := key(run, pid, "w1")
	if _, err := pool.Exec(ctx, `UPDATE factory_state SET updated_at=now()-interval '1 year' WHERE namespace='generated-event' AND key=$1`, queueKey); err != nil {
		t.Fatal(err)
	}
	if err := s.nextGeneratedEvent(ctx); err != nil {
		t.Fatal(err)
	}
	var queued generatedEvent
	if found, err := get(ctx, pool, "generated-event", queueKey, &queued); err != nil || !found || !queued.Done || queued.Error != "" {
		t.Fatal("durable queue did not drain", queued, err)
	}
	if count != 1 {
		t.Fatal("queue replay repeated payment")
	}
	var receipt Receipt
	found, err := get(ctx, pool, "logical-delivery", key(run, pid, "webhook.approval.decided", "a1"), &receipt)
	if err != nil || !found || receipt.Version != "1.0.0" {
		t.Fatal("source version not retained", receipt, err)
	}
	// Remove only this fixture's queued event so unrelated worker tests cannot consume it.
	if _, err := pool.Exec(ctx, `DELETE FROM factory_state WHERE namespace='generated-event' AND key=$1`, key(run, pid, "w1")); err != nil {
		t.Fatal(err)
	}
}
