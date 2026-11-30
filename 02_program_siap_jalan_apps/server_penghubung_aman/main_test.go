package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRelayVerifySignature_RejectsReplayWithinWindow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	HMACSecret = []byte("p1-relay-replay-test-secret-key-32-bytes")
	replayMu.Lock()
	replaySeen = make(map[string]int64)
	replayMu.Unlock()

	r := buildRelayRouter()
	body := []byte(`{"message":""}`) // passes auth check, hits Empty payload 400 only AFTER verifySignature!
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, HMACSecret)
	mac.Write(append([]byte(ts), body...))
	sig := hex.EncodeToString(mac.Sum(nil))

	// First request must pass HMAC verification (drops at payload empty 400, NOT 401)
	req1 := httptest.NewRequest(http.MethodPost, "/relay/telegram/send", bytes.NewReader(body))
	req1.Header.Set("X-Timestamp", ts)
	req1.Header.Set("X-Signature", sig)
	req1.Header.Set("X-Nonce", "nonce-1")
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code == http.StatusUnauthorized {
		t.Fatalf("first valid signed request was rejected with 401: %s", w1.Body.String())
	}

	// Replayed identical signed request within 60s window MUST fail with 401
	req2 := httptest.NewRequest(http.MethodPost, "/relay/telegram/send", bytes.NewReader(body))
	req2.Header.Set("X-Timestamp", ts)
	req2.Header.Set("X-Signature", sig)
	req2.Header.Set("X-Nonce", "nonce-1")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("SECURITY REGRESSION: replayed request within 60s window expected 401, got %d (%s)", w2.Code, w2.Body.String())
	}
}
