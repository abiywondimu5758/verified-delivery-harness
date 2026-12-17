package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGeneratedSwitchPreservesInFlightVersionAndLogicalReplay(t *testing.T) {
	database := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("FACTORY_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(database)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = DatabasePoolSize
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	var oldCalls, newCalls, modelCalls atomic.Int32
	s := &Server{Store: Store{Pool: pool}, WorldHost: "simhours.example", GeneratedProducts: true}
	if err := s.Store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s.Client = &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "simhours.example" {
			modelCalls.Add(1)
			return mockResponse(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": `{"intent":"notify"}`}}}, "usage": map[string]any{"prompt_tokens": 12, "completion_tokens": 4, "total_tokens": 16}}), nil
		}
		var r wire.Request
		_ = json.NewDecoder(req.Body).Decode(&r)
		if r.Method == "initialize" {
			return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"protocolVersion": "2025-06-18"}}), nil
		}
		if r.Method == "notifications/initialized" {
			return mockResponse(map[string]any{}), nil
		}
		var c wire.Call
		_ = json.Unmarshal(r.Params, &c)
		var args map[string]any
		_ = json.Unmarshal(c.Arguments, &args)
		if args["intent"] != "notify" {
			t.Fatal("fact extraction did not feed deterministic code", args)
		}
		if args["version"] == "old" {
			oldCalls.Add(1)
			close(started)
			select {
			case <-release:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
		} else {
			newCalls.Add(1)
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": map[string]any{"sent": true}}}), nil
	})}
	s.Models = []wire.Model{{Provider: "gemini", Name: "fixture", Key: "fixture", HTTP: s.Client}}
	run := fmt.Sprintf("switch-%d", time.Now().UnixNano())
	pid := "product-" + run
	makeProduct := func(label, version string) Product {
		return Product{RunID: run, Version: version, World: World{URL: "https://simhours.example/mcp", AppToken: "fixture", Expires: time.Now().Add(time.Hour)}, Generated: &generatedProduct{ProductID: pid, Schemas: map[string]map[string]any{"factory_extract": schema(map[string]any{"text": stringType, "fields": stringType}, "text", "fields"), "send": schema(map[string]any{"version": stringType, "intent": stringType, "idempotency_key": stringType}, "version", "intent")}, Program: product.Program{Identities: map[string]any{"job": map[string]any{"$ref": "input.payload.id"}}, Workflows: map[string][]product.Step{"job": {{ID: "facts", Tool: "factory_extract", Args: map[string]any{"text": map[string]any{"$ref": "input.payload.text"}, "fields": "intent explicitly stated, or unknown"}}, {ID: "send", Tool: "send", Args: map[string]any{"version": label, "intent": map[string]any{"$ref": "steps.facts.intent"}}}, {ID: "done", Return: map[string]any{"status": "handled"}}}}}}}
	}
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return putProduct(ctx, tx, pid, makeProduct("old", "1.0.0")) }); err != nil {
		t.Fatal(err)
	}
	invoke := func(request, id string) (Receipt, error) {
		payload, _ := json.Marshal(map[string]any{"id": id, "text": "Please notify me"})
		args, _ := json.Marshal(Delivery{ID: request, ProductID: pid, Kind: "job", Now: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Payload: payload})
		out, err := s.call(ctx, request, wire.Call{Name: "deliver", Arguments: args})
		if err != nil {
			return Receipt{}, err
		}
		raw, _ := json.Marshal(out)
		var receipt Receipt
		err = json.Unmarshal(raw, &receipt)
		return receipt, err
	}
	type result struct {
		receipt Receipt
		err     error
	}
	done := make(chan result, 1)
	go func() { r, e := invoke("old-request", "a"); done <- result{r, e} }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("old request did not start")
	}
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return putProduct(ctx, tx, pid, makeProduct("new", "1.1.0")) }); err != nil {
		t.Fatal(err)
	}
	newReceipt, err := invoke("new-request", "b")
	if err != nil || newReceipt.Version != "1.1.0" {
		t.Fatal("new traffic failed during switch", newReceipt, err)
	}
	once.Do(func() { close(release) })
	old := <-done
	if old.err != nil || old.receipt.Version != "1.0.0" {
		t.Fatal("in-flight version changed", old)
	}
	replay, err := invoke("redelivered-old", "a")
	if err != nil || replay.Version != "1.0.0" || oldCalls.Load() != 1 || newCalls.Load() != 1 {
		t.Fatal("logical replay lost original version or repeated effect", replay, err)
	}
	expired := makeProduct("new", "1.1.0")
	expired.World.Expires = time.Now().Add(-time.Minute)
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return putProduct(ctx, tx, pid, expired) }); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke("expired-request", "c"); err == nil {
		t.Fatal("expired token executed work")
	}
	if newCalls.Load() != 1 {
		t.Fatal("expired run made external call")
	}
	if modelCalls.Load() != 2 {
		t.Fatal("replay or expiry repeated model extraction", modelCalls.Load())
	}
}
