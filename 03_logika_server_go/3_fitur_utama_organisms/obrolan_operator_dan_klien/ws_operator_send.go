package chat

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/agentkey"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"gorm.io/gorm"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func handleOperatorSendMessage(event ChatEvent, db *gorm.DB) {
	dataMap, ok := event.Data.(map[string]interface{})
	if !ok {
		return
	}
	text, _ := dataMap["message"].(string)
	attachURL, _ := dataMap["attachment_url"].(string)

	// Look up active incident and its site_id
	var incident struct {
		IncidentID int
		SiteID     string
	}
	db.Table("fleet_incidents").
		Select("incident_id, site_id").
		Where("pc_name = ? AND status NOT IN ('RESOLVED', 'CLOSED', 'DLQ', 'FAILED')", event.ClientID).
		Order("created_at desc").
		Limit(1).
		Scan(&incident)

	msg := database.ChatMessage{
		ClientID:       event.ClientID,
		Sender:         "OPERATOR",
		Message:        text,
		AttachmentPath: attachURL,
		ReadStatus:     "SENT",
		IncidentID:     incident.IncidentID,
		ThreadType:     "SUPPORT",
		IsSystemMsg:    false,
	}
	db.Create(&msg)
	triggerChatCompactionIfNeeded(db, incident.IncidentID)
	db.Exec(`UPDATE chat_messages SET delivered_at = NOW() WHERE id = ?`, msg.ID)
	db.Exec(`UPDATE chat_sessions SET updated_at = NOW(), unread_count = 0 WHERE client_id = ?`, event.ClientID)
	invalidateChatSessionsCache()

	// Immutable audit logging
	_ = core.WriteAuditLog(db, "CHAT_MESSAGE_SENT", event.OperatorID, fmt.Sprintf("incident_%d", incident.IncidentID), map[string]interface{}{
		"message_id": msg.ID,
		"text":       text,
	})

	// Publish to NATS thread for Live Sync
	if getChatNatsConn() != nil && incident.IncidentID > 0 {
		threadMsg := LiveThreadMessage{
			MessageID:   uuid.New().String(),
			ID:          int64(msg.ID),
			IncidentID:  incident.IncidentID,
			ClientID:    event.ClientID,
			SenderType:  "OPERATOR",
			Message:     text,
			Attachment:  attachURL,
			Timestamp:   time.Now().Format(time.RFC3339),
			IsSystemMsg: false,
			ThreadType:  "SUPPORT",
		}
		b, _ := json.Marshal(threadMsg)
		site := core.CleanSiteID(incident.SiteID)
		_ = getChatNatsConn().Publish(fmt.Sprintf("chat.site.%s.thread.%d", site, incident.IncidentID), b)
	}

	// ALWAYS publish to globalChatHub so ingestion_server (Client WS) and Dashboard UI receive the echo
	globalChatHub.publishEvent(ChatEvent{
		Type: "RECEIVE_MESSAGE", ClientID: event.ClientID, OperatorID: event.OperatorID,
		SenderType: "OPERATOR",
		Data: map[string]interface{}{
			"message_id":     msg.ID,
			"message":        text,
			"attachment_url": attachURL,
			"timestamp":      time.Now().Format(time.RFC3339),
		},
	})

	// Dispatch OTA Desktop Notification (Linux notify-send / Windows BalloonTip) via TCP Socket Port 10000
	go func() {
		var devIP string
		db.Raw(`SELECT ip FROM fleet_devices WHERE (pc_name = ? OR LOWER(pc_name) = LOWER(?)) AND ip IS NOT NULL AND ip != '' LIMIT 1`, event.ClientID, event.ClientID).Scan(&devIP)
		if devIP != "" && devIP != "N/A" {
			msgSnippet := text
			if len(msgSnippet) > 80 {
				msgSnippet = msgSnippet[:80] + "..."
			}
			notifTitle := "💬 Pesan Baru dari Support NOC"
			notifPayload := map[string]interface{}{
				"title":   notifTitle,
				"message": msgSnippet,
			}

			// Send SHOW_NOTIFICATION socket command
			secretKey := agentkey.AgentHMACKey()
			if len(secretKey) > 0 {
				execID := uuid.NewString()
				payload, signErr := security.BuildSignedCommandEnvelopeV2(secretKey, event.ClientID, "SHOW_NOTIFICATION", "", execID, notifPayload)
				if signErr == nil {
					addr := net.JoinHostPort(devIP, "10000")
					conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
					if err == nil {
						pBytes, _ := json.Marshal(payload)
						_, _ = conn.Write(append(pBytes, '\n'))
						conn.Close()
						fmt.Printf("[NOTIF] Desktop notification pushed to %s (%s:10000)\n", event.ClientID, devIP)
					}
				}
			}
		}
	}()
}

func markMessagesRead(clientID, readerType string, db *gorm.DB) {
	sender := "CLIENT"
	if readerType == "OPERATOR" {
		sender = "CLIENT" // operator reads client messages
	} else {
		sender = "OPERATOR" // client reads operator messages
	}
	db.Exec(`
		UPDATE chat_messages
		SET read_status = 'READ', read_at = NOW()
		WHERE client_id = ? AND sender = ? AND read_status != 'READ'
	`, clientID, sender)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// --- ATTACHMENT UPLOAD ---

// chatContentMatchesExt verifies detected MIME against extension [WS-4 / T-02]
func chatContentMatchesExt(mime, ext string) bool {
	switch ext {
	case ".jpg", ".jpeg":
		return strings.HasPrefix(mime, "image/jpeg")
	case ".png":
		return strings.HasPrefix(mime, "image/png")
	case ".gif":
		return strings.HasPrefix(mime, "image/gif")
	case ".pdf":
		return strings.HasPrefix(mime, "application/pdf")
	case ".zip":
		return strings.HasPrefix(mime, "application/zip") || strings.HasPrefix(mime, "application/x-zip")
	case ".txt", ".log":
		return strings.HasPrefix(mime, "text/plain")
	default:
		return false
	}
}

func handleChatAttachmentUpload(c *gin.Context) {
	clientID := c.PostForm("client_id")
	if clientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "client_id required"})
		return
	}

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No file uploaded"})
		return
	}
	defer file.Close()

	// Validate file type
	allowedTypes := map[string]bool{
		".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
		".pdf": true, ".txt": true, ".log": true, ".zip": true,
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !allowedTypes[ext] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File type not allowed"})
		return
	}

	// Max 10MB
	if header.Size > 10*1024*1024 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File exceeds 10MB limit"})
		return
	}

	// [T-02 / WS-4] Content type sniffing: prevent disguised malicious files
	sniffBuf := make([]byte, 512)
	n, readErr := io.ReadFull(file, sniffBuf)
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to inspect file content"})
		return
	}
	detectedMIME := http.DetectContentType(sniffBuf[:n])
	if !chatContentMatchesExt(detectedMIME, ext) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File content does not match extension"})
		return
	}
	// Rewind file to start
	if seeker, ok := file.(io.ReadSeeker); ok {
		_, _ = seeker.Seek(0, io.SeekStart)
	}

	uploadDir := "/app/uploads/chat"
	if _, err := os.Stat("/app"); os.IsNotExist(err) {
		uploadDir = "./uploads/chat"
	}
	_ = os.MkdirAll(uploadDir, 0755)

	// [T-02 / WS-4] Ignore client_id in filename to prevent path traversal; generate random UUID
	filename := uuid.New().String() + ext
	destPath := filepath.Join(uploadDir, filename)
	destFile, err := os.Create(destPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save file"})
		return
	}
	defer destFile.Close()

	buf := make([]byte, 32*1024)
	copyFile(file, destFile, buf)

	attachType := "file"
	if ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".gif" {
		attachType = "image"
	}

	c.JSON(http.StatusOK, gin.H{
		"url":             fmt.Sprintf("/uploads/chat/%s", filename),
		"attachment_type": attachType,
		"filename":        filepath.Base(header.Filename),
	})
}

func copyFile(src multipart.File, dst *os.File, buf []byte) {
	for {
		n, err := src.Read(buf)
		if n > 0 {
			dst.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
}
