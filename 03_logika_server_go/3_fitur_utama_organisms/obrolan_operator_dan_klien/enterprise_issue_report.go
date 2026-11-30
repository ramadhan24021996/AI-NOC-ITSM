package chat

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/ai"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

type AIIssueReport struct {
	IssueName        string                   `json:"issue_name"`
	Severity         string                   `json:"severity"` // CRITICAL, HIGH, MEDIUM, LOW
	DetectedAt       string                   `json:"detected_at"`
	AffectedModules  []string                 `json:"affected_modules"`
	PossibleCauses   []string                 `json:"possible_causes"`
	AIAnalysis       string                   `json:"ai_analysis"`
	SystemImpact     string                   `json:"system_impact"`
	Recommendations  []string                 `json:"recommendations"`
	RemediationSteps []string                 `json:"remediation_steps"`
	HandlingStatus   string                   `json:"handling_status"`
	Progress         int                      `json:"progress"`
	ErrorLogs        []string                 `json:"error_logs"`
	Timeline         []map[string]interface{} `json:"timeline"`
	// Per-platform payloads
	DashboardPayload map[string]interface{} `json:"dashboard_payload"`
	TelegramPayload  string                 `json:"telegram_payload"`
	OperatorPayload  map[string]interface{} `json:"operator_payload"` // for OSI AI Support Chat
}

// GET /api/enterprise/chat/issue_report/:client_id
// Returns a structured AI issue report for the active incident linked to this client
func handleAIIssueReport(c *gin.Context, db *gorm.DB, sup *ai.AISupervisor) {
	clientID := c.Param("client_id")
	platform := c.Query("platform") // "dashboard", "telegram", "operator"
	if platform == "" {
		platform = "dashboard"
	}

	// Get last 50 client messages for context (Sprint M P4 fix)
	var messages []database.ChatMessage
	db.Where("client_id = ? AND sender = 'CLIENT'", clientID).
		Order("id desc").Limit(50).Find(&messages)

	var combined strings.Builder
	for i := len(messages) - 1; i >= 0; i-- {
		combined.WriteString(messages[i].Message)
		combined.WriteString(" ")
	}
	query := strings.TrimSpace(combined.String())

	// Get active incident
	var inc struct {
		IncidentID  int    `gorm:"column:incident_id"`
		SiteID      string `gorm:"column:site_id"`
		Severity    string `gorm:"column:severity"`
		Description string `gorm:"column:description"`
		Status      string `gorm:"column:status"`
	}
	db.Table("fleet_incidents").
		Select("incident_id, site_id, severity, description, status").
		Where("pc_name = ? AND status NOT IN ('RESOLVED', 'CLOSED', 'DLQ', 'FAILED')", clientID).
		Order("created_at desc").Limit(1).Scan(&inc)

	severity := inc.Severity
	if severity == "" {
		severity = "MEDIUM"
	}
	issueName := inc.Description
	if issueName == "" {
		issueName = "Issue terdeteksi dari laporan client"
	}

	aiAnalysis := "Tidak ada analisis tersedia."
	if sup != nil && query != "" {
		_, report := sup.DiagnoseIncident(query, "")
		if len(report) > 0 {
			l := len(report)
			if l > 1500 {
				l = 1500
			}
			aiAnalysis = report[:l]
		}
	}

	report := AIIssueReport{
		IssueName:       issueName,
		Severity:        severity,
		DetectedAt:      time.Now().Format(time.RFC3339),
		AffectedModules: []string{"Chat System", "OSI AI Support Chat", "Dashboard Live Chat"},
		PossibleCauses: []string{
			"WebSocket disconnected",
			"Event listener tidak aktif",
			"Queue message gagal diproses",
			"API sinkronisasi gagal",
			"Database insert gagal",
		},
		AIAnalysis:   aiAnalysis,
		SystemImpact: "Komunikasi dua arah antara client dan operator terganggu.",
		Recommendations: []string{
			"Periksa koneksi WebSocket",
			"Verifikasi endpoint API",
			"Validasi event broadcast",
			"Restart message queue bila diperlukan",
			"Sinkronisasi ulang data yang gagal",
		},
		RemediationSteps: []string{
			"1. Periksa apakah koneksi jaringan normal",
			"2. Klik tombol Reconnect pada aplikasi",
			"3. Tunggu proses sinkronisasi selesai",
			"4. Jika masalah berlanjut, hubungi Administrator",
		},
		HandlingStatus: "IN_PROGRESS",
		Progress:       0,
		ErrorLogs:      []string{},
		Timeline: []map[string]interface{}{
			{"time": time.Now().Format(time.RFC3339), "event": "Issue terdeteksi oleh AI", "actor": "AI_SYSTEM"},
		},
	}

	// Build per-platform payloads
	report.DashboardPayload = map[string]interface{}{
		"issue_name":        report.IssueName,
		"severity":          report.Severity,
		"detected_at":       report.DetectedAt,
		"affected_modules":  report.AffectedModules,
		"possible_causes":   report.PossibleCauses,
		"ai_analysis":       report.AIAnalysis,
		"system_impact":     report.SystemImpact,
		"recommendations":   report.Recommendations,
		"remediation_steps": report.RemediationSteps,
		"handling_status":   report.HandlingStatus,
		"progress":          report.Progress,
		"error_logs":        report.ErrorLogs,
		"timeline":          report.Timeline,
	}
	report.TelegramPayload = fmt.Sprintf(
		"🚨 <b>%s ALERT: %s</b>\n\n"+
			"⏰ <b>Waktu:</b> %s\n"+
			"📊 <b>AI Analisis:</b> %s\n\n"+
			"💡 <b>Langkah Penanganan:</b>\n1. Periksa koneksi jaringan\n2. Verifikasi endpoint API\n3. Restart message queue bila diperlukan",
		report.Severity, report.IssueName, report.DetectedAt, aiAnalysis,
	)
	report.OperatorPayload = map[string]interface{}{
		"detail_issue":    issueName,
		"cara_penanganan": report.RemediationSteps,
	}

	// Return full report or platform-specific
	switch platform {
	case "telegram":
		c.JSON(http.StatusOK, gin.H{"telegram_text": report.TelegramPayload})
	case "operator":
		c.JSON(http.StatusOK, report.OperatorPayload)
	default:
		c.JSON(http.StatusOK, report)
	}

	// Async: Push report to all operators and target client via WebSocket and Telegram via NATS
	if inc.IncidentID > 0 {
		go func() {
			if globalChatHub != nil {
				globalChatHub.mu.RLock()
				// Push to operator dashboards
				for _, conn := range globalChatHub.operators {
					_ = conn.WriteJSON(ChatEvent{
						Type:       "AI_ISSUE_REPORT",
						ClientID:   clientID,
						SenderType: "AI",
						Data:       report.DashboardPayload,
					})
				}
				// Push to target client PC support chat window
				if safeConn, ok := globalChatHub.clients[clientID]; ok {
					_ = safeConn.conn.WriteJSON(ChatEvent{
						Type:       "AI_ISSUE_REPORT",
						ClientID:   clientID,
						SenderType: "AI_HYPOTHESIS",
						Data:       report.DashboardPayload,
					})
				}
				globalChatHub.mu.RUnlock()
			}

			// Persist AI Issue Alert in chat_messages so it appears in client history
			issueMsg := database.ChatMessage{
				ClientID:    clientID,
				Sender:      "AI_HYPOTHESIS",
				Message:     fmt.Sprintf("🚨 [AI ISSUE ALERT] %s\n\nAnalisis: %s", report.IssueName, report.AIAnalysis),
				ReadStatus:  "DELIVERED",
				IncidentID:  inc.IncidentID,
				ThreadType:  "SUPPORT",
				IsSystemMsg: false,
			}
			db.Create(&issueMsg)
			// Publish to Telegram via NATS
			if getChatNatsConn() != nil {
				b, _ := json.Marshal(LiveThreadMessage{
					MessageID:   uuid.New().String(),
					IncidentID:  inc.IncidentID,
					ClientID:    clientID,
					SenderType:  "SYSTEM",
					Message:     report.TelegramPayload,
					Timestamp:   time.Now().Format(time.RFC3339),
					IsSystemMsg: true,
					ThreadType:  "SUPPORT",
				})
				site := core.CleanSiteID(inc.SiteID)
				_ = getChatNatsConn().Publish(
					fmt.Sprintf("chat.site.%s.thread.%d", site, inc.IncidentID), b,
				)
			}
		}()
	}
}

// --- ROUTE REGISTRATION ---

// POST /api/enterprise/chat/sessions/status/:client_id
func handleEnterpriseSessionStatus(c *gin.Context, db *gorm.DB) {
	clientID := strings.TrimSpace(c.Param("client_id"))
	var req struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resolvedID, pcName := resolveChatClientIdentity(db, clientID)
	res := db.Exec(`UPDATE chat_sessions SET status = ?, updated_at = NOW() WHERE client_id = ? OR LOWER(pc_name) = LOWER(?)`, req.Status, resolvedID, pcName)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": res.Error.Error()})
		return
	}
	if res.RowsAffected == 0 {
		_ = db.Exec(`INSERT INTO chat_sessions (client_id, pc_name, status, unread_count, created_at, updated_at) VALUES (?, ?, ?, 0, NOW(), NOW()) ON CONFLICT (client_id) DO UPDATE SET status = EXCLUDED.status, updated_at = NOW()`, clientID, pcName, req.Status).Error
	}
	invalidateChatSessionsCache()
	// Broadcast status change
	if globalChatHub != nil {
		globalChatHub.publishEvent(ChatEvent{
			Type:       "SESSION_ASSIGNED",
			ClientID:   clientID,
			SenderType: "SYSTEM",
			Data: map[string]interface{}{
				"status": req.Status,
			},
		})
	}
	c.JSON(http.StatusOK, gin.H{"status": "updated", "new_status": req.Status})
}
