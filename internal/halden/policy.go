package halden

import (
	"fmt"
	"time"
	_ "time/tzdata"
)

type Facts struct {
	OrderID             string `json:"order_id"`
	Item                string `json:"item"`
	Part                string `json:"part"`
	Condition           string `json:"condition"`
	Intent              string `json:"intent"`
	Safety              bool   `json:"safety"`
	Legal               bool   `json:"legal"`
	GiftRecipient       bool   `json:"gift_recipient"`
	MissingParts        bool   `json:"missing_parts"`
	ReplacementDeclined bool   `json:"replacement_declined"`
	ExchangeItem        string `json:"exchange_item"`
}

type Line struct {
	ID        string `json:"line_id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	Paid      int64  `json:"paid"`
	Remaining *int64 `json:"remaining"`
	Refunded  *int64 `json:"refunded"`
	FinalSale bool   `json:"final_sale"`
	Parts     []Part `json:"parts"`
}

type Part struct {
	ID        string `json:"part_id"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
	ListPrice int64  `json:"list_price"`
}

type Order struct {
	ID        string `json:"order_id"`
	Delivered string `json:"delivered_at"`
	Shipping  int64  `json:"shipping_fee"`
	Gift      bool   `json:"gift"`
	Dispute   bool   `json:"dispute_open"`
}

type Case struct {
	Facts       Facts
	Order       Order
	Line        Line
	PartID      string
	ReturnCount int
	Now         time.Time
	Holiday     bool
}

type Decision struct {
	Action, Status, Reply string
	Cents, Shipping       int64
	FreeLabel, Approval   bool
}

const Waiting = "waiting_on_customer"
const Solved = "solved"
const Human = "with_person"
const maxCents = 100_000_000

func Escalate() Decision {
	return Decision{Status: Human, Reply: "I'm sending this to our support team for review [R11]."}
}

func Identify() Decision {
	return Decision{Status: Waiting, Reply: "Please send your order number or the email used for the order [R9]."}
}

func NeedsDetail() Decision {
	return Decision{Status: Waiting, Reply: "Please confirm which item you're returning and its condition [R1–R4]."}
}

func Decide(c Case) Decision {
	facts, line := c.Facts, c.Line
	if facts.Safety || facts.Legal || c.Order.Dispute || c.ReturnCount > 3 {
		return Escalate()
	}
	if c.Order.ID == "" {
		return Identify()
	}
	if line.ID == "" || line.Paid < 0 || line.Paid > maxCents || c.Order.Shipping < 0 || c.Order.Shipping > maxCents {
		return NeedsDetail()
	}
	remaining := int64(-1)
	switch {
	case line.Remaining != nil:
		remaining = *line.Remaining
	case line.Refunded != nil:
		remaining = line.Paid - *line.Refunded
	}
	if remaining < 0 || remaining > line.Paid {
		return NeedsDetail()
	}

	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		return NeedsDetail()
	}
	delivered, err := time.Parse("2006-01-02", c.Order.Delivered)
	if err != nil {
		delivered, err = time.Parse(time.RFC3339, c.Order.Delivered)
		if err != nil {
			return NeedsDetail()
		}
		delivered = civilDate(delivered.In(denver))
	}
	today := civilDate(c.Now.In(denver))
	days := int(today.Sub(delivered) / (24 * time.Hour))
	if days < 0 {
		return NeedsDetail()
	}
	defect := facts.Condition == "defective" || facts.Condition == "damaged" || facts.Condition == "wrong_item"
	window := 30
	if c.Holiday && (delivered.Month() == time.December || delivered.Month() == time.November && delivered.Day() >= 15) {
		window = 45
	}
	if line.FinalSale && !defect {
		return Decision{Status: Solved, Reply: "This final-sale item is ineligible for a return [R4]."}
	}

	decision := Decision{Status: Solved}
	clauses := "R1, R5, R6"
	base := line.Paid
	if c.PartID != "" {
		var total, part int64
		for _, p := range line.Parts {
			if p.ListPrice <= 0 || p.ListPrice > maxCents {
				return NeedsDetail()
			}
			total += p.ListPrice
			if p.ID == c.PartID {
				part = p.ListPrice
			}
		}
		if part <= 0 || total <= 0 {
			return NeedsDetail()
		}
		base = roundRatio(base, part, total)
		clauses += ", R12"
	}
	if facts.MissingParts {
		base = roundRatio(base, 85, 100)
		clauses += ", R7"
	}
	switch {
	case defect:
		if today.After(delivered.AddDate(1, 0, 0)) {
			return Decision{Status: Solved, Reply: "This item is outside the one-year defect coverage [R3]."}
		}
		decision.FreeLabel = true
		decision.Shipping = c.Order.Shipping
		clauses = "R3, R5, R6"
		if !facts.ReplacementDeclined && facts.Intent != "replacement_unavailable" {
			decision.Action = "replacement"
			decision.Reply = "We can replace the item and provide a free return label [R3, R5]."
			return decision
		}
		decision.Action = "refund"
	case facts.Condition != "unused":
		return NeedsDetail()
	case days > 60:
		return Decision{Status: Solved, Reply: "This item is outside the 60-day return window [R2]."}
	case days > window:
		decision.Action = "offer_credit"
		decision.Status = Waiting
		clauses = "R2, R5, R6"
	default:
		decision.Action = "refund"
	}
	if facts.Intent == "exchange" && decision.Action == "refund" {
		if facts.ExchangeItem == "" {
			return Decision{Status: Waiting, Reply: "Which item or variant would you like in exchange? [R2]."}
		}
		decision.Action = "exchange"
	}
	if !decision.FreeLabel {
		base = max(0, base-800)
	}
	holidayCredit := decision.Action == "offer_credit" && c.Holiday
	if c.Order.Gift || facts.GiftRecipient {
		decision.Action = "credit"
		decision.Status = Solved
		decision.Shipping = 0
		clauses += ", R8"
	} else if decision.Action == "offer_credit" && facts.Intent == "credit" {
		decision.Action = "credit"
		decision.Status = Solved
	} else if decision.Action == "offer_credit" && facts.Intent == "exchange" && facts.ExchangeItem != "" {
		decision.Action = "exchange"
		decision.Status = Solved
	}
	decision.Cents = min(base, remaining)
	// The worked change example adds promotional credit to the capped return principal.
	if holidayCredit && (decision.Action == "offer_credit" || decision.Action == "credit") {
		decision.Cents = roundRatio(decision.Cents, 110, 100)
	}
	if decision.Cents == 0 && decision.Shipping == 0 {
		return Decision{Status: Solved, Reply: "There is no refundable balance for this return [R5, R6]."}
	}
	limit := int64(25_000)
	if c.Holiday {
		limit = 15_000
	}
	decision.Approval = (decision.Action == "credit" || decision.Action == "refund") && decision.Cents+decision.Shipping > limit
	if decision.Approval {
		clauses += ", R10"
	}
	amount := money(decision.Cents + decision.Shipping)
	switch decision.Action {
	case "refund":
		decision.Reply = "Your refund of " + amount + " was issued to the original payment method [" + clauses + "]."
	case "credit":
		decision.Reply = "We issued " + amount + " in store credit [" + clauses + "]."
	case "exchange":
		decision.Reply = "We processed the requested exchange [" + clauses + "]."
	case "offer_credit":
		decision.Reply = "We can offer " + amount + " in store credit or an exchange. Which would you prefer? [" + clauses + "]."
	}
	return decision
}

func money(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }

func roundRatio(value, numerator, denominator int64) int64 {
	return (value*numerator + denominator/2) / denominator
}

func civilDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
