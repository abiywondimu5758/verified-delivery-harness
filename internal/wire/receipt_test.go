package wire

import "testing"

func TestLiveServiceFailureWithIgnoredOutput(t *testing.T) {
	raw := []byte(`{"ok":true,"data":{"status":"error","response":{"error":"exceeds_remaining"},"tool":"payments_refund"},"error":null}`)
	if err := decodeToolResult("payments_refund", raw, nil); err == nil {
		t.Fatal("failed financial mutation accepted as success")
	}
}

func TestLivePolicyServiceReceipt(t *testing.T) {
	var result struct {
		Pages []struct {
			ID string `json:"id"`
		} `json:"pages"`
	}
	raw := []byte(`{"ok":true,"data":{"status":"ok","replayed":false,"response":{"pages":[{"id":"returns","title":"Returns policy (version 1)"}]},"tool":"policy_list"},"error":null,"grade":null}`)
	if err := decodeToolResult("policy_list", raw, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Pages) != 1 || result.Pages[0].ID != "returns" {
		t.Fatalf("missing actual policy pages: %+v", result)
	}
}
