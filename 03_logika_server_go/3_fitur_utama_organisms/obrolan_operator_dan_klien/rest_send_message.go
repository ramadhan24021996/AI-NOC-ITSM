package chat

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SendChatMessage handles chat messages sent via HTTP fallback or REST API when websocket is down.
func (h *Handler) SendChatMessage(c *gin.Context) {
	var rawReq struct {
		ClientID       string      `json:"client_id"`
		ClientIDAlt    string      `json:"clientID"`
		PCName         string      `json:"pc_name"`
		Host           string      `json:"host"`
		Target         string      `json:"target"`
		DeviceID       string      `json:"device_id"`
		Sender         string      `json:"sender"`
		Author         string      `json:"author"`
		User           string      `json:"user"`
		Role           string      `json:"role"`
		Message        string      `json:"message"`
		Content        string      `json:"content"`
		Text           string      `json:"text"`
		AttachmentPath string      `json:"attachment_path"`
		AttachmentURL  string      `json:"attachment_url"`
		IncidentID     interface{} `json:"incident_id"`
	}

	if err := c.ShouldBindJSON(&rawReq); err != nil && err.Error() != "EOF" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid JSON payload: " + err.Error()})
		return
	}

	// Normalize clientID
	clientID := strings.TrimSpace(rawReq.ClientID)
	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.ClientIDAlt)
	}
	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.PCName)
	}
	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.Host)
	}
	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.Target)
	}
	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.DeviceID)
	}

	// Normalize sender
	sender := strings.TrimSpace(rawReq.Sender)
	if sender == "" {
		sender = strings.TrimSpace(rawReq.Author)
	}
	if sender == "" {
		sender = strings.TrimSpace(rawReq.User)
	}
	if sender == "" {
		sender = strings.TrimSpace(rawReq.Role)
	}
	if sender == "" {
		sender = "operator"
	}

	// Normalize message content
	msgText := strings.TrimSpace(rawReq.Message)
	if msgText == "" {
		msgText = strings.TrimSpace(rawReq.Content)
	}
	if msgText == "" {
		msgText = strings.TrimSpace(rawReq.Text)
	}

	// Normalize attachment
	attachmentPath := strings.TrimSpace(rawReq.AttachmentPath)
	if attachmentPath == "" {
		attachmentPath = strings.TrimSpace(rawReq.AttachmentURL)
	}

	// Normalize incidentID
	incidentID := 0
	switch v := rawReq.IncidentID.(type) {
	case float64:
		incidentID = int(v)
	case int:
		incidentID = v
	case int64:
		incidentID = int(v)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			incidentID = parsed
		}
	}

	// Fail fast if client_id or message text is missing
	if clientID == "" || msgText == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "client_id and message (or content/text) are required fields",
		})
		return
	}

	now := time.Now()
	nowStr := now.Format(time.RFC3339)
	var insertedID int64 = 0
	dbSaved := false

	if h.db != nil {
		// Ensure chat tables exist
		h.db.Exec(`CREATE TABLE IF NOT EXISTS chat_sessions (
			id SERIAL PRIMARY KEY,
			client_id TEXT UNIQUE NOT NULL,
			pc_name TEXT,
			status TEXT DEFAULT 'OPEN',
			metadata JSONB,
			unread_count INTEGER DEFAULT 0,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`)

		h.db.Exec(`CREATE TABLE IF NOT EXISTS chat_messages (
			id SERIAL PRIMARY KEY,
			client_id TEXT NOT NULL,
			sender TEXT NOT NULL,
			message TEXT,
			attachment_path TEXT,
			read_status TEXT DEFAULT 'unread',
			incident_id INTEGER,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`)

		// 1. Upsert Session
		var sessionCount int64
		h.db.Table("chat_sessions").Where("client_id = ?", clientID).Count(&sessionCount)
		if sessionCount == 0 {
			h.db.Exec(`INSERT INTO chat_sessions (client_id, pc_name, status, unread_count, created_at, updated_at)
				VALUES (?, ?, 'OPEN', 1, NOW(), NOW())`, clientID, clientID)
		} else {
			h.db.Exec(`UPDATE chat_sessions SET updated_at = NOW(), unread_count = COALESCE(unread_count, 0) + 1 WHERE client_id = ?`, clientID)
		}

		// 2. Insert Message into chat_messages
		type ChatMessageModel struct {
			ID             int64     `gorm:"primaryKey;autoIncrement;column:id"`
			ClientID       string    `gorm:"column:client_id"`
			Sender         string    `gorm:"column:sender"`
			Message        string    `gorm:"column:message"`
			AttachmentPath string    `gorm:"column:attachment_path"`
			ReadStatus     string    `gorm:"column:read_status"`
			IncidentID     *int      `gorm:"column:incident_id"`
			CreatedAt      time.Time `gorm:"column:created_at"`
		}

		var incPtr *int
		if incidentID > 0 {
			incPtr = &incidentID
		}

		msgRecord := ChatMessageModel{
			ClientID:       clientID,
			Sender:         sender,
			Message:        msgText,
			AttachmentPath: attachmentPath,
			ReadStatus:     "unread",
			IncidentID:     incPtr,
			CreatedAt:      now,
		}

		err := h.db.Table("chat_messages").Create(&msgRecord).Error
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"status":  "error",
				"message": "Failed to save message to database: " + err.Error(),
			})
			return
		}

		insertedID = msgRecord.ID
		dbSaved = true
	}

	// If no DB instance was attached, generate timestamp-based ID fallback
	if insertedID == 0 {
		insertedID = now.UnixNano() / 1e6
	}

	msgData := gin.H{
		"id":              insertedID,
		"client_id":       clientID,
		"sender":          sender,
		"message":         msgText,
		"attachment_path": attachmentPath,
		"read_status":     "unread",
		"created_at":      nowStr,
	}

	if incidentID > 0 {
		msgData["incident_id"] = incidentID
	}

	// Broadcast via NATS real-time channels
	natsDispatched := false
	if h.natsConn != nil {
		payload, err := json.Marshal(msgData)
		if err == nil {
			_ = h.natsConn.Publish("chat.message."+clientID, payload)
			_ = h.natsConn.Publish("chat.events", payload)
			if incidentID > 0 {
				_ = h.natsConn.Publish(fmt.Sprintf("incident.thread.%d", incidentID), payload)
			}
			natsDispatched = true
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":    "success",
		"message":   "Message saved and sent successfully",
		"data":      msgData,
		"db_saved":  dbSaved,
		"nats_sent": natsDispatched,
	})
}
