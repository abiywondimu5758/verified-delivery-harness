package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

// Item is the envelope returned by endpoint_inbox_next. Payload is kept raw so
// the factory layer can apply the same decoding and validation as HTTPS calls.
type Item struct {
	MessageID string          `json:"message_id"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
}

type API interface {
	Next(context.Context, int) (Item, error)
	Ack(context.Context, string) error
	Reply(context.Context, string, any, error) error
}

type Client struct{ MCP *wire.Client }

func (c Client) Next(ctx context.Context, wait int) (Item, error) {
	var item Item
	if err := c.MCP.Call(ctx, "endpoint_inbox_next", map[string]any{"wait_s": wait}, &item); err != nil {
		return Item{}, err
	}
	return item, nil
}

func (c Client) Ack(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("relay message id is required")
	}
	return c.MCP.Call(ctx, "endpoint_inbox_ack", map[string]string{"message_id": id}, nil)
}

func (c Client) Reply(ctx context.Context, id string, output any, callErr error) error {
	if id == "" {
		return errors.New("relay message id is required")
	}
	args := map[string]any{"message_id": id}
	if callErr != nil {
		args["error"] = callErr.Error()
	} else {
		args["output"] = output
	}
	return c.MCP.Call(ctx, "endpoint_reply", args, nil)
}

// Run polls, claims and replies to relay items. A message is acknowledged
// before dispatch, so a process crash after acknowledgement is observable and
// cannot silently double-claim work.
func Run(ctx context.Context, api API, dispatch func(context.Context, Item) (any, error)) error {
	for {
		item, err := api.Next(ctx, 25)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("relay inbox: %w", err)
		}
		if item.MessageID == "" {
			continue
		}
		if err := api.Ack(ctx, item.MessageID); err != nil {
			return fmt.Errorf("relay ack: %w", err)
		}
		output, dispatchErr := dispatch(ctx, item)
		if err := api.Reply(ctx, item.MessageID, output, dispatchErr); err != nil {
			return fmt.Errorf("relay reply: %w", err)
		}
	}
}

func New(url, token, host string) (*Client, error) {
	if url == "" || token == "" || host == "" {
		return nil, errors.New("relay URL, token and host are required")
	}
	return &Client{MCP: &wire.Client{URL: url, Token: token, AllowedHost: host, HTTP: &http.Client{Timeout: 30 * time.Second}}}, nil
}
