package main

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"strings"
	"time"
)

func handleMessageUpdate(msg map[string]interface{}) {
	text, _ := msg["text"].(string)
	caption, _ := msg["caption"].(string)

	if text == "" && caption != "" {
		text = caption
	}

	from, _ := msg["from"].(map[string]interface{})
	senderID := int64(0)
	if from != nil {
		if idVal, ok := from["id"].(float64); ok {
			senderID = int64(idVal)
		}
	}

	chatID := int64(0)
	if chat, ok := msg["chat"].(map[string]interface{}); ok {
		if idVal, ok := chat["id"].(float64); ok {
			chatID = int64(idVal)
		}
	}

	if text == "" {
		return
	}

	// Handle Slash Command first
	if strings.HasPrefix(text, "/") {
		handleSlashCommand(chatID, senderID, text)
		return
	}

	var attachmentPath string

	replyTo, ok := msg["reply_to_message"].(map[string]interface{})
	if !ok {
		return
	}

	parentMsgIDFloat, ok := replyTo["message_id"].(float64)
	if !ok {
		return
	}
	parentMsgID := int64(parentMsgIDFloat)

	if DB == nil {
		return
	}

	var mapping struct {
		ClientID      string `gorm:"column:client_id"`
		ChatMessageID int64  `gorm:"column:chat_message_id"`
	}
	err := DB.Table("telegram_chat_mappings").Where("telegram_message_id = ?", parentMsgID).First(&mapping).Error
	if err != nil {
		return
	}

	var incidentID int
	if mapping.ChatMessageID > 0 {
		var chatMsg struct {
			IncidentID int `gorm:"column:incident_id"`
		}
		if err := DB.Table("chat_messages").Select("incident_id").Where("id = ?", mapping.ChatMessageID).First(&chatMsg).Error; err == nil {
			incidentID = chatMsg.IncidentID
		}
	}
	if incidentID == 0 && mapping.ClientID != "" {
		var session struct {
			PCName string `gorm:"column:pc_name"`
		}
		DB.Table("chat_sessions").Select("pc_name").Where("client_id = ?", mapping.ClientID).Scan(&session)

		lookupName := mapping.ClientID
		if session.PCName != "" {
			lookupName = session.PCName
		}

		var incident struct {
			IncidentID int `gorm:"column:incident_id"`
		}
		if err := DB.Table("fleet_incidents").Select("incident_id").Where("pc_name = ? AND status != 'RESOLVED'", lookupName).Order("incident_id DESC").First(&incident).Error; err == nil {
			incidentID = incident.IncidentID
		}
	}

	if incidentID == 0 {
		return
	}

	// Authenticate and authorize Telegram sender BEFORE downloading any attachments
	operatorID, role, ok := validateTelegramOperator(senderID, incidentID)
	if !ok {
		sendTelegramMessage(chatID, "❌ <b>UNAUTHORIZED:</b> Akun Telegram Anda tidak terdaftar atau tidak memiliki akses ke incident ini.")
		return
	}

	if photoList, ok := msg["photo"].([]interface{}); ok && len(photoList) > 0 {
		if photoItem, ok := photoList[len(photoList)-1].(map[string]interface{}); ok {
			if fileID, ok := photoItem["file_id"].(string); ok {
				attPath, err := downloadAndUploadTelegramFile(fileID, "photo.jpg")
				if err == nil {
					attachmentPath = attPath
				} else {
					fmt.Printf("[BOT ERROR] Failed to download/upload photo from Telegram: %v\n", err)
				}
			}
		}
	} else if doc, ok := msg["document"].(map[string]interface{}); ok {
		if fileID, ok := doc["file_id"].(string); ok {
			fileName, _ := doc["file_name"].(string)
			if fileName == "" {
				fileName = "file"
			}
			attPath, err := downloadAndUploadTelegramFile(fileID, fileName)
			if err == nil {
				attachmentPath = attPath
			} else {
				fmt.Printf("[BOT ERROR] Failed to download/upload document from Telegram: %v\n", err)
			}
		}
	}

	var inc struct {
		OwnerID         string `gorm:"column:owner_id"`
		EscalationLevel int    `gorm:"column:escalation_level"`
	}
	if err := DB.Table("fleet_incidents").
		Select("owner_id, escalation_level").
		Where("incident_id = ?", incidentID).
		First(&inc).Error; err == nil {

		opLevelVal := 1
		switch role {
		case "L2":
			opLevelVal = 2
		case "L3":
			opLevelVal = 3
		case "ADMIN":
			opLevelVal = 4
		}

		if inc.OwnerID != "" && inc.OwnerID != operatorID {
			isEscalatedOperator := inc.EscalationLevel > 0 && opLevelVal >= inc.EscalationLevel
			if !isEscalatedOperator {
				sendTelegramMessage(chatID, fmt.Sprintf("❌ <b>ERROR:</b> Kepemilikan Terkunci. Incident ini dimiliki oleh operator lain (%s). Hanya Owner atau Operator Eskalasi Level L%d ke atas yang dapat membalas/menyelesaikan.", inc.OwnerID, inc.EscalationLevel))
				return
			}
		}

		if inc.OwnerID == "" {
			DB.Table("fleet_incidents").
				Where("incident_id = ?", incidentID).
				Updates(map[string]interface{}{
					"owner_id":    operatorID,
					"assigned_at": time.Now(),
					"status":      "ASSIGNED",
				})

			DB.Table("incident_assignments").Create(&map[string]interface{}{
				"incident_id": incidentID,
				"operator_id": operatorID,
				"assigned_at": time.Now(),
				"is_current":  true,
			})
			sendTelegramMessage(chatID, fmt.Sprintf("📝 Incident #%d otomatis ditugaskan ke Anda (%s).", incidentID, operatorID))
		}
	}

	var clientID string
	DB.Table("fleet_incidents").Select("pc_name").Where("incident_id = ?", incidentID).Scan(&clientID)

	newMsg := map[string]interface{}{
		"incident_id":     incidentID,
		"client_id":       clientID,
		"sender":          "OPERATOR",
		"message":         text,
		"attachment_path": attachmentPath,
		"thread_type":     "SUPPORT",
		"is_system_msg":   false,
		"created_at":      time.Now(),
	}
	if err := DB.Table("chat_messages").Create(&newMsg).Error; err != nil {
		fmt.Printf("[BOT ERROR] Failed to save chat message: %v\n", err)
		return
	}

	var lastMsg struct {
		ID int64
	}
	DB.Table("chat_messages").Select("id").Where("incident_id = ? AND message = ?", incidentID, text).Order("id DESC").Limit(1).Scan(&lastMsg)

	liveMsg := LiveThreadMessage{
		MessageID:   uuid.New().String(),
		ID:          lastMsg.ID,
		IncidentID:  incidentID,
		ClientID:    clientID,
		SenderType:  "OPERATOR",
		Message:     text,
		Attachment:  attachmentPath,
		Timestamp:   time.Now().Format(time.RFC3339),
		IsSystemMsg: false,
		ThreadType:  "SUPPORT",
		Metadata: map[string]interface{}{
			"source_channel": "telegram",
			"operator_id":    operatorID,
		},
	}
	liveBytes, _ := json.Marshal(liveMsg)
	if natsConn != nil {
		siteID := getIncidentSiteID(DB, int64(incidentID))
		_ = natsConn.Publish(fmt.Sprintf("chat.site.%s.thread.%d", siteID, incidentID), liveBytes)
	}

	_ = writeAuditLog(DB, "TELEGRAM_REPLY_SENT", operatorID, fmt.Sprintf("incident:%d", incidentID), map[string]interface{}{
		"message_id": lastMsg.ID,
		"channel":    "telegram",
	})
}
