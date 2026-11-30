// Package auth menyediakan autentikasi LDAP & JWT untuk portal.
// Dipindahkan dari portal/ldap_auth.go ke package terpisah agar dapat
// diimpor dan diuji secara independen.
package auth

import (
	"crypto/subtle"
	"crypto/tls"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

func matchAllowlistedCredential(allowlistCSV, expectedPassword, username, password string) bool {
	if allowlistCSV == "" || expectedPassword == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(password), []byte(expectedPassword)) != 1 {
		return false
	}
	for _, u := range strings.Split(allowlistCSV, ",") {
		if strings.EqualFold(strings.TrimSpace(u), username) {
			return true
		}
	}
	return false
}

// ValidateLDAP memeriksa kredensial terhadap LDAP/Active Directory.
// Mengembalikan role ("admin"/"operator") dan status sukses.
func ValidateLDAP(username, password string) (role string, ok bool) {
	if username == "" || password == "" {
		return "", false
	}

	ldapURL := strings.TrimSpace(os.Getenv("LDAP_URL"))
	if ldapURL == "" {
		// Fallback ke env variables hanya untuk username yang secara eksplisit di-allowlist (fail-closed)
		adminUsers := os.Getenv("LDAP_ADMIN_USERS")
		adminPass := os.Getenv("LDAP_ADMIN_PASSWORD")
		if matchAllowlistedCredential(adminUsers, adminPass, username, password) {
			return "admin", true
		}

		operatorUsers := os.Getenv("LDAP_OPERATOR_USERS")
		operatorPass := os.Getenv("LDAP_OPERATOR_PASSWORD")
		if matchAllowlistedCredential(operatorUsers, operatorPass, username, password) {
			return "operator", true
		}
		return "", false
	}

	parsedURL, err := url.Parse(ldapURL)
	if err != nil {
		fmt.Printf("[AUTH] Invalid LDAP URL: %v\n", err)
		return "", false
	}
	scheme := strings.ToLower(parsedURL.Scheme)
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: parsedURL.Hostname(),
	}

	var l *ldap.Conn
	switch scheme {
	case "ldaps":
		l, err = ldap.DialURL(ldapURL, ldap.DialWithTLSConfig(tlsCfg))
	case "ldap":
		l, err = ldap.DialURL(ldapURL)
		if err == nil {
			allowInsecure := strings.TrimSpace(os.Getenv("LDAP_ALLOW_INSECURE"))
			if allowInsecure != "true" && allowInsecure != "1" {
				if tlsErr := l.StartTLS(tlsCfg); tlsErr != nil {
					l.Close()
					fmt.Printf("[AUTH] LDAP StartTLS required but failed (set LDAP_ALLOW_INSECURE=true only for local dev): %v\n", tlsErr)
					return "", false
				}
			}
		}
	case "ldapi":
		l, err = ldap.DialURL(ldapURL)
	default:
		fmt.Printf("[AUTH] Unsupported LDAP scheme: %s\n", scheme)
		return "", false
	}
	if err != nil {
		fmt.Printf("[AUTH] LDAP connection error: %v\n", err)
		return "", false
	}
	defer l.Close()

	bindDN := os.Getenv("LDAP_BIND_DN")
	bindPassword := os.Getenv("LDAP_BIND_PASSWORD")
	baseDN := os.Getenv("LDAP_BASE_DN")

	if bindDN != "" && bindPassword != "" {
		if err = l.Bind(bindDN, bindPassword); err != nil {
			fmt.Printf("[AUTH] LDAP bind error: %v\n", err)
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
		fmt.Printf("[AUTH] LDAP search error or user not found: %v\n", err)
		return "", false
	}

	userDN := sr.Entries[0].DN
	if err = l.Bind(userDN, password); err != nil {
		fmt.Printf("[AUTH] LDAP user auth failed: %v\n", err)
		return "", false
	}

	// Periksa apakah user adalah admin
	adminUsers := os.Getenv("LDAP_ADMIN_USERS")
	if adminUsers != "" {
		for _, u := range strings.Split(adminUsers, ",") {
			if strings.EqualFold(strings.TrimSpace(u), username) {
				return "admin", true
			}
		}
	}

	return "operator", true
}
