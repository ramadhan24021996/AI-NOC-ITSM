package incident

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestP04_ViewerForbiddenOnDirectApproveAndRemediate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{}

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user", "viewer_user")
		c.Set("username", "viewer_user")
		c.Set("role", "viewer")
		c.Next()
	})
	r.POST("/api/incidents/approve_timeline", h.DirectApproveTimeline)
	r.POST("/api/incidents/remediate", h.RemediateIncident)

	for _, tc := range []struct {
		path string
		body string
	}{
		{"/api/incidents/approve_timeline", `{"incident_id":1,"approval_id":1}`},
		{"/api/incidents/remediate", `{"incident_id":1,"device_name":"PC-01","action_code":"CLEAR_SPOOLER"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("SECURITY REGRESSION (P0-4): viewer got HTTP %d on %s (want 403 Forbidden), body=%s",
				w.Code, tc.path, w.Body.String())
		}
	}
}
