package security

import (
	"testing"
	"time"
)

func TestCommandEnvelopeV2_BindsAllEnvelopeFields(t *testing.T) {
	secret := []byte("envelope-v2-test-secret-32-bytes!!")
	now := time.Now().Unix()
	params := map[string]interface{}{"target": "10.0.0.5"}

	tok, err := ComputeCommandHMACV2(secret, CommandProtocolVersionV2, "LINUX-NODE-01", "PING", "10.0.0.5", now, "exec-uuid-1", params)
	if err != nil {
		t.Fatalf("ComputeCommandHMACV2 failed: %v", err)
	}

	if ok, msg := VerifyCommandHMACV2(secret, "v2", "LINUX-NODE-01", "PING", "10.0.0.5", now, "exec-uuid-1", params, tok); !ok {
		t.Fatalf("expected valid v2 signature to pass, got: %s", msg)
	}

	// Stripping or altering agent_id must invalidate HMAC
	if ok, _ := VerifyCommandHMACV2(secret, "v2", "", "PING", "10.0.0.5", now, "exec-uuid-1", params, tok); ok {
		t.Fatalf("SECURITY REGRESSION: stripping agent_id passed v2 HMAC")
	}
	if ok, _ := VerifyCommandHMACV2(secret, "v2", "LINUX-NODE-02", "PING", "10.0.0.5", now, "exec-uuid-1", params, tok); ok {
		t.Fatalf("SECURITY REGRESSION: altered agent_id passed v2 HMAC")
	}

	// Altering outer target must invalidate HMAC
	if ok, _ := VerifyCommandHMACV2(secret, "v2", "LINUX-NODE-01", "PING", "10.0.0.99", now, "exec-uuid-1", params, tok); ok {
		t.Fatalf("SECURITY REGRESSION: altered outer target passed v2 HMAC")
	}

	// Downgrading/missing protocol_version must fail
	if ok, _ := VerifyCommandHMACV2(secret, "", "LINUX-NODE-01", "PING", "10.0.0.5", now, "exec-uuid-1", params, tok); ok {
		t.Fatalf("SECURITY REGRESSION: missing protocol_version accepted")
	}
	if ok, _ := VerifyCommandHMACV2(secret, "v1", "LINUX-NODE-01", "PING", "10.0.0.5", now, "exec-uuid-1", params, tok); ok {
		t.Fatalf("SECURITY REGRESSION: v1 protocol_version accepted")
	}

	// Delimiter injection in execution_id (':') or agent_id ('|') rejected
	if _, err := ComputeCommandHMACV2(secret, "v2", "LINUX|01", "PING", "10.0.0.5", now, "exec-1", params); err == nil {
		t.Fatalf("expected '|' in agent_id to be rejected")
	}
	if _, err := ComputeCommandHMACV2(secret, "v2", "LINUX-01", "PING", "10.0.0.5", now, "exec:1", params); err == nil {
		t.Fatalf("expected ':' in execution_id to be rejected")
	}
}
