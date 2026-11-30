package incident

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestNormalizeRecoveryMode(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"Advisory", "Advisory", true},
		{"advisory", "Advisory", true},
		{"HITL", "HITL", true},
		{"Semi-Auto", "HITL", true},
		{"semi_auto", "HITL", true},
		{"Autonomous", "Autonomous", true},
		{"Full-Auto", "Autonomous", true},
		{"FULL_AUTO", "Autonomous", true},
		{"INVALID_MODE", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeRecoveryMode(tc.in)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("normalizeRecoveryMode(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestGovernanceIncidentHandlers_NilDBAndValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(nil, nil, nil, ".")
	r := gin.New()
	h.RegisterRoutes(r)

	// Nil-DB GET endpoints return clean safe defaults (200)
	for _, path := range []string{
		"/api/approval_queue",
		"/api/approval_outbox",
		"/api/hitl/failed_actions",
		"/api/security/policies",
		"/api/governance/recovery_mode",
		"/api/governance/chaos_status",
		"/api/governance/orr_status",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("GET %s expected 200 on nil DB, got %d: %s", path, w.Code, w.Body.String())
		}
	}

	// Verify GetChaosStatus has honest 0 readiness and nil last_run when DB is nil
	wChaos := httptest.NewRecorder()
	r.ServeHTTP(wChaos, httptest.NewRequest(http.MethodGet, "/api/governance/chaos_status", nil))
	var chaosBody map[string]interface{}
	if err := json.Unmarshal(wChaos.Body.Bytes(), &chaosBody); err != nil {
		t.Fatalf("invalid chaos_status JSON: %v", err)
	}
	if chaosBody["readiness_score"] != float64(0) {
		t.Errorf("expected readiness_score 0 on nil DB, got %v", chaosBody["readiness_score"])
	}

	// Verify rca_only=true filter builds valid SQL clauses
	params := parseAIDecisionFilterParams(&gin.Context{
		Request: httptest.NewRequest(http.MethodGet, "/api/ai_decision_logs?rca_only=true", nil),
	}, 50, 500)
	if params.WhereClause == "" {
		t.Errorf("expected non-empty WhereClause for rca_only=true")
	}

	// Mutating endpoints return 503 when DB is nil
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/hitl/approve", `{"id":1,"version":1}`},
		{http.MethodPost, "/api/hitl/reject", `{"id":1,"version":1}`},
		{http.MethodPost, "/api/governance/recovery_mode", `{"recovery_mode":"HITL"}`},
		{http.MethodPost, "/api/governance/chaos/inject", `{"scenario":"Netdata Delay"}`},
		{http.MethodPost, "/api/governance/chaos/stop", `{}`},
		{http.MethodPost, "/api/hitl/replay/1", `{}`},
		{http.MethodDelete, "/api/hitl/purge/1", `{}`},
		{http.MethodPost, "/api/security/policies/save", `{"rule_name":"LOW_SEVERITY","min_confidence":0.4,"action_allowed":"AUTO_EXECUTE"}`},
		{http.MethodDelete, "/api/security/policies/1", ``},
		{http.MethodPost, "/api/security/ai_constraints", `{"min_confidence":"85"}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s expected 503 on nil DB, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// Verify GET /api/security/policies returns honest empty [] instead of fake seeded rows on nil DB
	wSec := httptest.NewRecorder()
	r.ServeHTTP(wSec, httptest.NewRequest(http.MethodGet, "/api/security/policies", nil))
	if wSec.Code != http.StatusOK || strings.TrimSpace(wSec.Body.String()) != "[]" {
		t.Errorf("GET /api/security/policies on nil DB expected [], got %d %s", wSec.Code, wSec.Body.String())
	}

	// Verify GET /api/security/ai_constraints returns empty {} on nil DB
	wCon := httptest.NewRecorder()
	r.ServeHTTP(wCon, httptest.NewRequest(http.MethodGet, "/api/security/ai_constraints", nil))
	if wCon.Code != http.StatusOK || strings.TrimSpace(wCon.Body.String()) != "{}" {
		t.Errorf("GET /api/security/ai_constraints on nil DB expected {}, got %d %s", wCon.Code, wCon.Body.String())
	}
}

func TestSecurityPolicies_ValidationAndFailClosedActor(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Rule name helper checks
	if !isValidSecurityRuleName("LOW_SEVERITY") || !isValidSecurityRuleName("CUSTOM-POLICY.V2") {
		t.Errorf("expected valid rule names to pass isValidSecurityRuleName")
	}
	for _, bad := range []string{"", "A", "BAD RULE", "<SCRIPT>ALERT(1)</SCRIPT>", "RULE;DROP", strings.Repeat("A", 65)} {
		if isValidSecurityRuleName(bad) {
			t.Errorf("expected %q to fail isValidSecurityRuleName", bad)
		}
	}

	// Fail-closed actor check when DB pointer is non-nil (superadmin role bypasses CheckPermission DB query, then hits missing user guard)
	dummyDB := &gorm.DB{}
	h := NewHandler(dummyDB, nil, nil, ".")

	rNoUser := gin.New()
	rNoUser.Use(func(c *gin.Context) {
		c.Set("role", "superadmin")
		c.Next()
	})
	h.RegisterRoutes(rNoUser)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/security/policies/save", `{"rule_name":"LOW_SEVERITY","min_confidence":0.5,"action_allowed":"AUTO_EXECUTE"}`},
		{http.MethodDelete, "/api/security/policies/1", ``},
		{http.MethodPost, "/api/security/ai_constraints", `{"min_confidence":"85"}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rNoUser.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without user expected 401 fail-closed, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// Validation checks with authenticated superadmin actor
	rAuth := gin.New()
	rAuth.Use(func(c *gin.Context) {
		c.Set("role", "superadmin")
		c.Set("user", "superadmin")
		c.Next()
	})
	h.RegisterRoutes(rAuth)

	badPolicyPayloads := []string{
		`{"rule_name":"<script>xss</script>","min_confidence":0.5,"action_allowed":"BLOCK"}`,
		`{"rule_name":"LOW SEVERITY","min_confidence":0.5,"action_allowed":"BLOCK"}`,
		`{"rule_name":"LOW_SEVERITY","min_confidence":150,"action_allowed":"BLOCK"}`,
		`{"rule_name":"LOW_SEVERITY","min_confidence":-0.1,"action_allowed":"BLOCK"}`,
		`{"rule_name":"LOW_SEVERITY","min_confidence":0.5,"action_allowed":"DROP_TABLE"}`,
	}
	for _, p := range badPolicyPayloads {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/security/policies/save", bytes.NewBufferString(p))
		req.Header.Set("Content-Type", "application/json")
		rAuth.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("SaveSecurityPolicy invalid payload %s expected 400, got %d: %s", p, w.Code, w.Body.String())
		}
	}

	badConstraintPayloads := []string{
		`{}`,
		`{"unknown_key":"123"}`,
		`{"min_confidence":"101"}`,
		`{"max_retry":"0"}`,
		`{"max_auto_severity":"SUPER"}`,
		`{"required_freshness_sec":"0"}`,
		`{"verification_timeout_sec":"2"}`,
		`{"min_evidence_count":"999"}`,
	}
	for _, p := range badConstraintPayloads {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/security/ai_constraints", bytes.NewBufferString(p))
		req.Header.Set("Content-Type", "application/json")
		rAuth.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("SaveAiConstraints invalid payload %s expected 400, got %d: %s", p, w.Code, w.Body.String())
		}
	}
}
