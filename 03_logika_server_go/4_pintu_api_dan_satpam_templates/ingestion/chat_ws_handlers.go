package ingestion

import (
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"net/http"
	"strings"
	"time"
)

func handleClientWebSocket(w http.ResponseWriter, r *http.Request) {
	if !verifyIngestionWSAuth(r) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	pcName := strings.TrimSpace(r.URL.Query().Get("pc_name"))
	if !isValidChatClientID(clientID) {
		http.Error(w, "valid client_id is required", http.StatusBadRequest)
		return
	}

	conn, err := chatUpgrader.Upgrade(w, r, nil)
	if err != nil {
		fmt.Printf(" [CHAT ERROR] Upgrade failed for %s: %v\n", clientID, err)
		return
	}

	clientConn := &wsClientConn{
		conn:     conn,
		clientID: clientID,
		pcName:   pcName,
	}

	wsChatClientsMu.Lock()
	if oldConn, exists := wsChatClients[clientID]; exists {
		oldConn.conn.Close()
	}
	wsChatClients[clientID] = clientConn
	wsChatClientsMu.Unlock()

	var session database.ChatSession
	if err := database.DB.Where("client_id = ?", clientID).First(&session).Error; err != nil {
		session = database.ChatSession{
			ClientID: clientID,
			PCName:   pcName,
			Status:   "OPEN",
		}
		database.DB.Create(&session)
	} else {
		session.Status = "ACTIVE"
		database.DB.Save(&session)
	}

	sendOperatorPresenceUpdate(clientID)

	fmt.Printf(" [CHAT] Client connected: %s (%s)\n", clientID, pcName)

	defer func() {
		wsChatClientsMu.Lock()
		if currentConn, exists := wsChatClients[clientID]; exists && currentConn == clientConn {
			delete(wsChatClients, clientID)
		}
		wsChatClientsMu.Unlock()
		conn.Close()
		fmt.Printf(" [CHAT] Client disconnected: %s\n", clientID)
	}()

	for {
		var event ChatEvent
		if err := conn.ReadJSON(&event); err != nil {
			break
		}
		event.ClientID = clientID

		switch event.Type {
		case "init_context":
			if metaMap, ok := event.Data.(map[string]interface{}); ok {
				metaBytes, _ := json.Marshal(metaMap)
				database.DB.Model(&database.ChatSession{}).Where("client_id = ?", clientID).Update("metadata", string(metaBytes))
			}
		case "diagnostic":
			handleDiagnosticsPayload(clientID, pcName, event.Data)
		case "typing":
			publishChatEvent(event)
		case "read_receipt":
			if dataMap, ok := event.Data.(map[string]interface{}); ok {
				if msgIDFloat, exists := dataMap["message_id"].(float64); exists {
					msgID := uint(msgIDFloat)
					database.DB.Model(&database.ChatMessage{}).Where("id = ? AND client_id = ?", msgID, clientID).Update("read_status", "READ")
					publishChatEvent(event)
				}
			}
		case "resolve_incident":
			if dataMap, ok := event.Data.(map[string]interface{}); ok {
				var incidentID uint
				if idVal, ok := dataMap["incident_id"].(float64); ok && idVal > 0 {
					incidentID = uint(idVal)
				}
				if isIncidentOwnedByClient(clientID, pcName, incidentID) {
					_ = DefaultIncidentService.ResolveIncident(clientID, incidentID)
				} else {
					fmt.Printf(" [CHAT SECURITY] Blocked unauthorized resolve_incident %d from client=%s\n", incidentID, clientID)
				}
			}
		case "escalate_incident":
			if dataMap, ok := event.Data.(map[string]interface{}); ok {
				var incidentID uint
				if idVal, ok := dataMap["incident_id"].(float64); ok && idVal > 0 {
					incidentID = uint(idVal)
				}
				if isIncidentOwnedByClient(clientID, pcName, incidentID) {
					_ = DefaultIncidentService.EscalateIncident(clientID, incidentID)
				} else {
					fmt.Printf(" [CHAT SECURITY] Blocked unauthorized escalate_incident %d from client=%s\n", incidentID, clientID)
				}
			}
		case "screenshot_upload":
			if dataMap, ok := event.Data.(map[string]interface{}); ok {
				rawPath, _ := dataMap["attachment_path"].(string)
				if safePath, ok := sanitizeChatAttachmentPath(rawPath); ok {
					RegisterScreenshotCallback(clientID, safePath)
				}
			}
		case "message":
			if dataMap, ok := event.Data.(map[string]interface{}); ok {
				text, _ := dataMap["message"].(string)
				rawAttach, _ := dataMap["attachment_path"].(string)
				attachment := ""
				if rawAttach != "" {
					if safePath, ok := sanitizeChatAttachmentPath(rawAttach); ok {
						attachment = safePath
					}
				}

				msg := database.ChatMessage{
					ClientID:       clientID,
					Sender:         "CLIENT",
					Message:        text,
					AttachmentPath: attachment,
					ReadStatus:     "SENT",
				}
				database.DB.Create(&msg)

				database.DB.Model(&database.ChatSession{}).Where("client_id = ?", clientID).Updates(map[string]interface{}{
					"status":     "WAITING_OPERATOR",
					"updated_at": time.Now(),
				})

				event.Data = msg
				publishChatEvent(event)

				sendTelegramChatAlert(pcName, clientID, msg)
			}
		}
	}
}

func sendOperatorPresenceUpdate(clientID string) {
	status := "OFFLINE"
	if redisClient != nil {
		if val, err := redisClient.Exists(ctx, "presence:operator").Result(); err == nil && val > 0 {
			status = "ONLINE"
		}
	}

	wsChatClientsMu.RLock()
	client, exists := wsChatClients[clientID]
	wsChatClientsMu.RUnlock()
	if exists {
		client.mu.Lock()
		_ = client.conn.WriteJSON(ChatEvent{
			Type:     "operator_status",
			ClientID: clientID,
			Sender:   "SYSTEM",
			Data: map[string]interface{}{
				"status":    status,
				"last_seen": time.Now().Unix(),
			},
		})
		client.mu.Unlock()
	}
}

func publishChatEvent(event ChatEvent) {
	if redisClient == nil {
		return
	}
	payloadBytes, _ := json.Marshal(event)
	_ = redisClient.Publish(ctx, "chat_channel", string(payloadBytes)).Err()
}
