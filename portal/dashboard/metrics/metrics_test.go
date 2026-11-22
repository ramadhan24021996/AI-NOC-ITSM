package metrics

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGovernanceMetricsAndAgentHealth_NilDBHonestDefaults(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(nil, nil)
	r := gin.New()
	h.RegisterRoutes(r)

	t.Run("GetGovernanceMetrics returns honest zeroes without Rule 6 violations", func(t *testing.T) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/governance_metrics", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		var resp map[string]float64
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		for _, k := range []string{
			"autonomous_decisions", "autonomous_success_rate", "verification_success_rate",
			"average_confidence", "hitl_approval_rate", "abort_count",
		} {
			if resp[k] != 0.0 {
				t.Errorf("expected %s == 0.0 on nil DB, got %v", k, resp[k])
			}
		}
	})

	t.Run("GetAgentHealth returns OFFLINE agents with 0 RTT on nil DB", func(t *testing.T) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/agent_health", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		var agents []struct {
			Subject string `json:"subject"`
			Status  string `json:"status"`
			RTTMs   int    `json:"rtt_ms"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &agents); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if len(agents) != 4 {
			t.Fatalf("expected 4 agents, got %d", len(agents))
		}
		for _, a := range agents {
			if a.Status != "OFFLINE" || a.RTTMs != 0 {
				t.Errorf("unexpected nil-DB agent state: %+v", a)
			}
		}
	})
}
