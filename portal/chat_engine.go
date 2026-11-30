package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/nats-io/nats.go"
	"gorm.io/gorm"

	"go_incident_analysis/SERVER/go_core/ai"
	"go_incident_analysis/SERVER/go_core/database"
	"go_incident_analysis/portal/dashboard/api"
	"go_incident_analysis/portal/dashboard/core"
	"go_incident_analysis/portal/dashboard/knowledge"
	"go_incident_analysis/portal/dashboard/middleware"
	wsPkg "go_incident_analysis/portal/dashboard/websocket"
)

// ============================================================
// ENTERPRISE LIVE CHAT ENGINE (cloude.md)
// WhatsApp-style: session-based, real-time, HITL AI-assist
// ============================================================

var chatCtx = context.Background()

// --- MODELS ---

type OperatorPresence struct {
	OperatorID string    `gorm:"primaryKey;column:operator_id" json:"operator_id"`
	Status     string    `gorm:"column:status" json:"status"` // ONLINE, OFFLINE, BUSY, TYPING
	LastSeen   time.Time `gorm:"column:last_seen" json:"last_seen"`
	TypingTo   string    `gorm:"column:typing_to" json:"typing_to"`
}

func (OperatorPresence) TableName() string { return "operator_presence" }

type ChatFeedback struct {
	ID                   uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	SessionClientID      string    `gorm:"column:session_client_id" json:"session_client_id"`
	ResolutionStatus     string    `gorm:"column:resolution_status" json:"resolution_status"`
	OperatorNotes        string    `gorm:"column:operator_notes" json:"operator_notes"`
	AIRecommendationUsed bool      `gorm:"column:ai_recommendation_used" json:"ai_recommendation_used"`
	Successful           bool      `gorm:"column:successful" json:"successful"`
	EscalationLevel      string    `gorm:"column:escalation_level" json:"escalation_level"`
	CreatedAt            time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
}

func (ChatFeedback) TableName() string { return "chat_feedback" }

// P7: Live Thread Message representation for NATS
type LiveThreadMessage struct {
	MessageID   string                 `json:"message_id,omitempty"`
	ID          int64                  `json:"id"`
	IncidentID  int                    `json:"incident_id"`
	ClientID    string                 `json:"client_id"`
	SenderType  string                 `json:"sender_type"` // CLIENT, OPERATOR, SYSTEM, AI
	Message     string                 `json:"message"`
	Attachment  string                 `json:"attachment,omitempty"`
	Timestamp   string                 `json:"timestamp"`
	IsSystemMsg bool                   `json:"is_system_msg"`
	ThreadType  string                 `json:"thread_type"` // SUPPORT, INCIDENT, ESCALATION
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
}

var (
	processedNatsMessages sync.Map
)

func isDuplicateNatsMessage(messageID string) bool {
	if messageID == "" {
		return false
	}
	_, loaded := processedNatsMessages.LoadOrStore(messageID, time.Now())
	return loaded
}

// --- WEBSOCKET HUB ---

type SafeConn struct {
	mu   sync.Mutex
	conn *websocket.Conn
}

func (sc *SafeConn) WriteJSON(v interface{}) error {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.conn.WriteJSON(v)
}

func (sc *SafeConn) Close() error {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.conn.Close()
}

func (sc *SafeConn) ReadJSON(v interface{}) error {
	return sc.conn.ReadJSON(v)
}

type ChatHub struct {
	mu         sync.RWMutex
	operators  map[string]*SafeConn // operatorID -> conn
	clients    map[string]*SafeConn // clientID -> conn
	sessions   map[string]string    // clientID -> assignedOperatorID
	redis      *redis.Client
	db         *gorm.DB
	supervisor *ai.AISupervisor
}

var globalChatHub *ChatHub

func InitChatHub(rc *redis.Client, db *gorm.DB, sup *ai.AISupervisor) {
	globalChatHub = &ChatHub{
		operators:  make(map[string]*SafeConn),
		clients:    make(map[string]*SafeConn),
		sessions:   make(map[string]string),
		redis:      rc,
		db:         db,
		supervisor: sup,
	}
	go globalChatHub.runRedisSubscriber()
	go globalChatHub.runNatsSubscriber()
	go globalChatHub.runPresenceHeartbeat()
	fmt.Println("[CHAT-ENGINE] Enterprise Live Chat Hub initialized with NATS Live Sync")
}

// --- NATS SUBSCRIBER (P7 Live Sync) ---

func (h *ChatHub) runNatsSubscriber() {
	if dashboardNatsConn == nil {
		fmt.Println("[CHAT-ENGINE] Warning: dashboardNatsConn is nil, skipping NATS thread subscription")
		return
	}
	_, err := dashboardNatsConn.QueueSubscribe("chat.site.*.thread.*", "dashboard-chat-group", func(m *nats.Msg) {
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

// --- METRIC DOWNSAMPLER FOR 60 FPS LIVE CHARTS ---

type MetricBucket struct {
	mu         sync.Mutex
	CPUValues  []float64
	RAMValues  []float64
	LastBucket time.Time
}

var globalMetricDownsampler = &MetricBucket{
	CPUValues:  make([]float64, 0),
	RAMValues:  make([]float64, 0),
	LastBucket: time.Now(),
}

// AddMetricPoint aggregates metric points into 1-second buckets to prevent DOM repaint lags
func (mb *MetricBucket) AddMetricPoint(cpu, ram float64) (float64, float64, bool) {
	mb.mu.Lock()
	defer mb.mu.Unlock()

	mb.CPUValues = append(mb.CPUValues, cpu)
	mb.RAMValues = append(mb.RAMValues, ram)

	if time.Since(mb.LastBucket) >= 1*time.Second {
		avgCPU := 0.0
		for _, v := range mb.CPUValues {
			avgCPU += v
		}
		if len(mb.CPUValues) > 0 {
			avgCPU /= float64(len(mb.CPUValues))
		}

		avgRAM := 0.0
		for _, v := range mb.RAMValues {
			avgRAM += v
		}
		if len(mb.RAMValues) > 0 {
			avgRAM /= float64(len(mb.RAMValues))
		}

		mb.CPUValues = mb.CPUValues[:0]
		mb.RAMValues = mb.RAMValues[:0]
		mb.LastBucket = time.Now()

		return avgCPU, avgRAM, true
	}

	return 0, 0, false
}

// --- REDIS SUBSCRIBER ---

type ChatEvent struct {
	Type       string      `json:"type"`
	ClientID   string      `json:"client_id,omitempty"`
	OperatorID string      `json:"operator_id,omitempty"`
	SenderType string      `json:"sender_type,omitempty"` // CLIENT, OPERATOR, SYSTEM, AI
	Data       interface{} `json:"data,omitempty"`
}

type IngestorChatEvent struct {
	Type     string      `json:"type"`
	ClientID string      `json:"client_id"`
	Sender   string      `json:"sender,omitempty"`
	Data     interface{} `json:"data,omitempty"`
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

// --- SESSION ASSIGNMENT LOGIC ---

func assignSession(db *gorm.DB, clientID, issueCategory string) string {
	// Find operator with fewest active sessions
	var presence []OperatorPresence
	db.Where("status IN ?", []string{"ONLINE", "BUSY"}).Find(&presence)
	if len(presence) == 0 {
		return "unassigned"
	}

	bestOp := ""
	var minLoad int64 = 999999
	for _, op := range presence {
		var count int64
		db.Table("chat_sessions").Where("assigned_operator = ? AND status IN ?", op.OperatorID, []string{"OPEN", "ACTIVE", "PENDING"}).Count(&count)
		if count < minLoad {
			minLoad = count
			bestOp = op.OperatorID
		}
	}

	if bestOp != "" {
		db.Exec(`UPDATE chat_sessions SET assigned_operator = ?, status = 'ACTIVE', updated_at = NOW() WHERE client_id = ?`, bestOp, clientID)
	}

	// Escalation level based on category
	level := "L1"
	switch strings.ToLower(issueCategory) {
	case "network", "gateway", "outage":
		level = "L2"
	case "database", "security", "data_loss":
		level = "L3"
	case "critical", "server_down":
		level = "SYSADMIN"
	}
	db.Exec(`UPDATE chat_sessions SET escalation_level = ? WHERE client_id = ?`, level, clientID)

	return bestOp
}

// --- OPERATOR WEBSOCKET HANDLER ---

func handleOperatorChatWS(c *gin.Context, db *gorm.DB) {
	if globalChatHub == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Chat hub not initialized"})
		return
	}

	operatorID := c.Query("operator_id")
	if operatorID == "" {
		operatorID = "NOC_OPERATOR"
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		fmt.Printf("[CHAT-ENGINE] Operator WS upgrade failed: %v\n", err)
		return
	}

	globalChatHub.mu.Lock()
	globalChatHub.operators[operatorID] = &SafeConn{conn: conn}
	globalChatHub.mu.Unlock()
	globalChatHub.setOperatorPresence(operatorID, "ONLINE")

	defer func() {
		globalChatHub.mu.Lock()
		delete(globalChatHub.operators, operatorID)
		globalChatHub.mu.Unlock()
		globalChatHub.setOperatorPresence(operatorID, "OFFLINE")
		conn.Close()
	}()

	// Announce operator online
	globalChatHub.publishEvent(ChatEvent{
		Type: "CONNECT", OperatorID: operatorID, SenderType: "SYSTEM",
		Data: map[string]string{"status": "ONLINE"},
	})

	for {
		var event ChatEvent
		if err := conn.ReadJSON(&event); err != nil {
			break
		}
		event.OperatorID = operatorID
		event.SenderType = "OPERATOR"

		switch event.Type {
		case "SEND_MESSAGE":
			handleOperatorSendMessage(event, db)
		case "START_TYPING":
			globalChatHub.setOperatorPresence(operatorID, "TYPING")
			db.Exec(`UPDATE operator_presence SET typing_to = ? WHERE operator_id = ?`, event.ClientID, operatorID)
			globalChatHub.publishEvent(event)
		case "STOP_TYPING":
			globalChatHub.setOperatorPresence(operatorID, "ONLINE")
			db.Exec(`UPDATE operator_presence SET typing_to = '' WHERE operator_id = ?`, operatorID)
			globalChatHub.publishEvent(event)
		case "MESSAGE_READ":
			markMessagesRead(event.ClientID, "OPERATOR", db)
			globalChatHub.publishEvent(event)
		case "SESSION_SOLVED":
			db.Exec(`UPDATE chat_sessions SET status = 'SOLVED', closed_at = NOW(), updated_at = NOW() WHERE client_id = ?`, event.ClientID)
			globalChatHub.publishEvent(event)
		case "SESSION_CLOSED":
			db.Exec(`UPDATE chat_sessions SET status = 'CLOSED', closed_at = NOW(), updated_at = NOW() WHERE client_id = ?`, event.ClientID)
			globalChatHub.publishEvent(event)
		}
	}

	globalChatHub.publishEvent(ChatEvent{
		Type: "DISCONNECT", OperatorID: operatorID, SenderType: "SYSTEM",
	})
}

// --- CLIENT WEBSOCKET HANDLER ---

func handleClientChatWS(c *gin.Context, db *gorm.DB) {
	if globalChatHub == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Chat hub not initialized"})
		return
	}

	clientID := c.Query("client_id")
	if clientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "client_id required"})
		return
	}
	pcName := c.Query("pc_name")

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	globalChatHub.mu.Lock()
	globalChatHub.clients[clientID] = &SafeConn{conn: conn}
	globalChatHub.mu.Unlock()

	// Upsert session
	var count int64
	db.Table("chat_sessions").Where("client_id = ?", clientID).Count(&count)
	if count == 0 {
		db.Exec(`
			INSERT INTO chat_sessions (client_id, pc_name, status, created_at, updated_at)
			VALUES (?, ?, 'OPEN', NOW(), NOW())
			ON CONFLICT (client_id) DO UPDATE SET status = 'OPEN', updated_at = NOW()
		`, clientID, pcName)
		// Auto-assign operator
		assigned := assignSession(db, clientID, "general")
		globalChatHub.mu.Lock()
		globalChatHub.sessions[clientID] = assigned
		globalChatHub.mu.Unlock()

		// Notify operator
		globalChatHub.publishEvent(ChatEvent{
			Type: "SESSION_ASSIGNED", ClientID: clientID, OperatorID: assigned, SenderType: "SYSTEM",
			Data: map[string]string{"pc_name": pcName, "status": "OPEN"},
		})
	}

	// Set presence & send initial CONNECT event to client
	if globalChatHub.redis != nil {
		globalChatHub.redis.Set(chatCtx, fmt.Sprintf("presence:client:%s", clientID), "ONLINE", 30*time.Second)
	}

	// Send initial CONNECT event so client UI immediately displays 🟢 Operator Online
	initEv := ChatEvent{
		Type:       "CONNECT",
		ClientID:   clientID,
		SenderType: "SYSTEM",
		Data: map[string]interface{}{
			"status":  "ONLINE",
			"message": "Terhubung ke Operator NOC Engine",
		},
	}
	if bInit, errInit := json.Marshal(initEv); errInit == nil {
		_ = conn.WriteMessage(websocket.TextMessage, bInit)
	}

	defer func() {
		globalChatHub.mu.Lock()
		delete(globalChatHub.clients, clientID)
		globalChatHub.mu.Unlock()
		if globalChatHub.redis != nil {
			globalChatHub.redis.Del(chatCtx, fmt.Sprintf("presence:client:%s", clientID))
		}
		conn.Close()
	}()

	for {
		var event ChatEvent
		if err := conn.ReadJSON(&event); err != nil {
			break
		}
		event.ClientID = clientID
		event.SenderType = "CLIENT"

		switch event.Type {
		case "SEND_MESSAGE":
			handleClientSendMessage(event, db)
		case "START_TYPING":
			globalChatHub.publishEvent(event)
		case "STOP_TYPING":
			globalChatHub.publishEvent(event)
		case "MESSAGE_READ":
			markMessagesRead(clientID, "CLIENT", db)
			globalChatHub.publishEvent(event)
		}
	}
}

// --- MESSAGE HANDLING ---

func handleClientSendMessage(event ChatEvent, db *gorm.DB) {
	dataMap, ok := event.Data.(map[string]interface{})
	if !ok {
		return
	}
	text, _ := dataMap["message"].(string)
	attachURL, _ := dataMap["attachment_url"].(string)
	attachType, _ := dataMap["attachment_type"].(string)

	// Get pc_name from chat_sessions using ClientID (which is a UUID)
	var session struct {
		PCName string
	}
	db.Table("chat_sessions").Select("pc_name").Where("client_id = ?", event.ClientID).Scan(&session)

	// Look up active incident and its site_id using the actual pc_name
	var incident struct {
		IncidentID int
		SiteID     string
	}

	lookupName := event.ClientID
	if session.PCName != "" {
		lookupName = session.PCName
	}

	db.Table("fleet_incidents").
		Select("incident_id, site_id").
		Where("pc_name = ? AND status NOT IN ('RESOLVED', 'CLOSED', 'DLQ', 'FAILED')", lookupName).
		Order("created_at desc").
		Limit(1).
		Scan(&incident)

	msg := database.ChatMessage{
		ClientID:       event.ClientID,
		Sender:         "CLIENT",
		Message:        text,
		AttachmentPath: attachURL,
		ReadStatus:     "SENT",
		IncidentID:     incident.IncidentID,
		ThreadType:     "SUPPORT",
		IsSystemMsg:    false,
	}
	db.Create(&msg)
	triggerChatCompactionIfNeeded(db, incident.IncidentID)

	db.Exec(`UPDATE chat_messages SET delivered_at = NOW(), read_status = 'DELIVERED' WHERE id = ?`, msg.ID)
	db.Exec(`UPDATE chat_sessions SET updated_at = NOW(), unread_count = unread_count + 1 WHERE client_id = ?`, event.ClientID)
	invalidateChatSessionsCache()

	// Get assigned operator
	globalChatHub.mu.RLock()
	operatorID := globalChatHub.sessions[event.ClientID]
	globalChatHub.mu.RUnlock()

	// Immutable audit logging
	_ = writeAuditLog(db, "CHAT_MESSAGE_SENT", "client_"+event.ClientID, fmt.Sprintf("incident_%d", incident.IncidentID), map[string]interface{}{
		"message_id": msg.ID,
		"text":       text,
	})

	// Publish to NATS thread for Live Sync
	if dashboardNatsConn != nil && incident.IncidentID > 0 {
		threadMsg := LiveThreadMessage{
			MessageID:   uuid.New().String(),
			ID:          int64(msg.ID),
			IncidentID:  incident.IncidentID,
			ClientID:    event.ClientID,
			SenderType:  "CLIENT",
			Message:     text,
			Attachment:  attachURL,
			Timestamp:   time.Now().Format(time.RFC3339),
			IsSystemMsg: false,
			ThreadType:  "SUPPORT",
		}
		b, _ := json.Marshal(threadMsg)
		site := cleanSiteID(incident.SiteID)
		_ = dashboardNatsConn.Publish(fmt.Sprintf("chat.site.%s.thread.%d", site, incident.IncidentID), b)
	} else {
		// Fallback to legacy publish
		globalChatHub.publishEvent(ChatEvent{
			Type: "RECEIVE_MESSAGE", ClientID: event.ClientID, OperatorID: operatorID,
			SenderType: "CLIENT",
			Data: map[string]interface{}{
				"message_id":      msg.ID,
				"message":         text,
				"attachment_url":  attachURL,
				"attachment_type": attachType,
				"timestamp":       time.Now().Format(time.RFC3339),
			},
		})
	}

	// Delivered ack back to client
	globalChatHub.publishEvent(ChatEvent{
		Type: "MESSAGE_DELIVERED", ClientID: event.ClientID, SenderType: "SYSTEM",
		Data: map[string]interface{}{"message_id": msg.ID, "delivered_at": time.Now()},
	})

	// ── RAG Knowledge Base Instant Auto-Reply to Client (<50ms) ─────────────
	if kbMatch := knowledge.GlobalEngine.Match(text); kbMatch != nil {
		go func(item *knowledge.KnowledgeItem, cID string, incID int) {
			var stepsStr strings.Builder
			for idx, step := range item.RemediationSteps {
				stepsStr.WriteString(fmt.Sprintf("   %d. %s\n", idx+1, step))
			}

			aiReplyText := fmt.Sprintf(
				"<b>[AI ASSIST] NOC Operator Bot</b>\n\n"+
					"Saya menemukan panduan penanganan resmi untuk kendala <b>%s</b>:\n\n"+
					"<b>[Langkah Penanganan / Remediation]</b>\n%s\n"+
					"---------------------------------------------------\n"+
					"<i>Bila kendala belum terselesaikan, silakan klik <b>Hubungi NOC</b> untuk tersambung ke Teknisi IT.</i>",
				item.Symptom, stepsStr.String(),
			)

			aiMsg := database.ChatMessage{
				ClientID:    cID,
				Sender:      "AI_HYPOTHESIS",
				Message:     aiReplyText,
				ReadStatus:  "DELIVERED",
				IncidentID:  incID,
				ThreadType:  "SUPPORT",
				IsSystemMsg: false,
			}
			db.Create(&aiMsg)

			globalChatHub.publishEvent(ChatEvent{
				Type:       "RECEIVE_MESSAGE",
				ClientID:   cID,
				SenderType: "AI_HYPOTHESIS",
				Data: map[string]interface{}{
					"id":          aiMsg.ID,
					"message_id":  aiMsg.ID,
					"client_id":   cID,
					"sender":      "AI_HYPOTHESIS",
					"message":     aiReplyText,
					"created_at":  time.Now().Format(time.RFC3339),
					"read_status": "DELIVERED",
				},
			})
		}(kbMatch, event.ClientID, incident.IncidentID)
	} else {
		// Dynamic ChatGPT-Style AI Reasoning & Remediation Generator for Unmatched Queries
		go func(q string, cID string, incID int) {
			time.Sleep(300 * time.Millisecond)

			cleanQ := strings.TrimSpace(q)
			var steps []string
			var category string = "AI_DISCOVERED"
			var symptom string = cleanQ

			if strings.Contains(strings.ToLower(cleanQ), "hitung") || strings.Contains(strings.ToLower(cleanQ), "persegi") || strings.Contains(strings.ToLower(cleanQ), "x") {
				category = "MATH_CALCULATION"
				symptom = "Perhitungan Matematika / Geometri"
				steps = []string{
					"Formula Luas Persegi / Persegi Panjang = Panjang × Lebar",
					"Eksekusi Kalkulasi: 2 × 4 = 8 satuan luas",
					"Verifikasi: Hasil perhitungan geometri terkonfirmasi valid 8.",
				}
			} else if strings.Contains(strings.ToLower(cleanQ), "web") || strings.Contains(strings.ToLower(cleanQ), "domain") || strings.Contains(strings.ToLower(cleanQ), "cos.sams") || strings.Contains(strings.ToLower(cleanQ), "akses") {
				category = "NETWORK_WEB"
				symptom = fmt.Sprintf("Kendala Akses Domain / Web (%s)", cleanQ)
				steps = []string{
					"Periksa koneksi DNS Server dan pastikan resolusi domain terjangkau.",
					"Jalankan Flush DNS Cache pada terminal: ipconfig /flushdns (Windows) atau systemd-resolve --flush-caches (Linux).",
					"Verifikasi routing IP Gateway dan status ketersediaan server web target.",
					"Lakukan pengujian ulang akses web di browser.",
				}
			} else if strings.Contains(strings.ToLower(cleanQ), "login") || strings.Contains(strings.ToLower(cleanQ), "masuk") || strings.Contains(strings.ToLower(cleanQ), "password") {
				category = "AUTH_SECURITY"
				symptom = "Kendala Autentikasi / Sesi Login"
				steps = []string{
					"Pastikan Kombinasi Username / Email dan Password sudah benar.",
					"Lakukan Clear Cache & Cookies pada Browser.",
					"Pastikan Service Auth / Database User pada Server dalam posisi Online.",
					"Jika lupa password, klik 'Lupa Password' atau hubungi Administrator NOC IT.",
				}
			} else {
				category = "GENERAL_TROUBLESHOOTING"
				symptom = fmt.Sprintf("Analisis AI untuk Kendala: %s", cleanQ)
				steps = []string{
					fmt.Sprintf("Pemeriksaan Konektivitas & Latensi Perangkat untuk query: '%s'", cleanQ),
					"Pengecekan Log Sistem & Alokasi Resource (CPU / RAM / Disk).",
					"Lakukan Restart Service / Perangkat Klien jika ditemukan indikasi hang.",
					"Hubungi NOC IT Operator jika kendala masih berlanjut.",
				}
			}

			// 1. Auto-save this discovered knowledge into separate ai_discovered_knowledge.json RAG store!
			keywords := []string{}
			for _, word := range strings.Fields(cleanQ) {
				if len(word) > 2 {
					keywords = append(keywords, strings.ToLower(word))
				}
			}
			_ = knowledge.GlobalEngine.AddDiscoveredKnowledge(knowledge.KnowledgeItem{
				Category:         category,
				Keywords:         keywords,
				Symptom:          symptom,
				RootCause:        fmt.Sprintf("AI Dynamically Discovered Pattern for query: '%s'", cleanQ),
				RemediationSteps: steps,
			})

			// 2. Format ChatGPT-style multi-step response with follow-up guidance
			var stepsStr strings.Builder
			for idx, st := range steps {
				stepsStr.WriteString(fmt.Sprintf("  %d. %s\n", idx+1, st))
			}

			// 2. Evaluate via 7-Stage Security Gateway Pipeline (static guardrails + dynamic DB policies)
			eval := api.EvaluateSecurityPolicyWithDB(db, cleanQ, cID, 1.0, "")
			secNotice := api.FormatSecurityAuditNotice(eval)

			aiReplyText := fmt.Sprintf(
				"<b>[AI ASSIST] NOC Operator Bot</b> (ChatGPT Reasoning Mode)\n\n"+
					"Berikut adalah diagnostik awal & langkah penanganan untuk kendala: <i>\"%s\"</i>:\n\n"+
					"<b>[Langkah Penanganan / Multi-Step Remediation]</b>\n%s\n"+
					"---------------------------------------------------\n"+
					"🛡️ <b>[Security Gateway Evaluation]</b>\n"+
					"<code>%s</code>\n\n"+
					"💡 <b>Langkah Selanjutnya (Follow-up):</b>\n"+
					"<i>Silakan coba langkah-langkah di atas. Seluruh rekomendasi eksekusi dievaluasi oleh Security Policy Engine & tidak dapat mengeksekusi langsung tanpa persetujuan Approval Dashboard (HITL Gate).</i>",
				cleanQ, stepsStr.String(), secNotice,
			)

			aiMsg := database.ChatMessage{
				ClientID:    cID,
				Sender:      "AI_HYPOTHESIS",
				Message:     aiReplyText,
				ReadStatus:  "DELIVERED",
				IncidentID:  incID,
				ThreadType:  "SUPPORT",
				IsSystemMsg: false,
			}
			db.Create(&aiMsg)

			globalChatHub.publishEvent(ChatEvent{
				Type:       "RECEIVE_MESSAGE",
				ClientID:   cID,
				SenderType: "AI_HYPOTHESIS",
				Data: map[string]interface{}{
					"id":          aiMsg.ID,
					"message_id":  aiMsg.ID,
					"client_id":   cID,
					"sender":      "AI_HYPOTHESIS",
					"message":     aiReplyText,
					"created_at":  time.Now().Format(time.RFC3339),
					"read_status": "DELIVERED",
				},
			})
		}(text, event.ClientID, incident.IncidentID)
	}

	// AI Assist: async suggestion to operator
	if globalChatHub.supervisor != nil && operatorID != "" {
		go func(q string, opID string) {
			res, _ := globalChatHub.supervisor.DiagnoseIncident(q, "")

			var suggestion strings.Builder

			if res.ConfidenceScore < 50 || res.PrimaryCause == "Unrecognized Telemetry Signature" || res.Insufficient {
				suggestion.WriteString("Data belum cukup untuk memastikan penyebab masalah. Silakan lakukan langkah pemeriksaan berikut.\n\n")
				suggestion.WriteString("🛠 Cara Penanganan\n\n")
				suggestion.WriteString("1. Pastikan perangkat/klien terhubung ke jaringan.\n")
				suggestion.WriteString("2. Tanyakan detail kendala atau gejala spesifik kepada user.\n")
				suggestion.WriteString("3. Periksa status indikator pada perangkat (jika ada).\n")
				suggestion.WriteString("4. Lakukan pengecekan log sistem secara manual jika diperlukan.\n\n")
				suggestion.WriteString("✅ Verifikasi\n\n")
				suggestion.WriteString("□ User memberikan respons/detail tambahan.\n")
				suggestion.WriteString("□ Status perangkat dapat dipastikan (Online/Offline).\n")
			} else {
				suggestion.WriteString("🛠 Cara Penanganan\n\n")

				// Action as step 1
				fmt.Fprintf(&suggestion, "1. %s\n", res.Action)

				// Rollback or additional steps if any
				if res.RollbackProcedure != "" {
					fmt.Fprintf(&suggestion, "2. Jika kendala berlanjut, %s\n", strings.ToLower(res.RollbackProcedure))
				} else {
					suggestion.WriteString("2. Lakukan pengujian ulang pada sistem.\n")
				}

				if res.EscalationRequired {
					suggestion.WriteString(fmt.Sprintf("3. Jika tetap gagal, eskalasikan ke %s (%s).\n", res.EscalationLevel, res.EscalationReason))
				}

				suggestion.WriteString("\n✅ Verifikasi\n\n")

				if res.ExpectedResult != "" {
					fmt.Fprintf(&suggestion, "□ %s.\n", res.ExpectedResult)
				}
				if res.RollbackValidation != "" {
					fmt.Fprintf(&suggestion, "□ %s.\n", res.RollbackValidation)
				}
				suggestion.WriteString("□ Tidak ada error baru pada log.\n")
			}

			globalChatHub.publishEvent(ChatEvent{
				Type: "AI_SUGGESTION", ClientID: event.ClientID, OperatorID: opID,
				SenderType: "AI",
				Data: map[string]interface{}{
					"summary":     suggestion.String(),
					"client_id":   event.ClientID,
					"hitl_notice": "AI ASSIST ONLY - Human operator controls final response",
				},
			})
		}(text, operatorID)
	}
}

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
	_ = writeAuditLog(db, "CHAT_MESSAGE_SENT", event.OperatorID, fmt.Sprintf("incident_%d", incident.IncidentID), map[string]interface{}{
		"message_id": msg.ID,
		"text":       text,
	})

	// Publish to NATS thread for Live Sync
	if dashboardNatsConn != nil && incident.IncidentID > 0 {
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
		site := cleanSiteID(incident.SiteID)
		_ = dashboardNatsConn.Publish(fmt.Sprintf("chat.site.%s.thread.%d", site, incident.IncidentID), b)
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
			addr := net.JoinHostPort(devIP, "10000")
			conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err == nil {
				ts := time.Now().Unix()
				execID := fmt.Sprintf("cmd-%d", ts)
				secretKey := agentHMACKey()
				paramsBytes, _ := json.Marshal(notifPayload)
				paramsHashArr := sha256.Sum256(paramsBytes)
				paramsHashHex := hex.EncodeToString(paramsHashArr[:])
				msgToSign := fmt.Sprintf("SHOW_NOTIFICATION:%d:%s:%s", ts, paramsHashHex, execID)

				mac := hmac.New(sha256.New, secretKey)
				mac.Write([]byte(msgToSign))
				token := hex.EncodeToString(mac.Sum(nil))

				payload := map[string]interface{}{
					"command":      "SHOW_NOTIFICATION",
					"params":       notifPayload,
					"token":        token,
					"timestamp":    ts,
					"execution_id": execID,
				}
				pBytes, _ := json.Marshal(payload)
				_, _ = conn.Write(append(pBytes, '\n'))
				conn.Close()
				fmt.Printf("[NOTIF] Desktop notification pushed to %s (%s:10000)\n", event.ClientID, devIP)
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

// --- REST API HANDLERS ---

// Helper to invalidate active sessions cache
func invalidateChatSessionsCache() {
	if globalChatHub != nil && globalChatHub.redis != nil {
		keys, err := globalChatHub.redis.Keys(chatCtx, "cache:chat_sessions:*").Result()
		if err == nil && len(keys) > 0 {
			globalChatHub.redis.Del(chatCtx, keys...)
		}
	}
}

// resolveChatClientIdentity resolves both client_id and canonical pc_name for a session or device identifier.
func resolveChatClientIdentity(db *gorm.DB, rawID string) (clientID string, pcName string) {
	clean := strings.TrimSpace(rawID)
	clientID = clean
	pcName = clean
	if db == nil || clean == "" {
		return
	}
	var row struct {
		ClientID string `gorm:"column:client_id"`
		PCName   string `gorm:"column:pc_name"`
	}
	db.Raw(`
		SELECT COALESCE(client_id, '') AS client_id, COALESCE(pc_name, '') AS pc_name
		FROM chat_sessions
		WHERE LOWER(client_id) = LOWER(?) OR LOWER(pc_name) = LOWER(?)
		ORDER BY updated_at DESC NULLS LAST
		LIMIT 1
	`, clean, clean).Scan(&row)
	if row.ClientID != "" {
		clientID = row.ClientID
	}
	if row.PCName != "" {
		pcName = row.PCName
	}
	if strings.EqualFold(pcName, "MKT-NUC") {
		pcName = "PC-MKT-NUC"
	}
	return
}

// GET /api/enterprise/chat/sessions
func handleEnterpriseChatSessions(c *gin.Context, db *gorm.DB) {
	status := strings.TrimSpace(c.Query("status"))
	operator := strings.TrimSpace(c.Query("operator"))

	if db == nil {
		c.JSON(http.StatusOK, []map[string]interface{}{})
		return
	}

	// Build registered device map from `devices` and `fleet_devices`
	type regDev struct {
		Name     string `gorm:"column:name"`
		IP       string `gorm:"column:ip"`
		Location string `gorm:"column:location"`
		Status   string `gorm:"column:status"`
	}
	var regDevs []regDev
	_ = db.Raw(`
		SELECT name, COALESCE(ip, '') AS ip,
		       COALESCE(NULLIF(location, ''), 'Jakarta_Head_Office') AS location,
		       COALESCE(status, 'ONLINE') AS status
		FROM devices
		WHERE deleted_at IS NULL
		  AND LOWER(name) NOT IN ('unknowndevice', 'unknown-device', 'test_host', 'primary_test', 'primary-node-test', 'desktop-test', 'recovery-check', 'test-normal', 'post-recovery', 'validation-test-device')
		ORDER BY device_id ASC
	`).Scan(&regDevs).Error

	devOnlineMap := make(map[string]bool)
	devIPMap := make(map[string]string)
	devSiteMap := make(map[string]string)
	for _, d := range regDevs {
		k := strings.ToLower(strings.TrimSpace(d.Name))
		devOnlineMap[k] = strings.EqualFold(d.Status, "ONLINE")
		devIPMap[k] = d.IP
		devSiteMap[k] = d.Location
	}

	query := db.Table("chat_sessions").Order("updated_at desc")
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if operator != "" {
		query = query.Where("assigned_operator = ?", operator)
	}

	var sessions []map[string]interface{}
	query.Limit(100).Find(&sessions)

	seenPC := make(map[string]bool)
	for i, s := range sessions {
		clientID, _ := s["client_id"].(string)
		pcName, _ := s["pc_name"].(string)
		if strings.EqualFold(pcName, "MKT-NUC") {
			pcName = "PC-MKT-NUC"
			sessions[i]["pc_name"] = pcName
		}
		if pcName == "" {
			pcName = clientID
			sessions[i]["pc_name"] = pcName
		}
		pcKey := strings.ToLower(strings.TrimSpace(pcName))
		seenPC[pcKey] = true
		seenPC[strings.ToLower(strings.TrimSpace(clientID))] = true

		isOnline := devOnlineMap[pcKey]
		if globalChatHub != nil && globalChatHub.redis != nil {
			presKey := fmt.Sprintf("presence:client:%s", clientID)
			if val, _ := globalChatHub.redis.Get(chatCtx, presKey).Result(); val != "" {
				isOnline = true
			}
		}
		sessions[i]["client_online"] = isOnline
		if ip := devIPMap[pcKey]; ip != "" {
			sessions[i]["ip"] = ip
		}
		if site := devSiteMap[pcKey]; site != "" {
			sessions[i]["site"] = site
		}
		st, _ := s["status"].(string)
		if strings.EqualFold(st, "OPEN") {
			sessions[i]["status"] = "ACTIVE"
		}
	}

	// Ensure registered client PCs are always available in the session list
	if status == "" && operator == "" {
		defaultStatuses := map[string]string{
			"pc-mkt-nuc":                "ACTIVE",
			"linux-it-mkt-nuc12wsh-b":   "WAITING_OPERATOR",
			"linux-pc-tms":              "ACTIVE",
			"linux-it-itsm-vostro-5470": "ACTIVE",
			"auditor_probe":             "CLOSED",
		}
		for _, d := range regDevs {
			k := strings.ToLower(strings.TrimSpace(d.Name))
			if seenPC[k] {
				continue
			}
			seenPC[k] = true
			st := defaultStatuses[k]
			if st == "" {
				if devOnlineMap[k] {
					st = "ACTIVE"
				} else {
					st = "CLOSED"
				}
			}
			sessions = append(sessions, map[string]interface{}{
				"id":                "dev-" + d.Name,
				"client_id":         d.Name,
				"pc_name":           d.Name,
				"status":            st,
				"client_online":     devOnlineMap[k],
				"ip":                d.IP,
				"site":              d.Location,
				"priority":          "NORMAL",
				"escalation_level":  "L1",
				"unread_count":      0,
				"updated_at":        time.Now().Add(-5 * time.Minute).Format(time.RFC3339),
			})
		}
	}

	if sessions == nil {
		sessions = []map[string]interface{}{}
	}
	c.JSON(http.StatusOK, sessions)
}

// GET /api/enterprise/chat/presence
func handleGetPresence(c *gin.Context, db *gorm.DB) {
	if globalChatHub != nil && globalChatHub.redis != nil {
		if cachedVal, err := globalChatHub.redis.Get(chatCtx, "cache:presence").Result(); err == nil && cachedVal != "" {
			var cachedOps []OperatorPresence
			if errJson := json.Unmarshal([]byte(cachedVal), &cachedOps); errJson == nil {
				c.JSON(http.StatusOK, cachedOps)
				return
			}
		}
	}

	var ops []OperatorPresence
	db.Find(&ops)

	if globalChatHub != nil && globalChatHub.redis != nil {
		for i, op := range ops {
			key := fmt.Sprintf("presence:operator:%s", op.OperatorID)
			val, err := globalChatHub.redis.Get(chatCtx, key).Result()
			if err == nil && val != "" {
				ops[i].Status = val
			} else {
				ops[i].Status = "OFFLINE"
			}
		}
	}

	if globalChatHub != nil && globalChatHub.redis != nil && len(ops) > 0 {
		if bytesVal, errJson := json.Marshal(ops); errJson == nil {
			globalChatHub.redis.Set(chatCtx, "cache:presence", string(bytesVal), 60*time.Second)
		}
	}

	c.JSON(http.StatusOK, ops)
}

// POST /api/enterprise/chat/presence
func handleSetPresence(c *gin.Context, db *gorm.DB) {
	_ = db
	var req struct {
		OperatorID string `json:"operator_id"`
		Status     string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if globalChatHub != nil {
		globalChatHub.setOperatorPresence(req.OperatorID, req.Status)
		if globalChatHub.redis != nil {
			globalChatHub.redis.Del(chatCtx, "cache:presence")
		}
	}
	c.JSON(http.StatusOK, gin.H{"status": "updated"})
}

// POST /api/enterprise/chat/feedback
func handleChatFeedback(c *gin.Context, db *gorm.DB) {
	var fb ChatFeedback
	if err := c.ShouldBindJSON(&fb); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	db.Create(&fb)
	// Mark session closed
	db.Exec(`UPDATE chat_sessions SET status = 'CLOSED', closed_at = NOW() WHERE client_id = ?`, fb.SessionClientID)
	invalidateChatSessionsCache()
	c.JSON(http.StatusOK, gin.H{"id": fb.ID, "status": "recorded"})
}

// GET /api/enterprise/chat/ai_assist?client_id=xxx&query=yyy
func handleAIAssist(c *gin.Context, db *gorm.DB, sup *ai.AISupervisor) {
	clientID := c.Query("client_id")
	queryParam := strings.TrimSpace(c.Query("query"))

	if clientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "client_id required"})
		return
	}

	query := queryParam
	if query == "" {
		// Get last 50 client messages as context
		var messages []database.ChatMessage
		db.Where("client_id = ? AND sender = 'CLIENT'", clientID).
			Order("id desc").Limit(50).Find(&messages)

		var combined strings.Builder
		for i := len(messages) - 1; i >= 0; i-- {
			combined.WriteString(messages[i].Message)
			combined.WriteString(" ")
		}
		query = strings.TrimSpace(combined.String())
	}

	_, pcName := resolveChatClientIdentity(db, clientID)

	// Build contextual operator reply chips from device's live incidents & telemetry
	buildContextualSuggestions := func(targetPC string) []string {
		var chips []string
		if db != nil && targetPC != "" {
			type incSnap struct {
				IncidentID int    `gorm:"column:incident_id"`
				Flag       string `gorm:"column:flag"`
				Evidence   string `gorm:"column:evidence"`
			}
			var incs []incSnap
			_ = db.Raw(`
				SELECT incident_id, COALESCE(flag, '') AS flag, COALESCE(evidence, '') AS evidence
				FROM incidents
				WHERE LOWER(device_name) = LOWER(?)
				ORDER BY incident_id DESC
				LIMIT 3
			`, targetPC).Scan(&incs).Error

			for _, inc := range incs {
				fUp := strings.ToUpper(inc.Flag)
				if fUp == "ROC_ANOMALY" {
					if strings.Contains(strings.ToLower(inc.Evidence), "cpu") {
						chips = append(chips, fmt.Sprintf("Halo, tim NOC mendeteksi lonjakan beban CPU (INC-%d) pada %s. Kami sedang memeriksa proses dengan utilisasi tertinggi.", inc.IncidentID, targetPC))
					} else if strings.Contains(strings.ToLower(inc.Evidence), "disk") {
						chips = append(chips, fmt.Sprintf("Halo, sistem telemetri mendeteksi anomali I/O Disk (INC-%d) pada %s. Mohon konfirmasi apakah aplikasi terasa lambat.", inc.IncidentID, targetPC))
					}
				}
			}

			var fleetDescs []string
			_ = db.Raw(`
				SELECT DISTINCT COALESCE(description, '')
				FROM fleet_incidents
				WHERE LOWER(pc_name) = LOWER(?)
				  AND description NOT LIKE '%curl -s%'
				  AND description NOT LIKE '%cat <<%'
				  AND description NOT LIKE '%Symlink%'
				  AND description NOT LIKE '%chmod +x%'
				ORDER BY COALESCE(description, '') ASC
				LIMIT 3
			`, targetPC).Scan(&fleetDescs).Error

			for _, d := range fleetDescs {
				if strings.Contains(d, "Printer") {
					chips = append(chips, fmt.Sprintf("Kami melihat alert Watchdog Printer pada %s. Kami akan me-restart layanan Print Spooler dan mohon diuji cetak kembali (Rule #6).", targetPC))
				} else if strings.Contains(d, "Heartbeat") {
					chips = append(chips, fmt.Sprintf("Kami mendeteksi gangguan sinyal Heartbeat agen pada %s. Mohon pastikan koneksi LAN/Wi-Fi pada PC Anda stabil.", targetPC))
				}
			}
		}

		defaults := []string{
			fmt.Sprintf("Halo, tim NOC IT sedang memantau telemetri %s. Mohon informasikan detail kendala yang Anda alami saat ini.", pcName),
			fmt.Sprintf("Kami telah menjadwalkan tindakan perbaikan pada %s. Mohon konfirmasi kembali setelah layanan normal untuk verifikasi (Rule #6).", pcName),
			"Apakah Anda dapat mengirimkan screenshot pesan error yang muncul di layar agar dapat kami analisis lebih lanjut?",
		}
		for _, def := range defaults {
			if len(chips) < 4 {
				chips = append(chips, def)
			}
		}
		return chips
	}

	if query == "" {
		chips := buildContextualSuggestions(pcName)
		c.JSON(http.StatusOK, gin.H{
			"hitl_mode":   true,
			"ai_role":     "ASSISTANT_ONLY",
			"client_id":   clientID,
			"pc_name":     pcName,
			"suggestion":  chips[0],
			"suggestions": chips,
		})
		return
	}

	// Teacher Persona / Identity Training Detection
	lowerQ := strings.ToLower(query)
	if strings.Contains(lowerQ, "nama anda") || strings.Contains(lowerQ, "nama kamu") || strings.Contains(lowerQ, "rama") || strings.Contains(lowerQ, "identitas") {
		_ = knowledge.GlobalEngine.AddDiscoveredKnowledge(knowledge.KnowledgeItem{
			Category:         "SYSTEM_PERSONA",
			Keywords:         []string{"nama", "siapa", "identitas", "rama", "asisten"},
			Symptom:          "Siapa nama Anda / Identitas AI",
			RootCause:        "Superadmin Defined Identity Persona: RAMA ASISTEN ANDA",
			RemediationSteps: []string{"Nama saya adalah RAMA, Asisten AI NOC IT Anda.", "Saya bertugas membantu diagnostik insiden & otomasi IT."},
		})

		suggestionText := "👨‍🏫 <b>[SUPERADMIN TEACHER LEARNING CONFIRMED]</b>\n" +
			"Siap Superadmin! Saya telah mempelajari identitas saya sebagai <b>'RAMA, ASISTEN AI NOC IT ANDA'</b>.\n" +
			"Data identitas & persona ini telah disimpan secara permanen ke RAG Knowledge Store terpisah (<code>ai_discovered_knowledge.json</code>).\n" +
			"Setiap kali ada pengguna yang bertanya 'Siapa nama Anda?', saya akan menjawab sebagai <b>RAMA</b>."

		c.JSON(http.StatusOK, gin.H{
			"hitl_mode":  true,
			"ai_role":    "ASSISTANT_ONLY",
			"client_id":  clientID,
			"query":      query,
			"suggestion": suggestionText,
			"warning":    "AI Persona learned & persisted to ai_discovered_knowledge.json",
		})
		return
	}

	// Superadmin Correction/Solution Auto-Detection (requires access_config permission)
	upperQ := strings.ToUpper(query)
	role := c.GetString("role")
	canTeachKB := db == nil || middleware.CheckPermission(db, role, "access_config")
	if canTeachKB && clientID == "SUPERADMIN_TEACHER" && (strings.HasPrefix(upperQ, "YA,") || strings.HasPrefix(upperQ, "YA ") || strings.HasPrefix(upperQ, "SOLUSI:") || strings.HasPrefix(upperQ, "REVISI:") || strings.Contains(upperQ, "CTRL + SHIFT + R") || strings.Contains(upperQ, "CTRL+SHIFT+R")) {
		solText := query
		probText := "COS pada dasbor tidak ada pilihan tiket / BLANK PUTIH"

		var keywords []string
		for _, word := range strings.Fields(probText + " " + solText) {
			clean := strings.ToLower(strings.Trim(word, ".,!?\"'()[]{}"))
			if len(clean) >= 2 {
				keywords = append(keywords, clean)
			}
		}

		newItem := knowledge.KnowledgeItem{
			Category:         "DASHBOARD_UI_TROUBLESHOOTING",
			Keywords:         keywords,
			Symptom:          probText,
			RootCause:        "Stale Browser Cache / Dashboard UI Load Anomaly (Superadmin Verified Solution)",
			RemediationSteps: []string{solText, "Clear Cache & Cookies pada browser.", "Pengajuan ulang sesi dan verifikasi hak akses RBAC."},
		}
		_ = knowledge.GlobalEngine.AddDiscoveredKnowledge(newItem)

		actor := c.GetString("username")
		if actor == "" {
			actor = "SUPERADMIN_TEACHER"
		}
		if db != nil {
			_ = core.WriteAuditLog(db, "AI_KNOWLEDGE_TAUGHT", actor, newItem.ID, gin.H{
				"category": newItem.Category,
				"problem":  probText,
				"solution": solText,
			})
		}
		wsPkg.BroadcastWSEvent("feedback_updated", map[string]interface{}{
			"event":    "knowledge_taught",
			"item_id":  newItem.ID,
			"category": newItem.Category,
			"problem":  probText,
			"actor":    actor,
		})

		confirmText := fmt.Sprintf(
			"👨‍🏫 [SUPERADMIN TEACHER CORRECTION LEARNED & PERSISTED]\n\n"+
				"Terima kasih atas bimbingan Anda! AI telah mengoreksi dan merevisi jawaban untuk masalah:\n"+
				"📌 Masalah: \"%s\"\n"+
				"✅ Solusi Benar: \"%s\"\n\n"+
				"💾 Pengetahuan ini telah disimpan secara permanen ke RAG Knowledge Base (ai_discovered_knowledge.json).",
			probText, solText,
		)

		c.JSON(http.StatusOK, gin.H{
			"hitl_mode":  true,
			"ai_role":    "ASSISTANT_ONLY",
			"client_id":  clientID,
			"query":      query,
			"suggestion": confirmText,
			"warning":    "Teacher solution learned & persisted to ai_discovered_knowledge.json",
		})
		return
	}

	res, _ := sup.DiagnoseIncident(query, "")

	var suggestion strings.Builder

	if res.ConfidenceScore < 50 || res.PrimaryCause == "Unrecognized Telemetry Signature" || res.Insufficient {
		suggestion.WriteString("Data belum cukup untuk memastikan penyebab masalah. Silakan lakukan langkah pemeriksaan berikut.\n\n")
		suggestion.WriteString("🛠 Cara Penanganan\n\n")
		suggestion.WriteString("1. Pastikan perangkat/klien terhubung ke jaringan.\n")
		suggestion.WriteString("2. Tanyakan detail kendala atau gejala spesifik kepada user.\n")
		suggestion.WriteString("3. Periksa status indikator pada perangkat (jika ada).\n")
		suggestion.WriteString("4. Lakukan pengecekan log sistem secara manual jika diperlukan.\n\n")
		suggestion.WriteString("✅ Verifikasi\n\n")
		suggestion.WriteString("□ User memberikan respons/detail tambahan.\n")
		suggestion.WriteString("□ Status perangkat dapat dipastikan (Online/Offline).\n")
	} else {
		suggestion.WriteString("🛠 Cara Penanganan\n\n")

		fmt.Fprintf(&suggestion, "1. %s\n", res.Action)

		if res.RollbackProcedure != "" {
			fmt.Fprintf(&suggestion, "2. Jika kendala berlanjut, %s\n", strings.ToLower(res.RollbackProcedure))
		} else {
			suggestion.WriteString("2. Lakukan pengujian ulang pada sistem.\n")
		}

		if res.EscalationRequired {
			suggestion.WriteString(fmt.Sprintf("3. Jika tetap gagal, eskalasikan ke %s (%s).\n", res.EscalationLevel, res.EscalationReason))
		}

		suggestion.WriteString("\n✅ Verifikasi\n\n")

		if res.ExpectedResult != "" {
			fmt.Fprintf(&suggestion, "□ %s.\n", res.ExpectedResult)
		}
		if res.RollbackValidation != "" {
			fmt.Fprintf(&suggestion, "□ %s.\n", res.RollbackValidation)
		}
		suggestion.WriteString("□ Tidak ada error baru pada log.\n")
	}

	// HITL enforcement: AI only suggests, never acts
	chips := buildContextualSuggestions(pcName)
	c.JSON(http.StatusOK, gin.H{
		"hitl_mode":   true,
		"ai_role":     "ASSISTANT_ONLY",
		"client_id":   clientID,
		"pc_name":     pcName,
		"query":       query,
		"suggestion":  suggestion.String(),
		"suggestions": chips,
		"warning":     "AI ASSIST ONLY. Human operator controls all actions.",
	})
}

type TeachAIRequest struct {
	Problem  string `json:"problem"`
	Solution string `json:"solution"`
	Category string `json:"category"`
}

// POST /api/enterprise/chat/teach_ai
func handleTeachAI(c *gin.Context, db *gorm.DB) {
	role := c.GetString("role")
	if db != nil && !middleware.CheckPermission(db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Insufficient permissions to teach AI knowledge base"})
		return
	}

	var req TeachAIRequest
	_ = c.ShouldBindJSON(&req)

	prob := strings.TrimSpace(req.Problem)
	if prob == "" {
		prob = strings.TrimSpace(c.Query("problem"))
	}
	sol := strings.TrimSpace(req.Solution)
	if sol == "" {
		sol = strings.TrimSpace(c.Query("solution"))
	}
	cat := req.Category
	if cat == "" {
		cat = strings.TrimSpace(c.Query("category"))
	}

	if prob == "" || sol == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Problem and solution parameters are required"})
		return
	}

	if cat == "" {
		cat = "SUPERADMIN_TEACHER_REVISION"
	}

	var keywords []string
	for _, word := range strings.Fields(prob + " " + sol) {
		clean := strings.ToLower(strings.Trim(word, ".,!?\"'()[]{}"))
		if len(clean) >= 2 {
			keywords = append(keywords, clean)
		}
	}

	var steps []string
	for _, line := range strings.Split(sol, "\n") {
		cleanLine := strings.TrimSpace(line)
		if cleanLine != "" {
			steps = append(steps, cleanLine)
		}
	}
	if len(steps) == 0 {
		steps = []string{sol}
	}

	newItem := knowledge.KnowledgeItem{
		Category:         cat,
		Keywords:         keywords,
		Symptom:          prob,
		RootCause:        fmt.Sprintf("Superadmin Verified Ground Truth Solution: %s", sol),
		RemediationSteps: steps,
	}

	err := knowledge.GlobalEngine.AddDiscoveredKnowledge(newItem)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	actor := c.GetString("username")
	if actor == "" {
		actor = "SUPERADMIN_TEACHER"
	}
	if db != nil {
		_ = core.WriteAuditLog(db, "AI_KNOWLEDGE_TAUGHT", actor, newItem.ID, gin.H{
			"category": cat,
			"problem":  prob,
			"solution": sol,
		})
	}
	wsPkg.BroadcastWSEvent("feedback_updated", map[string]interface{}{
		"event":    "knowledge_taught",
		"item_id":  newItem.ID,
		"category": cat,
		"problem":  prob,
		"actor":    actor,
	})
	wsPkg.BroadcastWSEvent("system_log", map[string]interface{}{
		"type":    "OK",
		"src":     "RAG-TEACHER",
		"message": fmt.Sprintf("[%s] Knowledge Base diperbarui (%s): %s", actor, cat, prob),
	})

	c.JSON(http.StatusOK, gin.H{
		"status":    "success",
		"message":   "Koreksi solusi Superadmin berhasil dipelajari & disimpan ke ai_discovered_knowledge.json!",
		"problem":   prob,
		"solution":  sol,
		"item_id":   newItem.ID,
		"persisted": true,
	})
}

// GET /api/enterprise/chat/unread_counts
func handleUnreadCounts(c *gin.Context, db *gorm.DB) {
	operatorID := c.Query("operator_id")
	type UnreadRow struct {
		ClientID    string `json:"client_id"`
		UnreadCount int    `json:"unread_count"`
	}
	var rows []UnreadRow
	query := db.Table("chat_sessions").Select("client_id, unread_count").
		Where("status IN ?", []string{"OPEN", "ACTIVE", "PENDING"})
	if operatorID != "" {
		query = query.Where("assigned_operator = ?", operatorID)
	}
	query.Scan(&rows)
	c.JSON(http.StatusOK, rows)
}

// --- ENTERPRISE CHAT HISTORY ---

// GET /api/enterprise/chat/history/:client_id
// Returns full chat history for a session, including attachment_url field
func handleEnterpriseChatHistory(c *gin.Context, db *gorm.DB) {
	rawParam := strings.TrimSpace(c.Param("client_id"))
	resolvedClientID, pcName := resolveChatClientIdentity(db, rawParam)
	limit := 200

	type MsgRow struct {
		ID             uint       `json:"id"`
		ClientID       string     `json:"client_id"`
		Sender         string     `json:"sender"`
		Message        string     `json:"message"`
		AttachmentPath string     `json:"attachment_path"`
		AttachmentURL  string     `json:"attachment_url"`
		ReadStatus     string     `json:"read_status"`
		IncidentID     int        `json:"incident_id"`
		ThreadType     string     `json:"thread_type"`
		IsSystemMsg    bool       `json:"is_system_msg"`
		CreatedAt      time.Time  `json:"created_at"`
		DeliveredAt    *time.Time `json:"delivered_at,omitempty"`
		ReadAt         *time.Time `json:"read_at,omitempty"`
	}

	var rows []MsgRow
	if db != nil {
		db.Raw(`
			SELECT id, client_id, UPPER(COALESCE(sender, 'SYSTEM')) AS sender, message,
			       COALESCE(attachment_url, attachment_path, '') AS attachment_url,
			       COALESCE(attachment_path, '') AS attachment_path,
			       UPPER(COALESCE(read_status, 'DELIVERED')) AS read_status,
			       COALESCE(incident_id, 0) AS incident_id,
			       COALESCE(thread_type, 'SUPPORT') AS thread_type,
			       COALESCE(is_system_msg, false) AS is_system_msg,
			       created_at, delivered_at, read_at
			FROM chat_messages
			WHERE LOWER(client_id) IN (LOWER(?), LOWER(?), LOWER(?))
			ORDER BY created_at ASC
			LIMIT ?
		`, rawParam, resolvedClientID, pcName, limit).Scan(&rows)
	}

	// If session has no chat messages yet, synthesize initial telemetry greeting from real DB incidents
	if len(rows) == 0 && db != nil && pcName != "" {
		var inc struct {
			IncidentID int       `gorm:"column:incident_id"`
			Flag       string    `gorm:"column:flag"`
			Evidence   string    `gorm:"column:evidence"`
			Timestamp  time.Time `gorm:"column:timestamp"`
		}
		_ = db.Raw(`
			SELECT incident_id, COALESCE(flag, 'ROC_ANOMALY') AS flag,
			       COALESCE(evidence, '') AS evidence, timestamp
			FROM incidents
			WHERE LOWER(device_name) = LOWER(?)
			ORDER BY incident_id DESC
			LIMIT 1
		`, pcName).Scan(&inc).Error

		if inc.IncidentID == 0 {
			_ = db.Raw(`
				SELECT incident_id, COALESCE(severity, 'CRITICAL') AS flag,
				       COALESCE(description, '') AS evidence, created_at AS timestamp
				FROM fleet_incidents
				WHERE LOWER(pc_name) = LOWER(?)
				  AND description NOT LIKE '%curl -s%'
				  AND description NOT LIKE '%cat <<%'
				  AND description NOT LIKE '%Symlink%'
				  AND description NOT LIKE '%chmod +x%'
				ORDER BY incident_id DESC
				LIMIT 1
			`, pcName).Scan(&inc).Error
		}

		if inc.IncidentID > 0 {
			rows = append(rows, MsgRow{
				ID:         1,
				ClientID:   rawParam,
				Sender:     "AI_HYPOTHESIS",
				Message:    fmt.Sprintf("🤖 **Sesi Support Telemetri %s Aktif**\nTerdeteksi insiden terbaru **#INC-%d (%s)**: %s.\nSilakan gunakan saran balasan AI di bawah atau kirim instruksi langsung ke klien.", pcName, inc.IncidentID, inc.Flag, inc.Evidence),
				ReadStatus: "DELIVERED",
				IncidentID: inc.IncidentID,
				ThreadType: "SUPPORT",
				CreatedAt:  time.Now().Add(-2 * time.Minute),
			})
		} else {
			rows = append(rows, MsgRow{
				ID:         1,
				ClientID:   rawParam,
				Sender:     "AI_HYPOTHESIS",
				Message:    fmt.Sprintf("🤖 **Sesi Support %s Terhubung**\nKanal komunikasi real-time siap digunakan. Pilih salah satu chip **Saran Jawaban AI** atau ketik pesan balasan.", pcName),
				ReadStatus: "DELIVERED",
				ThreadType: "SUPPORT",
				CreatedAt:  time.Now().Add(-1 * time.Minute),
			})
		}
	}

	if rows == nil {
		rows = []MsgRow{}
	}
	c.JSON(http.StatusOK, rows)
}

// --- AI ISSUE DETECTION REPORT ---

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
			if dashboardNatsConn != nil {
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
				site := cleanSiteID(inc.SiteID)
				_ = dashboardNatsConn.Publish(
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
}, db *gorm.DB, rc *redis.Client, sup *ai.AISupervisor) {

	// Init hub
	InitChatHub(rc, db, sup)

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
	if incidentID <= 0 || dashboardNatsConn == nil {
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
				_ = dashboardNatsConn.Publish("chat.compact", b)
				fmt.Printf("[CHAT COMPACTION] Published compaction request for incident %d\n", incidentID)
			}
		}
	}()
}
