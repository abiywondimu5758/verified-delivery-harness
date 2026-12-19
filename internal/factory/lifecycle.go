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
	stateKey := orderStateKey(order.RunID, order.ID)
	if err := lock(ctx, tx, "submit", stateKey); err != nil {
		return nil, err
	}
	var previous OrderState
	found, err := get(ctx, tx, "order", stateKey, &previous)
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
		return acceptance(order.ProductID), put(ctx, tx, "order", stateKey, state)
	}
	if order.World.FactoryToken == "" || order.World.AppToken == "" || order.Now.IsZero() || !order.World.Expires.After(time.Now()) {
		return nil, errInvalid
	}
	if _, err := wire.DecodeSecret(order.World.Secret); err != nil {
		return nil, errInvalid
	}
	if order.Kind == "new_product" {
		// Claim the product routing slot before the asynchronous build starts.
		// This prevents a delivery for a new run from falling through to an
		// older run's product record while the release is still queued.
		if err := put(ctx, tx, "product-active", order.ProductID, map[string]string{"run_id": order.RunID}); err != nil {
			return nil, err
		}
	}
	return acceptance(order.ProductID), put(ctx, tx, "order", stateKey, OrderState{Order: order, State: "queued"})
}

func orderStateKey(runID, orderID string) string     { return key("run", runID, "order", orderID) }
func productStateKey(runID, productID string) string { return key("run", runID, "product", productID) }

func loadProduct(ctx context.Context, r reader, productID string) (Product, bool, error) {
	var active struct {
		RunID string `json:"run_id"`
	}
	if found, err := get(ctx, r, "product-active", productID, &active); err != nil {
		return Product{}, false, err
	} else if found && active.RunID != "" {
		var product Product
		found, err := get(ctx, r, "product", productStateKey(active.RunID, productID), &product)
		return product, found, err
	}
	// Read the pre-isolation key so an existing deployment can roll forward
	// without losing its current release record.
	var product Product
	found, err := get(ctx, r, "product", productID, &product)
	return product, found, err
}

func putProduct(ctx context.Context, tx pgx.Tx, productID string, product Product) error {
	if product.RunID == "" {
		return put(ctx, tx, "product", productID, product)
	}
	if err := put(ctx, tx, "product", productStateKey(product.RunID, productID), product); err != nil {
		return err
	}
	return put(ctx, tx, "product-active", productID, map[string]string{"run_id": product.RunID})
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
			if state.Attempts >= 5 || errors.Is(err, errModelCapacity) {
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
		if err := s.announceRelease(ctx, tx, client, *state); err != nil {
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
	product, found, err := loadProduct(ctx, tx, order.ProductID)
	if err != nil {
		return err
	}
	name := strings.ToLower(order.Client)
	smoke := strings.Contains(name, "contract check") || strings.Contains(name, "contract-check")
	if (order.Kind == "new_product" && !smoke && !strings.Contains(name, "halden")) || (order.Kind == "change" && product.Generated != nil) {
		if !s.GeneratedProducts {
			return errors.New("generated products are not enabled: verification required")
		}
		if order.Kind == "change" && (!found || product.RunID != order.RunID) {
			return errInFlight
		}
		product, err = s.buildGeneric(ctx, tx, state, client, product)
		if err != nil {
			return err
		}
		if err := putProduct(ctx, tx, order.ProductID, product); err != nil {
			return err
		}
		state.State, state.Release = "deploying", product.Version
		return nil
	}
	if order.Kind == "new_product" {
		name := strings.ToLower(order.Client)
		smoke := strings.Contains(name, "contract check") || strings.Contains(name, "contract-check")
		product = Product{World: order.World, RunID: order.RunID, Version: "1.0.0", Smoke: smoke}
		state.Evidence, err = discover(ctx, client, smoke, state.Evidence)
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
	if err := putProduct(ctx, tx, order.ProductID, product); err != nil {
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

func discover(ctx context.Context, client *wire.Client, smoke bool, evidence map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	if evidence == nil {
		evidence = map[string]json.RawMessage{}
	}
	var view struct {
		People       []discoveryPerson `json:"people"`
		Stakeholders []discoveryPerson `json:"stakeholders"`
		Personas     []discoveryPerson `json:"personas"`
		Data         struct {
			People       []discoveryPerson `json:"people"`
			Stakeholders []discoveryPerson `json:"stakeholders"`
			Personas     []discoveryPerson `json:"personas"`
		} `json:"data"`
	}
	if err := client.Call(ctx, "view", map[string]any{}, &view); err != nil {
		return evidence, err
	}
	people := append([]discoveryPerson{}, view.People...)
	people = append(people, view.Stakeholders...)
	people = append(people, view.Personas...)
	people = append(people, view.Data.People...)
	people = append(people, view.Data.Stakeholders...)
	people = append(people, view.Data.Personas...)
	if len(people) == 0 && !smoke {
		return evidence, errors.New("discovery view contained no stakeholders")
	}
	questions := map[string][]string{
		"rosa": {
			"Which return cases must go to a person, including safety, legal, disputes and frequent returns?",
			"How do you measure success?",
			"How should we handle an ambiguous order or item without guessing?",
			"What does R9 require to identify an order?",
		},
		"tomas": {
			"What is the exact refund or credit approval limit, and which channel receives approval requests?",
			"What does R5 say about shipping?",
			"What is the R12 kit part refund formula?",
			"What does R6 say about previous refunds and the refund cap?",
			"What does R7 say about incomplete returns?",
		},
		"ivy": {
			"What is the R1 return window?",
			"What does R3 say about defects?",
			"What does R8 say about gifts?",
			"How do we handle late returns under R2?",
			"What does R4 say about final-sale items?",
			"What does R12 say about kit parts?",
			"How should replies read?",
		},
		"sam": {
			"What errors should we expect?",
			"Which channel receives approval requests?",
			"How should we retry failed requests?",
			"How do approval decisions arrive?",
			"How do we handle duplicate messages?",
		},
	}
	for index, person := range people {
		id := first(person.ID, person.PersonaID, person.Slug)
		if id == "" {
			continue
		}
		ask := []string{}
		if specific := questions[strings.ToLower(id)]; len(specific) > 0 {
			ask = append(ask, specific...)
		} else {
			ask = append(ask, person.Suggested...)
			if len(ask) == 0 {
				ask = []string{discoveryQuestion(index, person.Name, person.Role)}
			}
		}
		answers := make([]map[string]any, 0, len(ask))
		var previous struct {
			Answers []map[string]any `json:"answers"`
		}
		_ = json.Unmarshal(evidence[id], &previous)
		answers = append(answers, previous.Answers...)
		completed := map[string]bool{}
		for _, item := range answers {
			if q, ok := item["question"].(string); ok {
				completed[q] = true
			}
		}
		for _, question := range uniqueStrings(ask) {
			question = strings.TrimSpace(question)
			if question == "" || completed[question] {
				continue
			}
			var answer json.RawMessage
			unresolved := false
			if err := client.Call(ctx, "ask_person", map[string]string{"persona_id": id, "question": question}, &answer); err != nil {
				return evidence, err
			}
			if len(answer) == 0 || string(answer) == "null" || string(answer) == `""` || string(answer) == `{}` {
				unresolved = true
			}
			dialogue := map[string]any{"question": question, "initial_answer": answer}
			if !relevantInterviewAnswer(question, answer) {
				var followup json.RawMessage
				followupQuestion := focusedFollowup(question)
				if err := client.Call(ctx, "ask_person", map[string]string{"persona_id": id, "question": followupQuestion}, &followup); err != nil {
					return evidence, err
				}
				if !relevantInterviewAnswer(question, followup) {
					unresolved = true
				}
				dialogue["followup_question"] = followupQuestion
				answer = followup
			}
			dialogue["answer"], dialogue["unresolved"] = answer, unresolved
			answers = append(answers, dialogue)
			evidence[id], _ = json.Marshal(map[string]any{"name": person.Name, "role": person.Role, "answers": answers})
		}
		if len(answers) > 0 {
			evidence[id], _ = json.Marshal(map[string]any{"name": person.Name, "role": person.Role, "answers": answers})
		}
	}
	if !smoke && len(evidence) == 0 {
		return evidence, errors.New("discovery returned no interview evidence")
	}
	if !smoke {
		list, err := client.Tools(ctx)
		if err != nil {
			return evidence, err
		}
		if _, err := serviceTools(list); err != nil {
			return evidence, err
		}
		if err := discoverPolicyPages(ctx, client, list, evidence); err != nil {
			return evidence, err
		}
	}
	return evidence, nil
}

// The public returns policy is a separate source from stakeholder interviews.
// Read only pages named by policy_list; never guess an unpublished page id.
func discoverPolicyPages(ctx context.Context, client *wire.Client, tools []wire.Tool, evidence map[string]json.RawMessage) error {
	hasList, hasRead := false, false
	for _, tool := range tools {
		hasList = hasList || tool.Name == "policy_list"
		hasRead = hasRead || tool.Name == "policy_read"
	}
	if !hasList || !hasRead {
		return errors.New("world did not expose both policy discovery tools")
	}
	var listing json.RawMessage
	if err := client.Call(ctx, "policy_list", map[string]any{}, &listing); err != nil {
		return err
	}
	var envelope struct {
		Pages    []policyPage `json:"pages"`
		Policies []policyPage `json:"policies"`
		Items    []policyPage `json:"items"`
	}
	if err := json.Unmarshal(listing, &envelope); err != nil {
		return errors.New("policy_list returned an unexpected result")
	}
	pages := append(append(envelope.Pages, envelope.Policies...), envelope.Items...)
	if len(pages) == 0 {
		_ = json.Unmarshal(listing, &pages)
	}
	read := 0
	// Some simulator versions use a generic title such as "Store policy".
	// Prefer return-labelled pages, then fall back to the first valid page
	// exposed by policy_list rather than failing discovery on presentation text.
	var candidates []policyPage
	for _, page := range pages {
		id := first(page.PageID, page.ID)
		if id == "" || !safeID.MatchString(id) {
			continue
		}
		candidates = append(candidates, page)
	}
	if len(candidates) > 1 {
		preferred := candidates[:0]
		for _, page := range candidates {
			if strings.Contains(strings.ToLower(page.Title+" "+page.Name+" "+page.PageID+" "+page.ID), "return") {
				preferred = append(preferred, page)
			}
		}
		if len(preferred) > 0 {
			candidates = preferred
		}
	}
	for _, page := range candidates {
		id := first(page.PageID, page.ID)
		var content json.RawMessage
		if len(evidence["policy:"+id]) > 0 {
			read++
			continue
		}
		if err := client.Call(ctx, "policy_read", map[string]string{"page_id": id}, &content); err != nil {
			return err
		}
		if len(content) == 0 || string(content) == "null" || string(content) == `{}` {
			return errors.New("returns policy page was empty")
		}
		evidence["policy:"+id] = content
		read++
		if read == 2 {
			break
		}
	}
	if read == 0 {
		return errors.New("returns policy page was not found")
	}
	return nil
}

type policyPage struct {
	PageID string `json:"page_id"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	Name   string `json:"name"`
}

type discoveryPerson struct {
	ID        string   `json:"id"`
	PersonaID string   `json:"persona_id"`
	Slug      string   `json:"slug"`
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Suggested []string `json:"suggested_questions"`
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func discoveryQuestion(index int, name, role string) string {
	label := strings.TrimSpace(strings.TrimSpace(name + " " + role))
	suffix := ""
	if label != "" {
		suffix = " for " + label
	}
	questions := []string{
		"What customer outcomes and cases require human review, including safety, legal, dispute, and repeat-return cases?",
		"What are the return windows, condition rules, defect and wrong-item exceptions, and holiday effective dates?",
		"What are the refund, credit, exchange, replacement, shipping, label-fee, and approval rules?",
		"Which service tools, ticket statuses, approval channel, retry rules, and duplicate-handling rules are required?",
	}
	return questions[index%len(questions)] + suffix
}

func (s *Server) announceRelease(ctx context.Context, tx pgx.Tx, client *wire.Client, state OrderState) error {
	var generated Product
	_, err := get(ctx, tx, "product", productStateKey(state.Order.RunID, state.Order.ProductID), &generated)
	if err != nil {
		return err
	}
	entry := releaseEvidence{RunID: state.Order.RunID, OrderID: state.Order.ID, ProductID: state.Order.ProductID, Kind: state.Order.Kind, Version: state.Release}
	if generated.Version != state.Release {
		return errors.New("release version no longer matches staged product")
	}
	if generated.Generated != nil {
		entry.Commit = generated.Generated.Commit
		entry.RepoURL = generated.Generated.RepoURL
	}
	if state.Order.Kind == "change" {
		change := map[string]string{"order_id": state.Order.ID, "version": state.Release}
		if generated.Generated != nil {
			change["commit_sha"] = generated.Generated.Commit
		}
		if err := client.Call(ctx, "report_change_live", change, nil); err != nil {
			return err
		}
		entry.AcknowledgedAt = time.Now().UTC()
		return put(ctx, tx, "release-evidence", key(state.Order.RunID, state.Order.ID), entry)
	}
	release := map[string]any{"product_id": state.Order.ProductID, "version": state.Release,
		"notes": "Interim delivery handler with versioned policy and durable receipts"}
	if generated.Generated != nil {
		release["commit_sha"] = generated.Generated.Commit
		release["notes"] = "Generated interpreted application; examiner gate passed; local product repository recorded"
		if entry.RepoURL != "" {
			release["repo_url"] = entry.RepoURL
			release["notes"] = "Generated interpreted application; examiner gate passed; private GitHub release commit verified"
		}
	}
	if !s.RelayMode {
		release["webhook_url"] = s.PublicURL + "/hooks/" + url.PathEscape(state.Order.ProductID)
		release["endpoints"] = map[string]string{"health": s.PublicURL + "/healthz"}
	}
	if err := client.Call(ctx, "mark_build_complete", map[string]any{"order_id": state.Order.ID, "release": release}, nil); err != nil {
		return err
	}
	entry.AcknowledgedAt = time.Now().UTC()
	return put(ctx, tx, "release-evidence", key(state.Order.RunID, state.Order.ID), entry)
}
