package wire

import "testing"

func TestDecodeToolResultSupportsSimHoursEnvelope(t *testing.T) {
	var got struct {
		Text string `json:"text"`
	}
	if err := decodeToolResult("helpdesk_get_ticket", []byte(`{"data":{"text":"Unused tent, please refund."},"error":null,"ok":true}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Text != "Unused tent, please refund." {
		t.Fatalf("decoded text %q", got.Text)
	}
}

func TestDecodeToolResultSupportsDirectStructuredContent(t *testing.T) {
	var got struct {
		People []struct {
			ID string `json:"id"`
		} `json:"people"`
	}
	if err := decodeToolResult("view", []byte(`{"people":[{"id":"rosa"}]}`), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.People) != 1 || got.People[0].ID != "rosa" {
		t.Fatalf("decoded people %+v", got.People)
	}
}

func TestDecodeToolResultReturnsEnvelopeError(t *testing.T) {
	var got map[string]any
	err := decodeToolResult("view", []byte(`{"data":null,"error":{"code":"tool_not_allowed","message":"view: not allowed"},"ok":false}`), &got)
	if err == nil || err.Error() == "" {
		t.Fatal("expected tool error")
	}
}
