// Package auth menyediakan autentikasi LDAP & JWT untuk portal.
// P1-1 Hardening: Delegasi langsung ke portal/dashboard/ldap agar tidak ada duplikasi logika
// (fail-closed tanpa fallback LDAP_OPERATOR_PASSWORD, wajib ldaps:// atau StartTLS TLS 1.2+,
// dan mendukung env ENTERPRISE_LDAP_*).
package auth

import (
	dashldap "go_incident_analysis/portal/dashboard/ldap"
)

// ValidateLDAP memeriksa kredensial terhadap LDAP/Active Directory secara fail-closed + TLS/StartTLS.
func ValidateLDAP(username, password string) (role string, ok bool) {
	return dashldap.ValidateLDAP(username, password)
}
