package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func setupAuthTestRouter(user, role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if user != "" || role != "" {
		r.Use(func(c *gin.Context) {
			if user != "" {
				c.Set("user", user)
			}
			if role != "" {
				c.Set("role", role)
			}
			c.Next()
		})
	}
	h := NewHandler(nil, nil)
	h.RegisterRoutes(r)
	return r
}

func doJSONReq(r *gin.Engine, method, path string, body interface{}) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestVerify_RequiresAuthenticatedContext(t *testing.T) {
	rUnauth := setupAuthTestRouter("", "")
	if w := doJSONReq(rUnauth, http.MethodGet, "/api/auth/verify", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when context is empty, got %d", w.Code)
	}

	rAuth := setupAuthTestRouter("viewer1", "viewer")
	w := doJSONReq(rAuth, http.MethodGet, "/api/auth/verify", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated verify, got %d", w.Code)
	}
	var verResp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &verResp); err != nil {
		t.Fatalf("verify JSON invalid: %v", err)
	}
	if _, ok := verResp["permissions"].(map[string]interface{}); !ok {
		t.Fatalf("expected permissions map in verify response, got %T", verResp["permissions"])
	}

	rAdm := setupAuthTestRouter("adm1", "admin")
	wAdm := doJSONReq(rAdm, http.MethodGet, "/api/auth/verify", nil)
	var admResp struct {
		Permissions map[string]bool `json:"permissions"`
	}
	if err := json.Unmarshal(wAdm.Body.Bytes(), &admResp); err != nil || !admResp.Permissions["all"] {
		t.Fatalf("expected admin verify permissions.all=true, got %+v err=%v", admResp.Permissions, err)
	}
}

func TestRBACAdminEndpoints_FailClosedForNonAdmin(t *testing.T) {
	nonAdmins := []struct {
		user string
		role string
	}{
		{"", ""},
		{"viewer1", "viewer"},
		{"op1", "operator"},
		{"noc1", "noc_engineering"},
	}

	for _, u := range nonAdmins {
		r := setupAuthTestRouter(u.user, u.role)
		checks := []struct {
			method string
			path   string
			body   interface{}
		}{
			{http.MethodGet, "/api/rbac/policies", nil},
			{http.MethodPost, "/api/rbac/policies", map[string]interface{}{"role_name": "viewer", "permissions": map[string]bool{"all": true}}},
			{http.MethodDelete, "/api/rbac/users/mkt", nil},
			{http.MethodGet, "/api/rbac/session_policies", nil},
			{http.MethodPost, "/api/rbac/session_policies", map[string]interface{}{"role_name": "viewer", "session_timeout_minutes": 60, "max_concurrent_sessions": 5}},
			{http.MethodGet, "/api/rbac/audit_logs", nil},
			{http.MethodPost, "/api/rbac/audit_logs", map[string]interface{}{"action": "FAKE", "target": "superadmin", "details": "spoof"}},
			{http.MethodGet, "/api/dashboard/layout/overrides", nil},
			{http.MethodPost, "/api/dashboard/layout/save", map[string]interface{}{"target_type": "role", "target_name": "viewer", "layout": "[]"}},
			{http.MethodPost, "/api/dashboard/layout/save", map[string]interface{}{"target_type": "user", "target_name": "superadmin", "layout": "[]"}},
			{http.MethodPost, "/api/dashboard/layout/reset", map[string]interface{}{"target_type": "role", "target_name": "viewer"}},
			{http.MethodPost, "/api/dashboard/layout/reset", map[string]interface{}{"target_type": "user", "target_name": "superadmin"}},
		}

		for _, chk := range checks {
			w := doJSONReq(r, chk.method, chk.path, chk.body)
			if w.Code != http.StatusForbidden {
				t.Errorf("user=%q role=%q %s %s expected 403, got %d (%s)", u.user, u.role, chk.method, chk.path, w.Code, w.Body.String())
			}
		}
	}
}

func TestAdminCannotModifySuperAdminOrAdminPolicies(t *testing.T) {
	rAdmin := setupAuthTestRouter("admin1", "admin")

	if w := doJSONReq(rAdmin, http.MethodPost, "/api/rbac/policies", map[string]interface{}{
		"role_name": "superadmin", "permissions": map[string]bool{"all": false},
	}); w.Code != http.StatusForbidden {
		t.Errorf("admin modifying superadmin policy expected 403, got %d", w.Code)
	}

	if w := doJSONReq(rAdmin, http.MethodPost, "/api/rbac/policies", map[string]interface{}{
		"role_name": "admin", "permissions": map[string]bool{"all": false},
	}); w.Code != http.StatusForbidden {
		t.Errorf("admin modifying admin policy expected 403, got %d", w.Code)
	}

	if w := doJSONReq(rAdmin, http.MethodPost, "/api/rbac/session_policies", map[string]interface{}{
		"role_name": "superadmin", "session_timeout_minutes": 120, "max_concurrent_sessions": 5,
	}); w.Code != http.StatusForbidden {
		t.Errorf("admin modifying superadmin session policy expected 403, got %d", w.Code)
	}

	if w := doJSONReq(rAdmin, http.MethodPost, "/api/dashboard/layout/save", map[string]interface{}{
		"target_type": "role", "target_name": "superadmin", "layout": "[]",
	}); w.Code != http.StatusForbidden {
		t.Errorf("admin modifying superadmin template expected 403, got %d", w.Code)
	}

	rSuper := setupAuthTestRouter("superadmin", "superadmin")
	if w := doJSONReq(rSuper, http.MethodPost, "/api/rbac/policies", map[string]interface{}{
		"role_name": "operator", "permissions": map[string]bool{"access_config": false},
	}); w.Code != http.StatusOK {
		t.Errorf("superadmin modifying operator policy expected 200, got %d (%s)", w.Code, w.Body.String())
	}
}

func TestDashboardLayout_OtherUserGuardAndValidation(t *testing.T) {
	rViewer := setupAuthTestRouter("mkt", "viewer")

	if w := doJSONReq(rViewer, http.MethodGet, "/api/dashboard/layout?username=superadmin", nil); w.Code != http.StatusForbidden {
		t.Errorf("viewer reading superadmin layout override expected 403, got %d", w.Code)
	}
	if w := doJSONReq(rViewer, http.MethodGet, "/api/dashboard/layout?role_name=admin", nil); w.Code != http.StatusForbidden {
		t.Errorf("viewer reading admin role layout expected 403, got %d", w.Code)
	}
	if w := doJSONReq(rViewer, http.MethodGet, "/api/dashboard/layout", nil); w.Code != http.StatusOK {
		t.Errorf("viewer reading own layout expected 200, got %d", w.Code)
	}
	if w := doJSONReq(rViewer, http.MethodPost, "/api/dashboard/layout/save", map[string]interface{}{
		"target_type": "user", "target_name": "mkt", "layout": "{invalid-json",
	}); w.Code != http.StatusBadRequest {
		t.Errorf("invalid layout JSON expected 400, got %d", w.Code)
	}
}

func TestSaveSessionPolicy_ValidationAndDeleteUserSelfGuard(t *testing.T) {
	rSuper := setupAuthTestRouter("superadmin_custom", "superadmin")

	if w := doJSONReq(rSuper, http.MethodPost, "/api/rbac/session_policies", map[string]interface{}{
		"role_name": "operator", "session_timeout_minutes": 0, "max_concurrent_sessions": 5,
	}); w.Code != http.StatusBadRequest {
		t.Errorf("zero timeout expected 400, got %d", w.Code)
	}
	if w := doJSONReq(rSuper, http.MethodPost, "/api/rbac/session_policies", map[string]interface{}{
		"role_name": "operator", "session_timeout_minutes": 60, "max_concurrent_sessions": 0,
	}); w.Code != http.StatusBadRequest {
		t.Errorf("zero max concurrent expected 400, got %d", w.Code)
	}
	if w := doJSONReq(rSuper, http.MethodPost, "/api/rbac/session_policies", map[string]interface{}{
		"role_name": "unknown_role", "session_timeout_minutes": 60, "max_concurrent_sessions": 5,
	}); w.Code != http.StatusBadRequest {
		t.Errorf("invalid role expected 400, got %d", w.Code)
	}
	if w := doJSONReq(rSuper, http.MethodDelete, "/api/rbac/users/superadmin_custom", nil); w.Code != http.StatusBadRequest {
		t.Errorf("deleting self expected 400, got %d", w.Code)
	}
}

func TestGetRolesAndDefaultLayouts(t *testing.T) {
	rUnauth := setupAuthTestRouter("", "")
	if w := doJSONReq(rUnauth, http.MethodGet, "/api/rbac/roles", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/rbac/roles, got %d", w.Code)
	}

	rAuth := setupAuthTestRouter("mkt", "viewer")
	w := doJSONReq(rAuth, http.MethodGet, "/api/rbac/roles", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/rbac/roles, got %d", w.Code)
	}
	var roles []map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &roles); err != nil {
		t.Fatalf("failed to parse roles response: %v", err)
	}
	if len(roles) != 5 {
		t.Fatalf("expected 5 canonical roles, got %d", len(roles))
	}
	if roles[2]["role_name"] != "noc_engineering" {
		t.Errorf("expected role index 2 to be noc_engineering, got %v", roles[2]["role_name"])
	}
}

func TestTOTP_GenerateComputeVerify(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil || len(secret) < 16 {
		t.Fatalf("expected valid Base32 secret, got %q err=%v", secret, err)
	}
	uri := BuildOTPAuthURI("NOC-IT-AI", "superadmin", secret)
	if !bytes.Contains([]byte(uri), []byte("otpauth://totp/NOC-IT-AI:superadmin?secret="+secret)) {
		t.Errorf("unexpected otpauth URI: %s", uri)
	}

	now := time.Unix(1795237200, 0)
	code, err := ComputeTOTPCode(secret, now)
	if err != nil || len(code) != 6 {
		t.Fatalf("failed computing code: %v (%q)", err, code)
	}

	if ok, _ := VerifyTOTPCode(secret, code, now); !ok {
		t.Errorf("current TOTP step should verify")
	}
	if ok, _ := VerifyTOTPCode(secret, code, now.Add(30*time.Second)); !ok {
		t.Errorf("skew +1 step should verify")
	}
	if ok, _ := VerifyTOTPCode(secret, code, now.Add(-30*time.Second)); !ok {
		t.Errorf("skew -1 step should verify")
	}
	if ok, _ := VerifyTOTPCode(secret, code, now.Add(120*time.Second)); ok {
		t.Errorf("expired step (+120s) must fail")
	}
	if ok, _ := VerifyTOTPCode(secret, "12345", now); ok {
		t.Errorf("short code must fail")
	}
	if ok, _ := VerifyTOTPCode(secret, "abcdef", now); ok {
		t.Errorf("non-numeric code must fail")
	}
}

func TestIssueSessionToken_EnforcesRoleSessionTimeout(t *testing.T) {
	const testSecret = "step2-unit-test-secret-key-at-least-32-chars"
	t.Setenv("JWT_SECRET", testSecret)

	h := NewHandler(nil, nil)
	cases := []struct {
		role        string
		wantMinutes int
	}{
		{"superadmin", 15},
		{"admin", 30},
		{"noc_engineering", 60},
		{"operator", 120},
		{"viewer", 240},
	}

	for _, tc := range cases {
		policy := h.getRoleSessionPolicy(tc.role)
		if policy.SessionTimeoutMinutes != tc.wantMinutes {
			t.Fatalf("role %s default timeout=%d, want %d", tc.role, policy.SessionTimeoutMinutes, tc.wantMinutes)
		}
		tok, _, _, expSec, err := h.issueSessionToken(context.Background(), "u_"+tc.role, tc.role, policy)
		if err != nil {
			t.Fatalf("issueSessionToken failed for %s: %v", tc.role, err)
		}
		if expSec != tc.wantMinutes*60 {
			t.Errorf("role %s expires_in=%d, want %d", tc.role, expSec, tc.wantMinutes*60)
		}
		parsed, err := jwt.Parse(tok, func(token *jwt.Token) (interface{}, error) {
			return []byte(testSecret), nil
		})
		if err != nil || !parsed.Valid {
			t.Fatalf("minted token invalid: %v", err)
		}
		claims := parsed.Claims.(jwt.MapClaims)
		diff := int64(claims["exp"].(float64)) - int64(claims["iat"].(float64))
		if diff != int64(tc.wantMinutes*60) {
			t.Errorf("role %s JWT exp-iat=%d, want %d", tc.role, diff, tc.wantMinutes*60)
		}
		if iatNs, _ := claims["iat_ns"].(string); iatNs == "" {
			t.Errorf("role %s missing exact iat_ns claim", tc.role)
		}
	}
}

func TestLogin_AndVerifyRealTokenExp(t *testing.T) {
	const testSecret = "step2-login-secret-key-at-least-32-chars"
	t.Setenv("JWT_SECRET", testSecret)
	origLDAP := ldapValidateFn
	ldapValidateFn = func(user, pass string) (string, bool) {
		if user == "ldapadmin" && pass == "AdminPass#2026" {
			return "admin", true
		}
		return "", false
	}
	defer func() { ldapValidateFn = origLDAP }()

	r := setupAuthTestRouter("", "")
	w := doJSONReq(r, http.MethodPost, "/api/auth/login", map[string]string{
		"user_id":  "ldapadmin",
		"password": "AdminPass#2026",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on LDAP login, got %d (%s)", w.Code, w.Body.String())
	}
	var loginResp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if gotExpIn := int(loginResp["expires_in"].(float64)); gotExpIn != 1800 {
		t.Errorf("admin login expires_in=%d, want 1800 (30m policy)", gotExpIn)
	}

	// Verify uses real token_exp from context when provided by middleware
	gin.SetMode(gin.TestMode)
	rv := gin.New()
	rv.Use(func(c *gin.Context) {
		c.Set("user", "ldapadmin")
		c.Set("role", "admin")
		c.Set("token_exp", int64(1999999999))
		c.Next()
	})
	NewHandler(nil, nil).RegisterRoutes(rv)
	wv := doJSONReq(rv, http.MethodGet, "/api/auth/verify", nil)
	if wv.Code != http.StatusOK {
		t.Fatalf("verify failed: %d", wv.Code)
	}
	var vr map[string]interface{}
	_ = json.Unmarshal(wv.Body.Bytes(), &vr)
	if int64(vr["expires_at"].(float64)) != 1999999999 {
		t.Errorf("verify expected exact token_exp 1999999999, got %v", vr["expires_at"])
	}
}

func TestMFAFlow_SetupEnableAndLogoutAllDevices(t *testing.T) {
	r := setupAuthTestRouter("op_mfa", "operator")

	wSetup := doJSONReq(r, http.MethodPost, "/api/auth/mfa/setup", nil)
	if wSetup.Code != http.StatusOK {
		t.Fatalf("setup MFA failed: %d (%s)", wSetup.Code, wSetup.Body.String())
	}
	var sr map[string]interface{}
	_ = json.Unmarshal(wSetup.Body.Bytes(), &sr)
	secret, _ := sr["secret"].(string)
	if secret == "" {
		t.Fatalf("expected MFA secret in setup response")
	}

	wBad := doJSONReq(r, http.MethodPost, "/api/auth/mfa/enable", map[string]string{
		"password": "DummyPassword!1",
		"code":     "000000",
	})
	if codeNow, _ := ComputeTOTPCode(secret, time.Now()); codeNow != "000000" && wBad.Code != http.StatusBadRequest {
		t.Errorf("wrong TOTP code should return 400, got %d", wBad.Code)
	}

	validCode, err := ComputeTOTPCode(secret, time.Now())
	if err != nil {
		t.Fatalf("ComputeTOTPCode failed: %v", err)
	}
	wGood := doJSONReq(r, http.MethodPost, "/api/auth/mfa/enable", map[string]string{
		"password": "DummyPassword!1",
		"code":     validCode,
	})
	if wGood.Code != http.StatusOK {
		t.Fatalf("enable MFA expected 200, got %d (%s)", wGood.Code, wGood.Body.String())
	}

	wLogoutAll := doJSONReq(r, http.MethodPost, "/api/auth/logout_all", nil)
	if wLogoutAll.Code != http.StatusOK {
		t.Fatalf("logout_all expected 200, got %d", wLogoutAll.Code)
	}
	var lr map[string]interface{}
	_ = json.Unmarshal(wLogoutAll.Body.Bytes(), &lr)
	if lr["all_devices"] != true {
		t.Errorf("expected all_devices=true, got %v", lr["all_devices"])
	}
}

func TestMergePermissions_PreservesExistingKeys(t *testing.T) {
	existing := []byte(`{"monitoring":true,"incident_create":true,"access_config":false,"view_audit":true}`)
	updates := map[string]interface{}{
		"access_config": true,
		"dlq_recovery":  true,
		"view_audit":    false,
	}
	outBytes, err := MergePermissions(existing, updates)
	if err != nil {
		t.Fatalf("MergePermissions error: %v", err)
	}
	var merged map[string]bool
	if err := json.Unmarshal(outBytes, &merged); err != nil {
		t.Fatalf("unmarshal merged failed: %v", err)
	}
	if !merged["monitoring"] || !merged["incident_create"] {
		t.Errorf("existing backend permission keys were wiped: %v", merged)
	}
	if !merged["access_config"] || !merged["dlq_recovery"] || merged["view_audit"] {
		t.Errorf("updated permission values incorrect: %v", merged)
	}
}

func TestSaveUser_PasswordComplexityAndRoleValidation(t *testing.T) {
	rSuper := setupAuthTestRouter("superadmin", "superadmin")

	if w := doJSONReq(rSuper, http.MethodPost, "/api/rbac/users", map[string]interface{}{
		"username":  "weakuser",
		"password":  "123",
		"role_name": "viewer",
	}); w.Code != http.StatusBadRequest {
		t.Errorf("weak password expected 400, got %d (%s)", w.Code, w.Body.String())
	}

	if w := doJSONReq(rSuper, http.MethodPost, "/api/rbac/users", map[string]interface{}{
		"username":  "badroleuser",
		"password":  "StrongPass#2026",
		"role_name": "superuser_fake",
	}); w.Code != http.StatusBadRequest {
		t.Errorf("invalid role_name expected 400, got %d (%s)", w.Code, w.Body.String())
	}

	if w := doJSONReq(rSuper, http.MethodPost, "/api/rbac/users", map[string]interface{}{
		"username":           "badjsonuser",
		"password":           "StrongPass#2026",
		"role_name":          "operator",
		"dashboard_settings": "{not-json",
	}); w.Code != http.StatusBadRequest {
		t.Errorf("invalid dashboard_settings JSON expected 400, got %d", w.Code)
	}

	if w := doJSONReq(rSuper, http.MethodPost, "/api/rbac/users", map[string]interface{}{
		"username":           "gooduser",
		"password":           "StrongPass#2026",
		"role_name":          "operator",
		"display_name":       "",
		"avatar":             "",
		"dashboard_settings": `{"theme":"dark","visible_panels":["overview"],"landing_panel":"overview"}`,
	}); w.Code != http.StatusOK {
		t.Errorf("valid user payload expected 200, got %d (%s)", w.Code, w.Body.String())
	}
}

func TestRefreshToken_SingleUseRotationPreventsReplay(t *testing.T) {
	const testSecret = "p1-refresh-rotation-secret-at-least-32-chars"
	t.Setenv("JWT_SECRET", testSecret)
	origLDAP := ldapValidateFn
	ldapValidateFn = func(user, pass string) (string, bool) {
		if user == "ldapadmin" && pass == "AdminPass#2026" {
			return "admin", true
		}
		return "", false
	}
	defer func() { ldapValidateFn = origLDAP }()

	r := setupAuthTestRouter("", "")
	wLogin := doJSONReq(r, http.MethodPost, "/api/auth/login", map[string]string{
		"user_id":  "ldapadmin",
		"password": "AdminPass#2026",
	})
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login failed: %d (%s)", wLogin.Code, wLogin.Body.String())
	}
	var loginResp map[string]interface{}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &loginResp)
	tok1, _ := loginResp["token"].(string)
	if tok1 == "" {
		t.Fatalf("missing initial JWT")
	}

	// Sleep 2ms so nanosecond JTI differs cleanly
	time.Sleep(2 * time.Millisecond)

	// 1st refresh using tok1 succeeds and issues tok2
	wRef1 := doJSONReq(r, http.MethodPost, "/api/auth/refresh", map[string]string{"token": tok1})
	if wRef1.Code != http.StatusOK {
		t.Fatalf("first refresh failed: %d (%s)", wRef1.Code, wRef1.Body.String())
	}
	var refResp1 map[string]interface{}
	_ = json.Unmarshal(wRef1.Body.Bytes(), &refResp1)
	tok2, _ := refResp1["token"].(string)
	if tok2 == "" || tok2 == tok1 {
		t.Fatalf("expected rotated new token distinct from tok1")
	}

	// Replaying tok1 MUST fail with 401
	wReplay := doJSONReq(r, http.MethodPost, "/api/auth/refresh", map[string]string{"token": tok1})
	if wReplay.Code != http.StatusUnauthorized {
		t.Fatalf("SECURITY REGRESSION: replaying rotated refresh token expected 401, got %d (%s)", wReplay.Code, wReplay.Body.String())
	}

	// Rotating tok2 should still succeed
	time.Sleep(2 * time.Millisecond)
	wRef2 := doJSONReq(r, http.MethodPost, "/api/auth/refresh", map[string]string{"token": tok2})
	if wRef2.Code != http.StatusOK {
		t.Fatalf("refresh with current token failed: %d (%s)", wRef2.Code, wRef2.Body.String())
	}
}

func TestScopedMFAEnrollmentToken_CannotUpgradeViaRefresh(t *testing.T) {
	const testSecret = "p1-mfa-scope-secret-key-at-least-32-chars"
	t.Setenv("JWT_SECRET", testSecret)

	h := NewHandler(nil, nil)
	pol := h.getRoleSessionPolicy("superadmin")
	if !pol.EnforceMFA {
		t.Fatalf("superadmin policy must enforce MFA")
	}
	enrollTok, _, _, expSec, err := h.issueSessionTokenWithScope(context.Background(), "superadmin", "superadmin", pol, true)
	if err != nil {
		t.Fatalf("issueSessionTokenWithScope failed: %v", err)
	}
	if expSec > 600 {
		t.Errorf("expected enrollment token expiry <= 600s, got %d", expSec)
	}

	parsed, err := jwt.Parse(enrollTok, func(token *jwt.Token) (interface{}, error) {
		return []byte(testSecret), nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("failed to parse enrollment token: %v", err)
	}
	claims := parsed.Claims.(jwt.MapClaims)
	if enrollClaim, _ := claims["mfa_enroll_only"].(bool); !enrollClaim {
		t.Fatalf("expected mfa_enroll_only=true claim on scoped enrollment token")
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	h.RegisterRoutes(r)
	wRef := doJSONReq(r, http.MethodPost, "/api/auth/refresh", map[string]string{"token": enrollTok})
	if wRef.Code != http.StatusOK {
		t.Fatalf("refresh of enrollment token failed: %d (%s)", wRef.Code, wRef.Body.String())
	}
	var refResp map[string]interface{}
	_ = json.Unmarshal(wRef.Body.Bytes(), &refResp)
	if reqEnroll, _ := refResp["mfa_enrollment_required"].(bool); !reqEnroll {
		t.Fatalf("expected refreshed enrollment token to preserve mfa_enrollment_required=true")
	}
	refTokStr, _ := refResp["token"].(string)
	parsedRef, _ := jwt.Parse(refTokStr, func(token *jwt.Token) (interface{}, error) {
		return []byte(testSecret), nil
	})
	if refClaims, ok := parsedRef.Claims.(jwt.MapClaims); !ok || refClaims["mfa_enroll_only"] != true {
		t.Fatalf("SECURITY REGRESSION: refreshed mfa_enroll_only token dropped mfa_enroll_only restriction")
	}
}
