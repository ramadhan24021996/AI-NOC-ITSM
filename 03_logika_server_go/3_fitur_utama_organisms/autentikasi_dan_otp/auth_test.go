package auth

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
