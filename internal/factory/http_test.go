package factory

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSignedContractThroughHTTP(t *testing.T) {
	url := os.Getenv("FACTORY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("FACTORY_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := Store{Pool: pool}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	signer := []byte("mock contract secret")
	server := &Server{Store: store, SigningKey: signer, Version: "test", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := server.Routes()
	prefix := strconv.FormatInt(time.Now().UnixNano(), 10)
	invoke := func(method, message string, id int, args any, stamp time.Time) (int, json.RawMessage) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": method, "arguments": args}})
		timestamp := strconv.FormatInt(stamp.Unix(), 10)
		mac := hmac.New(sha256.New, signer)
		fmt.Fprintf(mac, "%s.%s.", message, timestamp)
		mac.Write(body)
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
		req.Header.Set("webhook-id", message)
		req.Header.Set("webhook-timestamp", timestamp)
		req.Header.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var payload struct {
			ID     int
			Result struct {
				Structured json.RawMessage `json:"structuredContent"`
			}
		}
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Error(err)
			}
			if payload.ID != id {
				t.Errorf("wrong RPC id %d", payload.ID)
			}
		}
		return rec.Code, payload.Result.Structured
	}
	stamp := time.Now()
	if code, _ := invoke("describe", prefix+"-health", 1, map[string]any{}, stamp.Add(-6*time.Minute)); code != 401 {
		t.Fatalf("stale status %d", code)
	}
	args := map[string]any{"order_id": "order-" + prefix, "run_id": "run-" + prefix, "kind": "new_product", "world": map[string]string{"mcp_url": "http://synthetic"}}
	code, firstResult := invoke("submit_order", prefix+"-order", 2, args, stamp)
	if code != 200 || !bytes.Contains(firstResult, []byte(`"accepted":true`)) {
		t.Fatalf("submit %d %s", code, firstResult)
	}
	code, repeat := invoke("submit_order", prefix+"-order", 3, args, stamp.Add(time.Second))
	if code != 200 || !bytes.Equal(firstResult, repeat) {
		t.Fatalf("order replay %d %s", code, repeat)
	}
	delivery := map[string]any{"product_id": "order-" + prefix, "request_id": "delivery-" + prefix, "kind": "ticket.created", "payload": map[string]string{}}
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			code, value := invoke("deliver", fmt.Sprintf("%s-%d", prefix, i), 10+i, delivery, stamp)
			if code != 200 || !bytes.Contains(value, []byte(`"status":"handled"`)) {
				t.Errorf("delivery %d %s", code, value)
			}
		})
	}
	wg.Wait()
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM factory_state WHERE namespace='delivery' AND key=$1", key("contract-smoke", "order-"+prefix, "delivery-"+prefix)).Scan(&count); err != nil || count != 1 {
		t.Fatalf("receipt count %d: %v", count, err)
	}
}

func TestRelayModeHTTPSKeepsSignedHealthOnly(t *testing.T) {
	key := []byte("synthetic HTTPS health key")
	server := &Server{RelayMode: true, SigningKey: key, Version: "fixture"}
	handler := server.Routes()
	request := func(method, name string, signed bool) (int, string) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "id": 1,
			"params": map[string]any{"name": name, "arguments": map[string]any{}}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
		if signed {
			stamp := strconv.FormatInt(time.Now().Unix(), 10)
			mac := hmac.New(sha256.New, key)
			fmt.Fprintf(mac, "test.%s.", stamp)
			mac.Write(body)
			req.Header.Set("webhook-id", "test")
			req.Header.Set("webhook-timestamp", stamp)
			req.Header.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, _ := request("tools/call", "describe", false); code != http.StatusUnauthorized {
		t.Fatal("unsigned health unexpectedly accepted", code)
	}
	if code, body := request("tools/call", "describe", true); code != http.StatusOK || !bytes.Contains([]byte(body), []byte(`"contract_version":"1"`)) {
		t.Fatal("signed health did not reach describe", code, body)
	}
	if _, body := request("tools/list", "", true); !bytes.Contains([]byte(body), []byte(`"name":"describe"`)) || bytes.Contains([]byte(body), []byte("submit_order")) {
		t.Fatal("HTTPS advertised the wrong tools in Relay mode", body)
	}
	for _, name := range []string{"submit_order", "order_status", "deliver"} {
		if _, body := request("tools/call", name, true); !bytes.Contains([]byte(body), []byte(`"code":-32601`)) {
			t.Fatal("HTTPS accepted a run tool in Relay mode", name, body)
		}
	}
}
