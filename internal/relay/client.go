package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

// Item is the envelope returned by endpoint_inbox_next. Payload is kept raw so
// the factory layer can apply the same decoding and validation as HTTPS calls.
type Item struct {
	MessageID  string          `json:"message_id"`
	Kind       string          `json:"kind"`
	RunID      string          `json:"run_id,omitempty"`
	ProductID  string          `json:"product_id,omitempty"`
	WebhookID  string          `json:"webhook_id,omitempty"`
	Type       string          `json:"type,omitempty"`
	Data       json.RawMessage `json:"data,omitempty"`
	Payload    json.RawMessage `json:"payload"`
	Tool       string          `json:"tool,omitempty"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	Args       json.RawMessage `json:"args,omitempty"`
	Input      json.RawMessage `json:"input,omitempty"`
	VirtualNow time.Time       `json:"virtual_now,omitempty"`
}

type API interface {
	Next(context.Context, int) (Item, error)
	Ack(context.Context, string) error
	Reply(context.Context, string, any, error) error
}

type Client struct {
	MCP *wire.Client
	Log *slog.Logger
}

func (c Client) log(msg string, args ...any) {
	if c.Log != nil {
		c.Log.Info(msg, args...)
	}
}

func (c Client) Next(ctx context.Context, wait int) (Item, error) {
	var envelope struct {
		Item *Item `json:"item"`
	}
	if err := c.MCP.Call(ctx, "endpoint_inbox_next", map[string]any{"wait_s": wait}, &envelope); err != nil {
		c.log("relay poll failed", "wait_s", wait, "reason", err.Error())
		return Item{}, err
	}
	if envelope.Item == nil {
		c.log("relay poll", "wait_s", wait, "item", false)
		return Item{}, nil
	}
	c.log("relay item received", "message_id", envelope.Item.MessageID, "kind", envelope.Item.Kind, "tool", envelope.Item.Tool, "bytes", len(envelope.Item.Payload)+len(envelope.Item.Arguments)+len(envelope.Item.Data))
	return *envelope.Item, nil
}

func (c Client) Ack(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("relay message id is required")
	}
	err := c.MCP.Call(ctx, "endpoint_inbox_ack", map[string]string{"message_id": id}, nil)
	c.log("relay ack", "message_id", id, "ok", err == nil)
	return err
}

func (c Client) Reply(ctx context.Context, id string, output any, callErr error) error {
	if id == "" {
		return errors.New("relay message id is required")
	}
	args := map[string]any{"message_id": id}
	if callErr != nil {
		// Relay error codes are identifiers, not free-form diagnostics. Keep
		// the wire value stable and bounded; detailed errors remain in logs.
		args["error"] = map[string]string{"code": "tool_error"}
	} else {
		args["output"] = output
	}
	err := c.MCP.Call(ctx, "endpoint_reply", args, nil)
	c.log("relay reply", "message_id", id, "ok", err == nil, "error", callErr != nil)
	return err
}

// Run polls, claims and replies to relay items. A message is acknowledged
// before dispatch, so a process crash after acknowledgement is observable and
// cannot silently double-claim work.
func Run(ctx context.Context, api API, dispatch func(context.Context, Item) (any, error)) error {
	return RunConcurrent(ctx, api, dispatch, 1)
}

// RunConcurrent uses one inbox poll and a bounded number of handlers. Capacity
// is acquired before fetching/claiming work, so acknowledged calls never sit
// in an unbounded local queue. The caller cancels ctx to drain on shutdown.
func RunConcurrent(ctx context.Context, api API, dispatch func(context.Context, Item) (any, error), concurrency int) error {
	if concurrency < 1 || concurrency > 16 {
		return errors.New("relay concurrency must be between 1 and 16")
	}
	var active sync.WaitGroup
	defer active.Wait()
	slots := make(chan struct{}, concurrency)
	for {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		item, err := api.Next(ctx, 25)
		if err != nil {
			<-slots
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("relay inbox: %w", err)
		}
		if item.MessageID == "" {
			<-slots
			continue
		}
		if err := api.Ack(ctx, item.MessageID); err != nil {
			<-slots
			return fmt.Errorf("relay ack: %w", err)
		}
		active.Add(1)
		go func(item Item) {
			defer active.Done()
			defer func() { <-slots }()
			callCtx, cancel := context.WithTimeout(ctx, 110*time.Second)
			output, dispatchErr := dispatch(callCtx, item)
			cancel()
			// A rejected individual reply must not stop other deliveries.
			_ = api.Reply(ctx, item.MessageID, output, dispatchErr)
		}(item)
	}
}

func New(url, token, host string) (*Client, error) {
	if url == "" || token == "" || host == "" {
		return nil, errors.New("relay URL, token and host are required")
	}
	return &Client{MCP: &wire.Client{URL: url, Token: token, AllowedHost: host, HTTP: &http.Client{Timeout: 30 * time.Second}}}, nil
}
