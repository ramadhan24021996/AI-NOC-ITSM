package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func openLivePostgresForKnowledgeTest(t *testing.T) *gorm.DB {
	t.Helper()
	var candidates []string
	if envDSN := strings.TrimSpace(os.Getenv("TEST_PG_DSN")); envDSN != "" {
		candidates = append(candidates, envDSN)
	}
	if out, err := exec.Command("docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", "osi-postgres").Output(); err == nil {
		ip := strings.TrimSpace(string(out))
		pass := "osi_secret_pass"
		if envOut, err2 := exec.Command("docker", "inspect", "-f", "{{range .Config.Env}}{{println .}}{{end}}", "osi-postgres").Output(); err2 == nil {
			for _, line := range strings.Split(string(envOut), "\n") {
				if strings.HasPrefix(line, "POSTGRES_PASSWORD=") {
					pass = strings.TrimSpace(strings.TrimPrefix(line, "POSTGRES_PASSWORD="))
					break
				}
			}
		}
		if ip != "" {
			candidates = append(candidates, "host="+ip+" user=postgres password="+pass+" dbname=osi_system port=5432 sslmode=disable")
		}
	}
	candidates = append(candidates, "host=127.0.0.1 user=postgres password=osi_secret_pass dbname=osi_system port=5432 sslmode=disable")

	var lastErr error
	for _, dsn := range candidates {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
		if err != nil {
			lastErr = err
			continue
		}
		sqlDB, err := db.DB()
		if err != nil || sqlDB.Ping() != nil {
			lastErr = err
			continue
		}
		return db
	}
	t.Skipf("skipping live postgres test (could not connect): %v", lastErr)
	return nil
}

func TestKnowledgeCenter_LivePostgresContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openLivePostgresForKnowledgeTest(t)

	h := &Handler{db: db}
	r := gin.New()
	r.GET("/api/knowledge/rag/status", h.GetKnowledgeRAGStatus)
	r.GET("/api/knowledge/rag/search", h.SearchKnowledgeRAG)
	r.POST("/api/knowledge/rag/search", h.SearchKnowledgeRAG)
	r.POST("/api/knowledge/obsidian/sync", h.SyncMultiSourceKnowledge)
	r.POST("/webhook/multi-source-rag-sync", h.SyncMultiSourceKnowledge)
	r.GET("/api/governance/sops", h.GetSOPs)
	r.POST("/api/governance/sops/execute", h.ExecuteSOP)

	t.Run("1_GetKnowledgeRAGStatus_LiveMetricsAnd14Sources", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/knowledge/rag/status", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var body struct {
			Status           string `json:"status"`
			TotalSOPs        int64  `json:"total_sops"`
			TotalVectors     int64  `json:"total_vectors"`
			TotalSources     int    `json:"total_sources"`
			ActiveSources    int    `json:"active_sources"`
			AvgSimilarityPct string `json:"avg_similarity_pct"`
			Sources          []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Status      string `json:"status"`
				RecordCount int64  `json:"record_count"`
			} `json:"sources"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid json: %v (body=%s)", err, w.Body.String())
		}
		if body.Status != "success" {
			t.Fatalf("expected status=success, got %s", body.Status)
		}
		if body.TotalSOPs <= 0 {
			t.Fatalf("expected total_sops > 0 from live DB, got %d", body.TotalSOPs)
		}
		if body.TotalVectors <= 0 {
			t.Fatalf("expected total_vectors > 0 from live DB, got %d", body.TotalVectors)
		}
		if body.TotalSources != 14 || len(body.Sources) != 14 {
			t.Fatalf("expected 14 knowledge sources, got total=%d len=%d", body.TotalSources, len(body.Sources))
		}
		if !strings.HasSuffix(body.AvgSimilarityPct, "%") {
			t.Fatalf("expected avg_similarity_pct suffix %%, got %s", body.AvgSimilarityPct)
		}
		t.Logf("Live KnowledgeRAGStatus: total_sops=%d total_vectors=%d active_sources=%d/%d avg_similarity_pct=%s",
			body.TotalSOPs, body.TotalVectors, body.ActiveSources, body.TotalSources, body.AvgSimilarityPct)
	})

	t.Run("2_SearchKnowledgeRAG_CategoryFilterAndRealScoring", func(t *testing.T) {
		for _, cat := range []string{"ALL", "SOP", "RCA", "PLAYBOOK"} {
			req, _ := http.NewRequest("GET", "/api/knowledge/rag/search?category="+cat+"&limit=15", nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("category %s expected 200, got %d: %s", cat, w.Code, w.Body.String())
			}
			var res struct {
				Category string `json:"category"`
				Count    int    `json:"count"`
				Results  []struct {
					ID       string  `json:"id"`
					Title    string  `json:"title"`
					Category string  `json:"category"`
					Source   string  `json:"source"`
					MatchPct float64 `json:"match_pct"`
				} `json:"results"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
				t.Fatalf("category %s unmarshal error: %v", cat, err)
			}
			if res.Category != cat {
				t.Fatalf("expected echoed category %s, got %s", cat, res.Category)
			}
			if len(res.Results) == 0 {
				t.Fatalf("expected non-empty results for category %s on live DB", cat)
			}
			for _, item := range res.Results {
				if cat != "ALL" && item.Category != cat {
					t.Fatalf("category filter %s leaked item with category %s (%s)", cat, item.Category, item.ID)
				}
				if strings.Contains(item.Title, "sprint_q_rag.db") {
					t.Fatalf("unexpected legacy fake sprint_q_rag.db placeholder in search results")
				}
			}
		}

		// Keyword search test
		reqQ, _ := http.NewRequest("GET", "/api/knowledge/rag/search?q=print+spooler&category=ALL", nil)
		wQ := httptest.NewRecorder()
		r.ServeHTTP(wQ, reqQ)
		if wQ.Code != http.StatusOK {
			t.Fatalf("keyword search expected 200, got %d", wQ.Code)
		}
		var qRes struct {
			Count   int `json:"count"`
			Results []struct {
				ID       string  `json:"id"`
				Title    string  `json:"title"`
				MatchPct float64 `json:"match_pct"`
			} `json:"results"`
		}
		_ = json.Unmarshal(wQ.Body.Bytes(), &qRes)
		if qRes.Count == 0 || len(qRes.Results) == 0 {
			t.Fatalf("expected keyword search 'print spooler' to return matches from live DB, got body=%s", wQ.Body.String())
		}
		t.Logf("Live SearchKnowledgeRAG(q='print spooler'): count=%d top1=%s (%s, %.1f%%)",
			qRes.Count, qRes.Results[0].ID, qRes.Results[0].Title, qRes.Results[0].MatchPct)
	})

	t.Run("3_GetSOPs_NoColumnAgentError", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/governance/sops", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var res struct {
			Active          []map[string]interface{} `json:"active"`
			Drafts          []map[string]interface{} `json:"drafts"`
			Recommendations []map[string]interface{} `json:"recommendations"`
			Success         bool                     `json:"success"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal GetSOPs failed: %v", err)
		}
		if !res.Success || len(res.Active) == 0 {
			t.Fatalf("expected non-empty active SOP list from GetSOPs, got body=%s", w.Body.String())
		}
		t.Logf("Live GetSOPs: active=%d drafts=%d recommendations=%d", len(res.Active), len(res.Drafts), len(res.Recommendations))
	})

	t.Run("4_ExecuteSOP_EnforcesRule6PendingVerification", func(t *testing.T) {
		payload := map[string]string{
			"name":    "SOP Clear Print Spooler",
			"command": "CLEAR_SPOOLER",
		}
		b, _ := json.Marshal(payload)

		// Unauthenticated caller must fail closed with 401
		reqUnauth, _ := http.NewRequest("POST", "/api/governance/sops/execute", bytes.NewReader(b))
		reqUnauth.Header.Set("Content-Type", "application/json")
		wUnauth := httptest.NewRecorder()
		r.ServeHTTP(wUnauth, reqUnauth)
		if wUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("SECURITY REGRESSION: unauthenticated ExecuteSOP expected 401, got %d: %s", wUnauth.Code, wUnauth.Body.String())
		}

		// Authenticated operator/admin proceeds and remains locked by Rule #6
		rAuth := gin.New()
		rAuth.Use(func(c *gin.Context) {
			c.Set("user", "sop_tester")
			c.Set("username", "sop_tester")
			c.Set("role", "superadmin")
			c.Next()
		})
		rAuth.POST("/api/governance/sops/execute", h.ExecuteSOP)

		req, _ := http.NewRequest("POST", "/api/governance/sops/execute", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		rAuth.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var res map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal ExecuteSOP failed: %v", err)
		}
		if res["status"] != "PENDING_VERIFICATION" {
			t.Fatalf("Rule #6 violation: expected status=PENDING_VERIFICATION, got %v", res["status"])
		}
		if res["rule6_gate"] != "LOCKED_UNTIL_DUAL_EVIDENCE" {
			t.Fatalf("Rule #6 violation: expected rule6_gate=LOCKED_UNTIL_DUAL_EVIDENCE, got %v", res["rule6_gate"])
		}
	})

	t.Run("5_SyncMultiSourceKnowledge_WebhookAndObsidianRoutes", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/webhook/multi-source-rag-sync", bytes.NewReader([]byte(`{"source":"all"}`)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var res struct {
			Status        string `json:"status"`
			ActiveSources int    `json:"active_sources"`
			TotalVectors  int64  `json:"total_vectors"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal SyncMultiSourceKnowledge failed: %v", err)
		}
		if res.Status != "success" || res.ActiveSources <= 0 || res.TotalVectors <= 0 {
			t.Fatalf("unexpected sync result: %+v", res)
		}
	})
}
