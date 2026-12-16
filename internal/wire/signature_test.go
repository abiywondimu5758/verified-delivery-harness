package wire

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestVerifyWebhook(t *testing.T) {
	key := []byte("test signing key")
	now := time.Unix(1797436800, 0)
	body := []byte(`{"jsonrpc":"2.0"}`)
	sign := func(at time.Time) http.Header {
		stamp := strconv.FormatInt(at.Unix(), 10)
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("msg." + stamp + "."))
		mac.Write(body)
		h := http.Header{}
		h.Set("webhook-id", "msg")
		h.Set("webhook-timestamp", stamp)
		h.Set("webhook-signature", "v1,eA== v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		return h
	}
	if !Verify(sign(now), body, key, now) {
		t.Fatal("valid signature was rejected")
	}
	if !Verify(sign(now.Add(time.Second)), body, key, now) {
		t.Fatal("resigned retry was rejected")
	}
	if Verify(sign(now.Add(-301*time.Second)), body, key, now) {
		t.Fatal("stale signature was accepted")
	}
	if Verify(sign(now.Add(301*time.Second)), body, key, now) {
		t.Fatal("future signature was accepted")
	}
	if Verify(sign(now), append(body, ' '), key, now) {
		t.Fatal("tampered body was accepted")
	}
}
