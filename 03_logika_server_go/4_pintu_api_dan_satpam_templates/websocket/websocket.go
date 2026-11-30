package websocket

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

// CheckSameOrigin enforces strict host:port origin validation (P1-3 CSWSH hardening).
// Rejects cross-port origins on the same host (no port-stripping bypass) and rejects
// empty Origin when browser Sec-Fetch-* headers are present.
func CheckSameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// Reject browser requests missing Origin; allow non-browser clients (still auth-gated)
		if r.Header.Get("Sec-Fetch-Mode") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			return false
		}
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u == nil || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	// Strict host:port match (prevents cross-port CSWSH)
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if allowed := strings.TrimSpace(os.Getenv("ALLOWED_ORIGIN")); allowed != "" {
		for _, item := range strings.Split(allowed, ",") {
			if strings.EqualFold(origin, strings.TrimSpace(item)) {
				return true
			}
		}
	}
	return false
}

// WebSocket upgrader. Token is carried in Sec-WebSocket-Protocol: "bearer, <jwt>" (see middleware).
var Upgrader = websocket.Upgrader{
	CheckOrigin:  CheckSameOrigin,
	Subprotocols: []string{"bearer"},
}

type wsClient struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

// WebSocket client registry
var (
	wsClients   = make(map[*wsClient]bool)
	wsClientsMu sync.Mutex
)

// In-memory logs buffer
var (
	internalLogs   = []map[string]interface{}{}
	internalLogsMu sync.Mutex
)

// Replay buffer for missed WebSocket events
var (
	eventBuffer   = []map[string]interface{}{}
	eventBufferMu sync.Mutex
)

const (
	// writeWait is the maximum time allowed to write a single message.
	writeWait = 10 * time.Second
	// pongWait is the maximum time to wait for a Pong reply after sending Ping.
	// The read deadline is reset to this value on every Pong received.
	pongWait = 60 * time.Second
	// pingPeriod controls how often the server sends Ping frames.
	// Must be strictly less than pongWait.
	pingPeriod = (pongWait * 9) / 10
	// maxMessageSize caps the size of messages sent by the client.
	maxMessageSize = 4096
)

func removeClient(client *wsClient) {
	wsClientsMu.Lock()
	if _, ok := wsClients[client]; ok {
		delete(wsClients, client)
		client.conn.Close()
	}
	wsClientsMu.Unlock()
}

func GetClientCount() int {
	wsClientsMu.Lock()
	defer wsClientsMu.Unlock()
	return len(wsClients)
}

func GetInternalLogs() []map[string]interface{} {
	internalLogsMu.Lock()
	defer internalLogsMu.Unlock()
	// Return a copy to avoid concurrency issues
	cpy := make([]map[string]interface{}, len(internalLogs))
	copy(cpy, internalLogs)
	return cpy
}

func AddInternalLog(logType, category, message string) {
	internalLogsMu.Lock()
	defer internalLogsMu.Unlock()

	logEntry := map[string]interface{}{
		"timestamp": time.Now().Format("2006-01-02 15:04:05"),
		"type":      logType,
		"category":  category,
		"message":   message,
	}

	internalLogs = append([]map[string]interface{}{logEntry}, internalLogs...)
	if len(internalLogs) > 2000 {
		internalLogs = internalLogs[:2000]
	}

	// Broadcast to all WS clients
	BroadcastWSEvent("system_log", map[string]interface{}{
		"message":   message,
		"type":      strings.ToLower(logType),
		"timestamp": logEntry["timestamp"],
		"category":  category,
	})
}

func BroadcastWSEvent(event string, data interface{}) {
	payload := map[string]interface{}{
		"event":     event,
		"data":      data,
		"timestamp": time.Now().UnixMilli(),
	}

	eventBufferMu.Lock()
	eventBuffer = append(eventBuffer, payload)
	if len(eventBuffer) > 100 {
		eventBuffer = eventBuffer[1:]
	}
	eventBufferMu.Unlock()

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return
	}

	wsClientsMu.Lock()
	clients := make([]*wsClient, 0, len(wsClients))
	for client := range wsClients {
		clients = append(clients, client)
	}
	wsClientsMu.Unlock()

	for _, client := range clients {
		client.mu.Lock()
		client.conn.SetWriteDeadline(time.Now().Add(writeWait))
		err := client.conn.WriteMessage(websocket.TextMessage, payloadBytes)
		client.mu.Unlock()
		if err != nil {
			removeClient(client)
		}
	}
}

// WS Handler
type Handler struct {
	db *gorm.DB
}

func NewHandler(db *gorm.DB) *Handler {
	return &Handler{db: db}
}

func (h *Handler) RegisterRoutes(r *gin.Engine) {
	r.GET("/ws/logs", h.WSLogs)
	r.GET("/api/server/logs", h.GetServerLogs)
}
