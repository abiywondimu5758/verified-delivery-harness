package factory

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
)

// HandleRelay routes relay messages through the same factory tool implementation
// used by HTTPS. Relay claims provide delivery deduplication; tool idempotency
// remains enforced by the factory store.
func (s *Server) HandleRelay(ctx context.Context, item relay.Item) (any, error) {
	switch item.Kind {
	case "health", "probe":
		return s.call(ctx, "", wire.Call{Name: "describe", Arguments: json.RawMessage(`{}`)})
	case "call":
		method, call, err := relayCall(item)
		if err != nil {
			return nil, err
		}
		if method == "initialize" || method == "ping" || method == "notifications/initialized" {
			return map[string]any{"ok": true}, nil
		}
		if method != "tools/call" {
			return nil, errors.New("unsupported relay method")
		}
		// Use the relay message as the correlation/idempotency key. Without it,
		// repeated contract-check calls collide with an empty webhook key.
		return s.call(ctx, item.MessageID, call)
	case "webhook":
		if item.Type != "approval.decided" {
			return map[string]any{"ok": true}, nil
		}
		var data struct {
			ID       string `json:"approval_id"`
			Amount   *int64 `json:"amount"`
			Decision string `json:"decision"`
		}
		if len(item.Data) == 0 {
			return nil, errors.New("relay webhook missing data")
		}
		if json.Unmarshal(item.Data, &data) != nil || data.ID == "" || data.Amount == nil || (data.Decision != "approved" && data.Decision != "rejected") {
			return nil, errors.New("invalid approval webhook")
		}
		if item.RunID == "" {
			return nil, errors.New("relay webhook missing run_id")
		}
		productID := item.ProductID
		if productID == "" {
			productID = item.RunID
		}
		id := key(item.RunID, productID, data.ID)
		message := key(item.RunID, productID, item.WebhookID)
		queued := approvalEvent{Product: productID, RunID: item.RunID, Event: event{Type: item.Type}}
		queued.Event.Data.ID, queued.Event.Data.Amount, queued.Event.Data.Decision = data.ID, data.Amount, data.Decision
		if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error {
			if err := lock(ctx, tx, "event-message", message); err != nil {
				return err
			}
			var seenMessage map[string]string
			seen, err := get(ctx, tx, "event-message", message, &seenMessage)
			if err != nil || seen {
				return err
			}
			if err := lock(ctx, tx, "event", id); err != nil {
				return err
			}
			var previous approvalEvent
			exists, err := get(ctx, tx, "event", id, &previous)
			if err != nil {
				return err
			}
			if !exists {
				if err := put(ctx, tx, "event", id, queued); err != nil {
					return err
				}
			}
			return put(ctx, tx, "event-message", message, map[string]string{"event_id": id})
		}); err != nil {
			return nil, err
		}
		return map[string]any{"accepted": true, "timestamp": time.Now().UTC()}, nil
	default:
		return nil, errors.New("unsupported relay item kind")
	}
}

// relayCall accepts both the documented native Relay envelope (tool plus
// arguments) and an MCP-wrapped call, so transport details are tested at one
// boundary instead of being guessed in the business logic.
func relayCall(item relay.Item) (string, wire.Call, error) {
	if item.Tool != "" {
		args := item.Arguments
		if len(args) == 0 {
			args = item.Args
		}
		if len(args) == 0 {
			args = item.Input
		}
		if len(args) == 0 {
			args = item.Payload
		}
		return "tools/call", wire.Call{Name: item.Tool, Arguments: args}, nil
	}
	var req struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal(item.Payload, &req) != nil || req.Method == "" {
		return "", wire.Call{}, errors.New("invalid relay call")
	}
	if req.Method != "tools/call" {
		return req.Method, wire.Call{}, nil
	}
	var call wire.Call
	if json.Unmarshal(req.Params, &call) != nil || call.Name == "" {
		return "", wire.Call{}, errors.New("invalid relay tool call")
	}
	return req.Method, call, nil
}
