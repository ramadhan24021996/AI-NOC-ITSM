package chat

import (
	"encoding/json"
	"fmt"
	"github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/ai"
	"gorm.io/gorm"
	"time"
)

func InitChatHub(rc *redis.Client, db *gorm.DB, nc *nats.Conn, sup *ai.AISupervisor) {
	globalChatHub = &ChatHub{
		operators:  make(map[string]*SafeConn),
		clients:    make(map[string]*SafeConn),
		sessions:   make(map[string]string),
		redis:      rc,
		db:         db,
		natsConn:   nc,
		supervisor: sup,
	}
	go globalChatHub.runRedisSubscriber()
	go globalChatHub.runNatsSubscriber()
	go globalChatHub.runPresenceHeartbeat()
	fmt.Println("[CHAT-ENGINE] Enterprise Live Chat Hub initialized with NATS Live Sync")
}

// --- NATS SUBSCRIBER (P7 Live Sync) ---

func (h *ChatHub) runNatsSubscriber() {
	nc := getChatNatsConn()
	if nc == nil {
		fmt.Println("[CHAT-ENGINE] Warning: getChatNatsConn() is nil, skipping NATS thread subscription")
		return
	}
	_, err := nc.QueueSubscribe("chat.site.*.thread.*", "dashboard-chat-group", func(m *nats.Msg) {
		var msg LiveThreadMessage
		if err := json.Unmarshal(m.Data, &msg); err != nil {
			return
		}

		if isDuplicateNatsMessage(msg.MessageID) {
			return
		}

		h.mu.RLock()
		defer h.mu.RUnlock()

		// Broadcast to all operators (Dashboard mirror)
		for _, conn := range h.operators {
			_ = conn.WriteJSON(ChatEvent{
				Type:       "RECEIVE_MESSAGE",
				ClientID:   msg.ClientID,
				OperatorID: "",
				SenderType: msg.SenderType,
				Data: map[string]interface{}{
					"message_id":     msg.ID,
					"message":        msg.Message,
					"attachment_url": msg.Attachment,
					"timestamp":      msg.Timestamp,
					"is_system_msg":  msg.IsSystemMsg,
					"thread_type":    msg.ThreadType,
					"incident_id":    msg.IncidentID,
					"metadata":       msg.Metadata,
				},
			})
		}

		// Also send to client WS if client is active
		if msg.ClientID != "" {
			if conn, ok := h.clients[msg.ClientID]; ok {
				_ = conn.WriteJSON(ChatEvent{
					Type:       "RECEIVE_MESSAGE",
					ClientID:   msg.ClientID,
					SenderType: msg.SenderType,
					Data: map[string]interface{}{
						"message_id":     msg.ID,
						"message":        msg.Message,
						"attachment_url": msg.Attachment,
						"timestamp":      msg.Timestamp,
						"incident_id":    msg.IncidentID,
					},
				})
			}
		}
	})
	if err != nil {
		fmt.Printf("[CHAT-ENGINE] NATS thread subscription failed: %v\n", err)
	} else {
		fmt.Println("[CHAT-ENGINE] Subscribed to NATS 'incident.thread.*' for Live Sync")
	}
}

func (h *ChatHub) runRedisSubscriber() {
	if h.redis == nil {
		return
	}
	pubsub := h.redis.Subscribe(chatCtx, "enterprise_chat", "chat_channel")
	ch := pubsub.Channel()
	for msg := range ch {
		if msg.Channel == "enterprise_chat" {
			var event ChatEvent
			if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
				continue
			}
			h.routeEvent(event)
		} else if msg.Channel == "chat_channel" {
			var event IngestorChatEvent
			if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
				continue
			}

			if event.ClientID == "" {
				continue
			}

			h.mu.RLock()
			assignedOp := h.sessions[event.ClientID]
			h.mu.RUnlock()

			if assignedOp == "" {
				var session struct {
					AssignedOperator string
				}
				h.db.Table("chat_sessions").Select("assigned_operator").Where("client_id = ?", event.ClientID).Scan(&session)
				assignedOp = session.AssignedOperator
				if assignedOp != "" {
					h.mu.Lock()
					h.sessions[event.ClientID] = assignedOp
					h.mu.Unlock()
				}
			}

			var opEvent ChatEvent
			switch event.Type {
			case "message":
				var msgID float64
				var messageText string
				var attachmentPath string
				var createdAtStr string
				var senderVal string

				if dataMap, ok := event.Data.(map[string]interface{}); ok {
					if idVal, ok := dataMap["id"].(float64); ok {
						msgID = idVal
					}
					if msgVal, ok := dataMap["message"].(string); ok {
						messageText = msgVal
					}
					if attachVal, ok := dataMap["attachment_path"].(string); ok {
						attachmentPath = attachVal
					}
					if createdVal, ok := dataMap["created_at"].(string); ok {
						createdAtStr = createdVal
					}
					if sender, ok := dataMap["sender"].(string); ok {
						senderVal = sender
					}
				}

				if senderVal == "" {
					senderVal = event.Sender
				}
				if senderVal == "" {
					senderVal = "CLIENT"
				}

				if senderVal == "OPERATOR" {
					continue
				}

				if createdAtStr == "" {
					createdAtStr = time.Now().Format(time.RFC3339)
				}

				opEvent = ChatEvent{
					Type:       "RECEIVE_MESSAGE",
					ClientID:   event.ClientID,
					OperatorID: assignedOp,
					SenderType: senderVal,
					Data: map[string]interface{}{
						"message_id":     msgID,
						"message":        messageText,
						"attachment_url": attachmentPath,
						"timestamp":      createdAtStr,
					},
				}

				if h.supervisor != nil && assignedOp != "" && senderVal == "CLIENT" {
					go func(q string, opID string, clientID string) {
						_, report := h.supervisor.DiagnoseIncident(q, "")
						h.publishEvent(ChatEvent{
							Type: "AI_SUGGESTION", ClientID: clientID, OperatorID: opID,
							SenderType: "AI",
							Data: map[string]interface{}{
								"summary":     report[:min(len(report), 800)],
								"client_id":   clientID,
								"hitl_notice": "AI ASSIST ONLY - Human operator controls final response",
							},
						})
					}(messageText, assignedOp, event.ClientID)
				}
			case "typing":
				isTyping := false
				if dataMap, ok := event.Data.(map[string]interface{}); ok {
					if tVal, ok := dataMap["typing"].(bool); ok {
						isTyping = tVal
					}
				}

				if event.Sender == "OPERATOR" {
					continue
				}

				opType := "STOP_TYPING"
				if isTyping {
					opType = "START_TYPING"
				}

				opEvent = ChatEvent{
					Type:       opType,
					ClientID:   event.ClientID,
					OperatorID: assignedOp,
					SenderType: "CLIENT",
				}
			case "read_receipt":
				opEvent = ChatEvent{
					Type:       "MESSAGE_READ",
					ClientID:   event.ClientID,
					OperatorID: assignedOp,
					SenderType: "CLIENT",
					Data:       event.Data,
				}
			default:
				continue
			}

			h.routeEvent(opEvent)
		}
	}
}

func (h *ChatHub) publishEvent(event ChatEvent) {
	if h.redis == nil {
		return
	}
	b, _ := json.Marshal(event)
	h.redis.Publish(chatCtx, "enterprise_chat", string(b))
}

func (h *ChatHub) routeEvent(event ChatEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	switch event.Type {
	case "RECEIVE_MESSAGE", "MESSAGE_DELIVERED", "MESSAGE_READ",
		"START_TYPING", "STOP_TYPING", "SESSION_ASSIGNED",
		"SESSION_SOLVED", "SESSION_CLOSED", "AI_SUGGESTION":

		// Send to target operator
		if event.OperatorID != "" && event.Type != "RECEIVE_MESSAGE" {
			if conn, ok := h.operators[event.OperatorID]; ok {
				_ = conn.WriteJSON(event)
			}
		}
		// Also fan-out to all operators for session list updates and incoming messages
		if event.Type == "SESSION_ASSIGNED" || event.Type == "SESSION_SOLVED" || event.Type == "RECEIVE_MESSAGE" {
			for _, conn := range h.operators {
				_ = conn.WriteJSON(event)
			}
		}
		// Send ack to client
		if event.ClientID != "" {
			if conn, ok := h.clients[event.ClientID]; ok {
				_ = conn.WriteJSON(event)
			}
		}
	}
}

// --- PRESENCE ENGINE ---

func (h *ChatHub) runPresenceHeartbeat() {
	if h.redis == nil {
		return
	}
	for {
		h.mu.RLock()
		for opID := range h.operators {
			key := fmt.Sprintf("presence:operator:%s", opID)
			h.redis.Set(chatCtx, key, "ONLINE", 30*time.Second)
		}
		for clID := range h.clients {
			key := fmt.Sprintf("presence:client:%s", clID)
			h.redis.Set(chatCtx, key, "ONLINE", 30*time.Second)
		}
		h.mu.RUnlock()
		time.Sleep(20 * time.Second)
	}
}

func (h *ChatHub) setOperatorPresence(operatorID, status string) {
	if h.redis != nil {
		key := fmt.Sprintf("presence:operator:%s", operatorID)
		h.redis.Set(chatCtx, key, status, 30*time.Second)
	}
	h.db.Exec(`
		INSERT INTO operator_presence (operator_id, status, last_seen)
		VALUES (?, ?, NOW())
		ON CONFLICT (operator_id) DO UPDATE
		  SET status = EXCLUDED.status, last_seen = EXCLUDED.last_seen
	`, operatorID, status)
}
