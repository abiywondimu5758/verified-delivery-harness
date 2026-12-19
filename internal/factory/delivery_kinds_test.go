package factory

import (
	"slices"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
)

func TestRecordedLarkspurDeliveryKinds(t *testing.T) {
	const brief = "Tickets arrive at your harness's `deliver` as `ticket.created` (payload `ticket_id`, `order_id`), and a `schedule.packing_report` job is due Monday 09:00. Your app acts on the **live** copy with the app token. Approval decisions and refund settlements reach your app as signed webhooks."
	view := map[string]any{"scenario": map[string]any{"instruction_md": brief}, "inbox": "ignore `schedule.untrusted`"}
	kinds := deliveryKinds(view, Order{}, Product{})
	want := []string{"schedule.packing_report", "ticket.created", "webhook.approval.decided", "webhook.refund.settled"}
	if !slices.Equal(kinds, want) {
		t.Fatal(kinds)
	}
	now := time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC)
	p := product.Program{Workflows: map[string][]product.Step{}, Identities: map[string]any{}}
	var cases []product.Case
	for _, k := range want {
		input := map[string]any{"virtual_now": now.Format(time.RFC3339), "payload": map[string]any{"id": k}}
		cases = append(cases, product.Case{Name: k, Kind: k, Input: input, Output: map[string]any{"status": "handled"}})
		p.Workflows[k] = []product.Step{{ID: "done", Return: map[string]any{"status": "handled"}}}
		p.Identities[k] = map[string]any{"$ref": "input.payload.id"}
	}
	if err := validateExam(cases, nil, true, now); err != nil {
		t.Fatal(err)
	}
	if err := validateExamKinds(cases, kinds); err != nil {
		t.Fatal(err)
	}
	if err := validateProgramKinds(p, kinds); err != nil {
		t.Fatal(err)
	}
	if err := product.Check(t.Context(), p, cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if _, err := p.Identity(c.Kind, c.Input); err != nil {
			t.Fatal(err)
		}
	}
	// The actual failed exam contained three transport categories. The draft
	// omitted the settlement callback. Neither can cross its stage boundary.
	bad := slices.Clone(cases[:3])
	for i := range bad {
		bad[i].Kind = "webhook"
	}
	if validateExamKinds(bad, kinds) == nil || practiceCase(now, bad) != nil {
		t.Fatal("bare webhook accepted")
	}
	if validateExamKinds(cases[:3], kinds) == nil {
		t.Fatal("missing settlement case accepted")
	}
	delete(p.Workflows, "webhook.refund.settled")
	if validateProgramKinds(p, kinds) == nil {
		t.Fatal("missing settlement workflow accepted")
	}
}
