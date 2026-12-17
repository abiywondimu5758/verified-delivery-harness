package factory

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestExportEvidenceIsRunScopedAndRedactsWorldCredentials(t *testing.T) {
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
	run := "evidence-test"
	otherRun := "other-evidence-test"
	secret := "sensitive-token-with-\"quotes\""
	raw, _ := json.Marshal(map[string]any{"question": "What is the limit?", "answer": map[string]string{
		"text": "Limit is 42. Attached token " + secret, "access_token": "another-secret",
	}})
	err = store.Transaction(ctx, func(tx pgx.Tx) error {
		order := OrderState{Order: Order{RunID: run, ID: "o1", ProductID: "p1", World: World{FactoryToken: secret}},
			Evidence: map[string]json.RawMessage{"interview:test": raw, "native-observations": json.RawMessage(`{"hidden":"observation-data"}`)}}
		if err := put(ctx, tx, "order", key(run, "o1"), order); err != nil {
			return err
		}
		if err := recordDelivery(ctx, tx, key(run, "p1", "r1"), run, Delivery{ID: "r1", ProductID: "p1", Kind: "schedule.test"},
			Receipt{ID: "r1", Status: "handled", Version: "1.0.0", Summary: "private-receipt-text"}, time.Now()); err != nil {
			return err
		}
		if err := put(ctx, tx, "release-evidence", key(run, "o1"), releaseEvidence{RunID: run, OrderID: "o1", Version: "1.0.0"}); err != nil {
			return err
		}
		return put(ctx, tx, "stage-ledger", key(otherRun, "other"), map[string]string{"run_id": otherRun, "stage": "other-run-only"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := store.ExportEvidence(ctx, run, &output); err != nil {
		t.Fatal(err)
	}
	if err := store.ExportEvidence(ctx, "unknown-evidence-test", io.Discard); err == nil {
		t.Fatal("exported an unknown run")
	}
	files := map[string]string{}
	reader := tar.NewReader(&output)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		files[header.Name] = string(data)
		for _, forbidden := range []string{secret, "sensitive-token", "another-secret", "observation-data", "private-receipt-text", "other-run-only"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatalf("export contained restricted data in %s", header.Name)
			}
		}
	}
	if len(files) != 5 || !strings.Contains(files["conversations/interviews.jsonl"], "Limit is 42. Attached token [REDACTED]") ||
		!strings.Contains(files["deliveries/receipts.jsonl"], "schedule.test") || !strings.Contains(files["ledger/releases.jsonl"], "1.0.0") {
		t.Fatalf("export missing expected evidence")
	}
}
