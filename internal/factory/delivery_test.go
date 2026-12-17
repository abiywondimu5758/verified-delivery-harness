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
	facts, err := server.extract(context.Background(), "Order 12345: unused tent, please refund", Order{})
	if err != nil {
		t.Fatal(err)
	}
	if facts.Condition != "unused" || facts.Intent != "refund" || facts.OrderID != "12345" {
		t.Fatalf("unexpected fallback facts: %+v", facts)
	}
}

func TestExchangeTargetExtractionAndNoGuessing(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		{"Unused trail shirt, exchange for trail-shirt-blue", "trail-shirt-blue"},
		{"Unused trail shirt, exchange please. Target SKU: trail-shirt-large", "trail-shirt-large"},
		{"Unused trail shirt, exchange for another size", ""},
	} {
		got := extractDeterministic(tt.text)
		if got.ExchangeItem != tt.want {
			t.Errorf("%q target=%q want=%q", tt.text, got.ExchangeItem, tt.want)
		}
	}
}

func TestPartDescriptionMatching(t *testing.T) {
	for _, tt := range []struct {
		input, label string
		want         bool
	}{
		{"tent stakes", "stakes", true}, {"tent-stakes", "Stakes", true},
		{"tent stakes", "stake bag", false}, {"tent stakes", "tent poles", false},
		{"", "stakes", false},
	} {
		if got := partLabelMatch(tt.input, tt.label); got != tt.want {
			t.Errorf("%q vs %q=%v", tt.input, tt.label, got)
		}
	}
}

func TestRecordedHaldenMessagesDoNotInventExchange(t *testing.T) {
	observed := extractDeterministic("Returning the trail shirt from HO-123, unused.")
	got := mergeFacts(halden.Facts{Item: "trail shirt", Condition: "unused", Intent: "exchange"}, observed)
	if got.Intent != "unknown" {
		t.Fatalf("bare return was classified as %q; want unknown/refund policy default", got.Intent)
	}
	if got.OrderID != "HO-123" || got.Condition != "unused" {
		t.Fatalf("recorded TK-123 facts = %+v", got)
	}

	got = mergeFacts(halden.Facts{Item: "tent", Part: "tent stakes", Condition: "damaged", Intent: "unknown"}, extractDeterministic("The tent stakes from HO-127 arrived bent, half of them are unusable."))
	if got.Condition != "damaged" || got.Part != "tent stakes" || got.Intent != "unknown" {
		t.Fatalf("recorded TK-127 facts = %+v", got)
	}
}
