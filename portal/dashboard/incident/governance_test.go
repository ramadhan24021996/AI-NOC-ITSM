package incident

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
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
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s expected 503 on nil DB, got %d: %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}
