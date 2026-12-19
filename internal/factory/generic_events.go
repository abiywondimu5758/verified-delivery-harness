package factory

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
	"github.com/jackc/pgx/v5"
)

type generatedEvent struct {
	Item     relay.Item `json:"item"`
	Done     bool       `json:"done"`
	Error    string     `json:"error,omitempty"`
	Attempts int        `json:"attempts"`
}

type approvalCapabilitiesKey struct{}
type approvalCapabilities struct {
	Allowed   map[string]bool
	Remaining int64
}

func (s *Server) WorkGeneratedEvents(ctx context.Context) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.nextGeneratedEvent(ctx); err != nil && ctx.Err() == nil {
				s.Log.Error("generated event worker", "reason", err.Error())
			}
		}
	}
}
func (s *Server) nextGeneratedEvent(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	var id string
	err := s.Store.Pool.QueryRow(ctx, `SELECT key FROM factory_state WHERE namespace='generated-event' AND value->>'done'='false' AND updated_at<now()-interval '250 milliseconds' ORDER BY updated_at LIMIT 1`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, "generated-event-worker", id); err != nil {
			return err
		}
		var e generatedEvent
		found, err := get(ctx, tx, "generated-event", id, &e)
		if err != nil || !found || e.Done {
			return err
		}
		err = s.applyGeneratedEvent(ctx, tx, e.Item)
		if err != nil {
			e.Error = err.Error()
			e.Attempts++
		} else {
			e.Done = true
			e.Error = ""
		}
		return put(ctx, tx, "generated-event", id, e)
	})
}
func (s *Server) applyGeneratedEvent(ctx context.Context, tx pgx.Tx, item relay.Item) error {
	if s.StopMutations {
		return errors.New("mutations paused")
	}
	p, found, err := loadProduct(ctx, tx, item.ProductID)
	if err != nil {
		return err
	}
	if !found || p.Generated == nil || p.RunID != item.RunID {
		return errInFlight
	}
	if !p.World.Expires.After(time.Now()) {
		return errors.New("world token expired")
	}
	if _, err := runControl(ctx, tx, p.RunID); err != nil {
		return err
	}
	kind := callbackKind(item.Type)
	input, err := product.Normalize(map[string]any{"payload": item.Data})
	if err != nil {
		return err
	}
	identity, err := p.Generated.Program.Identity(kind, input)
	if err != nil {
		return err
	}
	// Correlate to durable application state, not the webhook wall timestamp.
	var origin struct {
		Value      any
		VirtualNow time.Time
		Version    string
	}
	found, err = get(ctx, tx, "product-data", key(item.RunID, item.ProductID, identity), &origin)
	if err != nil {
		return err
	}
	if !found || origin.VirtualNow.IsZero() {
		return errInFlight
	}
	if item.Type == "approval.decided" {
		var decision struct {
			Amount   *int64 `json:"amount"`
			Decision string `json:"decision"`
		}
		if json.Unmarshal(item.Data, &decision) != nil || decision.Amount == nil || *decision.Amount < 0 || (decision.Decision != "approved" && decision.Decision != "rejected") {
			return errors.New("invalid approval decision")
		}
		plan, ok := origin.Value.(map[string]any)
		if !ok {
			return errors.New("approval missing stored plan")
		}
		amount, ok := plan["amount"].(float64)
		if !ok || amount != float64(*decision.Amount) {
			return errors.New("approval amount differs from stored plan")
		}
		field := "approved_tools"
		remaining := *decision.Amount
		if decision.Decision == "rejected" {
			field = "rejected_tools"
			remaining = 0
		}
		allowed := map[string]bool{}
		if entries, ok := plan[field].([]any); ok {
			for _, entry := range entries {
				if name, ok := entry.(string); ok {
					allowed[name] = true
				}
			}
		}
		ctx = context.WithValue(ctx, approvalCapabilitiesKey{}, &approvalCapabilities{Allowed: allowed, Remaining: remaining})
	}
	var artifact generatedProduct
	found, err = get(ctx, tx, "artifact", key(item.RunID, item.ProductID, origin.Version), &artifact)
	if err != nil {
		return err
	}
	if !found {
		return errInFlight
	}
	p.Generated, p.Version = &artifact, origin.Version
	id := item.WebhookID
	if id == "" {
		id = item.MessageID
	}
	_, err = s.deliverGeneric(ctx, tx, p, Delivery{ID: id, ProductID: item.ProductID, Kind: kind, Now: origin.VirtualNow, Payload: item.Data})
	return err
}
