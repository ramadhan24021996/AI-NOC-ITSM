package incident

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestSandboxVerifyAndRemediate_Rule6(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{db: nil}
	r := gin.New()
	r.POST("/api/incident/sandbox_verify", h.SandboxVerifyIncident)
	r.POST("/api/incident/remediate", h.RemediateIncident)

	t.Run("SandboxVerify passes safe printer spooler incident", func(t *testing.T) {
		body := strings.NewReader(`{"incident_id":"1042","device_name":"PC-FINANCE-01","description":"Print spooler stuck"}`)
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("POST", "/api/incident/sandbox_verify", body)
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("Expected HTTP 200, got %d", w.Code)
		}
		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("JSON parse error: %v", err)
		}
		if resp["status"] != "PASSED" {
			t.Errorf("Expected status PASSED, got %v", resp["status"])
		}
		if resp["action_code"] != "ACT_RESET_PRINTER_DRIVER" {
			t.Errorf("Expected ACT_RESET_PRINTER_DRIVER, got %v", resp["action_code"])
		}
		if resp["rule6_gate"] != "LOCKED_UNTIL_DUAL_EVIDENCE" {
			t.Errorf("Expected rule6_gate LOCKED_UNTIL_DUAL_EVIDENCE, got %v", resp["rule6_gate"])
		}
	})

	t.Run("SandboxVerify blocks destructive payload", func(t *testing.T) {
		body := strings.NewReader(`{"incident_id":"1042","device_name":"PC-FINANCE-01","action_code":"rm -rf /"}`)
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("POST", "/api/incident/sandbox_verify", body)
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Fatalf("Expected HTTP 403 for destructive payload, got %d", w.Code)
		}
	})

	t.Run("RemediateIncident locks status in PENDING_VERIFICATION per Rule #6", func(t *testing.T) {
		body := strings.NewReader(`{"incident_id":"1042","device_name":"PC-FINANCE-01","description":"DNS failure on gateway"}`)
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("POST", "/api/incident/remediate", body)
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		if w.Code != http.StatusAccepted {
			t.Fatalf("Expected HTTP 202 Accepted, got %d", w.Code)
		}
		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("JSON parse error: %v", err)
		}
		if resp["status"] != StatePendingVerification {
			t.Errorf("Rule #6 violation: expected status PENDING_VERIFICATION, got %v", resp["status"])
		}
	})
}

func openLiveTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	pass := os.Getenv("DB_PASSWORD")
	if pass == "" {
		if raw, err := os.ReadFile("../../../.env"); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "DB_PASSWORD=") {
					pass = strings.Trim(strings.TrimPrefix(line, "DB_PASSWORD="), `"'`)
					break
				}
			}
		}
	}
	if pass == "" {
		t.Skip("Skipping live PostgreSQL test: DB_PASSWORD not available")
	}
	dsn := "host=127.0.0.1 port=5433 user=postgres password=" + pass + " dbname=osi_system sslmode=disable TimeZone=UTC"
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Skipf("Skipping live PostgreSQL test: %v", err)
	}
	return db
}

func TestEvidenceExplorer_LivePostgresContract(t *testing.T) {
	db := openLiveTestDB(t)
	EnsureEvidenceSchema(db)

	gin.SetMode(gin.TestMode)
	h := &Handler{db: db}

	makeRouter := func(role string) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set("user", "test_"+role)
			c.Set("role", role)
			c.Next()
		})
		r.GET("/api/evidence_explorer", h.GetEvidenceExplorer)
		r.GET("/api/evidence_explorer/:incident_id", h.GetEvidenceExplorerDetail)
		return r
	}

	t.Run("RBAC blocks viewer without view_evidence with HTTP 403", func(t *testing.T) {
		r := makeRouter("viewer")
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/api/evidence_explorer", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("Expected HTTP 403 for viewer, got %d", w.Code)
		}
	})

	t.Run("GetEvidenceExplorer live response has normalized quality <= 100%, 0 warnings, and consistent pipeline", func(t *testing.T) {
		r := makeRouter("superadmin")
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/api/evidence_explorer", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("Expected HTTP 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("JSON unmarshal failed: %v", err)
		}
		if warnings, ok := resp["warnings"].([]interface{}); ok && len(warnings) > 0 {
			t.Errorf("Expected 0 SQL warnings on live DB, got: %v", warnings)
		}
		logs, _ := resp["logs"].([]interface{})
		if len(logs) == 0 {
			t.Fatalf("Expected non-empty logs from live DB")
		}
		for _, item := range logs {
			m, _ := item.(map[string]interface{})
			q, _ := m["quality"].(float64)
			c, _ := m["confidence"].(float64)
			if q < 0 || q > 100 {
				t.Errorf("Log %v has out-of-range quality: %v", m["trace_id"], q)
			}
			if c < 0 || c > 100 {
				t.Errorf("Log %v has out-of-range confidence: %v", m["trace_id"], c)
			}
		}
		stats, _ := resp["stats"].(map[string]interface{})
		pipe, _ := stats["pipeline"].(map[string]interface{})
		norm := int(pipe["normalized"].(float64))
		sumStatuses := int(pipe["pass"].(float64) + pipe["conflict"].(float64) + pipe["stale"].(float64) + pipe["duplicate"].(float64) + pipe["need_more"].(float64) + pipe["rejected"].(float64))
		if norm != len(logs) || sumStatuses != len(logs) {
			t.Errorf("Pipeline counts mismatch: normalized=%d, sumStatuses=%d, len(logs)=%d", norm, sumStatuses, len(logs))
		}
		t.Logf("Live Readiness=%v | Scope=%v | Validated=%v | Conflict=%v | NeedMore=%v | Rejected=%v | Pipeline=%v",
			resp["readiness"], stats["scope_label"], stats["validated_pct"], stats["conflict_pct"], stats["need_more_pct"], stats["rejected_pct"], pipe)
	})

	t.Run("GetEvidenceExplorerDetail succeeds for alphanumeric EQ-INC-TEST-01, orphan VER-16804 (1001), and numeric 888126", func(t *testing.T) {
		r := makeRouter("superadmin")
		for _, id := range []string{"EQ-INC-TEST-01", "INC-TEST-01", "VER-1001", "1001", "38", "888126"} {
			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", "/api/evidence_explorer/"+id, nil)
			r.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("Expected HTTP 200 for detail %s, got %d: %s", id, w.Code, w.Body.String())
			}
			var detail map[string]interface{}
			if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
				t.Fatalf("JSON unmarshal failed for %s: %v", id, err)
			}
			if detail["status"] != "success" || detail["audit_hash"] == "" {
				t.Errorf("Invalid detail payload for %s: %v", id, detail)
			}
		}

		// Nonexistent incident returns 404
		w404 := httptest.NewRecorder()
		req404, _ := http.NewRequest("GET", "/api/evidence_explorer/99999999", nil)
		r.ServeHTTP(w404, req404)
		if w404.Code != http.StatusNotFound {
			t.Errorf("Expected HTTP 404 for nonexistent 99999999, got %d", w404.Code)
		}
	})
}

func TestKnowledgeGraph_LivePostgresContract(t *testing.T) {
	db := openLiveTestDB(t)
	EnsureEvidenceSchema(db)

	gin.SetMode(gin.TestMode)
	h := &Handler{db: db}

	makeRouter := func(role string) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set("user", "test_"+role)
			c.Set("role", role)
			c.Next()
		})
		r.GET("/api/knowledge_graph", h.GetKnowledgeGraph)
		r.GET("/api/cognitive_memory/graph", h.GetKnowledgeGraph)
		r.POST("/api/knowledge_graph/discovery", h.TriggerKnowledgeGraphDiscovery)
		r.POST("/api/knowledge_graph/rollback", h.RollbackKnowledgeGraph)
		return r
	}

	t.Run("RBAC blocks viewer without view_kgraph with HTTP 403", func(t *testing.T) {
		r := makeRouter("viewer")
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/api/knowledge_graph", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("Expected HTTP 403 for viewer on /api/knowledge_graph, got %d", w.Code)
		}
	})

	t.Run("GetKnowledgeGraph returns authentic topology, centrality, and causal RCA path without empty parentheses", func(t *testing.T) {
		r := makeRouter("superadmin")
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/api/knowledge_graph", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("Expected HTTP 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("JSON unmarshal error: %v", err)
		}
		metrics, _ := resp["metrics"].(map[string]interface{})
		if metrics == nil || metrics["nodes"].(float64) <= 0 || metrics["relationships"].(float64) <= 0 {
			t.Fatalf("Expected positive nodes and relationships in metrics, got %v", metrics)
		}
		activeInc, _ := resp["active_incident"].(string)
		if strings.Contains(activeInc, "()") {
			t.Errorf("active_incident must not contain empty parentheses '()': %q", activeInc)
		}
		rcaPath, _ := resp["rca_path"].([]interface{})
		if len(rcaPath) == 0 {
			t.Errorf("Expected non-empty causal rca_path")
		}
		centrality, _ := resp["centrality"].([]interface{})
		if len(centrality) == 0 {
			t.Errorf("Expected non-empty centrality list")
		}
		t.Logf("Live KnowledgeGraph: topology=%v | metrics=%v | active_incident=%q | state_machine=%v | rca_steps=%d | top_centrality=%v",
			resp["topology"], metrics, activeInc, resp["state_machine"], len(rcaPath), centrality[0])
	})

	t.Run("TriggerKnowledgeGraphDiscovery and RollbackKnowledgeGraph succeed and persist versions", func(t *testing.T) {
		r := makeRouter("superadmin")

		wDisc := httptest.NewRecorder()
		reqDisc, _ := http.NewRequest("POST", "/api/knowledge_graph/discovery", strings.NewReader(`{}`))
		reqDisc.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(wDisc, reqDisc)
		if wDisc.Code != http.StatusOK {
			t.Fatalf("Expected HTTP 200 on discovery, got %d: %s", wDisc.Code, wDisc.Body.String())
		}

		wRb := httptest.NewRecorder()
		reqRb, _ := http.NewRequest("POST", "/api/knowledge_graph/rollback", strings.NewReader(`{}`))
		reqRb.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(wRb, reqRb)
		if wRb.Code != http.StatusOK {
			t.Fatalf("Expected HTTP 200 on rollback, got %d: %s", wRb.Code, wRb.Body.String())
		}
	})
}
