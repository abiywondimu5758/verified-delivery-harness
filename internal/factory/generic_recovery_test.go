package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGeneratedRetryRetainsOriginalClockAndSuccessfulEffect(t *testing.T) {
	database := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("FACTORY_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	first, second := 0, 0
	s := &Server{Store: Store{Pool: pool}, WorldHost: "simhours.example", GeneratedProducts: true}
	if err := s.Store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		var request wire.Request
		_ = json.NewDecoder(req.Body).Decode(&request)
		if request.Method == "initialize" {
			return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"protocolVersion": "2025-06-18"}}), nil
		}
		if request.Method == "notifications/initialized" {
			return mockResponse(map[string]any{}), nil
		}
		var call wire.Call
		_ = json.Unmarshal(request.Params, &call)
		switch call.Name {
		case "first":
			first++
		case "second":
			second++
			if second == 1 {
				return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "synthetic downstream failure"}}}}), nil
			}
		default:
			t.Fatal("retry executed changed source", call.Name)
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": map[string]any{"done": true}}}), nil
	})}
	run := fmt.Sprintf("recovery-%d", time.Now().UnixNano())
	pid := "product-" + run
	var program product.Program
	if err := json.Unmarshal([]byte(`{"identities":{"job":{"$ref":"input.payload.id"}},"workflows":{"job":[{"id":"save","tool":"factory_state_put","args":{"key":"original-plan","value":{"clock":{"$ref":"input.virtual_now"}}}},{"id":"one","tool":"first","args":{}},{"id":"two","tool":"second","args":{}},{"id":"done","return":{"status":"handled"}}]}}`), &program); err != nil {
		t.Fatal(err)
	}
	p := Product{RunID: run, Version: "1.0.0", World: World{URL: "https://simhours.example/mcp", AppToken: "fixture", Expires: time.Now().Add(time.Hour)}, Generated: &generatedProduct{Program: program, ProductID: pid, Schemas: map[string]map[string]any{"first": schema(map[string]any{"idempotency_key": stringType}), "second": schema(map[string]any{"idempotency_key": stringType})}}}
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return putProduct(ctx, tx, pid, p) }); err != nil {
		t.Fatal(err)
	}
	original := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	invoke := func(id string, clock time.Time) error {
		raw, _ := json.Marshal(Delivery{ID: id, ProductID: pid, Kind: "job", Now: clock, Payload: json.RawMessage(`{"id":"same-job"}`)})
		_, err := s.call(ctx, id, wire.Call{Name: "deliver", Arguments: raw})
		return err
	}
	if err := invoke("first-request", original); err == nil {
		t.Fatal("downstream failure was hidden")
	}
	if first != 1 || second != 1 {
		t.Fatal("initial effects", first, second)
	}
	p.Version = "1.1.0"
	p.Generated.Program.Workflows["job"] = []product.Step{{ID: "bad", Tool: "changed-source", Args: map[string]any{}}}
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return putProduct(ctx, tx, pid, p) }); err != nil {
		t.Fatal(err)
	}
	if err := invoke("new-transport", original.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if first != 1 || second != 2 {
		t.Fatal("successful effect repeated", first, second)
	}
	var saved struct {
		Value      map[string]any
		VirtualNow time.Time
		Version    string
	}
	found, err := get(ctx, pool, "product-data", key(run, pid, "original-plan"), &saved)
	if err != nil || !found || !saved.VirtualNow.Equal(original) || saved.Version != "1.0.0" || saved.Value["clock"] != original.Format(time.RFC3339) {
		t.Fatal("retry changed original decision clock/version", saved, err)
	}
}
