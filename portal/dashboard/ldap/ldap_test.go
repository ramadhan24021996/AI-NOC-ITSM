package ldap_test

import (
	"net"
	"testing"

	"go_incident_analysis/portal/dashboard/ldap"
)

func TestValidateLDAP_OperatorFallbackRequiresAllowlist(t *testing.T) {
	t.Setenv("LDAP_URL", "")
	t.Setenv("LDAP_OPERATOR_PASSWORD", "OpPass#2026!")
	t.Setenv("LDAP_OPERATOR_USERS", "nocop1, nocop2")

	if role, ok := ldap.ValidateLDAP("arbitrary_attacker", "OpPass#2026!"); ok || role != "" {
		t.Fatalf("expected unlisted user with shared operator password to be rejected, got role=%q ok=%v", role, ok)
	}
	if role, ok := ldap.ValidateLDAP("NOCOP1", "OpPass#2026!"); !ok || role != "operator" {
		t.Fatalf("expected allowlisted operator user to succeed, got role=%q ok=%v", role, ok)
	}

	t.Setenv("LDAP_OPERATOR_USERS", "")
	if role, ok := ldap.ValidateLDAP("nocop1", "OpPass#2026!"); ok || role != "" {
		t.Fatalf("expected empty LDAP_OPERATOR_USERS to fail closed, got role=%q ok=%v", role, ok)
	}
}

func TestValidateLDAP_PlaintextLDAPFailsWithoutStartTLS(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			_ = conn.Close()
		}
	}()

	t.Setenv("LDAP_URL", "ldap://"+ln.Addr().String())
	t.Setenv("LDAP_ALLOW_INSECURE", "")

	if role, ok := ldap.ValidateLDAP("admin", "secret"); ok || role != "" {
		t.Fatalf("expected plaintext ldap:// without StartTLS to fail closed, got role=%q ok=%v", role, ok)
	}
}
