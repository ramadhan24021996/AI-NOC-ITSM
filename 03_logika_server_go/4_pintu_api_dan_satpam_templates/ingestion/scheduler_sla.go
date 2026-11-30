package ingestion

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/nats-io/nats.go"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func sendTelegramChatAlert(pcName, clientID string, msg database.ChatMessage) {
	relayURL := "http://localhost:9998/relay/telegram/send"
	if os.Getenv("DB_HOST") == "postgres" {
		relayURL = "http://osi-secure-relay:9998/relay/telegram/send"
	}

	text := fmt.Sprintf("💬 <b>CHAT DARI CLIENT:</b> %s\nID: `<code>%s</code>`\nPesan: %s", pcName, clientID, msg.Message)
	if msg.AttachmentPath != "" {
		text += fmt.Sprintf("\nLampiran: %s", msg.AttachmentPath)
	}

	var photoB64 string
	if msg.AttachmentPath != "" {
		if safeRel, ok := sanitizeChatAttachmentPath(msg.AttachmentPath); ok {
			ext := strings.ToLower(filepath.Ext(safeRel))
			if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif" || ext == ".bmp" {
				imgData, err := os.ReadFile("./" + safeRel)
				if err != nil {
					imgData, err = os.ReadFile("/app/" + safeRel)
				}
				if err == nil {
					photoB64 = base64.StdEncoding.EncodeToString(imgData)
				} else {
					fmt.Printf("[TELEGRAM CHAT ERROR] Failed to read attachment image %s: %v\n", safeRel, err)
				}
			}
		} else {
			fmt.Printf("[TELEGRAM CHAT SECURITY] Blocked unsafe attachment path: %s\n", msg.AttachmentPath)
		}
	}

	secret, ok := getRelayHMACSecret()
	if !ok {
		fmt.Println("[TELEGRAM CHAT SECURITY] Relay HMAC secret unavailable; aborting Telegram alert.")
		return
	}

	payload := map[string]interface{}{
		"message": text,
	}
	if photoB64 != "" {
		payload["photo_b64"] = photoB64
	}
	payloadBytes, _ := json.Marshal(payload)

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	msgToSign := append([]byte(ts), payloadBytes...)

	mac := hmac.New(sha256.New, secret)
	mac.Write(msgToSign)
	sig := hex.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequest("POST", relayURL, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", sig)
	req.Header.Set("X-Timestamp", ts)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err == nil {
		defer resp.Body.Close()
		var respMap map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&respMap)

		if telegramMsgIDVal, ok := respMap["message_id"]; ok {
			var telegramMsgID int64
			if floatVal, ok := telegramMsgIDVal.(float64); ok {
				telegramMsgID = int64(floatVal)
			} else if intVal, ok := telegramMsgIDVal.(int64); ok {
				telegramMsgID = intVal
			}

			if telegramMsgID > 0 {
				mapping := database.TelegramChatMapping{
					TelegramMessageID: telegramMsgID,
					ClientID:          clientID,
					ChatMessageID:     msg.ID,
				}
				database.DB.Create(&mapping)
			}
		}
	}
}

func StartSchedulerSubscriptions() {
	if natsConn == nil {
		return
	}

	// 1. Cleanup Subscription
	_, _ = natsConn.Subscribe("scheduler.cleanup", func(m *nats.Msg) {
		if database.DB == nil {
			return
		}
		fmt.Println(" [SCHEDULER TASK] Executing DB Cleanups (system_audits)")
		database.DB.Exec(`DELETE FROM system_audits WHERE id NOT IN (
			SELECT id FROM system_audits ORDER BY timestamp DESC LIMIT 100
		)`)
	})

	// 2. Retention Subscription
	_, _ = natsConn.Subscribe("scheduler.retention", func(m *nats.Msg) {
		if database.DB == nil {
			return
		}
		fmt.Println(" [SCHEDULER TASK] Executing PG Partition Retention (manage_partitions)")
		database.DB.Exec("SELECT manage_partitions()")
	})

	// 3. SLA Check Subscription
	_, _ = natsConn.Subscribe("scheduler.sla.check", func(m *nats.Msg) {
		fmt.Println(" [SCHEDULER TASK] Executing SLA Check")
		handleSLACheck()
	})

	// Fleet Device Heartbeat Check — marks devices OFFLINE if last_seen > 3 minutes
	_, _ = natsConn.Subscribe("scheduler.fleet.heartbeat", func(m *nats.Msg) {
		if database.DB == nil {
			return
		}
		result := database.DB.Exec(`
			UPDATE fleet_devices
			SET online = false, status = 'OFFLINE'
			WHERE last_seen < NOW() - INTERVAL '3 minutes'
			  AND online = true
		`)
		if result.RowsAffected > 0 {
			fmt.Printf(" [FLEET HEARTBEAT] Marked %d device(s) as OFFLINE (last_seen > 3 min)\n", result.RowsAffected)
		}
	})

	fmt.Println(" [INGESTOR] Scheduler NATS tasks subscribed successfully.")
}

func handleSLACheck() {
	if database.DB == nil {
		return
	}

	type IncidentRow struct {
		IncidentID  int    `gorm:"column:incident_id"`
		DeviceID    string `gorm:"column:device_id"`
		SiteID      string `gorm:"column:site_id"`
		Description string `gorm:"column:description"`
	}
	var breachedIncidents []IncidentRow

	// Select incidents that are about to breach SLA
	database.DB.Raw(`
		SELECT incident_id, device_name as device_id, '' as site_id, flag as description 
		FROM incident_states 
		WHERE status NOT IN ('RESOLVED', 'CLOSED', 'DLQ', 'FAILED') 
		  AND sla_deadline < NOW() 
		  AND sla_breached = FALSE
	`).Scan(&breachedIncidents)

	if len(breachedIncidents) > 0 {
		for _, inc := range breachedIncidents {
			// Update database
			database.DB.Exec("UPDATE incident_states SET sla_breached = TRUE WHERE incident_id = ?", inc.IncidentID)

			// Publish warning message to chat
			if natsConn != nil {
				fmt.Printf(" [SLA BREACH] Incident %d on device %s breached SLA!\n", inc.IncidentID, inc.DeviceID)

				warningMsg := fmt.Sprintf("[SLA BREACH ALERT] Incident ID %d has breached its SLA deadline! Immediate operator intervention is required.", inc.IncidentID)

				database.DB.Exec(`
					INSERT INTO chat_messages (client_id, sender, message, attachment_path, read_status, incident_id, is_system_msg, created_at)
					VALUES (?, 'SYSTEM', ?, '', 'SENT', ?, TRUE, NOW())
				`, inc.DeviceID, warningMsg, inc.IncidentID)

				siteClean := strings.ToLower(strings.TrimSpace(inc.SiteID))
				if siteClean == "" {
					siteClean = "unknown"
				}

				payload := map[string]interface{}{
					"message_id":    fmt.Sprintf("sla-breach-%d", inc.IncidentID),
					"id":            time.Now().Unix(),
					"incident_id":   inc.IncidentID,
					"client_id":     inc.DeviceID,
					"sender_type":   "SYSTEM",
					"message":       warningMsg,
					"timestamp":     time.Now().Format(time.RFC3339),
					"is_system_msg": true,
					"thread_type":   "SUPPORT",
				}
				b, err := json.Marshal(payload)
				if err == nil {
					_, _ = natsJS.Publish(fmt.Sprintf("chat.site.%s.thread.%d", siteClean, inc.IncidentID), b)
				}

				_, _ = natsJS.Publish("incident.sla.breach", b)
			}
		}
	}
}
