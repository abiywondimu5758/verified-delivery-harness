package wire

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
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
