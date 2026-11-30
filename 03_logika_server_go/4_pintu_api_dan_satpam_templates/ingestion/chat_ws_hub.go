package ingestion

import (
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"net/http"
	"sync"
	"time"
)

var chatUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		_, ok := isAllowedAgentOrigin(r)
		return ok
	},
}

type wsClientConn struct {
	conn     *websocket.Conn
	clientID string
	pcName   string
	mu       sync.Mutex
}

var (
	wsChatClients   = make(map[string]*wsClientConn)
	wsChatClientsMu sync.RWMutex
)

type ChatEvent struct {
	Type     string      `json:"type"` // message, typing, operator_status, read_receipt, init_context, diagnostic
	ClientID string      `json:"client_id"`
	Sender   string      `json:"sender,omitempty"`
	Data     interface{} `json:"data,omitempty"`
}

type DashboardChatEvent struct {
	Type       string      `json:"type"`
	ClientID   string      `json:"client_id,omitempty"`
	OperatorID string      `json:"operator_id,omitempty"`
	SenderType string      `json:"sender_type,omitempty"`
	Data       interface{} `json:"data,omitempty"`
}

func StartChatRedisSubscriber() {
	if redisClient == nil {
		return
	}
	pubsub := redisClient.Subscribe(ctx, "chat_channel", "enterprise_chat")
	ch := pubsub.Channel()

	go func() {
		fmt.Println(" [CHAT] Ingestion Server listening to Redis chat_channel and enterprise_chat")
		for msg := range ch {
			if msg.Channel == "chat_channel" {
				var event ChatEvent
				if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
					continue
				}

				// Forward to local client WebSocket if registered here
				wsChatClientsMu.RLock()
				clientConn, exists := wsChatClients[event.ClientID]
				wsChatClientsMu.RUnlock()

				if exists {
					clientConn.mu.Lock()
					_ = clientConn.conn.WriteJSON(event)
					clientConn.mu.Unlock()
				}
			} else if msg.Channel == "enterprise_chat" {
				var event DashboardChatEvent
				if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
					continue
				}

				if event.ClientID == "" {
					continue
				}

				// Forward to local client WebSocket if registered here
				wsChatClientsMu.RLock()
				clientConn, exists := wsChatClients[event.ClientID]
				wsChatClientsMu.RUnlock()

				if !exists {
					continue
				}

				var clientEvent ChatEvent
				switch event.Type {
				case "RECEIVE_MESSAGE":
					if event.SenderType == "CLIENT" {
						continue
					}
					var messageText string
					var attachmentUrl string
					var msgID float64
					var timestampStr string

					if dataMap, ok := event.Data.(map[string]interface{}); ok {
						if msgVal, ok := dataMap["message"].(string); ok {
							messageText = msgVal
						}
						if attachVal, ok := dataMap["attachment_url"].(string); ok {
							attachmentUrl = attachVal
						}
						if idVal, ok := dataMap["message_id"].(float64); ok {
							msgID = idVal
						}
						if tsVal, ok := dataMap["timestamp"].(string); ok {
							timestampStr = tsVal
						}
					}

					if timestampStr == "" {
						timestampStr = time.Now().Format(time.RFC3339)
					}

					sender := event.SenderType
					if sender == "" {
						sender = "OPERATOR"
					}

					clientEvent = ChatEvent{
						Type:     "message",
						ClientID: event.ClientID,
						Sender:   sender,
						Data: map[string]interface{}{
							"id":              msgID,
							"client_id":       event.ClientID,
							"sender":          sender,
							"message":         messageText,
							"attachment_path": attachmentUrl,
							"read_status":     "DELIVERED",
							"created_at":      timestampStr,
						},
					}
				case "START_TYPING", "STOP_TYPING":
					clientEvent = ChatEvent{
						Type:     "typing",
						ClientID: event.ClientID,
						Sender:   "OPERATOR",
						Data: map[string]interface{}{
							"typing": event.Type == "START_TYPING",
						},
					}
				case "CONNECT", "DISCONNECT":
					status := "OFFLINE"
					if event.Type == "CONNECT" {
						status = "ONLINE"
					}
					clientEvent = ChatEvent{
						Type:     "operator_status",
						ClientID: event.ClientID,
						Sender:   "SYSTEM",
						Data: map[string]interface{}{
							"status":    status,
							"last_seen": time.Now().Unix(),
						},
					}
				case "SESSION_SOLVED", "SESSION_CLOSED":
					clientEvent = ChatEvent{
						Type:     "message",
						ClientID: event.ClientID,
						Sender:   "SYSTEM",
						Data: map[string]interface{}{
							"id":              0,
							"client_id":       event.ClientID,
							"sender":          "SYSTEM",
							"message":         "Sesi chat telah diselesaikan oleh Teknisi IT.",
							"attachment_path": "",
							"read_status":     "READ",
							"created_at":      time.Now().Format(time.RFC3339),
						},
					}
				default:
					continue
				}

				clientConn.mu.Lock()
				_ = clientConn.conn.WriteJSON(clientEvent)
				clientConn.mu.Unlock()
			}
		}
	}()
}
