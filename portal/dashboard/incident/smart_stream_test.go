package incident

import (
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

func openLivePostgresForSmartStreamTest(t *testing.T) *gorm.DB {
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

func TestSmartIncidentStream_NilDB(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{db: nil}
	r := gin.New()
	r.GET("/api/incidents/smart_stream", h.GetSmartIncidentStream)

	req, _ := http.NewRequest("GET", "/api/incidents/smart_stream", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on nil DB, got %d", w.Code)
	}
	var res struct {
		Status string            `json:"status"`
		Items  []SmartStreamItem `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if res.Status != "success" || len(res.Items) != 0 {
		t.Fatalf("expected empty items on nil DB, got %+v", res)
	}
}

func TestSmartIncidentStream_LivePostgresContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openLivePostgresForSmartStreamTest(t)

	h := &Handler{db: db}
	r := gin.New()
	r.GET("/api/incidents/smart_stream", h.GetSmartIncidentStream)

	req, _ := http.NewRequest("GET", "/api/incidents/smart_stream?limit=50", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body struct {
		Status string `json:"status"`
		KPI    struct {
			Total           int     `json:"total"`
			AutoResolved    int     `json:"auto_resolved"`
			WaitingHITL     int     `json:"waiting_hitl"`
			PlaybookRunning int     `json:"playbook_running"`
			Failed          int     `json:"failed"`
			AvgConfidence   float64 `json:"avg_confidence"`
		} `json:"kpi"`
		Items []SmartStreamItem `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if body.Status != "success" || len(body.Items) == 0 {
		t.Fatalf("expected non-empty smart stream items, got status=%s len=%d", body.Status, len(body.Items))
	}

	seenIDs := make(map[string]bool)
	statusCounts := make(map[string]int)
	onlineCount := 0
	offlineCount := 0
	rocAnomalyFound := false

	for _, item := range body.Items {
		if seenIDs[item.ID] {
			t.Fatalf("duplicate stream card ID detected: %s", item.ID)
		}
		seenIDs[item.ID] = true
		statusCounts[item.Status]++

		if strings.EqualFold(item.PCName, "UNKNOWN-DEVICE") || item.PCName == "" {
			t.Fatalf("card %s has unenriched device name: %q", item.ID, item.PCName)
		}
		if item.PCOnline {
			onlineCount++
		} else {
			offlineCount++
		}

		// Rule #6 invariant: AUTO_RESOLVED must have Rule6Verified == true
		if item.Status == "AUTO_RESOLVED" && !item.Telemetry.Rule6Verified {
			t.Fatalf("Rule #6 violation on card %s: status=AUTO_RESOLVED without Rule6Verified", item.ID)
		}
		if !item.Telemetry.Rule6Verified && item.Status == "AUTO_RESOLVED" {
			t.Fatalf("Rule #6 violation on card %s", item.ID)
		}

		// No raw NOC Operational Report markdown in recommended_action
		if strings.Contains(item.RecommendedAction, "NOC Operational Report") || strings.HasPrefix(item.RecommendedAction, "###") {
			t.Fatalf("raw markdown report leaked into recommended_action on card %s: %s", item.ID, item.RecommendedAction)
		}

		if item.Telemetry.OSILayerLabel == "" || item.Telemetry.Rule6Gate == "" {
			t.Fatalf("missing telemetry enrichment on card %s: %+v", item.ID, item.Telemetry)
		}

		if item.Flag == "ROC_ANOMALY" && item.Telemetry.ZScore > 0 {
			rocAnomalyFound = true
		}
	}

	if onlineCount == 0 || offlineCount == 0 {
		t.Fatalf("expected both ONLINE and OFFLINE registered devices in stream, got online=%d offline=%d", onlineCount, offlineCount)
	}
	for _, st := range []string{"AUTO_RESOLVED", "WAITING_APPROVAL", "PLAYBOOK_RUNNING", "FAILED"} {
		if statusCounts[st] == 0 {
			t.Fatalf("expected at least 1 card with status %s for filter coverage, got counts=%v", st, statusCounts)
		}
	}
	if !rocAnomalyFound {
		t.Fatalf("expected ROC_ANOMALY cards with z_score telemetry enrichment in smart stream")
	}

	t.Logf("Live SmartIncidentStream: total=%d | online=%d offline=%d | statuses=%v | avg_conf=%.1f%%",
		body.KPI.Total, onlineCount, offlineCount, statusCounts, body.KPI.AvgConfidence)
}
