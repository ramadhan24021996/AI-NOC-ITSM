package ldap

import "testing"

func TestP11_LDAPFailClosedNoOperatorPasswordFallback(t *testing.T) {
	t.Setenv("ENTERPRISE_LDAP_URL", "")
	t.Setenv("LDAP_URL", "")
	t.Setenv("LDAP_OPERATOR_PASSWORD", "op-secret")
	t.Setenv("LDAP_ADMIN_USERS", "admin1")
	t.Setenv("LDAP_ADMIN_PASSWORD", "adm-secret")

	if role, ok := ValidateLDAP("any_random_attacker", "op-secret"); ok || role != "" {
		t.Fatalf("SECURITY REGRESSION (P1-1): LDAP_OPERATOR_PASSWORD authenticated arbitrary user (role=%q)", role)
	}
	if role, ok := ValidateLDAP("admin1", "adm-secret"); ok || role != "" {
		t.Fatalf("SECURITY REGRESSION (P1-1): static LDAP_ADMIN_PASSWORD authenticated without LDAP server (role=%q)", role)
	}
}

func TestP11_ValidateLDAPURLAndEnvPrecedence(t *testing.T) {
	if _, err := ValidateLDAPURL("ldaps://ad.corp.local:636"); err != nil {
		t.Fatalf("expected ldaps:// to pass, got: %v", err)
	}
	if _, err := ValidateLDAPURL("ldap://ad.corp.local:389"); err != nil {
		t.Fatalf("expected ldap:// (for StartTLS upgrade) to pass, got: %v", err)
	}
	for _, bad := range []string{"", "http://ad.corp.local", "file:///etc/passwd", "ldaps://"} {
		if _, err := ValidateLDAPURL(bad); err == nil {
			t.Fatalf("SECURITY REGRESSION (P1-1): invalid LDAP URL %q accepted", bad)
		}
	}

	t.Setenv("LDAP_URL", "ldaps://legacy.local:636")
	t.Setenv("ENTERPRISE_LDAP_URL", "ldaps://enterprise.local:636")
	if got := getLDAPEnv("ENTERPRISE_LDAP_URL", "LDAP_URL"); got != "ldaps://enterprise.local:636" {
		t.Fatalf("expected ENTERPRISE_LDAP_URL precedence, got %q", got)
	}
}
