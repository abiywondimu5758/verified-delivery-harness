package factory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/halden"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
)

type approval struct {
	Plan plan
	Base string
	Done bool
}

type event struct {
	Type string `json:"type"`
	Data struct {
		ID       string `json:"approval_id"`
		Amount   *int64 `json:"amount"`
		Decision string `json:"decision"`
	} `json:"data"`
}

func (s *Server) applyPlan(ctx context.Context, tx pgx.Tx, svc services, productID, runID, base string, work plan) (string, string, error) {
	decision := work.Decision
	if decision.Action == "replacement" {
		var result struct {
			Status string
			Out    bool `json:"out_of_stock"`
		}
		if err := svc.call(ctx, "payments_replacement", effectArgs(work, base, "replacement"), &result); err != nil {
			return "", "", err
		}
		if result.Out || result.Status == "out_of_stock" {
			work.Case.Facts.Intent = "replacement_unavailable"
			work.Decision = halden.Decide(work.Case)
			decision = work.Decision
		}
	}
	if decision.Approval {
		amount := decision.Cents + decision.Shipping
		var result struct {
			ID string `json:"approval_id"`
		}
		err := svc.call(ctx, "teamchat_request_approval", arguments{
			"channel": "refund-approvals", "subject": work.Ticket, "ticket_id": work.Ticket,
			"amount": amount, "amount_cents": amount, "summary": decision.Reply,
			"message": decision.Reply, "idempotency_key": key(base, "approval"),
		}, &result)
		if err != nil {
			return "", "", err
		}
		if result.ID == "" {
			return "", "", errors.New("approval response omitted approval id")
		}
		if err := svc.call(ctx, "helpdesk_note", arguments{"ticket_id": work.Ticket, "text": "Awaiting refund approval.", "note": "Awaiting refund approval.", "body": "Awaiting refund approval.", "idempotency_key": key(base, "approval-note")}, nil); err != nil {
			return "", "", err
		}
		if err := put(ctx, tx, "approval", key(runID, productID, result.ID), approval{Plan: work, Base: base}); err != nil {
			return "", "", err
		}
		return "deferred", "Awaiting approval under R10", nil
	}
	if err := finish(ctx, svc, work, base); err != nil {
		return "", "", err
	}
	return "handled", decision.Reply, nil
}

func effectArgs(work plan, base, operation string) arguments {
	d := work.Decision
	args := arguments{
		"order_id": work.Order, "line_id": work.Line, "line_item_id": work.Line, "ticket_id": work.Ticket,
		"amount": d.Cents, "amount_cents": d.Cents, "shipping_fee": d.Shipping, "shipping_amount": d.Shipping,
		"shipping_cents": d.Shipping, "shipping_refund": d.Shipping, "refund_shipping": d.Shipping > 0,
		"free": d.FreeLabel, "label_fee": int64(800), "fee": int64(800),
		"quantity": 1, "method": "original_payment_method", "reason": "Halden Trail returns policy",
		"idempotency_key": key(base, operation),
	}
	if d.FreeLabel {
		args["label_fee"] = 0
		args["fee"] = 0
	}
	if work.Part != "" {
		args["part_id"] = work.Part
	}
	if work.Exchange != "" {
		args["sku"] = work.Exchange
		args["replacement_sku"] = work.Exchange
		args["exchange_sku"] = work.Exchange
	}
	return args
}

func finish(ctx context.Context, svc services, work plan, base string) error {
	d := work.Decision
	switch d.Action {
	case "refund", "credit", "exchange":
		tool := "payments_" + d.Action
		args := effectArgs(work, base, d.Action)
		if d.Shipping > 0 {
			supported, err := svc.args(tool, args)
			if err != nil {
				return err
			}
			explicit := false
			for _, field := range []string{"shipping_fee", "shipping_amount", "shipping_cents", "shipping_refund", "refund_shipping"} {
				if _, ok := supported[field]; ok {
					explicit = true
					break
				}
			}
			if !explicit {
				return errors.New("world refund schema has no explicit shipping field")
			}
		}
		if err := svc.call(ctx, tool, args, nil); err != nil {
			return err
		}
	}
	if d.Action == "refund" || d.Action == "credit" || d.Action == "exchange" || d.Action == "replacement" {
		if err := svc.call(ctx, "payments_label", effectArgs(work, base, "label"), nil); err != nil {
			return err
		}
	}
	return reply(ctx, svc, work.Ticket, base, d.Reply, d.Status)
}

func reply(ctx context.Context, svc services, ticket, base, message, status string) error {
	message += "\nHalden Trail Support"
	if err := svc.call(ctx, "helpdesk_reply", arguments{"ticket_id": ticket, "text": message, "body": message, "message": message, "reply": message, "idempotency_key": key(base, "reply")}, nil); err != nil {
		return err
	}
	return svc.call(ctx, "helpdesk_set_status", arguments{"ticket_id": ticket, "status": status, "idempotency_key": key(base, "status")}, nil)
}

func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("product")
	if !safeID.MatchString(productID) {
		http.Error(w, "invalid product", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	product, found, err := loadProduct(ctx, s.Store.Pool, productID)
	if err != nil {
		http.Error(w, "temporarily unavailable", 503)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	body, err := readBody(w, r)
	if err != nil {
		http.Error(w, "invalid request body", 400)
		return
	}
	secret, err := wire.DecodeSecret(product.World.Secret)
	if err != nil || !wire.Verify(r.Header, body, secret, time.Now()) {
		http.Error(w, "invalid signature", 401)
		return
	}
	var incoming event
	if json.Unmarshal(body, &incoming) != nil {
		http.Error(w, "invalid event", 400)
		return
	}
	if incoming.Type != "approval.decided" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	data := incoming.Data
	if data.ID == "" || data.Amount == nil || (data.Decision != "approved" && data.Decision != "rejected") {
		http.Error(w, "invalid approval event", 400)
		return
	}
	queued := approvalEvent{Product: productID, RunID: product.RunID, Event: incoming}
	id := key(product.RunID, productID, data.ID)
	message := key(product.RunID, productID, r.Header.Get("webhook-id"))
	err = s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, "event-message", message); err != nil {
			return err
		}
		var received map[string]string
		seen, err := get(ctx, tx, "event-message", message, &received)
		if err != nil || seen {
			return err
		}
		if err := lock(ctx, tx, "event", id); err != nil {
			return err
		}
		var previous approvalEvent
		exists, err := get(ctx, tx, "event", id, &previous)
		if err != nil {
			return err
		}
		if !exists {
			if err := put(ctx, tx, "event", id, queued); err != nil {
				return err
			}
		}
		return put(ctx, tx, "event-message", message, map[string]string{"event_id": id})
	})
	if err != nil {
		http.Error(w, "temporarily unavailable", 503)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

type approvalEvent struct {
	Product  string
	RunID    string `json:"run_id,omitempty"`
	Event    event
	Done     bool `json:"done"`
	Error    string
	Attempts int
}

func (s *Server) WorkApprovals(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.nextApproval(ctx); err != nil && ctx.Err() == nil {
			s.Log.Warn("approval worker", "reason", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) nextApproval(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	var id string
	err := s.Store.Pool.QueryRow(ctx, `SELECT key FROM factory_state WHERE namespace='event'
 AND value->>'done'='false' AND updated_at < now() - interval '1 second' ORDER BY updated_at LIMIT 1`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, "approval-worker", id); err != nil {
			return err
		}
		var item approvalEvent
		found, err := get(ctx, tx, "event", id, &item)
		if err != nil || !found || item.Done {
			return err
		}
		step, stop := context.WithTimeout(ctx, 50*time.Second)
		defer stop()
		err = s.applyApproval(step, tx, id, item)
		if err != nil {
			item.Attempts++
			item.Error = err.Error()
			item.Done = item.Attempts >= 12
		} else {
			item.Done = true
			item.Error = ""
		}
		return put(ctx, tx, "event", id, item)
	})
}

func (s *Server) applyApproval(ctx context.Context, tx pgx.Tx, id string, item approvalEvent) error {
	var pending approval
	found, err := get(ctx, tx, "approval", id, &pending)
	if err != nil || !found {
		return firstError(err, errInFlight)
	}
	if pending.Done {
		return nil
	}
	d := pending.Plan.Decision
	if *item.Event.Data.Amount != d.Cents+d.Shipping {
		return errors.New("approval amount differs from recorded plan")
	}
	product, found, err := loadProduct(ctx, tx, item.Product)
	if item.RunID != "" {
		found, err = get(ctx, tx, "product", productStateKey(item.RunID, item.Product), &product)
	}
	if err != nil || !found || s.StopMutations || !product.World.Expires.After(time.Now()) {
		return firstError(err, errInFlight)
	}
	svc, err := connectServices(ctx, s.world(product.World, false))
	if err != nil {
		return err
	}
	if item.Event.Data.Decision == "approved" {
		err = finish(ctx, svc, pending.Plan, pending.Base)
	} else {
		err = reply(ctx, svc, pending.Plan.Ticket, pending.Base, "The request was declined after review [R10].", halden.Human)
	}
	if err != nil {
		return err
	}
	pending.Done = true
	return put(ctx, tx, "approval", id, pending)
}
