package wire

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

type Request struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type Call struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type Tool struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	OutputSchema map[string]any `json:"outputSchema,omitempty"`
	InputSchema  map[string]any `json:"inputSchema"`
}

type Result struct {
	Content    []map[string]string `json:"content"`
	Structured json.RawMessage     `json:"structuredContent"`
	IsError    bool                `json:"isError"`
}

type Client struct {
	URL, Token, AllowedHost string
	HTTP                    *http.Client
	session                 string
	protocol                string
}

func (c *Client) Initialize(ctx context.Context) error {
	var result struct {
		Protocol string `json:"protocolVersion"`
	}
	if err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "verified-delivery", "version": "0.1.0"},
	}, &result); err != nil {
		return err
	}
	c.protocol = result.Protocol
	return c.request(ctx, "notifications/initialized", nil, nil)
}

func (c *Client) Tools(ctx context.Context) ([]Tool, error) {
	var result struct {
		Tools []Tool `json:"tools"`
		Next  string `json:"nextCursor"`
	}
	var all []Tool
	cursor := ""
	for range 20 {
		params := map[string]string{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		if err := c.request(ctx, "tools/list", params, &result); err != nil {
			return nil, err
		}
		all = append(all, result.Tools...)
		if result.Next == "" {
			return all, nil
		}
		cursor = result.Next
		result.Next = ""
	}
	return nil, errors.New("too many MCP tools pages")
}

func (c *Client) Call(ctx context.Context, name string, arguments any, out any) error {
	var result Result
	if err := c.request(ctx, "tools/call", map[string]any{"name": name, "arguments": arguments}, &result); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if result.IsError {
		return fmt.Errorf("%s returned a tool error", name)
	}
	data := result.Structured
	if len(data) == 0 && len(result.Content) == 1 && result.Content[0]["type"] == "text" {
		data = []byte(result.Content[0]["text"])
	}
	if len(data) == 0 {
		if out == nil {
			return nil
		}
		return fmt.Errorf("%s returned no tool result", name)
	}
	return decodeToolResult(name, data, out)
}

// decodeToolResult accepts both direct MCP structured content and the
// Sim Hours envelope, which places the tool payload under data and reports
// tool failures under error. Keeping this at the wire boundary prevents every
// service-specific decoder from silently accepting an empty object.
func decodeToolResult(name string, data []byte, out any) error {
	var envelope struct {
		OK    *bool           `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &envelope); err == nil &&
		(envelope.OK != nil || envelope.Error != nil) {
		if envelope.Error != nil || envelope.OK != nil && !*envelope.OK {
			code := "unknown"
			if envelope.Error != nil && envelope.Error.Code != "" {
				code = envelope.Error.Code
			}
			return fmt.Errorf("%s returned tool error %s", name, code)
		}
		if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
			data = envelope.Data
		} else if out != nil {
			return fmt.Errorf("%s returned no tool data", name)
		}
	}
	// World service calls wrap their result in a service receipt inside data.
	// Keep ordinary tool payloads intact unless the receipt identifies its tool.
	var receipt struct {
		Tool     string          `json:"tool"`
		Status   string          `json:"status"`
		Response json.RawMessage `json:"response"`
	}
	if json.Unmarshal(data, &receipt) == nil && receipt.Tool == name && receipt.Status != "" {
		if receipt.Status != "ok" {
			var failure struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(receipt.Response, &failure)
			return fmt.Errorf("%s returned service error %s", name, failure.Error)
		}
		data = receipt.Response
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s returned an unexpected result", name)
	}
	return nil
}

func ValidateURL(raw, allowed string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Hostname(), allowed) ||
		u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return errors.New("world URL must use the configured HTTPS host")
	}
	return nil
}

func (c *Client) request(ctx context.Context, method string, params any, out any) error {
	if err := ValidateURL(c.URL, c.AllowedHost); err != nil {
		return err
	}
	body := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		body["params"] = params
	}
	if out != nil {
		body["id"] = 1
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	if c.protocol != "" {
		req.Header.Set("MCP-Protocol-Version", c.protocol)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		kind := "connection"
		var networkError net.Error
		var dnsError *net.DNSError
		if errors.Is(err, context.Canceled) {
			kind = "canceled"
		} else if errors.As(err, &dnsError) {
			kind = "dns"
		} else if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkError) && networkError.Timeout() {
			kind = "timeout"
		}
		return fmt.Errorf("world request failed (%s)", kind)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("world returned HTTP %d", res.StatusCode)
	}
	if method == "initialize" {
		c.session = res.Header.Get("Mcp-Session-Id")
	}
	if out == nil {
		return nil
	}
	var envelope struct {
		ID     int
		Result json.RawMessage
		Error  *struct{ Code int }
	}
	limited := io.LimitReader(res.Body, 2<<20)
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		scanner := bufio.NewScanner(limited)
		scanner.Buffer(make([]byte, 4096), 2<<20)
		var event []string
		for scanner.Scan() {
			line := scanner.Text()
			if value, ok := strings.CutPrefix(line, "data:"); ok {
				event = append(event, strings.TrimPrefix(value, " "))
			} else if line == "" && len(event) > 0 {
				candidate := strings.Join(event, "\n")
				event = nil
				if json.Unmarshal([]byte(candidate), &envelope) == nil && envelope.ID == 1 {
					break
				}
			}
		}
	} else if err := json.NewDecoder(limited).Decode(&envelope); err != nil {
		return errors.New("invalid world response")
	}
	if envelope.Error != nil {
		return fmt.Errorf("world RPC error %d", envelope.Error.Code)
	}
	if envelope.ID != 1 || len(envelope.Result) == 0 {
		return errors.New("world response missing result")
	}
	return json.Unmarshal(envelope.Result, out)
}
