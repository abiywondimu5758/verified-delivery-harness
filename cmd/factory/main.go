package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/factory"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/product"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/relay"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5/pgxpool"
)

var version = "0.1.0-dev"

func main() {
	if (len(os.Args) == 3 && os.Args[1] == "export-evidence") || (len(os.Args) == 4 && os.Args[1] == "export-product") {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := exportEvidence(ctx, os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "evidence export failed")
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && (os.Args[1] == "pause-run" || os.Args[1] == "resume-run") {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
		if err != nil {
			os.Exit(1)
		}
		defer pool.Close()
		if err := (factory.Store{Pool: pool}).SetRunPaused(ctx, os.Args[2], os.Args[1] == "pause-run"); err != nil {
			fmt.Fprintln(os.Stderr, "run control failed")
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		res, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://127.0.0.1:" + env("PORT", "8080") + "/healthz")
		if err != nil {
			os.Exit(1)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			os.Exit(1)
		}
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("factory stopped", "reason", err.Error())
		os.Exit(1)
	}
}

func exportEvidence(ctx context.Context, args []string) error {
	if os.Getenv("DATABASE_URL") == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()
	store := factory.Store{Pool: pool}
	if args[0] == "export-product" {
		return store.ExportProduct(ctx, env("PRODUCT_REPOSITORY_ROOT", "/var/lib/factory/products"), args[1], args[2], os.Stdout)
	}
	return store.ExportEvidence(ctx, args[1], os.Stdout)
}

func run(logger *slog.Logger) error {
	if os.Getenv("TEST_MODE") != "true" {
		return errors.New("set TEST_MODE=true for simulated services")
	}
	public := strings.TrimRight(os.Getenv("PUBLIC_BASE_URL"), "/")
	relayURL, relayKey := os.Getenv("SIMHOURS_RELAY_URL"), os.Getenv("SIMHOURS_RELAY_KEY")
	relayMode := relayURL != "" || relayKey != ""
	if relayMode && (relayURL == "" || relayKey == "") {
		return errors.New("SIMHOURS_RELAY_URL and SIMHOURS_RELAY_KEY are both required")
	}
	signingSecret := os.Getenv("SIMHOURS_SIGNING_SECRET")
	var secret []byte
	if !relayMode || (public != "" && signingSecret != "") {
		var err error
		secret, err = httpsSigningKey(public, signingSecret)
		if err != nil {
			if !relayMode {
				return err
			}
			logger.Warn("HTTPS health probe disabled", "reason", err)
		}
	}
	if os.Getenv("DATABASE_URL") == "" {
		return errors.New("DATABASE_URL is required")
	}
	base, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	startup, done := context.WithTimeout(base, 15*time.Second)
	defer done()
	dbConfig, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	dbConfig.MaxConns = factory.DatabasePoolSize
	pool, err := pgxpool.NewWithConfig(startup, dbConfig)
	if err != nil {
		return errors.New("database pool setup failed")
	}
	defer pool.Close()
	store := factory.Store{Pool: pool}
	if err := store.Migrate(startup); err != nil {
		return fmt.Errorf("database migration failed: %T", err)
	}
	client := &http.Client{Timeout: 9 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	models := make([]wire.Model, 0, 2)
	for _, provider := range []string{"gemini", "groq"} {
		prefix := strings.ToUpper(provider)
		name, key := os.Getenv(prefix+"_MODEL"), os.Getenv(prefix+"_API_KEY")
		if name != "" && key != "" {
			model := wire.Model{Provider: provider, Name: name, Key: key, HTTP: client}
			input, output := os.Getenv(prefix+"_INPUT_USD_PER_MILLION"), os.Getenv(prefix+"_OUTPUT_USD_PER_MILLION")
			if input != "" || output != "" {
				a, e1 := strconv.ParseFloat(input, 64)
				b, e2 := strconv.ParseFloat(output, 64)
				if e1 != nil || e2 != nil || a < 0 || b < 0 || math.IsInf(a, 0) || math.IsInf(b, 0) || math.IsNaN(a) || math.IsNaN(b) {
					return errors.New("invalid configured model token pricing")
				}
				model.Pricing = &wire.TokenPricing{InputUSDPerMillion: a, OutputUSDPerMillion: b}
			}
			models = append(models, model)
		}
	}
	var relayReady atomic.Bool
	relayHost := env("SIMHOURS_RELAY_HOST", "simhours.10academy.org")
	var relayTemplate *relay.Client
	if relayMode {
		if err := wire.ValidateURL(relayURL, relayHost); err != nil {
			return errors.New("invalid Sim Hours Relay URL")
		}
		relayTemplate, err = relay.New(relayURL, relayKey, relayHost)
		if err != nil {
			return err
		}
	}
	service := &factory.Server{Store: store, WorldHost: env("SIMHOURS_WORLD_HOST", "simhours.10academy.org"),
		ProductRoot: env("PRODUCT_REPOSITORY_ROOT", "/var/lib/factory/products"),
		PublicURL:   public, Version: version, RepoURL: os.Getenv("FACTORY_REPO_URL"), SigningKey: secret, Client: client,
		Models: models, Log: logger, StopMutations: os.Getenv("STOP_MUTATIONS") == "true", RelayMode: relayMode, RelayReady: relayReady.Load, GeneratedProducts: os.Getenv("ENABLE_GENERATED_PRODUCTS") == "true"}
	botOwner, botToken := os.Getenv("PRODUCT_GITHUB_BOT_OWNER"), os.Getenv("PRODUCT_GITHUB_BOT_TOKEN")
	if botOwner != "" || botToken != "" {
		publisher, err := product.NewGitHubPublisher(botOwner, botToken)
		if err != nil {
			return err
		}
		service.PublishProduct = publisher.Publish
	}
	handler := service.Routes()
	// Leave database capacity for the worker, health checks and durable plans.
	slots := make(chan struct{}, 10)
	bounded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" || r.Method != http.MethodPost {
			handler.ServeHTTP(w, r)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	})
	server := &http.Server{Addr: ":" + env("PORT", "8080"), Handler: bounded, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 115 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	var workers sync.WaitGroup
	workers.Go(func() { service.Work(base) })
	workers.Go(func() { service.WorkApprovals(base) })
	if service.GeneratedProducts {
		workers.Go(func() { service.WorkGeneratedEvents(base) })
	}
	if relayMode {
		workers.Go(func() {
			dispatch := func(ctx context.Context, item relay.Item) (any, error) {
				out, err := service.HandleRelay(ctx, item)
				if err != nil {
					logger.Error("relay dispatch", "kind", item.Kind, "tool", item.Tool, "message_id", item.MessageID, "payload_bytes", len(item.Payload), "arguments_bytes", len(item.Arguments)+len(item.Args)+len(item.Input), "data_bytes", len(item.Data)+len(item.Body), "reason", err.Error())
				}
				return out, err
			}
			superviseRelay(base, logger, time.Second, 30*time.Second, relayReady.Store, func() *relay.Client {
				// Fresh wire client prevents an expired session ID crossing reconnects.
				rc := *relayTemplate
				mcp := *relayTemplate.MCP
				rc.MCP = &mcp
				rc.Log = logger
				rc.OnPoll = func(ok bool) {
					if wasReady := relayReady.Swap(ok); ok && !wasReady {
						logger.Info("relay ready")
					}
				}
				return &rc
			}, dispatch)
		})
	}
	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()
	logger.Info("factory listening", "port", env("PORT", "8080"), "version", version, "model_count", len(models))
	select {
	case err := <-errCh:
		cancel()
		workers.Wait()
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-base.Done():
		grace, stop := context.WithTimeout(context.Background(), 115*time.Second)
		defer stop()
		err := server.Shutdown(grace)
		workers.Wait()
		return err
	}
	return nil
}

func httpsSigningKey(public, signingSecret string) ([]byte, error) {
	address, err := url.Parse(public)
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil ||
		address.Path != "" || address.RawQuery != "" || address.Fragment != "" || (address.Port() != "" && address.Port() != "443" && address.Port() != "8443") {
		return nil, errors.New("PUBLIC_BASE_URL must be an HTTPS origin on port 443 or 8443")
	}
	return wire.DecodeSecret(signingSecret)
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
