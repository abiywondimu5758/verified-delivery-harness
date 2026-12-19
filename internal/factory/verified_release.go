package factory

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type verifiedRelease struct {
	OrderHash string                     `json:"order_hash"`
	Evidence  map[string]json.RawMessage `json:"evidence"`
	View      json.RawMessage            `json:"view"`
	Source    string                     `json:"source"`
	Product   Product                    `json:"product"`
}

// Persist outside the worker transaction before publication. This record
// survives a process exit or rollback after a remote accepted the commit.
func (s *Server) checkpointRelease(ctx context.Context, state *OrderState, p Product) error {
	audit, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.Store.Transaction(audit, func(tx pgx.Tx) error {
		return put(audit, tx, "verified-release", key(state.Order.RunID, state.Order.ID), verifiedRelease{Source: state.DraftSource, Product: p, OrderHash: orderFingerprint(state.Order), Evidence: state.Evidence, View: state.DiscoveryView})
	})
}

func (s *Server) recoverRelease(ctx context.Context, state *OrderState) (*Product, error) {
	var saved verifiedRelease
	found, err := get(ctx, s.Store.Pool, "verified-release", key(state.Order.RunID, state.Order.ID), &saved)
	if err != nil || !found {
		return nil, err
	}
	if saved.Source != state.DraftSource || saved.OrderHash != orderFingerprint(state.Order) {
		return nil, nil
	}
	p := saved.Product
	if p.Generated == nil || p.RunID != state.Order.RunID || p.Generated.ProductID != state.Order.ProductID {
		return nil, errors.New("verified release identity mismatch")
	}
	return &p, nil
}

func orderFingerprint(order Order) string { raw, _ := json.Marshal(order); return key(string(raw)) }

func (s *Server) restoreVerifiedDiscovery(ctx context.Context, state *OrderState) error {
	var saved verifiedRelease
	found, err := get(ctx, s.Store.Pool, "verified-release", key(state.Order.RunID, state.Order.ID), &saved)
	if err != nil || !found {
		return err
	}
	if saved.OrderHash != orderFingerprint(state.Order) {
		return nil
	}
	state.Evidence = saved.Evidence
	state.DiscoveryView = saved.View
	state.DraftSource = saved.Source
	return nil
}
