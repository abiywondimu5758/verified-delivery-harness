package factory

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

// HandleRelay routes relay messages through the same factory tool implementation
// used by HTTPS. Relay claims provide delivery deduplication; tool idempotency
// remains enforced by the factory store.
func (s *Server) HandleRelay(ctx context.Context, item relay.Item) (any, error) {
	switch item.Kind {
	case "health", "probe":
		return s.call(ctx, "", wire.Call{Name: "describe", Arguments: json.RawMessage(`{}`)})
	case "call":
		var req struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(item.Payload, &req) != nil {
			return nil, errors.New("invalid relay call")
		}
		if req.Method == "initialize" || req.Method == "ping" || req.Method == "notifications/initialized" {
			return map[string]any{"ok": true}, nil
		}
		if req.Method != "tools/call" {
			return nil, errors.New("unsupported relay method")
		}
		var call wire.Call
		if json.Unmarshal(req.Params, &call) != nil {
			return nil, errors.New("invalid relay tool call")
		}
		return s.call(ctx, "", call)
	default:
		return nil, errors.New("unsupported relay item kind")
	}
}
