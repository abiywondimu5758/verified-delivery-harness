package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReleaseCheckpointSurvivesProcessExit(t *testing.T) {
	dsn := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable database required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := Server{Store: Store{Pool: pool}}
	if err := s.Store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run := os.Getenv("FACTORY_CRASH_TEST_RUN")
	if run != "" {
		state := OrderState{DraftSource: "source-v1", Order: Order{RunID: run, ID: "order", ProductID: "product"}}
		state.Evidence = map[string]json.RawMessage{"interview": []byte(`{"verified":true}`)}
		state.DiscoveryView = []byte(`{"people":[{"id":"owner"}]}`)
		sha, err := product.SaveRepository(ctx, os.Getenv("FACTORY_CRASH_TEST_ROOT"), run, "product", "order", []byte("{}"), []byte("{}"))
		if err != nil {
			t.Fatal(err)
		}
		p := Product{RunID: run, Version: "1.0.0", Generated: &generatedProduct{ProductID: "product", Commit: sha}}
		err = s.Store.Transaction(ctx, func(tx pgx.Tx) error {
			if err := s.checkpointRelease(ctx, &state, p); err != nil {
				return err
			}
			if err := put(ctx, tx, "crash-uncommitted", run, true); err != nil {
				return err
			}
			// A local bare remote stands in for a Git host that accepted the push.
			bundle := filepath.Join(os.Getenv("FACTORY_CRASH_TEST_ROOT"), "accepted.bundle")
			f, err := os.Create(bundle)
			if err != nil {
				return err
			}
			if err := product.ExportBundle(ctx, os.Getenv("FACTORY_CRASH_TEST_ROOT"), run, "product", sha, f); err != nil {
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
			os.Exit(23)
			return nil
		})
		t.Fatal("child survived", err)
	}
	run = fmt.Sprintf("process-crash-%d", time.Now().UnixNano())
	root := t.TempDir()
	child := exec.Command(os.Args[0], "-test.run=^TestReleaseCheckpointSurvivesProcessExit$", "-test.v")
	child.Env = append(os.Environ(), "FACTORY_CRASH_TEST_RUN="+run, "FACTORY_CRASH_TEST_ROOT="+root)
	output, err := child.CombinedOutput()
	if status, ok := err.(*exec.ExitError); !ok || status.ExitCode() != 23 {
		t.Fatalf("child: %v %s", err, output)
	}
	state := OrderState{DraftSource: "source-v1", Order: Order{RunID: run, ID: "order", ProductID: "product"}}
	state.DraftSource = ""
	if err := s.restoreVerifiedDiscovery(ctx, &state); err != nil {
		t.Fatal(err)
	}
	if state.DraftSource != "source-v1" || len(state.Evidence["interview"]) == 0 || len(state.DiscoveryView) == 0 {
		t.Fatal("discovery checkpoint lost")
	}
	recovered, err := s.recoverRelease(ctx, &state)
	if err != nil || recovered == nil {
		t.Fatal("lost checkpoint", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "select count(*) from factory_state where namespace='crash-uncommitted' and key=$1", run).Scan(&n); err != nil || n != 0 {
		t.Fatal("outer transaction persisted", err, n)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	if b, err := exec.Command("git", "clone", "--bare", filepath.Join(root, "accepted.bundle"), clone).CombinedOutput(); err != nil {
		t.Fatalf("clone %v %s", err, b)
	}
	sha, err := exec.Command("git", "-C", clone, "rev-parse", "refs/heads/release-"+recovered.Generated.Commit).Output()
	if err != nil || string(sha) != recovered.Generated.Commit+"\n" {
		t.Fatal("accepted commit differs", err)
	}
	state.DraftSource = "changed-source"
	if p, err := s.recoverRelease(ctx, &state); err != nil || p != nil {
		t.Fatal("stale checkpoint reused", err)
	}
}

func TestConcurrentBudgetReservationsStress(t *testing.T) {
	dsn := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable database required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := Store{Pool: pool}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run := fmt.Sprintf("stress-budget-%d", time.Now().UnixNano())
	var wg sync.WaitGroup
	results := make(chan error, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- store.reserveGeneration(ctx, Order{RunID: run, Kind: "new_product"}, 0)
		}()
	}
	wg.Wait()
	close(results)
	passed := 0
	for err := range results {
		if err == nil {
			passed++
		} else if err != errModelCapacity {
			t.Fatal(err)
		}
	}
	if passed != 7 {
		t.Fatal("overdraw or lost capacity", passed)
	}
	var c RunControl
	if ok, err := get(ctx, pool, "run-control", run, &c); err != nil || !ok || c.ModelCalls != 7 {
		t.Fatal(c, err)
	}
}
