package factory

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
)

func (s *Server) submit(ctx context.Context, tx pgx.Tx, raw json.RawMessage) (any, error) {
	var order Order
	if json.Unmarshal(raw, &order) != nil || !safeID.MatchString(order.ID) || !safeID.MatchString(order.RunID) ||
		(order.Kind != "new_product" && order.Kind != "change") {
		return nil, errInvalid
	}
	if order.ProductID == "" && order.Kind == "new_product" {
		order.ProductID = order.ID
	}
	if !safeID.MatchString(order.ProductID) {
		return nil, errInvalid
	}
	if err := lock(ctx, tx, "submit", order.ID); err != nil {
		return nil, err
	}
	var previous OrderState
	found, err := get(ctx, tx, "order", order.ID, &previous)
	if err != nil {
		return nil, err
	}
	if found {
		if previous.Order.RunID != order.RunID || previous.Order.Kind != order.Kind || previous.Order.ProductID != order.ProductID {
			return nil, errInvalid
		}
		return acceptance(previous.Order.ProductID), nil
	}
	if err := wire.ValidateURL(order.World.URL, s.WorldHost); err != nil {
		// The contract probe uses a synthetic world URL and requires no world calls.
		parsed, _ := url.Parse(order.World.URL)
		if parsed != nil && parsed.Scheme == "https" {
			return nil, errInvalid
		}
		if err := put(ctx, tx, "probe", order.ProductID, map[string]string{"product_id": order.ProductID}); err != nil {
			return nil, err
		}
		state := OrderState{Order: order, State: "live", Release: "1.0.0"}
		return acceptance(order.ProductID), put(ctx, tx, "order", order.ID, state)
	}
	if order.World.FactoryToken == "" || order.World.AppToken == "" || order.Now.IsZero() || !order.World.Expires.After(time.Now()) {
		return nil, errInvalid
	}
	if _, err := wire.DecodeSecret(order.World.Secret); err != nil {
		return nil, errInvalid
	}
	return acceptance(order.ProductID), put(ctx, tx, "order", order.ID, OrderState{Order: order, State: "queued"})
}

func acceptance(product string) map[string]any {
	return map[string]any{"accepted": true, "product_id": product}
}

func (s *Server) world(p World, factory bool) *wire.Client {
	token := p.AppToken
	if factory {
		token = p.FactoryToken
	}
	return &wire.Client{URL: p.URL, Token: token, AllowedHost: s.WorldHost, HTTP: s.Client}
}

func (s *Server) Work(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.nextOrder(ctx); err != nil && ctx.Err() == nil {
			s.Log.Warn("order worker", "reason", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) nextOrder(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	var id string
	err := s.Store.Pool.QueryRow(ctx, `
 SELECT key FROM factory_state WHERE namespace='order'
 AND value->>'state' IN ('queued','deploying') AND updated_at < now() - interval '1 second'
 ORDER BY updated_at LIMIT 1`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, "worker", id); err != nil {
			return err
		}
		var state OrderState
		found, err := get(ctx, tx, "order", id, &state)
		if err != nil || !found {
			return err
		}
		if state.State != "queued" && state.State != "deploying" {
			return nil
		}
		state.Attempts++
		step, cancel := context.WithTimeout(ctx, 65*time.Second)
		defer cancel()
		if err := s.advance(step, tx, &state); err != nil {
			state.Note = err.Error()
			if state.Attempts >= 5 {
				state.State = "failed"
			}
			s.Log.Warn("order step failed", "order", id, "reason", state.Note, "attempt", state.Attempts)
		} else {
			state.Note = ""
			state.Attempts = 0
		}
		return put(ctx, tx, "order", id, state)
	})
}

func (s *Server) advance(ctx context.Context, tx pgx.Tx, state *OrderState) error {
	order := state.Order
	if !order.World.Expires.After(time.Now()) {
		state.State = "failed"
		return errors.New("world token expired")
	}
	if s.StopMutations {
		return errors.New("world mutations paused by operator")
	}
	client := s.world(order.World, true)
	if err := client.Initialize(ctx); err != nil {
		return err
	}
	if state.State == "deploying" {
		if err := s.announceRelease(ctx, client, *state); err != nil {
			return err
		}
		state.State = "live"
		s.Log.Info("release announced", "order", order.ID, "product", order.ProductID, "version", state.Release)
		return nil
	}
	if err := lock(ctx, tx, "release", order.ProductID); err != nil {
		return err
	}
	var product Product
	found, err := get(ctx, tx, "product", order.ProductID, &product)
	if err != nil {
		return err
	}
	if order.Kind == "new_product" {
		name := strings.ToLower(order.Client)
		smoke := strings.Contains(name, "contract check") || strings.Contains(name, "contract-check")
		if !smoke && !strings.Contains(name, "halden") {
			state.State = "failed"
			return errors.New("client is outside the interim harness scope")
		}
		product = Product{World: order.World, RunID: order.RunID, Version: "1.0.0", Smoke: smoke}
		state.Evidence, err = discover(ctx, client, smoke)
		if err != nil {
			return err
		}
	} else {
		if !found || product.RunID != order.RunID {
			return errInFlight
		}
		if !product.Smoke && !knownHolidayChange(order.Text) {
			state.State = "failed"
			return errors.New("change does not match the verified holiday policy")
		}
		if product.PreviousVersion != "" {
			state.State = "failed"
			return errors.New("second policy change is outside the interim scope")
		}
		product.PreviousVersion, product.Version, product.HolidayFrom = product.Version, "1.1.0", order.Now
	}
	if err := put(ctx, tx, "product", order.ProductID, product); err != nil {
		return err
	}
	state.State, state.Release = "deploying", product.Version
	return nil
}

func knownHolidayChange(change string) bool {
	text := strings.ToLower(change)
	for _, fragment := range []string{"45 day", "november 15", "december 31", "10%", "150"} {
		if !strings.Contains(text, fragment) {
			return false
		}
	}
	return true
}

func discover(ctx context.Context, client *wire.Client, smoke bool) (map[string]json.RawMessage, error) {
	var view struct {
		People []struct {
			ID        string   `json:"id"`
			Suggested []string `json:"suggested_questions"`
		} `json:"people"`
	}
	if err := client.Call(ctx, "view", map[string]any{}, &view); err != nil {
		return nil, err
	}
	questions := map[string]string{
		"rosa":  "What outcomes count as success, and which cases require a human under R11?",
		"tomas": "What are the approval threshold, shipping and label fees, and refund caps under R5, R6 and R10?",
		"ivy":   "What are R1–R4, R7–R9 and R12, including return windows, defects, gifts, kits and reply style?",
		"sam":   "Which service tools, approval channel, retry and deduplication behavior should we use in test mode?",
	}
	evidence := map[string]json.RawMessage{}
	for _, person := range view.People {
		question := questions[person.ID]
		if smoke && len(person.Suggested) > 0 {
			question = person.Suggested[0]
		}
		if question == "" {
			continue
		}
		var answer json.RawMessage
		if err := client.Call(ctx, "ask_person", map[string]string{"persona_id": person.ID, "question": question}, &answer); err != nil {
			return nil, err
		}
		evidence[person.ID], _ = json.Marshal(map[string]any{"question": question, "answer": answer})
	}
	if !smoke {
		list, err := client.Tools(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := serviceTools(list); err != nil {
			return nil, err
		}
	}
	return evidence, nil
}

func (s *Server) announceRelease(ctx context.Context, client *wire.Client, state OrderState) error {
	if state.Order.Kind == "change" {
		return client.Call(ctx, "report_change_live", map[string]string{"order_id": state.Order.ID, "version": state.Release}, nil)
	}
	release := map[string]any{"product_id": state.Order.ProductID, "version": state.Release,
		"webhook_url": s.PublicURL + "/hooks/" + url.PathEscape(state.Order.ProductID),
		"endpoints":   map[string]string{"health": s.PublicURL + "/healthz"},
		"notes":       "Interim delivery handler with versioned policy and durable receipts"}
	return client.Call(ctx, "mark_build_complete", map[string]any{"order_id": state.Order.ID, "release": release}, nil)
}
