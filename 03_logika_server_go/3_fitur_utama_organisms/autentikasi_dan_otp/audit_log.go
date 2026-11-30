package auth

import (
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net/http"
	"strings"
	"time"
)

type AuditLogEntry struct {
	LogID     int       `gorm:"column:log_id;primaryKey;autoIncrement" json:"log_id"`
	Username  string    `gorm:"column:username" json:"username"`
	Action    string    `gorm:"column:action" json:"action"`
	Target    string    `gorm:"column:target" json:"target"`
	Details   string    `gorm:"column:details" json:"details"`
	IPAddress string    `gorm:"column:ip_address" json:"ip_address"`
	CreatedAt time.Time `gorm:"column:created_at" json:"created_at"`
}

func (h *Handler) LogAudit(username, action, target, details, ipAddress string) {
	if h.db == nil {
		return
	}
	logEntry := map[string]interface{}{
		"username":   username,
		"action":     action,
		"target":     target,
		"details":    details,
		"ip_address": ipAddress,
	}
	h.db.Table("rbac_audit_logs").Create(&logEntry)
}

func currentUserAndRole(c *gin.Context) (string, string) {
	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	roleVal, _ := c.Get("role")
	role, _ := roleVal.(string)
	return strings.TrimSpace(currentUser), strings.ToLower(strings.TrimSpace(role))
}

func (h *Handler) GetAuditLogs(c *gin.Context) {
	currentUser, role := currentUserAndRole(c)
	allowed := currentUser != "" && isAdminRole(role)
	if !allowed && currentUser != "" && h.db != nil {
		allowed = middleware.CheckPermission(h.db, role, "view_audit")
	}
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators or auditors can view RBAC audit logs"})
		return
	}

	logs := make([]AuditLogEntry, 0)
	if h.db != nil {
		if err := h.db.Table("rbac_audit_logs").Order("created_at DESC, log_id DESC").Limit(100).Find(&logs).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, logs)
}

func (h *Handler) WriteAuditLog(c *gin.Context) {
	currentUser, _, ok := requireAdminRole(c, "Only administrators can write audit logs")
	if !ok {
		return
	}

	var req struct {
		Action  string `json:"action"`
		Target  string `json:"target"`
		Details string `json:"details"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	req.Action = strings.TrimSpace(req.Action)
	req.Target = strings.TrimSpace(req.Target)
	if req.Action == "" || req.Target == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "action and target are required"})
		return
	}

	h.LogAudit(currentUser, req.Action, req.Target, req.Details, c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true})
}
