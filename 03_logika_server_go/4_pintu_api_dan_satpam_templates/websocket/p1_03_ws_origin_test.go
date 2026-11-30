package websocket

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestP13_CheckSameOriginStrictHostPortAndBrowserOrigin(t *testing.T) {
	t.Setenv("ALLOWED_ORIGIN", "https://portal.corp.local:9443")

	// 1. Exact host:port match allowed
	rExact := httptest.NewRequest(http.MethodGet, "https://portal.corp.local:9443/ws", nil)
	rExact.Host = "portal.corp.local:9443"
	rExact.Header.Set("Origin", "https://portal.corp.local:9443")
	if !CheckSameOrigin(rExact) {
		t.Fatalf("expected exact host:port origin to be allowed")
	}

	// 2. Cross-port CSWSH on same hostname MUST be rejected (no port-stripping bypass)
	rCrossPort := httptest.NewRequest(http.MethodGet, "http://portal.corp.local:9999/ws", nil)
	rCrossPort.Host = "portal.corp.local:9999"
	rCrossPort.Header.Set("Origin", "http://portal.corp.local:8080")
	if CheckSameOrigin(rCrossPort) {
		t.Fatalf("SECURITY REGRESSION (P1-3): cross-port same-hostname CSWSH origin was accepted")
	}

	// 3. Explicit ALLOWED_ORIGIN match succeeds
	rAllowed := httptest.NewRequest(http.MethodGet, "http://osi-dashboard-server:9999/ws", nil)
	rAllowed.Host = "osi-dashboard-server:9999"
	rAllowed.Header.Set("Origin", "https://portal.corp.local:9443")
	if !CheckSameOrigin(rAllowed) {
		t.Fatalf("expected explicit ALLOWED_ORIGIN to be allowed")
	}

	// 4. Browser request with Sec-Fetch-Site and missing Origin MUST be rejected
	rBrowserNoOrigin := httptest.NewRequest(http.MethodGet, "https://portal.corp.local:9443/ws", nil)
	rBrowserNoOrigin.Host = "portal.corp.local:9443"
	rBrowserNoOrigin.Header.Set("Sec-Fetch-Site", "cross-site")
	if CheckSameOrigin(rBrowserNoOrigin) {
		t.Fatalf("SECURITY REGRESSION (P1-3): browser WS request with Sec-Fetch-Site and empty Origin accepted")
	}

	// 5. Untrusted external origin rejected
	rEvil := httptest.NewRequest(http.MethodGet, "https://portal.corp.local:9443/ws", nil)
	rEvil.Host = "portal.corp.local:9443"
	rEvil.Header.Set("Origin", "https://evil.attacker.tld")
	if CheckSameOrigin(rEvil) {
		t.Fatalf("SECURITY REGRESSION (P1-3): untrusted origin accepted")
	}
}
