package factory

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestModelAttemptsPersistAcrossCallerRollback(t *testing.T) {
	database := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("FACTORY_TEST_DATABASE_URL is unset")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := Store{Pool: pool}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	calls := 0
	real := os.Getenv("FACTORY_REAL_MODEL_AUDIT") == "true"
	model := wire.Model{Provider: "gemini", Name: "fixture", Key: "fixture", HTTP: &http.Client{
		Timeout: 25 * time.Second, Transport: doRequest(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				res := mockResponse(map[string]string{"error": "synthetic overload"})
				res.StatusCode = 503
				return res, nil
			}
			if real {
				return http.DefaultTransport.RoundTrip(req)
			}
			return mockResponse(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"ok":true}`}}},
				"usage": wire.Usage{PromptTokens: 9, CompletionTokens: 3, TotalTokens: 12}}), nil
		}),
	}}
	if real {
		model.Name, model.Key = os.Getenv("GEMINI_MODEL"), os.Getenv("GEMINI_API_KEY")
	}
	order := Order{RunID: "synthetic-retry-" + time.Now().UTC().Format("20060102T150405.000000000"), ID: "order", ProductID: "product"}
	server := Server{Store: store}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	ctx, cancel := context.WithTimeout(ctx, 85*time.Second)
	defer cancel()
	model = server.meterModel(ctx, model, order, "audit")
	var answer map[string]any
	if err := model.GenerateJSON(ctx, `Return exactly the JSON object {"ok":true}.`, "This is a synthetic harness rehearsal.", 256, &answer); err != nil {
		t.Fatal(err)
	}
	if answer["ok"] != true {
		t.Fatal("unexpected response")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT value->'attempt' FROM factory_state
		WHERE namespace='model-attempt' AND value->>'run_id'=$1
		ORDER BY (value->'attempt'->>'number')::int`, order.RunID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil || len(raw) != calls || calls < 2 {
		t.Fatalf("recorded %d of %d HTTP calls: %v", len(raw), calls, err)
	}
	var first, last wire.ModelAttempt
	if json.Unmarshal(raw[0], &first) != nil || json.Unmarshal(raw[len(raw)-1], &last) != nil {
		t.Fatal("invalid attempt records")
	}
	if first.HTTPStatus != 503 || !first.RetryPlanned || first.Usage != nil ||
		last.HTTPStatus != 200 || last.Outcome != "passed" || last.Usage == nil || last.Number != calls {
		t.Fatalf("unexpected retry or usage evidence: first=%+v last=%+v", first, last)
	}
	t.Logf("live_provider=%t injected_503=1 persisted_attempts=%d final_status=%d final_total_tokens=%d", real, calls, last.HTTPStatus, last.Usage.TotalTokens)
}

func TestExportAcknowledgedProductBundle(t *testing.T) {
	database := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("FACTORY_TEST_DATABASE_URL is unset")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := Store{Pool: pool}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	run, id, orderID := "bundle-run", "product", "release-order"
	sha, err := product.SaveRepository(ctx, root, run, id, orderID, []byte(`{"version":1}`), []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	pending, err := product.SaveRepository(ctx, root, run, id, "pending-order", []byte(`{"version":2}`), []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := store.ExportProduct(ctx, root, run, "pending-order", &output); err == nil {
		t.Fatal("exported a candidate without a release acknowledgement")
	}
	entry := releaseEvidence{RunID: run, OrderID: orderID, ProductID: id, Commit: sha, Version: "1.0.0", AcknowledgedAt: time.Now()}
	if err := store.Transaction(ctx, func(tx pgx.Tx) error {
		return put(ctx, tx, "release-evidence", key(run, orderID), entry)
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.ExportProduct(ctx, root, run, orderID, &output); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "review.bundle")
	if err := os.WriteFile(bundle, output.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	if out, err := exec.Command("git", "clone", "--branch", "release-"+sha, bundle, clone).CombinedOutput(); err != nil {
		t.Fatalf("independent clone: %s: %v", out, err)
	}
	got, err := exec.Command("git", "-C", clone, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(got)) != sha {
		t.Fatalf("wrong review commit: %s, %v", got, err)
	}
	if err := exec.Command("git", "-C", clone, "cat-file", "-e", pending).Run(); err == nil {
		t.Fatal("unacknowledged successor appeared in the release bundle")
	}
	t.Logf("independent clone verified synthetic release %s and excluded pending successor", sha)
}
