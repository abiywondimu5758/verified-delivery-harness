package wire

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestTransportDiagnosticsRedactRequestURL(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
	}{
		{"timeout", context.DeadlineExceeded}, {"canceled", context.Canceled}, {"dns", &net.DNSError{Err: "lookup failed"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{URL: "https://simhours.example/mcp?token=secret", AllowedHost: "simhours.example", HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, &url.Error{Op: "Post", URL: "https://secret.example/token", Err: tt.err}
			})}}
			err := c.Call(context.Background(), "view", map[string]any{}, nil)
			if err == nil || !strings.Contains(err.Error(), "("+tt.name+")") || strings.Contains(err.Error(), "secret") {
				t.Fatalf("unsafe or missing diagnostic: %v", err)
			}
		})
	}
}
