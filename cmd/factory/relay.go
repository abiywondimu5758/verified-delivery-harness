package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
)

func superviseRelay(
	ctx context.Context,
	logger *slog.Logger,
	minimum, maximum time.Duration,
	ready func(bool),
	newClient func() *relay.Client,
	dispatch func(context.Context, relay.Item) (any, error),
) {
	delay := minimum
	defer ready(false)
	for ctx.Err() == nil {
		client := newClient()
		handshake, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := client.MCP.Initialize(handshake)
		cancel()
		phase := "initialize"
		if err == nil {
			phase = "inbox"
			connected := time.Now()
			err = relay.RunConcurrent(ctx, client, dispatch, 8)
			if time.Since(connected) >= maximum {
				delay = minimum
			}
		}
		ready(false)
		if ctx.Err() != nil {
			return
		}
		// MCP errors contain status and error type, never the Relay key.
		logger.Warn("relay disconnected", "phase", phase, "reason", err, "retry_in_ms", delay.Milliseconds())
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(delay*2, maximum)
	}
}
