package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
)

// ─── helpers ────────────────────────────────────────────────────────────────

func minimalRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.AuthMiddleware(nil))
	r.GET("/health", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/api/protected", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/api/protected", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func csrfRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.AuthMiddleware(nil))
	r.Use(middleware.CSRFMiddleware())
	r.POST("/api/auth/login", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/api/protected", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

// ─── K-04: default-deny ─────────────────────────────────────────────────────

// test_K04_public_health_no_token: /health must pass without token.
func Test_K04_PublicHealthNoToken(t *testing.T) {
	r := minimalRouter()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for /health, got %d", w.Code)
	}
}

// test_K04_protected_no_token: non-public route → 401 without token.
func Test_K04_ProtectedNoToken(t *testing.T) {
	r := minimalRouter()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/protected", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for /api/protected, got %d", w.Code)
	}
}

// test_K04_notify_requires_auth: /api/fleet/notify must NOT bypass auth.
func Test_K04_NotifyRequiresAuth(t *testing.T) {
	r := minimalRouter()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/fleet/notify", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("K-04: /api/fleet/notify should return 401, got %d", w.Code)
	}
}

// test_K04_ws_logs_requires_auth: /ws/logs must require auth.
func Test_K04_WsLogsRequiresAuth(t *testing.T) {
	r := minimalRouter()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/logs", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("K-04: /ws/logs should return 401, got %d", w.Code)
	}
}

// test_K04_isPublicPath: IsPublicPath exact contract.
func Test_K04_IsPublicPath(t *testing.T) {
	cases := []struct {
		path   string
		expect bool
	}{
		{"/", true},
		{"/health", true},
		{"/api/auth/login", true},
		{"/static/app.js", true},
		{"/api/fleet/notify", false},
		{"/api/jarvis/query", false},
		{"/api/fleet/ota", false},
		{"/api/protected", false},
		{"/ws/logs", false},
		{"/ws/client_chat", false},
	}
	for _, tc := range cases {
		if got := middleware.IsPublicPath(tc.path); got != tc.expect {
			t.Errorf("IsPublicPath(%q) = %v, want %v", tc.path, got, tc.expect)
		}
	}
}

// test_K04_csrf_login_exempt: /api/auth/login and /api/auth/login/send-otp must NOT get a CSRF-403.
func Test_K04_CsrfLoginExempt(t *testing.T) {
	r := csrfRouter()
	r.POST("/api/auth/login/send-otp", func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
	if w.Code == http.StatusForbidden {
		t.Errorf("K-04: CSRF middleware wrongly rejected /api/auth/login with 403")
	}

	wOTP := httptest.NewRecorder()
	r.ServeHTTP(wOTP, httptest.NewRequest(http.MethodPost, "/api/auth/login/send-otp", nil))
	if wOTP.Code == http.StatusForbidden {
		t.Errorf("K-04: CSRF middleware wrongly rejected /api/auth/login/send-otp with 403")
	}

	rAuth := minimalRouter()
	wProtected := httptest.NewRecorder()
	rAuth.ServeHTTP(wProtected, httptest.NewRequest(http.MethodPost, "/api/auth/mfa/send-otp", nil))
	if wProtected.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 on unauthenticated /api/auth/mfa/send-otp, got %d", wProtected.Code)
	}
}

func TestCheckPermission_NoHardcodedNocEngineeringBypass(t *testing.T) {
	if !middleware.CheckPermission(nil, "superadmin", "access_config") {
		t.Errorf("expected superadmin to have implicit permission")
	}
	if !middleware.CheckPermission(nil, "ADMIN", "access_config") {
		t.Errorf("expected admin (case-insensitive) to have implicit permission")
	}
	if middleware.CheckPermission(nil, "noc_engineering", "access_config") {
		t.Errorf("noc_engineering must NOT bypass rbac_policies lookup when db is nil")
	}
	if middleware.CheckPermission(nil, "operator", "access_config") {
		t.Errorf("operator must NOT have permission when db is nil")
	}
	if middleware.CheckPermission(nil, "", "access_config") {
		t.Errorf("empty role must NOT have permission")
	}
}

func TestEvaluatePermissionsJSON(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		key  string
		want bool
	}{
		{"all grants any key", `{"all": true, "access_config": false}`, "access_governance", true},
		{"explicit true", `{"all": false, "view_audit": true}`, "view_audit", true},
		{"explicit false", `{"all": false, "view_audit": false}`, "view_audit", false},
		{"missing key defaults false", `{"monitoring": true}`, "access_config", false},
		{"invalid json returns false", `{bad-json`, "access_config", false},
	}
	for _, tc := range cases {
		if got := middleware.EvaluatePermissionsJSON([]byte(tc.raw), tc.key); got != tc.want {
			t.Errorf("%s: EvaluatePermissionsJSON(%q, %q) = %v, want %v", tc.name, tc.raw, tc.key, got, tc.want)
		}
	}
}

func TestIsTokenRevokedByTimestamp(t *testing.T) {
	revokedNs := int64(1795237000_000000000)

	if middleware.IsTokenRevokedByTimestamp(jwt.MapClaims{"iat_ns": "1795236999000000000"}, 0) {
		t.Errorf("revokedBefore=0 must never revoke")
	}
	if !middleware.IsTokenRevokedByTimestamp(jwt.MapClaims{"iat_ns": "1795237000000000000"}, revokedNs) {
		t.Errorf("token issued exactly at revokedBeforeNs must be revoked")
	}
	if !middleware.IsTokenRevokedByTimestamp(jwt.MapClaims{"iat_ns": "1795236000000000000"}, revokedNs) {
		t.Errorf("token issued before revokedBeforeNs must be revoked")
	}
	if middleware.IsTokenRevokedByTimestamp(jwt.MapClaims{"iat_ns": "1795237000000000001"}, revokedNs) {
		t.Errorf("token issued 1ns after revokedBeforeNs must remain valid")
	}
	if !middleware.IsTokenRevokedByTimestamp(jwt.MapClaims{"iat": float64(1795236999)}, revokedNs) {
		t.Errorf("legacy token with iat before revocation must be revoked")
	}
	if middleware.IsTokenRevokedByTimestamp(jwt.MapClaims{"iat": float64(1795237005)}, revokedNs) {
		t.Errorf("legacy token with iat after revocation must stay valid")
	}
	if !middleware.IsTokenRevokedByTimestamp(jwt.MapClaims{}, revokedNs) {
		t.Errorf("token missing iat claims must be revoked when revocation timestamp exists")
	}
}

func TestJarvisVoiceRoutesRequireAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.AuthMiddleware(nil))
	r.Use(middleware.CSRFMiddleware())
	for _, path := range []string{"/api/jarvis/voice/query", "/api/jarvis/voice/config", "/api/jarvis/voice/duplex"} {
		p := path
		r.Any(p, func(c *gin.Context) { c.Status(http.StatusOK) })
	}

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/jarvis/voice/query"},
		{http.MethodGet, "/api/jarvis/voice/config"},
		{http.MethodPost, "/api/jarvis/voice/config"},
		{http.MethodGet, "/api/jarvis/voice/duplex"},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("SECURITY REGRESSION: unauthenticated %s %s returned %d, want 401", tc.method, tc.path, w.Code)
		}
	}
}

func TestExpiredJWTRejectedOnProtectedRoute(t *testing.T) {
	const testSecret = "p1-expired-jwt-secret-key-at-least-32-chars"
	t.Setenv("JWT_SECRET", testSecret)

	expiredTok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": "superadmin",
		"role":    "superadmin",
		"exp":     time.Now().Add(-10 * time.Minute).Unix(),
		"iat":     time.Now().Add(-30 * time.Minute).Unix(),
	})
	tokStr, err := expiredTok.SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("failed to sign expired token: %v", err)
	}

	r := minimalRouter()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set("Authorization", "Bearer "+tokStr)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expired JWT on protected route expected 401, got %d (%s)", w.Code, w.Body.String())
	}
}

func TestIsMFAEnrollmentAllowedPath(t *testing.T) {
	allowed := []string{
		"/api/auth/mfa/setup",
		"/api/auth/mfa/send-otp",
		"/api/auth/mfa/enable",
		"/api/auth/mfa/status",
		"/api/auth/verify",
		"/api/auth/logout",
	}
	for _, p := range allowed {
		if !middleware.IsMFAEnrollmentAllowedPath(p) {
			t.Errorf("expected %s to be allowed during MFA enrollment", p)
		}
	}
	blocked := []string{
		"/api/incidents",
		"/api/rbac/users",
		"/api/rbac/policies",
		"/api/auth/profile",
		"/api/fleet/ota",
		"/api/ai/file/save",
	}
	for _, p := range blocked {
		if middleware.IsMFAEnrollmentAllowedPath(p) {
			t.Errorf("SECURITY REGRESSION: %s must NOT be reachable with an MFA-enrollment-only token", p)
		}
	}
}
