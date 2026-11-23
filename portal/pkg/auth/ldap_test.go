package auth

import "testing"

func TestPkgAuthLDAP_FailClosedNoOperatorPasswordFallback(t *testing.T) {
	t.Setenv("ENTERPRISE_LDAP_URL", "")
	t.Setenv("LDAP_URL", "")
	t.Setenv("LDAP_OPERATOR_PASSWORD", "op-secret")
	t.Setenv("LDAP_ADMIN_USERS", "admin1")
	t.Setenv("LDAP_ADMIN_PASSWORD", "adm-secret")

	if role, ok := ValidateLDAP("random_user", "op-secret"); ok || role != "" {
		t.Fatalf("SECURITY REGRESSION: portal/pkg/auth.ValidateLDAP accepted static LDAP_OPERATOR_PASSWORD (role=%q)", role)
	}
	if role, ok := ValidateLDAP("admin1", "adm-secret"); ok || role != "" {
		t.Fatalf("SECURITY REGRESSION: portal/pkg/auth.ValidateLDAP accepted static LDAP_ADMIN_PASSWORD (role=%q)", role)
	}
}
