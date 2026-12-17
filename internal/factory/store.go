package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const migration = `
CREATE TABLE IF NOT EXISTS factory_state (
 namespace text NOT NULL,
 key text NOT NULL,
 value jsonb NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (namespace, key)
);
CREATE INDEX IF NOT EXISTS factory_queued ON factory_state (updated_at)
WHERE namespace = 'order' AND value->>'state' IN ('queued','deploying');
`

type Store struct{ Pool *pgxpool.Pool }

// Both transports can be active: 10 HTTP handlers + 8 Relay handlers. Each
// delivery can hold its outer transaction, a durable effect transaction and
// a short budget reservation. Leave capacity for lifecycle/event workers.
const DatabasePoolSize int32 = 64

func (s Store) Migrate(ctx context.Context) error {
	return s.Transaction(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, "migration", "v1"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, migration)
		return err
	})
}

func (s Store) Transaction(ctx context.Context, f func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, f)
}

func lock(ctx context.Context, tx pgx.Tx, namespace, key string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", namespace+":"+key)
	return err
}

type reader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func get(ctx context.Context, r reader, namespace, key string, out any) (bool, error) {
	var raw []byte
	err := r.QueryRow(ctx, "SELECT value FROM factory_state WHERE namespace=$1 AND key=$2", namespace, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return false, fmt.Errorf("decode %s state: %w", namespace, err)
	}
	return true, nil
}

func put(ctx context.Context, tx pgx.Tx, namespace, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
 INSERT INTO factory_state (namespace,key,value) VALUES ($1,$2,$3)
 ON CONFLICT (namespace,key) DO UPDATE SET value=excluded.value,updated_at=now()`, namespace, key, raw)
	return err
}
