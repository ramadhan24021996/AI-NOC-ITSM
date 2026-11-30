package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

func TestP05_ValidateRemediationExecutionToken_FailClosed(t *testing.T) {
	secret := []byte("p05-test-auditor-key-2026")
	nowStr := time.Now().UTC().Format(time.RFC3339)

	sign := func(tok map[string]interface{}, key []byte) string {
		payload := map[string]interface{}{
			"incident_id": tok["incident_id"],
			"version":     tok["version"],
			"created_at":  tok["created_at"],
			"ttl_sec":     tok["ttl_sec"],
		}
		b, _ := json.Marshal(payload)
		m := hmac.New(sha256.New, key)
		m.Write(b)
		return hex.EncodeToString(m.Sum(nil))
	}

	// 1. Nil execution_token must fail closed
	if ok, _ := validateRemediationExecutionToken(nil, secret); ok {
		t.Fatalf("SECURITY REGRESSION (P0-5): nil execution_token accepted")
	}

	// 2. Empty key must fail closed (no hardcoded fallback)
	validTok := map[string]interface{}{
		"incident_id": 42,
		"version":     1,
		"created_at":  nowStr,
		"ttl_sec":     float64(300),
	}
	validTok["signature"] = sign(validTok, secret)
	if ok, _ := validateRemediationExecutionToken(validTok, nil); ok {
		t.Fatalf("SECURITY REGRESSION (P0-5): empty tokenKey accepted")
	}

	// 3. Hardcoded legacy fallback key must NOT validate
	legacyTok := map[string]interface{}{
		"incident_id": 42,
		"version":     1,
		"created_at":  nowStr,
		"ttl_sec":     float64(300),
	}
	legacyTok["signature"] = sign(legacyTok, []byte("ENTERPRISE_AIOPS_SECRET_KEY_V1"))
	if ok, _ := validateRemediationExecutionToken(legacyTok, secret); ok {
		t.Fatalf("SECURITY REGRESSION (P0-5): legacy hardcoded key signature accepted")
	}

	// 4. Expired token must be rejected
	expiredTok := map[string]interface{}{
		"incident_id": 42,
		"version":     1,
		"created_at":  time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339),
		"ttl_sec":     float64(60),
	}
	expiredTok["signature"] = sign(expiredTok, secret)
	if ok, _ := validateRemediationExecutionToken(expiredTok, secret); ok {
		t.Fatalf("SECURITY REGRESSION (P0-5): expired execution_token accepted")
	}

	// 5. Valid token succeeds
	if ok, reason := validateRemediationExecutionToken(validTok, secret); !ok {
		t.Fatalf("expected valid execution_token to pass, got: %s", reason)
	}
}
