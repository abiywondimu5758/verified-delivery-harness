package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRelayApprovalUsesStoredProductAndDeduplicates(t *testing.T) {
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
	s := &Server{Store: Store{Pool: pool}}
	if err := s.Store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run := fmt.Sprintf("relay-audit-%d", time.Now().UnixNano())
	product := "product-" + run
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, err := pool.Exec(cleanupCtx, `DELETE FROM factory_state WHERE key=ANY($1::text[])`, []string{
			product, productStateKey(run, product), orderStateKey(run, "order"),
			key(run, product, "approval-1"), key(run, product, "approval-2"),
			key(run, product, "message-1"), key(run, product, "message-2"),
		})
		if err != nil {
			t.Errorf("cleanup relay fixture: %v", err)
		}
	}()
	err = s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		if err := putProduct(ctx, tx, product, Product{RunID: run, Version: "1.0.0"}); err != nil {
			return err
		}
		return put(ctx, tx, "order", orderStateKey(run, "order"), OrderState{Order: Order{ID: "order", RunID: run, ProductID: product, Kind: "new_product"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	item := relay.Item{Kind: "webhook", RunID: run, MessageID: "message-1", Type: "approval.decided", Data: json.RawMessage(`{"approval_id":"approval-1","amount":30000,"decision":"approved"}`)}
	for i := 0; i < 2; i++ {
		if _, err := s.HandleRelay(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	var event approvalEvent
	found, err := get(ctx, pool, "event", key(run, product, "approval-1"), &event)
	if err != nil || !found || event.Product != product {
		t.Fatalf("event = %#v, found %v, error %v", event, found, err)
	}
	// A different approval without webhook_id must not collide with the first.
	item.MessageID = "message-2"
	item.Data = json.RawMessage(`{"approval_id":"approval-2","amount":40000,"decision":"approved"}`)
	if _, err := s.HandleRelay(ctx, item); err != nil {
		t.Fatal(err)
	}
	found, err = get(ctx, pool, "event", key(run, product, "approval-2"), &event)
	if err != nil || !found {
		t.Fatal("second approval was lost", err)
	}
	item.ProductID = "unrelated-product"
	if _, err := s.HandleRelay(ctx, item); err == nil {
		t.Fatal("accepted product outside run")
	}
}
