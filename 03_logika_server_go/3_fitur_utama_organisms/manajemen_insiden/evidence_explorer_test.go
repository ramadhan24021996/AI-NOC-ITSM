package incident

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEvidenceExplorer_NilDB(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{db: nil}
	r := gin.New()
	r.GET("/api/evidence_explorer", h.GetEvidenceExplorer)
	r.GET("/api/evidence/explorer", h.GetEvidenceExplorer)
	r.GET("/api/evidence_explorer/:incident_id", h.GetEvidenceExplorerDetail)
	r.GET("/api/evidence/explorer/:incident_id", h.GetEvidenceExplorerDetail)

	t.Run("GetEvidenceExplorer nil DB returns safe fallback", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/api/evidence_explorer", nil)
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("Expected HTTP 200, got %d", w.Code)
		}

		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("JSON parse error: %v", err)
		}

		readiness, ok := resp["readiness"].(map[string]interface{})
		if !ok {
			t.Fatalf("Expected readiness object in response")
		}
		if readiness["status"] != "NO EVIDENCE DATA" {
			t.Errorf("Expected status 'NO EVIDENCE DATA', got %v", readiness["status"])
		}
		if readiness["conflicts"].(float64) != 0 {
			t.Errorf("Expected 0 conflicts, got %v", readiness["conflicts"])
		}
	})

	t.Run("GetEvidenceExplorer alias route works", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/api/evidence/explorer", nil)
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("Expected HTTP 200 on alias route, got %d", w.Code)
		}
	})

	t.Run("GetEvidenceExplorerDetail rejects invalid incident_id", func(t *testing.T) {
		for _, bad := range []string{"not a number!", "-5", "0", "INC-"} {
			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", "/api/evidence_explorer/"+bad, nil)
			r.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("Expected HTTP 400 for invalid incident_id %q, got %d", bad, w.Code)
			}
		}
	})

	t.Run("GetEvidenceExplorerDetail accepts alphanumeric incident_id INC-TEST-01 (503 on nil DB)", func(t *testing.T) {
		for _, validID := range []string{"INC-TEST-01", "EQ-INC-TEST-01", "VER-1001"} {
			w := httptest.NewRecorder()
			req, _ := http.NewRequest("GET", "/api/evidence_explorer/"+validID, nil)
			r.ServeHTTP(w, req)

			if w.Code != http.StatusServiceUnavailable {
				t.Fatalf("Expected HTTP 503 on nil DB for valid ID %q, got %d", validID, w.Code)
			}
		}
	})

	t.Run("GetEvidenceExplorerDetail nil DB returns 503", func(t *testing.T) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/api/evidence_explorer/101", nil)
		r.ServeHTTP(w, req)

		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("Expected HTTP 503 for nil DB, got %d", w.Code)
		}
	})
}

func TestEvidenceExplorer_Rule6Logic(t *testing.T) {
	now := time.Now()
	before := now.Add(-10 * time.Minute)
	after := now.Add(10 * time.Minute)

	t.Run("Rule 6 satisfied when T_post >= T_exec and no asset mismatch", func(t *testing.T) {
		st := rule6State{
			ExecAt: &before,
			PostAt: &after,
			Bound:  !after.Before(before),
		}
		if !st.satisfied() {
			t.Errorf("Expected Rule #6 to be satisfied when T_post >= T_exec")
		}
	})

	t.Run("Rule 6 not satisfied when T_post < T_exec", func(t *testing.T) {
		st := rule6State{
			ExecAt: &after,
			PostAt: &before,
			Bound:  !before.Before(after),
		}
		if st.satisfied() {
			t.Errorf("Expected Rule #6 to fail when T_post < T_exec")
		}
	})

	t.Run("Rule 6 not satisfied when target_asset mismatches", func(t *testing.T) {
		st := rule6State{
			ExecAt:        &before,
			PostAt:        &after,
			Bound:         true,
			AssetMismatch: true,
		}
		if st.satisfied() {
			t.Errorf("Expected Rule #6 to fail when target_asset mismatches")
		}
	})

	t.Run("Rule 6 not satisfied by ADR decision_passed alone without T_exec and T_post", func(t *testing.T) {
		st := rule6State{
			DecisionPassed: true,
			Bound:          false,
		}
		if st.satisfied() {
			t.Errorf("Rule #6 violation: DecisionPassed alone must NOT satisfy dual-evidence requirement")
		}
	})
}

func TestEvidenceExplorer_ScoreAndParamNormalization(t *testing.T) {
	t.Run("evNormalizeScorePct handles both 0..1 and 0..100 scales", func(t *testing.T) {
		cases := []struct {
			in   float64
			want float64
		}{
			{0, 0},
			{-5, 0},
			{0.85, 85},
			{1.0, 100},
			{79.0, 79},
			{20.0, 20},
			{100.0, 100},
			{145.0, 100},
		}
		for _, tc := range cases {
			got := evNormalizeScorePct(tc.in)
			if got != tc.want {
				t.Errorf("evNormalizeScorePct(%v) = %v, want %v", tc.in, got, tc.want)
			}
		}
	})

	t.Run("parseEvidenceIncidentParam normalizes numeric, prefixed, and alphanumeric IDs", func(t *testing.T) {
		incID, idStr, ok := parseEvidenceIncidentParam("EQ-INC-TEST-01")
		if !ok || incID != 0 || idStr != "INC-TEST-01" {
			t.Errorf("Expected (0, INC-TEST-01, true), got (%d, %q, %v)", incID, idStr, ok)
		}
		incID, idStr, ok = parseEvidenceIncidentParam("VER-1001")
		if !ok || incID != 1001 || idStr != "1001" {
			t.Errorf("Expected (1001, 1001, true), got (%d, %q, %v)", incID, idStr, ok)
		}
		incID, idStr, ok = parseEvidenceIncidentParam("INC-38")
		if !ok || incID != 38 || idStr != "38" {
			t.Errorf("Expected (38, 38, true), got (%d, %q, %v)", incID, idStr, ok)
		}
	})

	t.Run("evExtractPayloadAssetAndConf extracts target_asset and confidence", func(t *testing.T) {
		asset, conf := evExtractPayloadAssetAndConf(`{"target_asset":"PC-MKT-NUC","verification_confidence":0.94}`)
		if asset != "PC-MKT-NUC" || conf != 0.94 {
			t.Errorf("Expected (PC-MKT-NUC, 0.94), got (%q, %v)", asset, conf)
		}
	})
}

func TestKnowledgeGraph_NilDB(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{db: nil}
	r := gin.New()
	r.GET("/api/knowledge_graph", h.GetKnowledgeGraph)
	r.GET("/api/cognitive_memory/graph", h.GetKnowledgeGraph)
	r.POST("/api/knowledge_graph/discovery", h.TriggerKnowledgeGraphDiscovery)
	r.POST("/api/knowledge_graph/rollback", h.RollbackKnowledgeGraph)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/api/knowledge_graph", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected HTTP 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("JSON parse error: %v", err)
	}

	for _, key := range []string{"topology", "metrics", "graph", "centrality", "rca_path"} {
		if _, ok := resp[key]; !ok {
			t.Errorf("Expected %s key in response", key)
		}
	}
	if resp["active_incident"] != "Tidak ada insiden aktif" {
		t.Errorf("Expected active_incident to be 'Tidak ada insiden aktif', got %v", resp["active_incident"])
	}

	// Alias route /api/cognitive_memory/graph works
	wAlias := httptest.NewRecorder()
	reqAlias, _ := http.NewRequest("GET", "/api/cognitive_memory/graph", nil)
	r.ServeHTTP(wAlias, reqAlias)
	if wAlias.Code != http.StatusOK {
		t.Errorf("Expected HTTP 200 on alias route /api/cognitive_memory/graph, got %d", wAlias.Code)
	}

	// Rollback with nil DB returns 503
	wRb := httptest.NewRecorder()
	reqRb, _ := http.NewRequest("POST", "/api/knowledge_graph/rollback", strings.NewReader(`{}`))
	r.ServeHTTP(wRb, reqRb)
	if wRb.Code != http.StatusServiceUnavailable {
		t.Errorf("Expected HTTP 503 on rollback with nil DB, got %d", wRb.Code)
	}
}
