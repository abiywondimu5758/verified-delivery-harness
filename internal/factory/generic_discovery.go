package factory

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
)

type discoveryQuestionPlan struct {
	Questions []struct {
		PersonaID string `json:"persona_id"`
		Question  string `json:"question"`
	} `json:"questions"`
}

const discoveryPlanInstruction = `Plan discovery questions for a client application. Return JSON {"questions":[{"persona_id":"verified ID","question":"specific question"}]}. Use only supplied people IDs, ask every role, and prefer their suggested_questions verbatim. Name the actual business topics from the brief and policies. Cover missing decision rules, exception boundaries, required evidence, authority, scheduled kinds/deadlines, failures/retries, duplicate events, success criteria and change timing. For a change, ask about the requested change, its effective boundary and exceptions. Use the prior evidence to avoid re-asking unchanged rules. Avoid generic questions. At most 12 questions total, each at most 500 characters. Do not invent answers.`

func validateDiscoveryPlan(plan discoveryQuestionPlan, allowed map[string]bool) error {
	if len(plan.Questions) == 0 || len(plan.Questions) > 12 {
		return errors.New("invalid discovery plan size")
	}
	covered := map[string]bool{}
	for _, q := range plan.Questions {
		if !allowed[q.PersonaID] || len([]rune(q.Question)) == 0 || len([]rune(q.Question)) > 500 {
			return errors.New("discovery question has unsupported identity or length")
		}
		covered[q.PersonaID] = true
	}
	for id := range allowed {
		if !covered[id] {
			return errors.New("discovery plan omitted a stakeholder")
		}
	}
	return nil
}

func (s *Server) discoverGeneric(ctx context.Context, tx pgx.Tx, state *OrderState, client *wire.Client, previous Product, people []map[string]any) error {
	allowed := map[string]bool{}
	for _, person := range people {
		id, _ := person["id"].(string)
		if id == "" {
			id, _ = person["persona_id"].(string)
		}
		if id != "" {
			allowed[id] = true
		}
	}
	if len(allowed) == 0 {
		// A valid JSON object can still be an incomplete discovery response.
		// Allow the next worker pass to fetch a usable view.
		state.DiscoveryView = nil
		return errors.New("generic discovery has no verified stakeholder identities")
	}
	var plan discoveryQuestionPlan
	if len(state.Evidence["discovery-plan"]) > 0 {
		if err := json.Unmarshal(state.Evidence["discovery-plan"], &plan); err != nil {
			return err
		}
	} else {
		if err := s.Store.reserveGeneration(ctx, state.Order, 2); err != nil {
			return err
		}
		var prior struct {
			Evidence map[string]json.RawMessage `json:"evidence"`
		}
		if previous.Generated != nil {
			if err := json.Unmarshal(previous.Generated.Mold, &prior); err != nil {
				return err
			}
		}
		request, err := json.Marshal(redactWorldEvidence(state.Order.World, map[string]any{
			"request": state.Order.Text, "kind": state.Order.Kind, "people": people,
			"current_evidence": state.Evidence, "prior_evidence": prior.Evidence,
		}))
		if err != nil {
			return err
		}
		model := s.meterModel(ctx, generationModel(s.Models[0]), state.Order, "plan-discovery")
		started := time.Now()
		var usage *wire.Usage
		model.OnUsage = func(u wire.Usage) { usage = &u }
		if err := model.GenerateJSON(ctx, discoveryPlanInstruction, string(request), 3500, &plan); err != nil {
			return errors.Join(err, s.recordStage(ctx, tx, state, "plan-discovery", model, started, usage, "", "failed"))
		}
		if err := validateDiscoveryPlan(plan, allowed); err != nil {
			return errors.Join(err, s.recordStage(ctx, tx, state, "plan-discovery", model, started, usage, "", "failed"))
		}
		if err := s.stageRecord(ctx, tx, state, "plan-discovery", model, started, usage, ""); err != nil {
			return err
		}
		state.Evidence["discovery-plan"], _ = json.Marshal(plan)
	}
	if err := validateDiscoveryPlan(plan, allowed); err != nil {
		delete(state.Evidence, "discovery-plan")
		return err
	}
	for _, q := range plan.Questions {
		k := "interview:" + key(q.PersonaID, q.Question)
		if len(state.Evidence[k]) > 0 {
			continue
		}
		if len(state.Evidence) >= 60 {
			return errors.New("discovery evidence budget exhausted")
		}
		var answer any
		if err := client.Call(ctx, "ask_person", map[string]any{"persona_id": q.PersonaID, "question": q.Question}, &answer); err != nil {
			return err
		}
		state.Evidence[k], _ = json.Marshal(map[string]any{"persona_id": q.PersonaID, "question": q.Question, "answer": answer})
	}
	return nil
}
