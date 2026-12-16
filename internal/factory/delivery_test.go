package factory

import (
	"context"
	"testing"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/halden"
)

func TestDeterministicClassificationHandlesNegationAndRisk(t *testing.T) {
	tests := []struct {
		name string
		text string
		want halden.Facts
	}{
		{name: "ordinary refund", text: "Order ABC-123 arrived unused. Please refund it.", want: halden.Facts{OrderID: "ABC-123", Condition: "unused", Intent: "refund"}},
		{name: "replacement wins over refund word", text: "The jacket is defective. I do not want a refund, please send a replacement.", want: halden.Facts{Condition: "defective", Intent: "replacement"}},
		{name: "negated damage", text: "The item is not damaged and I want an exchange for a different color.", want: halden.Facts{Condition: "unknown", Intent: "exchange"}},
		{name: "safety and declined replacement", text: "The tent pole broke and injured my hand. Do not send a replacement; I want my money back.", want: halden.Facts{Condition: "defective", Intent: "refund", Safety: true, ReplacementDeclined: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := extractDeterministic(test.text)
			if got.OrderID != test.want.OrderID || got.Condition != test.want.Condition || got.Intent != test.want.Intent || got.Safety != test.want.Safety || got.ReplacementDeclined != test.want.ReplacementDeclined {
				t.Fatalf("facts = %+v, want key fields %+v", got, test.want)
			}
		})
	}
}

func TestExtractFallsBackWithoutModels(t *testing.T) {
	server := &Server{}
	facts, err := server.extract(context.Background(), "Order 12345: unused tent, please refund")
	if err != nil {
		t.Fatal(err)
	}
	if facts.Condition != "unused" || facts.Intent != "refund" || facts.OrderID != "12345" {
		t.Fatalf("unexpected fallback facts: %+v", facts)
	}
}
