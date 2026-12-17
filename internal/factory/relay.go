package factory

import (
	"bytes"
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
		var normalizeErr error
		item, normalizeErr = relay.NormalizeWebhook(item)
		if normalizeErr != nil {
			return nil, normalizeErr
		}
		if handled, out, err := s.generatedWebhook(ctx, item); handled || err != nil {
			return out, err
		}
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
			// run_id identifies a run, not a product. Resolve only a unique
			// product actually registered for that run; never guess an identity.
			rows, err := s.Store.Pool.Query(ctx, `SELECT DISTINCT value->'order'->>'product_id'
 FROM factory_state WHERE namespace='order' AND value->'order'->>'run_id'=$1
 AND value->'order'->>'kind'='new_product'`, item.RunID)
			if err != nil {
				return nil, err
			}
			var products []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return nil, err
				}
				products = append(products, id)
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return nil, err
			}
			if len(products) != 1 || !safeID.MatchString(products[0]) {
				return nil, errors.New("relay webhook product mapping is not unique")
			}
			productID = products[0]
		}
		var product Product
		found, err := get(ctx, s.Store.Pool, "product", productStateKey(item.RunID, productID), &product)
		if err != nil {
			return nil, err
		}
		if !found || product.RunID != item.RunID {
			return nil, errors.New("relay webhook product does not belong to run")
		}
		id := key(item.RunID, productID, data.ID)
		eventID := item.WebhookID
		if eventID == "" {
			eventID = item.MessageID
		}
		if eventID == "" {
			return nil, errors.New("relay webhook missing message identity")
		}
		message := key(item.RunID, productID, eventID)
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
		var args json.RawMessage
		for _, candidate := range []json.RawMessage{item.Arguments, item.Args, item.Input, item.Payload} {
			if len(candidate) == 0 || bytes.Equal(bytes.TrimSpace(candidate), []byte("null")) {
				continue
			}
			var object map[string]json.RawMessage
			if json.Unmarshal(candidate, &object) != nil || object == nil {
				return "", wire.Call{}, errors.New("relay arguments must be an object")
			}
			canonical, _ := json.Marshal(object)
			if args != nil && !bytes.Equal(args, canonical) {
				return "", wire.Call{}, errors.New("conflicting relay argument fields")
			}
			args = canonical
		}
		if args == nil {
			return "", wire.Call{}, errors.New("relay call missing arguments")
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
