package chat

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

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

	conn, err := chatUpgrader.Upgrade(c.Writer, c.Request, nil)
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

	conn, err := chatUpgrader.Upgrade(c.Writer, c.Request, nil)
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
