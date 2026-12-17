package factory

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
)

func (s *Server) meterModel(ctx context.Context, model wire.Model, order Order, stage string) wire.Model {
	if s.Store.Pool == nil || order.RunID == "" {
		return model
	}
	prior := model.OnAttempt
	callID := rand.Text()
	model.OnAttempt = func(attempt wire.ModelAttempt) {
		if prior != nil {
			prior(attempt)
		}
		var cost any
		if model.Pricing != nil && attempt.Usage != nil {
			cost = model.Pricing.Estimate(*attempt.Usage)
		}
		// Keep retry evidence even when the caller times out or rolls back.
		audit, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err := s.Store.Transaction(audit, func(tx pgx.Tx) error {
			return put(audit, tx, "model-attempt", key(order.RunID, callID, attempt.StartedAt.Format(time.RFC3339Nano)), map[string]any{
				"run_id": order.RunID, "order_id": order.ID, "product_id": order.ProductID,
				"stage": stage, "provider": model.Provider, "model": model.Name, "call_id": callID,
				"attempt": attempt, "estimated_cost_usd": cost,
			})
		})
		if err != nil && s.Log != nil {
			s.Log.Warn("model attempt evidence write failed", "call_id", callID, "attempt", attempt.Number)
		}
	}
	return model
}
