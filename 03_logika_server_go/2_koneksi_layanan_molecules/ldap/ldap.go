package ldap

import (
	"crypto/tls"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

func getLDAPEnv(primary, legacy string) string {
	if v := strings.TrimSpace(os.Getenv(primary)); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv(legacy))
}

// ValidateLDAPURL ensures only ldaps:// or ldap:// (which will be upgraded via mandatory StartTLS) are accepted.
func ValidateLDAPURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil || u.Host == "" {
		return nil, fmt.Errorf("invalid LDAP URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "ldaps" && scheme != "ldap" {
		return nil, fmt.Errorf("unsupported LDAP scheme %q (ldaps:// or ldap://+StartTLS required)", u.Scheme)
	}
	return u, nil
}

// ValidateLDAP checks credentials against LDAP/Active Directory.
// P1-1 Hardening:
//   - Fail-closed when ENTERPRISE_LDAP_URL / LDAP_URL is not configured (removed insecure LDAP_OPERATOR_PASSWORD fallback).
//   - Enforces TLS via ldaps:// or mandatory StartTLS (TLS 1.2+) on ldap://.
//   - Standardizes ENTERPRISE_LDAP_* environment variables with legacy LDAP_* fallback.
func ValidateLDAP(username, password string) (role string, ok bool) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return "", false
	}

	ldapURL := getLDAPEnv("ENTERPRISE_LDAP_URL", "LDAP_URL")
	if ldapURL == "" {
		// Fail-closed: never authenticate via static env passwords without a real directory server.
		return "", false
	}

	parsedURL, err := ValidateLDAPURL(ldapURL)
	if err != nil {
		fmt.Printf("[LDAP SECURITY] Rejected LDAP URL: %v\n", err)
		return "", false
	}

	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: parsedURL.Hostname(),
	}

	var l *ldap.Conn
	if strings.EqualFold(parsedURL.Scheme, "ldaps") {
		l, err = ldap.DialURL(ldapURL, ldap.DialWithTLSConfig(tlsCfg))
	} else {
		l, err = ldap.DialURL(ldapURL)
		if err == nil {
			if tlsErr := l.StartTLS(tlsCfg); tlsErr != nil {
				l.Close()
				fmt.Printf("[LDAP SECURITY] Mandatory StartTLS failed (refusing plaintext bind): %v\n", tlsErr)
				return "", false
			}
		}
	}
	if err != nil {
		fmt.Printf("[LDAP] Connection error: %v\n", err)
		return "", false
	}
	defer l.Close()

	bindDN := getLDAPEnv("ENTERPRISE_LDAP_BIND_DN", "LDAP_BIND_DN")
	bindPassword := getLDAPEnv("ENTERPRISE_LDAP_BIND_PASSWORD", "LDAP_BIND_PASSWORD")
	baseDN := getLDAPEnv("ENTERPRISE_LDAP_BASE_DN", "LDAP_BASE_DN")
	if baseDN == "" {
		fmt.Printf("[LDAP SECURITY] Missing ENTERPRISE_LDAP_BASE_DN / LDAP_BASE_DN\n")
		return "", false
	}

	if bindDN != "" && bindPassword != "" {
		if err := l.Bind(bindDN, bindPassword); err != nil {
			fmt.Printf("[LDAP] Service bind error: %v\n", err)
			return "", false
		}
	}

	searchRequest := ldap.NewSearchRequest(
		baseDN,
		ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false,
		fmt.Sprintf("(&(objectClass=organizationalPerson)(uid=%s))", ldap.EscapeFilter(username)),
		[]string{"dn"},
		nil,
	)

	sr, err := l.Search(searchRequest)
	if err != nil || len(sr.Entries) != 1 {
		fmt.Printf("[LDAP] Search error or user not found: %v\n", err)
		return "", false
	}

	userDN := sr.Entries[0].DN
	if err := l.Bind(userDN, password); err != nil {
		fmt.Printf("[LDAP] User auth failed: %v\n", err)
		return "", false
	}

	adminUsers := getLDAPEnv("ENTERPRISE_LDAP_ADMIN_USERS", "LDAP_ADMIN_USERS")
	if adminUsers != "" {
		for _, u := range strings.Split(adminUsers, ",") {
			if strings.EqualFold(strings.TrimSpace(u), username) {
				return "admin", true
			}
		}
	}

	return "operator", true
}
