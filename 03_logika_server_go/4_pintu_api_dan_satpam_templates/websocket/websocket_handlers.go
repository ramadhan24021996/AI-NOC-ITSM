package websocket

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func (h *Handler) WSOperatorChat(c *gin.Context) {
	conn, err := Upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		fmt.Printf("[WS ERROR] Failed to upgrade Operator Chat WebSocket: %v\n", err)
		return
	}
	client := &wsClient{conn: conn}
	conn.SetReadLimit(maxMessageSize)
	conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	wsClientsMu.Lock()
	wsClients[client] = true
	wsClientsMu.Unlock()

	welcome := map[string]interface{}{
		"event": "chat_welcome",
		"data":  map[string]interface{}{"role": "operator", "status": "CONNECTED"},
	}
	if b, jerr := json.Marshal(welcome); jerr == nil {
		client.mu.Lock()
		conn.SetWriteDeadline(time.Now().Add(writeWait))
		_ = conn.WriteMessage(websocket.TextMessage, b)
		client.mu.Unlock()
	}

	pingDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				client.mu.Lock()
				conn.SetWriteDeadline(time.Now().Add(writeWait))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					client.mu.Unlock()
					return
				}
				client.mu.Unlock()
			case <-pingDone:
				return
			}
		}
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
	close(pingDone)
	removeClient(client)
}

func (h *Handler) WSClientChat(c *gin.Context) {
	conn, err := Upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		fmt.Printf("[WS ERROR] Failed to upgrade Client Chat WebSocket: %v\n", err)
		return
	}
	client := &wsClient{conn: conn}
	conn.SetReadLimit(maxMessageSize)
	conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	wsClientsMu.Lock()
	wsClients[client] = true
	wsClientsMu.Unlock()

	welcome := map[string]interface{}{
		"event": "chat_welcome",
		"data":  map[string]interface{}{"role": "client", "status": "CONNECTED"},
	}
	if b, jerr := json.Marshal(welcome); jerr == nil {
		client.mu.Lock()
		conn.SetWriteDeadline(time.Now().Add(writeWait))
		_ = conn.WriteMessage(websocket.TextMessage, b)
		client.mu.Unlock()
	}

	pingDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				client.mu.Lock()
				conn.SetWriteDeadline(time.Now().Add(writeWait))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					client.mu.Unlock()
					return
				}
				client.mu.Unlock()
			case <-pingDone:
				return
			}
		}
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
	close(pingDone)
	removeClient(client)
}

func (h *Handler) WSLogs(c *gin.Context) {
	conn, err := Upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		fmt.Printf("[WS ERROR] Failed to upgrade WebSocket: %v\n", err)
		return
	}

	client := &wsClient{conn: conn}

	// Configure connection limits and handlers BEFORE writing anything.
	conn.SetReadLimit(maxMessageSize)
	conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		// Each Pong from the client resets the read deadline, keeping the
		// connection alive as long as the client is responsive.
		conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	// Register client BEFORE spawning goroutines so BroadcastWSEvent can
	// reach this connection immediately.
	wsClientsMu.Lock()
	wsClients[client] = true
	wsClientsMu.Unlock()

	// ── Send initial welcome (protected by write mutex) ────────────────────
	welcome := map[string]interface{}{
		"event": "system_log",
		"data": map[string]interface{}{
			"message":   "WebSocket log stream connected successfully (Go Backend)",
			"type":      "ok",
			"timestamp": time.Now().Format("2006-01-02 15:04:05"),
		},
	}
	if welcomeBytes, jerr := json.Marshal(welcome); jerr == nil {
		client.mu.Lock()
		conn.SetWriteDeadline(time.Now().Add(writeWait))
		_ = conn.WriteMessage(websocket.TextMessage, welcomeBytes)
		client.mu.Unlock()
	}

	// ── Replay missed events from buffer (protected by write mutex) ──────────
	eventBufferMu.Lock()
	bufferedEvents := make([]map[string]interface{}, len(eventBuffer))
	copy(bufferedEvents, eventBuffer)
	eventBufferMu.Unlock()

	for _, p := range bufferedEvents {
		pBytes, jerr := json.Marshal(p)
		if jerr != nil {
			continue
		}
		client.mu.Lock()
		conn.SetWriteDeadline(time.Now().Add(writeWait))
		_ = conn.WriteMessage(websocket.TextMessage, pBytes)
		client.mu.Unlock()
	}

	// ── Ping goroutine ───────────────────────────────────────────────────────
	// Sends a Ping frame every pingPeriod. If the client does not send back a
	// Pong within pongWait, SetReadDeadline causes ReadMessage to return an
	// error, which exits the read loop below and triggers cleanup.
	pingDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				client.mu.Lock()
				conn.SetWriteDeadline(time.Now().Add(writeWait))
				pingErr := conn.WriteMessage(websocket.PingMessage, nil)
				client.mu.Unlock()
				if pingErr != nil {
					// Write failed; connection is gone. Read loop will also
					// detect this and handle cleanup.
					return
				}
			case <-pingDone:
				return
			}
		}
	}()

	// ── Read loop (blocking) ─────────────────────────────────────────────────
	// Exits on any read error: normal close, peer reset, or read deadline
	// exceeded (i.e., Pong not received within pongWait).
	for {
		if _, _, readErr := conn.ReadMessage(); readErr != nil {
			break
		}
	}

	// Signal ping goroutine to stop, then clean up.
	close(pingDone)
	removeClient(client)
}
