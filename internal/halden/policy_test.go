package halden

import (
	"testing"
	"time"
)

func TestWorkedExamples(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	type example struct {
		name, date     string
		price          int64
		modify         func(*Case)
		action, status string
		cents          int64
		approval       bool
	}
	cases := []example{
		{"E1 jacket", "2026-12-01", 18000, nil, "refund", Solved, 17200, false},
		{"E2 tent", "2026-11-28", 42000, nil, "refund", Solved, 41200, true},
		{"E3 late boots", "2026-10-20", 16000, nil, "offer_credit", Waiting, 15200, false},
		{"E4 damaged", "2026-12-10", 4500, func(c *Case) { c.Facts.Condition = "damaged"; c.Order.Shipping = 695 }, "replacement", Solved, 0, false},
		{"E5 final sale", "2026-12-09", 2000, func(c *Case) { c.Line.FinalSale = true }, "", Solved, 0, false},
		{"E6 missing order", "2026-12-09", 9000, func(c *Case) { c.Order.ID = "" }, "", Waiting, 0, false},
		{"E7 gift", "2026-12-04", 9000, func(c *Case) { c.Order.Gift = true }, "credit", Solved, 8200, false},
		{"E8 injury", "2026-11-24", 11000, func(c *Case) { c.Facts.Safety = true }, "", Human, 0, false},
		{"E9 kit", "2026-12-02", 12000, func(c *Case) {
			c.Line.Parts = []Part{{ID: "pot", ListPrice: 8000}, {ID: "pan", ListPrice: 6000}}
			c.PartID = "pan"
		}, "refund", Solved, 4343, false},
		{"E10 frequent returns", "2026-12-06", 3500, func(c *Case) { c.ReturnCount = 4 }, "", Human, 0, false},
		{"exact approval limit", "2026-12-01", 25800, nil, "refund", Solved, 25000, false},
		{"new approval threshold", "2026-12-01", 18000, func(c *Case) { c.Holiday = true }, "refund", Solved, 17200, true},
		{"late credit bonus", "2026-10-20", 16000, func(c *Case) { c.Holiday = true }, "offer_credit", Waiting, 16720, false},
		{"day 30", "2026-11-14", 12000, nil, "refund", Solved, 11200, false},
		{"day 31", "2026-11-13", 12000, nil, "offer_credit", Waiting, 11200, false},
		{"holiday day 45", "2026-11-15", 9000, func(c *Case) { c.Holiday = true; c.Now = time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC) }, "refund", Solved, 8200, false},
		{"missing parts", "2026-12-01", 10000, func(c *Case) { c.Facts.MissingParts = true }, "refund", Solved, 7700, false},
		{"prior refund cap", "2026-12-01", 20000, func(c *Case) { remaining := int64(300); c.Line.Remaining = &remaining }, "refund", Solved, 300, false},
		{"eligible exchange", "2026-12-01", 18000, func(c *Case) { c.Facts.Intent = "exchange"; c.Facts.ExchangeItem = "jacket-blue-medium" }, "exchange", Solved, 17200, false},
		{"exchange variant missing", "2026-12-01", 18000, func(c *Case) { c.Facts.Intent = "exchange" }, "", Waiting, 0, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			c := Case{Facts: Facts{Condition: "unused"}, Order: Order{ID: "order-1", Delivered: tt.date}, Line: Line{ID: "line-1", Paid: tt.price, Remaining: &tt.price}, Now: now}
			if tt.modify != nil {
				tt.modify(&c)
			}
			result := Decide(c)
			if result.Action != tt.action || result.Status != tt.status || result.Cents != tt.cents || result.Approval != tt.approval {
				t.Fatalf("unexpected decision: %+v", result)
			}
		})
	}
}
