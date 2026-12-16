package factory

import (
	"encoding/json"
	"testing"
)

func TestLiveOrderLineMap(t *testing.T) {
	var result paymentOrder
	if err := json.Unmarshal([]byte(`{"order":{"id":"HO-101","delivered_on":"2026-12-01","lines":{"L1":{"line_id":"L1","paid":18000,"remaining":18000}}}}`), &result); err != nil {
		t.Fatal(err)
	}
	if result.Nested == nil || len(result.Nested.LineItems) != 1 || result.Nested.LineItems[0].Paid != 18000 {
		t.Fatalf("bad live order: %+v", result)
	}
}
