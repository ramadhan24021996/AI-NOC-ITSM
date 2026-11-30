package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestP04_PrivilegedEndpointsRejectViewerRoleAndMissingActor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Test both nil DB + explicit viewer role (403) and non-nil DB + missing actor (401)
	h := NewHandler(nil, nil, nil, ".", "")

	viewerRouter := gin.New()
	viewerRouter.Use(func(c *gin.Context) {
		c.Set("username", "readonly-user")
		c.Set("user", "readonly-user")
		c.Set("role", "viewer")
		c.Next()
	})
	viewerRouter.GET("/api/ai_file/read", h.GetAIFile)
	viewerRouter.POST("/api/ai_file/save", h.SaveAIFile)
	viewerRouter.POST("/api/governance/sops/execute", h.ExecuteSOP)
	viewerRouter.POST("/api/fleet/ota/trigger", h.TriggerOTAUpdate)
	viewerRouter.POST("/api/fleet/admin/devices/save", h.SaveDevice)
	viewerRouter.POST("/api/n8n/trigger", h.TriggerN8NWorkflow)
	viewerRouter.POST("/api/admin/cleanup_telemetry", h.CleanupTelemetryData)
	viewerRouter.POST("/api/fleet/admin/printers/hardware_diagnostic_test", h.RunPrinterHardwareDiagnosticTest)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/ai_file/read?name=ai_config.json", ""},
		{http.MethodPost, "/api/ai_file/save", `{"name":"ai_config.json","content":"{}"}`},
		{http.MethodPost, "/api/governance/sops/execute", `{"name":"SOP-1"}`},
		{http.MethodPost, "/api/fleet/ota/trigger", `{"device_name":"PC-01"}`},
		{http.MethodPost, "/api/fleet/admin/devices/save", `{"pc_name":"PC-01"}`},
		{http.MethodPost, "/api/n8n/trigger", `{}`},
		{http.MethodPost, "/api/admin/cleanup_telemetry", `{"days":30}`},
		{http.MethodPost, "/api/fleet/admin/printers/hardware_diagnostic_test", `{"target_type":"DEVICE_NODE","endpoint":"/dev/usb/lp0"}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		viewerRouter.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("SECURITY REGRESSION: %s %s allowed viewer role (status=%d body=%s)", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// Empty actor with non-nil DB must return 401 fail-closed
	hWithDB := &Handler{db: &gorm.DB{}}
	noActorRouter := gin.New()
	noActorRouter.POST("/api/fleet/ota/trigger", hWithDB.TriggerOTAUpdate)
	reqNoActor := httptest.NewRequest(http.MethodPost, "/api/fleet/ota/trigger", bytes.NewBufferString(`{"device_name":"PC-01"}`))
	reqNoActor.Header.Set("Content-Type", "application/json")
	wNoActor := httptest.NewRecorder()
	noActorRouter.ServeHTTP(wNoActor, reqNoActor)
	if wNoActor.Code != http.StatusUnauthorized {
		t.Errorf("missing actor returned %d, want 401", wNoActor.Code)
	}
}

func TestP04_PrinterDiagnosticTargetValidation(t *testing.T) {
	if err := validatePrinterDiagnosticTarget("DEVICE_NODE", "/dev/usb/lp0"); err != nil {
		t.Errorf("expected valid /dev/usb/lp0 to pass: %v", err)
	}
	if err := validatePrinterDiagnosticTarget("DEVICE_NODE", "/etc/passwd"); err == nil {
		t.Errorf("SECURITY REGRESSION: arbitrary file path passed DEVICE_NODE validation")
	}
	if err := validatePrinterDiagnosticTarget("CUPS_QUEUE", "--option"); err == nil {
		t.Errorf("SECURITY REGRESSION: flag injection passed CUPS_QUEUE validation")
	}
	if err := validatePrinterDiagnosticTarget("NETWORK_SOCKET", "127.0.0.1:9100"); err == nil {
		t.Errorf("SECURITY REGRESSION: loopback SSRF passed NETWORK_SOCKET validation")
	}
	if err := validatePrinterDiagnosticTarget("NETWORK_SOCKET", "192.168.1.200:9100"); err != nil {
		t.Errorf("expected LAN printer socket to pass: %v", err)
	}
}
