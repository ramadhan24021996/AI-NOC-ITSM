package ldap

import pkgauth "go_incident_analysis/portal/pkg/auth"

// ValidateLDAP checks credentials against LDAP/Active Directory via the canonical hardened implementation.
func ValidateLDAP(username, password string) (role string, ok bool) {
	return pkgauth.ValidateLDAP(username, password)
}
