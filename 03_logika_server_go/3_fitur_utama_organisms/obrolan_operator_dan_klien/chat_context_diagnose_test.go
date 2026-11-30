package chat

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestChatContextAndOfflineDiagnose(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{}

	r := gin.New()
	r.GET("/api/dashboard_chat/device_context/:client_id", h.GetChatDeviceContext)
	r.POST("/api/offline/diagnose", h.OfflineDiagnose)

	t.Run("GetChatDeviceContext returns incident context for client", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/api/dashboard_chat/device_context/POS-JAKARTA-01", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", w.Code)
		}

		var resp map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if resp["client_id"] != "POS-JAKARTA-01" {
			t.Fatalf("expected client_id POS-JAKARTA-01, got %v", resp["client_id"])
		}
	})

	t.Run("OfflineDiagnose generates dynamic 5 Whys analysis", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/offline/diagnose", bytes.NewBufferString(`{"question":"Mengapa printer thermal offline?"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", w.Code)
		}

		var resp map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if resp["success"] != true {
			t.Fatalf("expected success true")
		}
		if resp["5_whys_analysis"] == nil {
			t.Fatalf("expected 5_whys_analysis field")
		}
	})
}
