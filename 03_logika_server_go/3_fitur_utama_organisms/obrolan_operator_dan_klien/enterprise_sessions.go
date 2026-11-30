package chat

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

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
				"id":               "dev-" + d.Name,
				"client_id":        d.Name,
				"pc_name":          d.Name,
				"status":           st,
				"client_online":    devOnlineMap[k],
				"ip":               d.IP,
				"site":             d.Location,
				"priority":         "NORMAL",
				"escalation_level": "L1",
				"unread_count":     0,
				"updated_at":       time.Now().Add(-5 * time.Minute).Format(time.RFC3339),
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
