package factory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
	"github.com/jackc/pgx/v5"
)

type Server struct {
	Store                                  Store
	WorldHost, PublicURL, Version, RepoURL string
	SigningKey                             []byte
	Client                                 *http.Client
	Models                                 []wire.Model
	Log                                    *slog.Logger
	StopMutations                          bool
	RelayMode                              bool
	RelayReady                             func() bool
	GeneratedProducts                      bool
	ProductRoot                            string
	PublishProduct                         func(context.Context, string, string, string, string) (string, error)
}

var (
	safeID      = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,160}$`)
	errInvalid  = errors.New("invalid tool arguments")
	errInFlight = errors.New("state not ready")
)

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.Store.Pool.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if s.RelayMode && (s.RelayReady == nil || !s.RelayReady()) {
			http.Error(w, "relay not connected", http.StatusServiceUnavailable)
			return
		}
		health(w, r)
	})
	mux.HandleFunc("POST /mcp", s.mcp)
	mux.HandleFunc("GET /mcp", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) })
	mux.HandleFunc("POST /hooks/{product}", s.webhook)
	return mux
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
}

func jsonResponse(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func toolResult(value any) map[string]any {
	raw, _ := json.Marshal(value)
	return map[string]any{"structuredContent": value, "content": []map[string]string{{"type": "text", "text": string(raw)}}}
}

func rpcError(w http.ResponseWriter, id json.RawMessage, code int, message string) {
	jsonResponse(w, map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
}

func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		http.Error(w, "invalid request body", 400)
		return
	}
	if s.Log != nil {
		s.Log.Info("http request received", "method", r.Method, "path", r.URL.Path, "bytes", len(body), "body_sha256", fmt.Sprintf("%x", sha256.Sum256(body)), "session", r.Header.Get("Mcp-Session-Id"))
	}
	if !wire.Verify(r.Header, body, s.SigningKey, time.Now()) {
		http.Error(w, "invalid signature", 401)
		return
	}
	var req wire.Request
	if json.Unmarshal(body, &req) != nil || req.Version != "2.0" {
		rpcError(w, nil, -32600, "invalid request")
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	response := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	switch req.Method {
	case "initialize":
		version := "2025-06-18"
		var params struct {
			Protocol string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		switch params.Protocol {
		case "2025-03-26", "2025-06-18", "2025-11-25":
			version = params.Protocol
		}
		response["result"] = map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "verified-delivery", "version": s.Version}}
	case "ping":
		response["result"] = map[string]any{}
	case "tools/list":
		advertised := tools
		if s.RelayMode {
			advertised = []wire.Tool{describeTool}
		}
		response["result"] = map[string]any{"tools": advertised}
	case "tools/call":
		var call wire.Call
		if json.Unmarshal(req.Params, &call) != nil {
			rpcError(w, req.ID, -32602, "invalid tool call")
			return
		}
		if s.RelayMode && call.Name != "describe" {
			rpcError(w, req.ID, -32601, "only describe is available over HTTPS in Relay mode")
			return
		}
		budget := 4500 * time.Millisecond
		switch call.Name {
		case "submit_order":
			budget = 9 * time.Second
		case "deliver":
			budget = 110 * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), budget)
		defer cancel()
		started := time.Now()
		value, err := s.call(ctx, r.Header.Get("webhook-id"), call)
		if err != nil {
			s.Log.Warn("tool call failed", "tool", call.Name, "reason", err.Error(), "elapsed_ms", time.Since(started).Milliseconds())
			if errors.Is(err, errInvalid) {
				rpcError(w, req.ID, -32602, "invalid tool arguments")
				return
			}
			http.Error(w, "tool temporarily unavailable", 503)
			return
		}
		response["result"] = toolResult(value)
	default:
		rpcError(w, req.ID, -32601, "method not found")
		return
	}
	jsonResponse(w, response)
}

func (s *Server) call(ctx context.Context, webhook string, call wire.Call) (any, error) {
	if call.Name == "describe" {
		models := make([]string, 0, len(s.Models))
		for _, model := range s.Models {
			models = append(models, model.Provider+"/"+model.Name)
		}
		harnesses := []string{"halden-interim"}
		if s.GeneratedProducts {
			harnesses = append(harnesses, "deterministic-product-runtime")
		}
		result := map[string]any{"contract_version": "1", "name": "Verified Delivery Harness", "version": s.Version, "harnesses": harnesses, "models": models}
		if s.RepoURL != "" {
			result["repo_url"] = s.RepoURL
		}
		return result, nil
	}
	if call.Name == "order_status" {
		var args struct {
			ID string `json:"order_id"`
		}
		if json.Unmarshal(call.Arguments, &args) != nil || !safeID.MatchString(args.ID) {
			return nil, errInvalid
		}
		var state OrderState
		var raw []byte
		err := s.Store.Pool.QueryRow(ctx, `SELECT value FROM factory_state
 WHERE namespace='order' AND value->'order'->>'order_id'=$1
 ORDER BY updated_at DESC LIMIT 1`, args.ID).Scan(&raw)
		found := err == nil
		if errors.Is(err, pgx.ErrNoRows) {
			found = false
		} else if err != nil {
			return nil, err
		} else if err := json.Unmarshal(raw, &state); err != nil {
			return nil, err
		}
		if !found {
			return map[string]string{"state": "failed", "note": "unknown order"}, nil
		}
		output := map[string]string{"state": state.State}
		if state.Note != "" {
			output["note"] = state.Note
		}
		if state.Release != "" {
			output["release"] = state.Release
		}
		return output, nil
	}
	if call.Name != "submit_order" && call.Name != "deliver" {
		return nil, errInvalid
	}

	// Fingerprint the operation independently of the JSON-RPC correlation ID.
	var normalized any
	if json.Unmarshal(call.Arguments, &normalized) != nil {
		return nil, errInvalid
	}
	canonical, _ := json.Marshal(normalized)
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(append([]byte(call.Name+"\n"), canonical...)))
	var value json.RawMessage
	err := s.Store.Transaction(ctx, func(tx pgx.Tx) error {
		messageKey, err := s.messageKey(ctx, tx, call, webhook)
		if err != nil {
			return err
		}
		if err := lock(ctx, tx, "message", messageKey); err != nil {
			return err
		}
		var previous struct {
			Fingerprint string
			Result      json.RawMessage
		}
		found, err := get(ctx, tx, "message", messageKey, &previous)
		if err != nil {
			return err
		}
		if found {
			if previous.Fingerprint != fingerprint {
				return errInvalid
			}
			value = previous.Result
			return nil
		}
		var result any
		if call.Name == "submit_order" {
			result, err = s.submit(ctx, tx, call.Arguments)
		} else {
			result, err = s.deliver(ctx, tx, call.Arguments)
		}
		if err != nil {
			return err
		}
		value, err = json.Marshal(result)
		if err != nil {
			return err
		}
		return put(ctx, tx, "message", messageKey, map[string]any{"Fingerprint": fingerprint, "Result": value})
	})
	return value, err
}

func (s *Server) messageKey(ctx context.Context, tx pgx.Tx, call wire.Call, webhook string) (string, error) {
	if call.Name == "submit_order" {
		var order struct {
			RunID string `json:"run_id"`
		}
		if json.Unmarshal(call.Arguments, &order) != nil || !safeID.MatchString(order.RunID) {
			return "", errInvalid
		}
		return key("message", order.RunID, webhook), nil
	}
	var delivery struct {
		ProductID string `json:"product_id"`
	}
	if json.Unmarshal(call.Arguments, &delivery) != nil || !safeID.MatchString(delivery.ProductID) {
		return "", errInvalid
	}
	var active struct {
		RunID string `json:"run_id"`
	}
	if found, err := get(ctx, tx, "product-active", delivery.ProductID, &active); err != nil {
		return "", err
	} else if found && active.RunID != "" {
		return key("message", active.RunID, webhook), nil
	}
	product, found, err := loadProduct(ctx, tx, delivery.ProductID)
	if err != nil {
		return "", err
	}
	if found && product.RunID != "" {
		return key("message", product.RunID, webhook), nil
	}
	return key("message", "contract-smoke", delivery.ProductID, webhook), nil
}
