package factory

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/jackc/pgx/v5"
)

type releaseEvidence struct {
	RunID          string    `json:"run_id"`
	OrderID        string    `json:"order_id"`
	ProductID      string    `json:"product_id"`
	Kind           string    `json:"kind"`
	Version        string    `json:"version"`
	Commit         string    `json:"commit,omitempty"`
	RepoURL        string    `json:"repo_url,omitempty"`
	AcknowledgedAt time.Time `json:"acknowledged_at"`
}

func recordDelivery(ctx context.Context, tx pgx.Tx, requestKey, runID string, d Delivery, r Receipt, started time.Time) error {
	if err := put(ctx, tx, "delivery", requestKey, r); err != nil {
		return err
	}
	return put(ctx, tx, "delivery-evidence", requestKey, map[string]any{
		"run_id": runID, "product_id": d.ProductID, "request_id": d.ID, "kind": d.Kind,
		"version": r.Version, "status": r.Status, "virtual_now": d.Now,
		"recorded_at": time.Now().UTC(), "elapsed_ms": time.Since(started).Milliseconds(),
	})
}

// ExportEvidence writes one consistent, read-only snapshot to a tar stream.
// It deliberately excludes order credentials, payloads, receipts' free text,
// private examiner cases, and product state.
func (s Store) ExportEvidence(ctx context.Context, runID string, out io.Writer) error {
	if !safeID.MatchString(runID) {
		return errors.New("invalid evidence run id")
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	datasets := map[string][]json.RawMessage{}
	for _, dataset := range []struct{ namespace, path string }{
		{"stage-ledger", "ledger/stages.jsonl"},
		{"model-attempt", "ledger/model-attempts.jsonl"},
		{"delivery-evidence", "deliveries/receipts.jsonl"},
		{"release-evidence", "ledger/releases.jsonl"},
	} {
		rows, err := tx.Query(ctx, `SELECT value FROM factory_state WHERE namespace=$1 AND value->>'run_id'=$2 ORDER BY updated_at,key`, dataset.namespace, runID)
		if err != nil {
			return err
		}
		datasets[dataset.path], err = pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
		if err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `SELECT value FROM factory_state WHERE namespace='order' AND value->'order'->>'run_id'=$1 ORDER BY key`, runID)
	if err != nil {
		return err
	}
	orders, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		return err
	}
	if len(orders) == 0 {
		return errors.New("no orders found for evidence run")
	}
	const conversations = "conversations/interviews.jsonl"
	datasets[conversations] = nil
	for _, raw := range orders {
		var state OrderState
		if err := json.Unmarshal(raw, &state); err != nil {
			return err
		}
		keys := make([]string, 0, len(state.Evidence))
		for k := range state.Evidence {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			value := state.Evidence[k]
			var fields map[string]json.RawMessage
			if json.Unmarshal(value, &fields) != nil {
				continue
			}
			if len(fields["answers"]) == 0 && (!strings.HasPrefix(k, "interview:") || len(fields["question"]) == 0 || len(fields["answer"]) == 0) {
				continue
			}
			entry := redactWorldEvidence(state.Order.World, value)
			line, err := json.Marshal(map[string]any{"run_id": runID, "order_id": state.Order.ID, "product_id": state.Order.ProductID, "evidence_key": k, "interview": entry})
			if err != nil {
				return err
			}
			datasets[conversations] = append(datasets[conversations], line)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	archive := tar.NewWriter(out)
	for _, path := range []string{"ledger/stages.jsonl", "ledger/model-attempts.jsonl", "ledger/releases.jsonl", "deliveries/receipts.jsonl", conversations} {
		var body strings.Builder
		for _, line := range datasets[path] {
			body.Write(line)
			body.WriteByte('\n')
		}
		if err := writeEvidenceFile(archive, path, body.String()); err != nil {
			return err
		}
	}
	return archive.Close()
}

func redactWorldEvidence(world World, value any) any {
	return maskEvidenceStrings(redactMold(value), []string{world.FactoryToken, world.AppToken, world.Secret})
}

func maskEvidenceStrings(value any, secrets []string) any {
	switch v := value.(type) {
	case string:
		for _, secret := range secrets {
			if secret != "" {
				v = strings.ReplaceAll(v, secret, "[REDACTED]")
			}
		}
		return v
	case map[string]any:
		result := make(map[string]any, len(v))
		for k, child := range v {
			result[maskEvidenceStrings(k, secrets).(string)] = maskEvidenceStrings(child, secrets)
		}
		return result
	case []any:
		for i := range v {
			v[i] = maskEvidenceStrings(v[i], secrets)
		}
	}
	return value
}

func writeEvidenceFile(archive *tar.Writer, path, body string) error {
	if err := archive.WriteHeader(&tar.Header{Name: path, Mode: 0600, Size: int64(len(body))}); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, err := io.WriteString(archive, body)
	return err
}

func (s Store) ExportProduct(ctx context.Context, root, runID, orderID string, out io.Writer) error {
	if !safeID.MatchString(runID) || !safeID.MatchString(orderID) {
		return errors.New("invalid run or order id")
	}
	var release releaseEvidence
	found, err := get(ctx, s.Pool, "release-evidence", key(runID, orderID), &release)
	if err != nil {
		return err
	}
	if !found || release.RunID != runID || release.OrderID != orderID || release.AcknowledgedAt.IsZero() || release.Commit == "" {
		return errors.New("no acknowledged generated release for this order")
	}
	return product.ExportBundle(ctx, root, runID, release.ProductID, release.Commit, out)
}
