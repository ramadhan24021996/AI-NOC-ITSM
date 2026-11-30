package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestP04_ViewerForbiddenOnAllPrivilegedEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{}

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user", "viewer_user")
		c.Set("username", "viewer_user")
		c.Set("role", "viewer")
		c.Next()
	})

	r.GET("/api/ai/file", h.GetAIFile)
	r.GET("/api/ai/file/download", h.DownloadAIFile)
	r.POST("/api/ai/file/save", h.SaveAIFile)
	r.GET("/api/ai/file/validate", h.ValidateAIFile)
	r.GET("/api/fleet/admin/printers/hardware_discovery", h.GetPrinterHardwareDiscovery)
	r.POST("/api/fleet/admin/printers/hardware_diagnostic_test", h.RunPrinterHardwareDiagnosticTest)
	r.DELETE("/api/fleet/sites/:id", h.DeleteSite)
	r.POST("/api/fleet/devices", h.SaveDevice)
	r.POST("/api/fleet/sites", h.SaveFleetSite)
	r.DELETE("/api/fleet/site/:site_id", h.DeleteFleetSite)
	r.POST("/api/fleet/ota/trigger", h.TriggerOTAUpdate)
	r.POST("/api/sop/create", h.CreateSOP)
	r.POST("/api/sop/promote", h.PromoteSOP)
	r.DELETE("/api/sop/delete", h.DeleteSOP)
	r.POST("/api/sop/execute", h.ExecuteSOP)
	r.POST("/api/n8n/trigger", h.TriggerN8NWorkflow)
	r.POST("/api/n8n/vault_sync", h.TriggerN8NVaultSyncV41)
	r.POST("/api/n8n/publish_postmortem", h.PublishPostMortemV42)

	cases := []struct {
		method string
		path   string
		body   string
	}{
		{"GET", "/api/ai/file?name=ai_config.json", ""},
		{"GET", "/api/ai/file/download?name=ai_config.json", ""},
		{"POST", "/api/ai/file/save", `{"name":"ai_config.json","content":"{}"}`},
		{"GET", "/api/ai/file/validate?name=ai_config.json", ""},
		{"GET", "/api/fleet/admin/printers/hardware_discovery", ""},
		{"POST", "/api/fleet/admin/printers/hardware_diagnostic_test", `{"target_type":"DEVICE_NODE","endpoint":"/dev/usb/lp0"}`},
		{"DELETE", "/api/fleet/sites/SITE-01", ""},
		{"POST", "/api/fleet/devices", `{"pc_name":"PC-01"}`},
		{"POST", "/api/fleet/sites", `{"site_id":"SITE-01"}`},
		{"DELETE", "/api/fleet/site/SITE-01", ""},
		{"POST", "/api/fleet/ota/trigger", `{"device_name":"PC-01"}`},
		{"POST", "/api/sop/create", `{"name":"SOP-1"}`},
		{"POST", "/api/sop/promote", `{"name":"SOP-1"}`},
		{"DELETE", "/api/sop/delete", ""},
		{"POST", "/api/sop/execute", `{"name":"SOP-1","target":"PC-01"}`},
		{"POST", "/api/n8n/trigger", `{"incident_id":1}`},
		{"POST", "/api/n8n/vault_sync", `{}`},
		{"POST", "/api/n8n/publish_postmortem", `{}`},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("SECURITY REGRESSION (P0-4): viewer got HTTP %d on %s %s (want 403 Forbidden), body=%s",
				w.Code, tc.method, tc.path, w.Body.String())
		}
	}
}

func TestP04_SaveAIFileDisabledInProductionByDefault(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("ENABLE_AI_FILE_WRITE", "")

	h := &Handler{}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user", "admin_user")
		c.Set("username", "admin_user")
		c.Set("role", "admin")
		c.Next()
	})
	r.POST("/api/ai/file/save", h.SaveAIFile)

	req := httptest.NewRequest("POST", "/api/ai/file/save", bytes.NewBufferString(`{"name":"ai_config.json","content":"{}"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("SECURITY REGRESSION (P0-4): SaveAIFile allowed without ENABLE_AI_FILE_WRITE=true (status=%d)", w.Code)
	}
}

func TestP04_PrinterDiagnosticTargetValidation(t *testing.T) {
	for _, good := range [][2]string{
		{"DEVICE_NODE", "/dev/lp0"},
		{"DEVICE_NODE", "/dev/usb/lp1"},
		{"NETWORK_SOCKET", "192.168.1.200:9100"},
		{"CUPS_QUEUE", "POS-58_Main"},
	} {
		if err := validatePrinterDiagnosticTarget(good[0], good[1]); err != nil {
			t.Fatalf("expected valid target (%s, %s) to pass, got: %v", good[0], good[1], err)
		}
	}

	for _, bad := range [][2]string{
		{"DEVICE_NODE", "/etc/passwd"},
		{"DEVICE_NODE", "/dev/sda1"},
		{"DEVICE_NODE", "/dev/usb/lp0;id"},
		{"NETWORK_SOCKET", "127.0.0.1:9100"},
		{"NETWORK_SOCKET", "localhost:9100"},
		{"NETWORK_SOCKET", "169.254.169.254:80"},
		{"NETWORK_SOCKET", "192.168.1.10:99999"},
		{"CUPS_QUEUE", "-flag"},
		{"CUPS_QUEUE", "printer;rm -rf /"},
	} {
		if err := validatePrinterDiagnosticTarget(bad[0], bad[1]); err == nil {
			t.Fatalf("SECURITY REGRESSION (P0-4): malicious target (%s, %s) accepted", bad[0], bad[1])
		}
	}
}

func TestP04_CleanupTelemetryAndMissingActorFailClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(nil, nil, nil, ".", "")

	viewerRouter := gin.New()
	viewerRouter.Use(func(c *gin.Context) {
		c.Set("username", "readonly-user")
		c.Set("user", "readonly-user")
		c.Set("role", "viewer")
		c.Next()
	})
	viewerRouter.POST("/api/admin/cleanup_telemetry", h.CleanupTelemetryData)
	reqViewer := httptest.NewRequest(http.MethodPost, "/api/admin/cleanup_telemetry", bytes.NewBufferString(`{"days":30}`))
	reqViewer.Header.Set("Content-Type", "application/json")
	wViewer := httptest.NewRecorder()
	viewerRouter.ServeHTTP(wViewer, reqViewer)
	if wViewer.Code != http.StatusForbidden {
		t.Fatalf("SECURITY REGRESSION: CleanupTelemetryData allowed viewer role (status=%d)", wViewer.Code)
	}

	hWithDB := &Handler{db: &gorm.DB{}}
	noActorRouter := gin.New()
	noActorRouter.POST("/api/fleet/ota/trigger", hWithDB.TriggerOTAUpdate)
	reqNoActor := httptest.NewRequest(http.MethodPost, "/api/fleet/ota/trigger", bytes.NewBufferString(`{"device_name":"PC-01"}`))
	reqNoActor.Header.Set("Content-Type", "application/json")
	wNoActor := httptest.NewRecorder()
	noActorRouter.ServeHTTP(wNoActor, reqNoActor)
	if wNoActor.Code != http.StatusUnauthorized {
		t.Fatalf("missing actor with non-nil DB returned %d, want 401", wNoActor.Code)
	}
}
