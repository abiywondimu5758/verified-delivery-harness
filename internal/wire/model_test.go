package wire

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGeminiExtractionUsesBoundedReasoning(t *testing.T) {
	var request map[string]any
	model := Model{Provider: "gemini", Name: "gemini-3.5-flash-lite", Key: "synthetic",
		HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{\"intent\":\"refund\"}"}}]}`))}, nil
		})}}
	var facts struct{ Intent string }
	if err := model.Extract(context.Background(), "Please refund my tent", "intent", &facts); err != nil {
		t.Fatal(err)
	}
	if request["reasoning_effort"] != "minimal" || facts.Intent != "refund" {
		t.Fatalf("unexpected extraction settings or result: reasoning=%v facts=%+v", request["reasoning_effort"], facts)
	}
}

func TestModelRetries503AndReportsUsage(t *testing.T) {
	calls := 0
	var usage Usage
	m := Model{Provider: "gemini", Name: "fixture", Key: "secret", OnUsage: func(u Usage) { usage = u }, HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		status, body := 503, `{"error":{"message":"temporary"}}`
		if calls == 2 {
			status, body = 200, `{"choices":[{"message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":12,"completion_tokens":4,"total_tokens":16}}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	var out map[string]any
	if err := m.GenerateJSON(context.Background(), "trusted", "synthetic", 100, &out); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || usage.TotalTokens != 16 || out["ok"] != true {
		t.Fatal("retry or metering failed", calls, usage, out)
	}
}

func TestExplicitTokenPriceEstimate(t *testing.T) {
	p := TokenPricing{InputUSDPerMillion: 1, OutputUSDPerMillion: 2}
	if got := p.Estimate(Usage{PromptTokens: 1000000, CompletionTokens: 500000}); got != 2 {
		t.Fatal(got)
	}
}

func TestModelDoesNotRetryAuthenticationOrIgnoreCancellation(t *testing.T) {
	calls := 0
	m := Model{Provider: "gemini", Name: "fixture", Key: "secret", HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}}
	if err := m.GenerateJSON(context.Background(), "trusted", "synthetic", 100, &map[string]any{}); err == nil || calls != 1 {
		t.Fatal("authentication error retried", calls, err)
	}
	m.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := m.GenerateJSON(ctx, "trusted", "synthetic", 100, &map[string]any{}); err == nil {
		t.Fatal("ignored cancellation")
	}
}
