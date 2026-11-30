package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestP04_JarvisVoiceRoutesRequireAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(AuthMiddleware(nil))
	r.POST("/api/jarvis/voice/query", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	r.GET("/api/jarvis/voice/config", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	r.POST("/api/jarvis/voice/config", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	r.GET("/api/jarvis/voice/duplex", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/jarvis/voice/query"},
		{http.MethodGet, "/api/jarvis/voice/config"},
		{http.MethodPost, "/api/jarvis/voice/config"},
		{http.MethodGet, "/api/jarvis/voice/duplex"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("SECURITY REGRESSION (P0-4): anonymous %s %s returned HTTP %d (want 401 Unauthorized)",
				tc.method, tc.path, w.Code)
		}
	}
}

func TestP04_CheckPermissionNoImplicitNOCEngineeringAdmin(t *testing.T) {
	if CheckPermission(nil, "noc_engineering", "access_config") {
		t.Fatalf("SECURITY REGRESSION (P0-4): noc_engineering should not have implicit superadmin access without DB policy")
	}
	if CheckPermission(nil, "viewer", "access_config") {
		t.Fatalf("SECURITY REGRESSION (P0-4): viewer should not pass CheckPermission")
	}
	if !CheckPermission(nil, "admin", "access_config") || !CheckPermission(nil, "superadmin", "access_config") {
		t.Fatalf("expected admin/superadmin to pass CheckPermission")
	}
}
