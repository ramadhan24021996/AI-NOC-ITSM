package chat

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

// POST /api/enterprise/chat/send
func handleEnterpriseSendMessage(c *gin.Context, db *gorm.DB) {
	var req struct {
		ClientID       string `json:"client_id"`
		PCName         string `json:"pc_name"`
		Sender         string `json:"sender"`
		Message        string `json:"message"`
		AttachmentPath string `json:"attachment_path"`
		AttachmentURL  string `json:"attachment_url"`
		IncidentID     int    `json:"incident_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": err.Error()})
		return
	}
	rawClient := strings.TrimSpace(req.ClientID)
	if rawClient == "" {
		rawClient = strings.TrimSpace(req.PCName)
	}
	msgText := strings.TrimSpace(req.Message)
	attach := strings.TrimSpace(req.AttachmentURL)
	if attach == "" {
		attach = strings.TrimSpace(req.AttachmentPath)
	}
	if rawClient == "" || (msgText == "" && attach == "") {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "client_id and message or attachment are required"})
		return
	}

	resolvedClientID, pcName := resolveChatClientIdentity(db, rawClient)
	if req.PCName != "" && (pcName == "" || pcName == rawClient) {
		pcName = strings.TrimSpace(req.PCName)
	}
	sender := strings.ToUpper(strings.TrimSpace(req.Sender))
	if sender == "" {
		sender = "OPERATOR"
	}
	now := time.Now()
	var insertedID uint

	if db != nil {
		_ = db.Exec(`
			INSERT INTO chat_sessions (client_id, pc_name, status, unread_count, created_at, updated_at)
			VALUES (?, ?, 'ACTIVE', 0, NOW(), NOW())
			ON CONFLICT (client_id) DO UPDATE SET
				pc_name = COALESCE(NULLIF(EXCLUDED.pc_name, ''), chat_sessions.pc_name),
				status = CASE WHEN chat_sessions.status = 'CLOSED' THEN 'ACTIVE' ELSE chat_sessions.status END,
				updated_at = NOW()
		`, resolvedClientID, pcName).Error

		msgRec := database.ChatMessage{
			ClientID:       resolvedClientID,
			Sender:         sender,
			Message:        msgText,
			AttachmentPath: attach,
			ReadStatus:     "DELIVERED",
			IncidentID:     req.IncidentID,
			ThreadType:     "SUPPORT",
			IsSystemMsg:    false,
			CreatedAt:      now,
		}
		if err := db.Create(&msgRec).Error; err == nil {
			insertedID = msgRec.ID
		}
		invalidateChatSessionsCache()
	}
	if insertedID == 0 {
		insertedID = uint(now.UnixNano() / 1e6)
	}

	msgPayload := map[string]interface{}{
		"id":              insertedID,
		"message_id":      insertedID,
		"client_id":       resolvedClientID,
		"pc_name":         pcName,
		"sender":          sender,
		"message":         msgText,
		"attachment_path": attach,
		"attachment_url":  attach,
		"read_status":     "DELIVERED",
		"incident_id":     req.IncidentID,
		"created_at":      now.Format(time.RFC3339),
		"timestamp":       now.Format(time.RFC3339),
	}

	if globalChatHub != nil {
		globalChatHub.publishEvent(ChatEvent{
			Type:       "RECEIVE_MESSAGE",
			ClientID:   resolvedClientID,
			SenderType: sender,
			Data:       msgPayload,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": "Message sent and saved",
		"data":    msgPayload,
	})
}

// DELETE /api/enterprise/chat/sessions/:client_id
func handleDeleteChatSession(c *gin.Context, db *gorm.DB) {
	role := strings.ToLower(strings.TrimSpace(c.GetString("role")))
	if db != nil && role != "superadmin" && role != "admin" && !middleware.CheckPermission(db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden: superadmin or access_config permission required"})
		return
	}
	clientID := c.Param("client_id")
	if clientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "client_id required"})
		return
	}

	// Delete from chat_sessions and chat_messages
	db.Exec(`DELETE FROM chat_sessions WHERE client_id = ? OR pc_name = ?`, clientID, clientID)
	db.Exec(`DELETE FROM chat_messages WHERE client_id = ?`, clientID)
	invalidateChatSessionsCache()

	// Close websocket connection if active
	if globalChatHub != nil {
		globalChatHub.mu.Lock()
		if safeConn, ok := globalChatHub.clients[clientID]; ok {
			safeConn.conn.Close()
			delete(globalChatHub.clients, clientID)
		}
		delete(globalChatHub.sessions, clientID)
		globalChatHub.mu.Unlock()

		// Broadcast SESSION_DELETED event to operators
		globalChatHub.publishEvent(ChatEvent{
			Type:       "SESSION_DELETED",
			ClientID:   clientID,
			SenderType: "SYSTEM",
			Data: map[string]interface{}{
				"client_id": clientID,
			},
		})
	}

	c.JSON(http.StatusOK, gin.H{"status": "deleted", "client_id": clientID})
}

func triggerChatCompactionIfNeeded(db *gorm.DB, incidentID int) {
	if incidentID <= 0 || getChatNatsConn() == nil {
		return
	}

	go func() {
		// Find the last checkpoint ID
		var lastCheckpointID uint
		_ = db.Table("chat_messages").
			Select("id").
			Where("incident_id = ? AND sender = 'SYSTEM' AND message LIKE '[CHAT SUMMARY CHECKPOINT]%'", incidentID).
			Order("created_at DESC").
			Limit(1).
			Scan(&lastCheckpointID)

		// Count messages since last checkpoint
		var count int64
		if lastCheckpointID > 0 {
			db.Table("chat_messages").
				Where("incident_id = ? AND id > ? AND message NOT LIKE '[CHAT SUMMARY CHECKPOINT]%'", incidentID, lastCheckpointID).
				Count(&count)
		} else {
			db.Table("chat_messages").
				Where("incident_id = ? AND message NOT LIKE '[CHAT SUMMARY CHECKPOINT]%'", incidentID).
				Count(&count)
		}

		// If count >= 15, trigger compaction via NATS
		if count >= 15 {
			payload := map[string]interface{}{
				"incident_id": incidentID,
			}
			b, err := json.Marshal(payload)
			if err == nil {
				_ = getChatNatsConn().Publish("chat.compact", b)
				fmt.Printf("[CHAT COMPACTION] Published compaction request for incident %d\n", incidentID)
			}
		}
	}()
}
