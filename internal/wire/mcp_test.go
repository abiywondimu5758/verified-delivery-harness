package wire

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestDecodeToolResultSupportsSimHoursEnvelope(t *testing.T) {
	var got struct {
		Text string `json:"text"`
	}
	if err := decodeToolResult("helpdesk_get_ticket", []byte(`{"data":{"text":"Unused tent, please refund."},"error":null,"ok":true}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Text != "Unused tent, please refund." {
		t.Fatalf("decoded text %q", got.Text)
	}
}

func TestDecodeToolResultSupportsDirectStructuredContent(t *testing.T) {
	var got struct {
		People []struct {
			ID string `json:"id"`
		} `json:"people"`
	}
	if err := decodeToolResult("view", []byte(`{"people":[{"id":"rosa"}]}`), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.People) != 1 || got.People[0].ID != "rosa" {
		t.Fatalf("decoded people %+v", got.People)
	}
}

func TestDecodeToolResultReturnsEnvelopeError(t *testing.T) {
	var got map[string]any
	err := decodeToolResult("view", []byte(`{"data":null,"error":{"code":"tool_not_allowed","message":"view: not allowed"},"ok":false}`), &got)
	if err == nil || err.Error() == "" {
		t.Fatal("expected tool error")
	}
}

func TestDecodeToolResultRejectsBusinessErrorWithoutOutput(t *testing.T) {
	err := decodeToolResult("payments_refund", []byte(`{"data":null,"error":{"code":"insufficient_balance","message":"rejected"},"ok":false}`), nil)
	if err == nil {
		t.Fatal("a rejected financial effect was accepted")
	}
	err = decodeToolResult("payments_refund", []byte(`{"data":null,"error":null,"ok":false}`), nil)
	if err == nil {
		t.Fatal("ok=false without a code was accepted")
	}
}

func TestCallRejectsFailedMutationWithNoOutput(t *testing.T) {
	client := &Client{
		URL: "https://simhours.example/mcp", AllowedHost: "simhours.example",
		HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{"structuredContent":{"ok":false,"data":null,"error":{"code":"approval_required"}}}}`))}, nil
		})},
	}
	if err := client.Call(context.Background(), "payments_refund", map[string]any{"amount": 100}, nil); err == nil {
		t.Fatal("failed mutation was reported as successful")
	}
}
