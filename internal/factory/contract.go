package factory

import (
	"encoding/json"
	"time"

	"github.com/abiywondimu5758/verified-delivery-harness/internal/wire"
)

type World struct {
	URL          string    `json:"mcp_url"`
	FactoryToken string    `json:"factory_token"`
	AppToken     string    `json:"app_token"`
	Secret       string    `json:"webhook_secret"`
	Expires      time.Time `json:"expires_at"`
}

type Order struct {
	ID        string    `json:"order_id"`
	RunID     string    `json:"run_id"`
	ProductID string    `json:"product_id"`
	Kind      string    `json:"kind"`
	Client    string    `json:"client_name"`
	Text      string    `json:"request_text"`
	Now       time.Time `json:"virtual_now"`
	World     World     `json:"world"`
}

type Delivery struct {
	ProductID string          `json:"product_id"`
	ID        string          `json:"request_id"`
	Kind      string          `json:"kind"`
	Now       time.Time       `json:"virtual_now"`
	Payload   json.RawMessage `json:"payload"`
}

type Receipt struct {
	ID      string `json:"request_id"`
	Status  string `json:"status"`
	Version string `json:"served_by_version,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type OrderState struct {
	Verified      *Product                   `json:"verified,omitempty"`
	DiscoveryView json.RawMessage            `json:"discovery_view,omitempty"`
	ExamFeedback  string                     `json:"exam_feedback,omitempty"`
	DraftSource   string                     `json:"draft_source,omitempty"`
	Order         Order                      `json:"order"`
	State         string                     `json:"state"`
	Release       string                     `json:"release,omitempty"`
	Note          string                     `json:"note,omitempty"`
	Attempts      int                        `json:"attempts"`
	Evidence      map[string]json.RawMessage `json:"evidence,omitempty"`
	Draft         json.RawMessage            `json:"draft,omitempty"`
	BuildFeedback string                     `json:"build_feedback,omitempty"`
}

type Product struct {
	World                           World
	RunID, Version, PreviousVersion string
	HolidayFrom                     time.Time
	Smoke                           bool
	Generation                      int
	Generated                       *generatedProduct `json:",omitempty"`
}

var stringType = map[string]string{"type": "string"}

func schema(fields map[string]any, required ...string) map[string]any {
	result := map[string]any{"type": "object", "properties": fields}
	if len(required) > 0 {
		result["required"] = required
	}
	return result
}

var describeTool = wire.Tool{Name: "describe", InputSchema: schema(map[string]any{})}

var tools = []wire.Tool{
	describeTool,
	{Name: "submit_order", InputSchema: schema(map[string]any{
		"order_id": stringType, "run_id": stringType, "product_id": stringType, "kind": map[string]any{"type": "string", "enum": []string{"new_product", "change"}},
		"client_name": stringType, "request_text": stringType, "virtual_now": stringType,
		"world": schema(map[string]any{"mcp_url": stringType, "factory_token": stringType, "app_token": stringType,
			"webhook_secret": stringType, "inbound_url": stringType, "inbound_secret": stringType, "expires_at": stringType},
			"mcp_url", "factory_token", "app_token", "webhook_secret", "expires_at"),
		"model_gateway": map[string]string{"type": "object"},
	}, "order_id", "run_id", "kind", "client_name", "request_text", "world", "virtual_now")},
	{Name: "order_status", InputSchema: schema(map[string]any{"order_id": stringType}, "order_id")},
	{Name: "deliver", InputSchema: schema(map[string]any{"request_id": stringType, "product_id": stringType, "kind": stringType, "virtual_now": stringType, "payload": map[string]string{"type": "object"}}, "request_id", "product_id", "kind", "virtual_now", "payload")},
}
