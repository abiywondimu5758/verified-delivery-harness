package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGenericLifecycleScheduledWorkAndRepeatedChanges(t *testing.T) {
	testLifecycle(t, false)
}
func TestGenericExamAndBuilderRecovery(t *testing.T) {
	testLifecycle(t, true)
}
func TestGenericWorkerRecoveryAndPublicationRetry(t *testing.T) {
	testLifecycleMode(t, true, true)
}
func testLifecycle(t *testing.T, recovery bool) { testLifecycleMode(t, recovery, false) }
func testLifecycleMode(t *testing.T, recovery, worker bool) {
	database := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if database == "" {
		t.Skip("FACTORY_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var program product.Program
	if err := json.Unmarshal([]byte(`{"workflows":{"schedule.daily":[{"id":"send","tool":"report_send","args":{"date":{"$ref":"input.virtual_now"}}},{"id":"done","return":{"status":"handled","summary":"Sent"}}]}}`), &program); err != nil {
		t.Fatal(err)
	}
	program.Identities = map[string]any{"schedule.daily": map[string]any{"$ref": "input.virtual_now"}}
	cases := []product.Case{}
	for _, date := range []string{"2026-12-17T00:00:00Z", "2026-12-18T00:00:00Z", "2026-12-19T00:00:00Z"} {
		cases = append(cases, product.Case{Name: date, Kind: "schedule.daily", Input: map[string]any{"virtual_now": date}, Calls: []product.ExpectedCall{{Tool: "report_send", Args: map[string]any{"date": date}, Result: map[string]any{"ok": true}}}, Output: map[string]any{"status": "handled", "summary": "Sent"}})
	}
	cases[0].Name = "private-test-marker"
	for i := range cases {
		cases[i].Evidence = []string{"Send daily reports"}
		cases[i].Requirement = "daily_report"
	}
	requirements := []requirement{{ID: "daily_report", Kind: "schedule.daily", Source: "Send daily reports", Tools: []string{"report_send"}, Status: "handled"}}
	modelCalls, worldEffects, announcements, practiceEffects := 0, 0, 0, 0
	breakBuild := false
	failBuilderOnce := !recovery
	exams, builds, views := 0, 0, 0
	changeQuestions := 0
	httpClient := &http.Client{Transport: doRequest(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "simhours.example" {
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				return nil, err
			}
			raw, _ := json.Marshal(body)
			if strings.Contains(string(raw), "must-never-leave-world") {
				t.Fatal("world credential leaked to model")
			}
			modelCalls++
			isExaminer := strings.Contains(string(raw), "You are an independent examiner")
			isPlanner := strings.Contains(string(raw), "Plan discovery questions")
			if !isExaminer && !isPlanner && failBuilderOnce {
				failBuilderOnce = false
				return nil, context.DeadlineExceeded
			}
			var answer any = map[string]any{"program": program}
			if breakBuild && !isExaminer && !isPlanner {
				data, _ := json.Marshal(program)
				var broken product.Program
				_ = json.Unmarshal(data, &broken)
				broken.Workflows["schedule.daily"][1].Return = map[string]any{"status": "rejected", "summary": "Incorrect release"}
				answer = map[string]any{"program": broken}
			}
			if isPlanner {
				question := "Which date does schedule.daily send in report_send?"
				if strings.Contains(string(raw), "confirmed revision") {
					if !strings.Contains(string(raw), "prior_evidence") || !strings.Contains(string(raw), "No financial actions") {
						t.Fatal("change planner did not receive prior evidence")
					}
					question = "When does this revision take effect for a queued report?"
				}
				answer = map[string]any{"questions": []map[string]any{{"persona_id": "operations", "question": question}}}
			} else if isExaminer {
				exams++
				if recovery && exams == 1 {
					answer = map[string]any{"requirements": requirements, "cases": cases[:2]}
				} else {
					if recovery && exams == 2 && !strings.Contains(string(raw), "3 to 40 cases") {
						t.Fatal("missing examiner feedback")
					}
					answer = map[string]any{"requirements": requirements, "cases": cases}
				}
			} else if strings.Contains(string(raw), "approval boundary") {
				t.Fatal("examiner cases leaked to builder")
			}
			if recovery && !isPlanner && !isExaminer {
				builds++
				if strings.Contains(string(raw), "private-test-marker") {
					t.Fatal("private case leaked to builder")
				}
				switch builds {
				case 1:
					wrong := program
					wrong.Workflows = map[string][]product.Step{"schedule.daily": append([]product.Step{{ID: "unexpected", Tool: "factory_state_get", Args: map[string]any{"key": "unexpected"}}}, program.Workflows["schedule.daily"]...)}
					answer = map[string]any{"program": wrong}
				case 2:
					if !strings.Contains(string(raw), "tool sequence") {
						t.Fatal("missing gate feedback")
					}
					answer = map[string]any{"program": map[string]any{"workflows": nil}}
				case 3:
					answer = map[string]any{}
				case 4:
					if !strings.Contains(string(raw), "unexpected") || !strings.Contains(string(raw), "nonempty workflows") {
						t.Fatal("lost previous draft or repair feedback")
					}
					answer = program
				}
			}
			content, _ := json.Marshal(answer)
			return mockResponse(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(content)}}}}), nil
		}
		var request wire.Request
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
			return nil, err
		}
		var result any = map[string]any{}
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-06-18"}
		case "tools/list":
			return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"tools": []wire.Tool{{Name: "practice_reset", InputSchema: schema(map[string]any{})}, {Name: "helpdesk_search", InputSchema: schema(map[string]any{"query": stringType}, "query")}, {Name: "report_send", InputSchema: schema(map[string]any{"date": stringType, "idempotency_key": stringType}, "date")}}}}), nil
		case "tools/call":
			var call wire.Call
			_ = json.Unmarshal(request.Params, &call)
			switch call.Name {
			case "view":
				views++
				result = map[string]any{"poll_number": views, "brief": "Send daily reports", "scenario": map[string]any{"instruction_md": "The job is `schedule.daily`."}, "people": []map[string]any{{"id": "operations"}}, "world": map[string]any{"factory_token": "must-never-leave-world"}}
			case "ask_person":
				if strings.Contains(string(call.Arguments), "queued report") {
					changeQuestions++
				}
				result = map[string]any{"reply": "schedule.daily provides virtual_now; call report_send with that date. Return handled and summary Sent. No financial actions."}
			case "mark_build_complete", "report_change_live":
				announcements++
				result = map[string]any{"ok": true}
			case "helpdesk_search":
				t.Fatal("build sent a practice search without a verified query")
			case "practice_reset":
				result = map[string]any{"reset": true}
			case "report_send":
				if strings.Contains(req.Header.Get("Authorization"), "must-never-leave-world") {
					practiceEffects++
				} else {
					worldEffects++
				}
				result = map[string]any{"sent": true}
			default:
				t.Fatalf("unexpected world tool %s", call.Name)
			}
		}
		return mockResponse(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"structuredContent": result}}), nil
	})}
	s := &Server{Store: Store{Pool: pool}, WorldHost: "simhours.example", Client: httpClient, Models: []wire.Model{{Provider: "gemini", Name: "fixture", Key: "fixture", HTTP: httpClient}}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), GeneratedProducts: true, ProductRoot: t.TempDir(), RelayMode: true}
	if err := s.Store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run := fmt.Sprintf("generic-audit-%d", time.Now().UnixNano())
	state := OrderState{State: "queued", Order: Order{ID: "new", RunID: run, ProductID: "product-" + run, Client: "Synthetic Daily Reports", Now: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Kind: "new_product", Text: "Send daily reports", World: World{URL: "https://simhours.example/mcp", FactoryToken: "must-never-leave-world", AppToken: "fixture", Expires: time.Now().Add(time.Hour)}}}
	defer func() {
		_, err := pool.Exec(context.Background(), "delete from factory_state where namespace='order' and value->'order'->>'run_id'=$1", run)
		if err != nil {
			t.Error(err)
		}
	}()
	workerStep := func() error {
		id := orderStateKey(run, state.Order.ID)
		if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error {
			if err := put(ctx, tx, "order", id, state); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "update factory_state set updated_at=now()-interval '100 years' where namespace='order' and key=$1", id)
			return err
		}); err != nil {
			return err
		}
		restarted := *s
		if err := restarted.nextOrder(ctx); err != nil {
			return err
		}
		found, err := get(ctx, pool, "order", id, &state)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("missing worker checkpoint")
		}
		return nil
	}
	// Persist and reload exactly as a subsequent worker transaction would.
	failures := []string{"provider_timeout"}
	if recovery {
		failures = []string{"3 to 40 cases", "effect 1 calls factory_state_get", "nonempty workflows", "nonempty workflows"}
	}
	for idx, want := range failures {
		if worker {
			if err := workerStep(); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(state.Note, want) || state.State == "failed" {
				t.Fatal("worker failed early", idx, state.State, state.Note)
			}
		} else {
			if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error {
				if err := s.advance(ctx, tx, &state); err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("attempt %d expected %s got %v", idx+1, want, err)
				}
				return put(ctx, tx, "order", orderStateKey(run, "new"), state)
			}); err != nil {
				t.Fatal(err)
			}
		}
		state = OrderState{}
		if found, err := get(ctx, pool, "order", orderStateKey(run, "new"), &state); err != nil || !found {
			t.Fatal("checkpoint", err)
		}
		if recovery && idx == 0 {
			var cached examination
			if found, err := get(ctx, pool, "examiner", key(run, "new"), &cached); err != nil || found || builds != 0 {
				t.Fatal("invalid exam cached or built", err)
			}
		}
		if recovery && idx >= 1 && !strings.Contains(string(state.Draft), "unexpected") {
			t.Fatal("draft replaced")
		}
	}
	var publishedCommit string
	publicationCalls := 0
	s.PublishProduct = func(_ context.Context, root, runID, productID, commit string) (string, error) {
		if root != s.ProductRoot || runID != run || productID != state.Order.ProductID || len(commit) != 40 {
			t.Fatal("publication did not receive the pinned product commit")
		}
		publicationCalls++
		if worker && publicationCalls == 1 {
			return "", fmt.Errorf("synthetic Git push timeout")
		}
		if worker && publishedCommit != "" && state.Order.Kind == "new_product" && publishedCommit != commit {
			t.Fatal("publication retry changed commit")
		}
		publishedCommit = commit
		return "https://github.com/fixture/private-product", nil
	}
	wantFailed, wantReleases := 1, 3
	if recovery {
		wantFailed, wantReleases = 3, 2
	}
	var failedStages int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM factory_state WHERE namespace='stage-ledger'
		AND value->>'run_id'=$1 AND value->>'outcome'='failed' AND value->>'stage'='build-and-gate'`, run).Scan(&failedStages); err != nil || failedStages != wantFailed {
		t.Fatalf("failed build was not recorded: %d, %v", failedStages, err)
	}
	for i := 0; i < wantReleases; i++ {
		if i > 0 {
			state.Order.ID = fmt.Sprintf("change-%d", i)
			state.Order.Kind = "change"
			state.Order.Text = "Continue daily reports under this confirmed revision"
			state.State = "queued"
			state.Evidence = nil
			state.DiscoveryView = nil
		}
		var err error
		if worker {
			if i == 0 {
				if err := workerStep(); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(state.Note, "synthetic Git push timeout") {
					t.Fatal("expected publication timeout", state.Note)
				}
			}
			err = workerStep()
		} else {
			err = s.Store.Transaction(ctx, func(tx pgx.Tx) error { return s.advance(ctx, tx, &state) })
		}

		if err != nil {
			t.Fatal(err)
		}
		if state.State != "deploying" {
			t.Fatal("gate did not stage release", state.State)
		}
		if worker {
			err = workerStep()
		} else {
			err = s.Store.Transaction(ctx, func(tx pgx.Tx) error { return s.advance(ctx, tx, &state) })
		}
		if err != nil {
			t.Fatal(err)
		}

		if state.State != "live" {
			t.Fatal("release not live")
		}
		var record releaseEvidence
		found, err := get(ctx, pool, "release-evidence", key(run, state.Order.ID), &record)
		if err != nil || !found || record.Commit != publishedCommit || record.RepoURL != "https://github.com/fixture/private-product" {
			t.Fatalf("release did not record the verified publication: %v %v", found, err)
		}
		if recovery && i == 0 {
			var control RunControl
			if found, err := get(ctx, pool, "run-control", run, &control); err != nil || !found || control.ModelCalls != 7 || control.MaxModelCalls != 10 || exams != 2 || builds != 4 || views != 1 {
				t.Fatal("budget or cache", control, exams, builds, views, err)
			}
			if err := s.Store.reserveGeneration(ctx, state.Order, 0); err != errModelCapacity {
				t.Fatal("change reserve spent", err)
			}
			var failed, passed int
			if err := pool.QueryRow(ctx, `select count(*) filter(where value->>'outcome'='failed'),count(*) filter(where value->>'outcome'='passed') from factory_state where namespace='stage-ledger' and value->>'stage'='examine' and value->>'run_id'=$1`, run).Scan(&failed, &passed); err != nil || failed != 1 || passed != 1 {
				t.Fatal("exam ledger", failed, passed, err)
			}
		}
	}
	version := fmt.Sprintf("1.%d.0", wantReleases-1)
	if state.Release != version || announcements != wantReleases || modelCalls != 10 || practiceEffects != wantReleases || changeQuestions != wantReleases-1 {
		t.Fatal("change lifecycle", state.Release, announcements, modelCalls)
	}
	args, _ := json.Marshal(Delivery{ProductID: state.Order.ProductID, ID: "daily-1", Kind: "schedule.daily", Now: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Payload: json.RawMessage(`{}`)})
	for i := 0; i < 2; i++ {
		if _, err := s.call(ctx, fmt.Sprintf("message-%d", i), wire.Call{Name: "deliver", Arguments: args}); err != nil {
			t.Fatal(err)
		}
	}
	if worldEffects != 1 {
		t.Fatal("duplicate delivery executed twice", worldEffects)
	}

	if worker {
		var batch sync.WaitGroup
		failures := make(chan error, 100)
		for i := 0; i < 100; i++ {
			batch.Add(1)
			go func(i int) {
				defer batch.Done()
				_, err := s.call(ctx, fmt.Sprintf("burst-replay-%d", i), wire.Call{Name: "deliver", Arguments: args})
				failures <- err
			}(i)
		}
		batch.Wait()
		close(failures)
		for err := range failures {
			if err != nil {
				t.Fatal("burst replay", err)
			}
		}
		if worldEffects != 1 {
			t.Fatal("burst repeated effect", worldEffects)
		}
	}
	// Same logical job, new transport request ID: must retain the first result.
	replayArgs, _ := json.Marshal(Delivery{ProductID: state.Order.ProductID, ID: "daily-redelivered", Kind: "schedule.daily", Now: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Payload: json.RawMessage(`{}`)})
	if _, err := s.call(ctx, "new-request-replay", wire.Call{Name: "deliver", Arguments: replayArgs}); err != nil {
		t.Fatal(err)
	}
	if worldEffects != 1 {
		t.Fatal("new request ID repeated a logical effect")
	}
	if err := s.Store.SetRunPaused(ctx, run, true); err != nil {
		t.Fatal(err)
	}
	newArgs, _ := json.Marshal(Delivery{ProductID: state.Order.ProductID, ID: "daily-paused", Kind: "schedule.daily", Now: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), Payload: json.RawMessage(`{}`)})
	if _, err := s.call(ctx, "paused-message", wire.Call{Name: "deliver", Arguments: newArgs}); err == nil {
		t.Fatal("paused run executed work")
	}
	if worldEffects != 1 {
		t.Fatal("pause happened after side effect")
	}
	if _, err := s.call(ctx, "paused-replay", wire.Call{Name: "deliver", Arguments: args}); err != nil {
		t.Fatal("pause prevented replay of completed receipt", err)
	}
	if err := s.Store.SetRunPaused(ctx, run, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		c, err := runControl(ctx, tx, run)
		if err != nil {
			return err
		}
		c.MaxEffects = c.Effects
		return put(ctx, tx, "run-control", run, c)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.call(ctx, "budget-message", wire.Call{Name: "deliver", Arguments: newArgs}); err == nil {
		t.Fatal("exhausted effect budget executed work")
	}
	if worldEffects != 1 {
		t.Fatal("budget checked after effect")
	}
	breakBuild = true
	state.Order.ID = "bad-change"
	state.State = "queued"
	if err := s.Store.Transaction(ctx, func(tx pgx.Tx) error { return s.advance(ctx, tx, &state) }); err == nil {
		t.Fatal("released a bad change")
	}

	var live Product
	found, err := get(ctx, pool, "product", productStateKey(run, state.Order.ProductID), &live)
	if err != nil || !found || live.Version != version || announcements != wantReleases {
		t.Fatal("failed gate changed live product", live.Version, announcements, err)
	}
}
