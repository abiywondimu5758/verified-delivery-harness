package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

type relayTransport func(*http.Request) (*http.Response, error)

func (f relayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRelaySupervisorRecoversFromHandshakeTimeoutAndExpiredSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var sessions atomic.Int32
	var ready atomic.Bool
	recovered := make(chan struct{})
	stopped := make(chan struct{})
	badSession := make(chan string, 1)
	go func() {
		defer close(stopped)
		superviseRelay(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Millisecond, 4*time.Millisecond, ready.Store, func() *relay.Client {
			session := sessions.Add(1)
			return &relay.Client{OnPoll: func(ok bool) {
				if wasReady := ready.Swap(ok); session == 3 && ok && !wasReady {
					close(recovered)
				}
			}, MCP: &wire.Client{URL: "https://relay.example", AllowedHost: "relay.example", Token: "fixture", HTTP: &http.Client{
				Transport: relayTransport(func(r *http.Request) (*http.Response, error) {
					if err := r.Context().Err(); err != nil {
						return nil, err
					}
					var call wire.Request
					_ = json.NewDecoder(r.Body).Decode(&call)
					status, body := 200, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`
					h := make(http.Header)
					switch call.Method {
					case "initialize":
						if id := r.Header.Get("Mcp-Session-Id"); id != "" {
							select {
							case badSession <- id:
							default:
							}
						}
						if session == 1 {
							return nil, context.DeadlineExceeded
						}
						h.Set("Mcp-Session-Id", "test-session")
					case "notifications/initialized":
						status, body = 202, ""
					case "tools/call":
						if session == 2 {
							status, body = 404, ""
						} else {
							body = `{"jsonrpc":"2.0","id":1,"result":{"structuredContent":{"item":null}}}`
						}
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: h}, nil
				}),
			}}}
		}, func(context.Context, relay.Item) (any, error) { return nil, nil })
	}()
	select {
	case <-recovered:
		cancel()
	case <-ctx.Done():
		t.Fatal("supervisor failed to recover through a fresh session")
	}
	<-stopped
	select {
	case id := <-badSession:
		t.Fatalf("stale session was reused: %q", id)
	default:
	}
	if ready.Load() || sessions.Load() != 3 {
		t.Fatalf("unexpected shutdown state: ready=%v sessions=%d", ready.Load(), sessions.Load())
	}
}
