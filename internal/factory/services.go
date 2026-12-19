package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/halden"
	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

type services struct {
	client  *wire.Client
	schemas map[string]map[string]any
}

var requiredServices = []string{
	"helpdesk_get_ticket", "helpdesk_reply", "helpdesk_set_status", "helpdesk_customer_returns", "helpdesk_note",
	"payments_get_order", "payments_find_orders", "payments_refund", "payments_credit", "payments_exchange",
	"payments_replacement", "payments_label", "teamchat_request_approval",
}

func serviceTools(tools []wire.Tool) (map[string]map[string]any, error) {
	result := make(map[string]map[string]any, len(tools))
	for _, tool := range tools {
		result[tool.Name] = tool.InputSchema
	}
	for _, name := range requiredServices {
		if result[name] == nil {
			return nil, fmt.Errorf("world is missing %s", name)
		}
	}
	return result, nil
}

func connectServices(ctx context.Context, client *wire.Client) (services, error) {
	if err := client.Initialize(ctx); err != nil {
		return services{}, err
	}
	tools, err := client.Tools(ctx)
	if err != nil {
		return services{}, err
	}
	schemas, err := serviceTools(tools)
	return services{client, schemas}, err
}

type arguments = map[string]any

func (s services) args(name string, candidates arguments) (arguments, error) {
	schema := s.schemas[name]
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s has no declared argument properties", name)
	}
	args := arguments{}
	for key, value := range candidates {
		if _, exists := props[key]; exists {
			args[key] = value
		}
	}
	if name == "teamchat_request_approval" || name == "teamchat_post" {
		if channel, ok := args["channel"].(string); ok {
			args["channel"] = strings.TrimPrefix(channel, "#")
		}
	}
	if raw, ok := schema["required"].([]any); ok {
		for _, key := range raw {
			field, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("%s has an invalid required argument", name)
			}
			if _, ok := args[field]; !ok {
				return nil, fmt.Errorf("%s has unsupported required argument %s", name, field)
			}
		}
	}
	if _, mutation := candidates["idempotency_key"]; mutation {
		if _, ok := args["idempotency_key"]; !ok {
			return nil, fmt.Errorf("%s is missing an idempotency key parameter", name)
		}
	}
	if err := wire.ValidateSchema(schema, args); err != nil {
		return nil, err
	}
	return args, nil
}

func (s services) call(ctx context.Context, name string, candidates arguments, out any) error {
	args, err := s.args(name, candidates)
	if err != nil {
		return err
	}
	for attempt := range 3 {
		err = s.client.Call(ctx, name, args, out)
		if err == nil {
			return nil
		}
		if !strings.Contains(err.Error(), "HTTP 503") && !strings.Contains(err.Error(), "request failed") && !strings.Contains(err.Error(), "service_unavailable") {
			return err
		}
		timer := time.NewTimer(time.Duration(1<<attempt) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}

type ticketData struct {
	Text            string          `json:"text"`
	Body            string          `json:"body"`
	Message         string          `json:"message"`
	Description     string          `json:"description"`
	CustomerMessage string          `json:"customer_message"`
	Messages        []ticketMessage `json:"messages"`
	Conversation    []ticketMessage `json:"conversation"`
	Ticket          struct {
		ID              string          `json:"id"`
		Customer        string          `json:"customer"`
		CustomerID      string          `json:"customer_id"`
		Email           string          `json:"email"`
		CustomerEmail   string          `json:"customer_email"`
		OrderID         string          `json:"order_id"`
		Text            string          `json:"text"`
		Body            string          `json:"body"`
		Message         string          `json:"message"`
		Description     string          `json:"description"`
		CustomerMessage string          `json:"customer_message"`
		Messages        []ticketMessage `json:"messages"`
		Conversation    []ticketMessage `json:"conversation"`
		Subject         string          `json:"subject"`
		Created         string          `json:"created_at"`
	}
}

type ticketMessage struct {
	Text       string `json:"text"`
	Body       string `json:"body"`
	Message    string `json:"message"`
	Role       string `json:"role"`
	AuthorRole string `json:"author_role"`
	SenderType string `json:"sender_type"`
}

type orderData struct {
	halden.Order
	Number        string `json:"id"`
	DeliveryDate  string `json:"delivery_date"`
	DeliveredDate string `json:"delivered"`
	DeliveredOn   string `json:"delivered_on"`
	LineItems     []struct {
		halden.Line
		AlternateID string `json:"id"`
	} `json:"lines"`
}

type paymentOrder struct {
	orderData
	Nested *orderData `json:"order"`
}

func (s services) ticket(ctx context.Context, id string) (ticketData, error) {
	var result ticketData
	err := s.call(ctx, "helpdesk_get_ticket", arguments{"ticket_id": id}, &result)
	result.Text = first(result.Text, result.Body, result.Message, result.Description, result.CustomerMessage,
		result.Ticket.Text, result.Ticket.Body, result.Ticket.Message, result.Ticket.Description, result.Ticket.CustomerMessage,
		customerMessageText(result.Messages...), customerMessageText(result.Conversation...),
		customerMessageText(result.Ticket.Messages...), customerMessageText(result.Ticket.Conversation...))
	return result, err
}

func customerMessageText(messages ...ticketMessage) string {
	for _, message := range messages {
		author := strings.ToLower(first(message.AuthorRole, message.Role, message.SenderType))
		if author != "" && author != "customer" && author != "user" && author != "requester" {
			continue
		}
		if text := first(message.Text, message.Body, message.Message); text != "" {
			return text
		}
	}
	return ""
}

func (s services) order(ctx context.Context, id string) (orderData, error) {
	var result paymentOrder
	err := s.call(ctx, "payments_get_order", arguments{"order_id": id}, &result)
	if result.Nested != nil {
		result.orderData = *result.Nested
	}
	info := result.orderData
	if info.ID == "" {
		info.ID = info.Number
	}
	if info.ID == "" && len(info.LineItems) > 0 {
		info.ID = id
	}
	if info.Delivered == "" {
		info.Delivered = first(info.DeliveredOn, info.DeliveryDate, info.DeliveredDate)
	}
	for index := range info.LineItems {
		line := &info.LineItems[index]
		if line.ID == "" {
			line.ID = line.AlternateID
		}
		if line.ID == "SHIP" && info.Shipping == 0 {
			info.Shipping = line.Paid
		}
	}
	return info, err
}

func (s services) findOrder(ctx context.Context, email string) (string, error) {
	if email == "" {
		return "", nil
	}
	var result struct {
		Orders []struct {
			OrderID string `json:"order_id"`
			ID      string `json:"id"`
		} `json:"orders"`
	}
	if err := s.call(ctx, "payments_find_orders", arguments{"query": email, "email": email, "customer_email": email}, &result); err != nil {
		return "", err
	}
	if len(result.Orders) != 1 {
		return "", nil
	}
	return first(result.Orders[0].OrderID, result.Orders[0].ID), nil
}

func (s services) returnCount(ctx context.Context, customer string) (int, error) {
	if customer == "" {
		return 0, errors.New("customer identifier is unavailable")
	}
	var result struct {
		Count   *int            `json:"count"`
		Returns json.RawMessage `json:"returns"`
	}
	if err := s.call(ctx, "helpdesk_customer_returns", arguments{"customer": customer, "customer_id": customer, "days": 90}, &result); err != nil {
		return 0, err
	}
	if result.Count != nil && *result.Count >= 0 {
		return *result.Count, nil
	}
	var count int
	if json.Unmarshal(result.Returns, &count) == nil && len(result.Returns) > 0 && string(result.Returns) != "null" && count >= 0 {
		return count, nil
	}
	var items []json.RawMessage
	if json.Unmarshal(result.Returns, &items) == nil && items != nil {
		return len(items), nil
	}
	return 0, errors.New("return history count is unavailable")
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
