package chat

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"
	"gorm.io/gorm"

	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/ai"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
)

// LegacyEventPublisher forwards legacy dashboard chat events into server_ws.
type LegacyEventPublisher func(eventType, clientID, sender string, data interface{})

// Handler serves REST, WebSocket, and AI-assisted enterprise chat endpoints.
type Handler struct {
	db            *gorm.DB
	rdb           *redis.Client
	natsConn      *nats.Conn
	supervisor    *ai.AISupervisor
	publishLegacy LegacyEventPublisher
}

// NewHandler creates a unified chat Handler with live Redis, NATS, and AI Supervisor wiring.
func NewHandler(db *gorm.DB, rdb *redis.Client, nc *nats.Conn, sup *ai.AISupervisor, pub LegacyEventPublisher) *Handler {
	return &Handler{
		db:            db,
		rdb:           rdb,
		natsConn:      nc,
		supervisor:    sup,
		publishLegacy: pub,
	}
}

// RegisterRoutes mounts REST and Enterprise WebSocket chat routes on the Gin engine.
func (h *Handler) RegisterRoutes(r *gin.Engine) {
	r.POST("/api/ai_command", h.AICommand)
	r.GET("/api/dashboard_chat/device_context/:client_id", h.GetChatDeviceContext)
	r.POST("/api/offline/diagnose", h.OfflineDiagnose)
	r.POST("/api/dashboard_chat/send", h.SendChatMessage)
	r.GET("/api/dashboard_chat/suggest", h.ChatSuggest)
	r.POST("/api/dashboard_chat/sessions/:client_id/status", h.UpdateChatSessionStatus)

	r.GET("/api/dashboard_chat/sessions", h.GetLegacyChatSessions)
	r.POST("/api/dashboard_chat/sessions/status/:client_id", h.UpdateLegacySessionStatus)
	r.GET("/api/dashboard_chat/history/:client_id", h.GetLegacyChatHistory)

	RegisterChatEngineRoutes(r, h.db, h.rdb, h.natsConn, h.supervisor)
}

// GetLegacyChatSessions retrieves all active chat sessions sorted by recent activity.
func (h *Handler) GetLegacyChatSessions(c *gin.Context) {
	var sessions []database.ChatSession
	if h.db != nil {
		h.db.Order("updated_at desc").Find(&sessions)
	}
	c.JSON(http.StatusOK, sessions)
}

// UpdateLegacySessionStatus updates session state and broadcasts operator status.
func (h *Handler) UpdateLegacySessionStatus(c *gin.Context) {
	clientID := c.Param("client_id")
	var req struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.db != nil {
		if err := h.db.Model(&database.ChatSession{}).Where("client_id = ?", clientID).Update("status", req.Status).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	if h.publishLegacy != nil {
		h.publishLegacy("operator_status", clientID, "SYSTEM", map[string]interface{}{"status": req.Status})
	}
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS"})
}

// GetLegacyChatHistory retrieves full message history for a given client agent.
func (h *Handler) GetLegacyChatHistory(c *gin.Context) {
	clientID := c.Param("client_id")
	var messages []database.ChatMessage
	if h.db != nil {
		h.db.Where("client_id = ?", clientID).Order("id asc").Find(&messages)
	}
	c.JSON(http.StatusOK, messages)
}
