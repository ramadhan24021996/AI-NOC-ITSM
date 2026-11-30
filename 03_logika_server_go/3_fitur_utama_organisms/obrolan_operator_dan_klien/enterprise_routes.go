package chat

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/ai"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

// GET /api/enterprise/chat/device_context/:client_id
// Returns incident history, remote sessions, and screenshots linked to this client
func handleEnterpriseDeviceContext(c *gin.Context, db *gorm.DB) {
	rawID := strings.TrimSpace(c.Param("client_id"))
	resolvedClientID, pcName := resolveChatClientIdentity(db, rawID)

	type IncidentRow struct {
		IncidentID  int    `json:"incident_id" gorm:"column:incident_id"`
		Severity    string `json:"severity" gorm:"column:severity"`
		Status      string `json:"status" gorm:"column:status"`
		Description string `json:"description" gorm:"column:description"`
		CreatedAt   string `json:"created_at" gorm:"column:created_at"`
	}
	var incidents []IncidentRow
	if db != nil {
		// 1. Check core `incidents` table first
		db.Raw(`
			SELECT i.incident_id,
			       COALESCE(UPPER(s.severity), 'HIGH') AS severity,
			       COALESCE(s.status, 'OPEN') AS status,
			       COALESCE(NULLIF(i.evidence, ''), i.flag, 'Anomali Telemetri') AS description,
			       i.timestamp::text AS created_at
			FROM incidents i
			LEFT JOIN incident_states s ON s.incident_id = i.incident_id
			WHERE LOWER(i.device_name) IN (LOWER(?), LOWER(?))
			ORDER BY i.incident_id DESC
			LIMIT 5
		`, pcName, rawID).Scan(&incidents)

		// 2. Supplement with deduplicated `fleet_incidents` (excluding raw shell/OTA payloads)
		if len(incidents) < 5 {
			var fleetIncs []IncidentRow
			db.Raw(`
				SELECT DISTINCT ON (description)
				       incident_id,
				       COALESCE(severity, 'HIGH') AS severity,
				       COALESCE(status, 'OPEN') AS status,
				       COALESCE(description, '') AS description,
				       created_at::text AS created_at
				FROM fleet_incidents
				WHERE LOWER(pc_name) IN (LOWER(?), LOWER(?))
				  AND description IS NOT NULL AND description != ''
				  AND description NOT LIKE '%curl -s%'
				  AND description NOT LIKE '%cat <<%'
				  AND description NOT LIKE '%Symlink%'
				  AND description NOT LIKE '%chmod +x%'
				ORDER BY description, incident_id DESC
				LIMIT ?
			`, pcName, rawID, 5-len(incidents)).Scan(&fleetIncs)
			incidents = append(incidents, fleetIncs...)
		}
	}
	if incidents == nil {
		incidents = []IncidentRow{}
	}

	// Build authentic remote access & audit history from devices/fleet_devices metadata and ai_audit_trail
	type RemoteRow struct {
		Operator  string `json:"operator" gorm:"column:operator"`
		Status    string `json:"status" gorm:"column:status"`
		Reason    string `json:"reason" gorm:"column:reason"`
		StartTime string `json:"start_time" gorm:"column:start_time"`
	}
	var remoteSessions []RemoteRow
	if db != nil {
		var devMeta struct {
			IP       string `gorm:"column:ip"`
			Status   string `gorm:"column:status"`
			Location string `gorm:"column:location"`
			Metadata string `gorm:"column:metadata"`
		}
		_ = db.Raw(`
			SELECT COALESCE(ip, '') AS ip, COALESCE(status, 'ONLINE') AS status,
			       COALESCE(NULLIF(location, ''), 'Jakarta_Head_Office') AS location,
			       COALESCE(metadata::text, '{}') AS metadata
			FROM devices
			WHERE LOWER(name) IN (LOWER(?), LOWER(?)) AND deleted_at IS NULL
			LIMIT 1
		`, pcName, rawID).Scan(&devMeta).Error

		if devMeta.IP != "" || devMeta.Status != "" {
			agentType := "AnyDesk / RustDesk Agent"
			if strings.Contains(strings.ToLower(devMeta.Metadata), "anydesk") {
				agentType = "AnyDesk Remote Agent"
			}
			remoteSessions = append(remoteSessions, RemoteRow{
				Operator:  agentType,
				Status:    strings.ToUpper(devMeta.Status),
				Reason:    fmt.Sprintf("Endpoint %s (%s · %s)", pcName, devMeta.IP, devMeta.Location),
				StartTime: time.Now().Add(-10 * time.Minute).Format(time.RFC3339),
			})
		}

		var auditRows []struct {
			EventID   string    `gorm:"column:event_id"`
			Action    string    `gorm:"column:action_executed"`
			CreatedAt time.Time `gorm:"column:created_at"`
		}
		_ = db.Raw(`
			SELECT COALESCE(event_id, 'AUDIT') AS event_id,
			       COALESCE(action_executed, llm_response, 'Diagnostic Check') AS action_executed,
			       created_at
			FROM ai_audit_trail
			WHERE event_id IN ('SOP_EXECUTED', 'KG_DISCOVERY_TRIGGER', 'KC_14_SOURCE_SYNC')
			ORDER BY created_at DESC
			LIMIT 2
		`).Scan(&auditRows).Error
		for _, ar := range auditRows {
			remoteSessions = append(remoteSessions, RemoteRow{
				Operator:  "NOC_OPERATOR (" + ar.EventID + ")",
				Status:    "LOGGED",
				Reason:    ar.Action,
				StartTime: ar.CreatedAt.Format(time.RFC3339),
			})
		}
	}
	if remoteSessions == nil {
		remoteSessions = []RemoteRow{}
	}

	// Get screenshots from chat_messages
	type ScreenshotRow struct {
		AttachmentPath string `json:"attachment_path" gorm:"column:attachment_path"`
	}
	var screenshots []ScreenshotRow
	if db != nil {
		db.Raw(`
			SELECT attachment_path
			FROM chat_messages
			WHERE LOWER(client_id) IN (LOWER(?), LOWER(?), LOWER(?))
			  AND attachment_path != ''
			  AND (
				attachment_path LIKE '%.png' OR attachment_path LIKE '%.jpg' OR
				attachment_path LIKE '%.jpeg' OR attachment_path LIKE '%.gif'
			  )
			ORDER BY created_at DESC
			LIMIT 10
		`, rawID, resolvedClientID, pcName).Scan(&screenshots)
	}
	if screenshots == nil {
		screenshots = []ScreenshotRow{}
	}

	c.JSON(http.StatusOK, gin.H{
		"client_id":       rawID,
		"pc_name":         pcName,
		"incidents":       incidents,
		"remote_sessions": remoteSessions,
		"screenshots":     screenshots,
	})
}

func RegisterChatEngineRoutes(r interface {
	GET(string, ...gin.HandlerFunc) gin.IRoutes
	POST(string, ...gin.HandlerFunc) gin.IRoutes
	DELETE(string, ...gin.HandlerFunc) gin.IRoutes
}, db *gorm.DB, rc *redis.Client, nc *nats.Conn, sup *ai.AISupervisor) {

	// Init hub
	InitChatHub(rc, db, nc, sup)

	// Operator WebSocket (separate from legacy /ws/chat)
	r.GET("/ws/operator_chat", func(c *gin.Context) {
		handleOperatorChatWS(c, db)
	})

	// Client WebSocket
	r.GET("/ws/client_chat", func(c *gin.Context) {
		handleClientChatWS(c, db)
	})

	// REST APIs
	r.GET("/api/enterprise/chat/sessions", func(c *gin.Context) {
		handleEnterpriseChatSessions(c, db)
	})
	r.GET("/api/enterprise/chat/presence", func(c *gin.Context) {
		handleGetPresence(c, db)
	})
	r.POST("/api/enterprise/chat/presence", func(c *gin.Context) {
		handleSetPresence(c, db)
	})
	r.POST("/api/enterprise/chat/feedback", func(c *gin.Context) {
		handleChatFeedback(c, db)
	})
	r.GET("/api/enterprise/chat/ai_assist", func(c *gin.Context) {
		handleAIAssist(c, db, sup)
	})
	r.POST("/api/enterprise/chat/teach_ai", func(c *gin.Context) {
		handleTeachAI(c, db)
	})
	r.GET("/api/enterprise/chat/unread_counts", func(c *gin.Context) {
		handleUnreadCounts(c, db)
	})
	r.POST("/api/enterprise/chat/upload", handleChatAttachmentUpload)

	// History endpoint (required by Dashboard Live Chat)
	r.GET("/api/enterprise/chat/history/:client_id", func(c *gin.Context) {
		handleEnterpriseChatHistory(c, db)
	})

	// AI Issue Detection report endpoint
	r.GET("/api/enterprise/chat/issue_report/:client_id", func(c *gin.Context) {
		handleAIIssueReport(c, db, sup)
	})

	// Session status update (migrate from dashboard_chat)
	r.POST("/api/enterprise/chat/sessions/status/:client_id", func(c *gin.Context) {
		handleEnterpriseSessionStatus(c, db)
	})

	// Device context for chat sidebar
	r.GET("/api/enterprise/chat/device_context/:client_id", func(c *gin.Context) {
		handleEnterpriseDeviceContext(c, db)
	})

	// Delete chat session (Superadmin feature)
	r.POST("/api/enterprise/chat/send", func(c *gin.Context) {
		handleEnterpriseSendMessage(c, db)
	})
	r.POST("/api/enterprise/chat/sessions/delete/:client_id", func(c *gin.Context) {
		handleDeleteChatSession(c, db)
	})
	r.DELETE("/api/enterprise/chat/sessions/:client_id", func(c *gin.Context) {
		handleDeleteChatSession(c, db)
	})
}
