package incident

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"gorm.io/gorm"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func isValidSecurityRuleName(name string) bool {
	if len(name) < 2 || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isUpper := c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if !isUpper && !isDigit && c != '_' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

func recordSecurityPolicyAudit(db *gorm.DB, actionType, actor, target string, payload interface{}, ipAddr string) {
	if db == nil {
		return
	}
	_ = core.WriteAuditLog(db, actionType, actor, target, payload)
	detailsBytes, _ := json.Marshal(payload)
	detailsStr := string(detailsBytes)
	if len(detailsStr) > 512 {
		detailsStr = detailsStr[:512]
	}
	_ = db.Exec(
		`INSERT INTO rbac_audit_logs (username, action, target, details, ip_address, created_at) VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		actor, actionType, target, detailsStr, strings.TrimSpace(ipAddr),
	)
}

func (h *Handler) GetSecurityPolicies(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "view_audit", "access_config") {
		return
	}
	type PolicyRow struct {
		ID            uint      `json:"id" gorm:"column:id"`
		RuleName      string    `json:"rule_name" gorm:"column:rule_name"`
		MinConfidence float64   `json:"min_confidence" gorm:"column:min_confidence"`
		ActionAllowed string    `json:"action_allowed" gorm:"column:action_allowed"`
		UpdatedAt     time.Time `json:"updated_at" gorm:"column:updated_at"`
	}
	if h.db == nil {
		c.JSON(http.StatusOK, []PolicyRow{})
		return
	}

	var rows []PolicyRow
	err := h.db.Raw(`
		SELECT id, rule_name, min_confidence as min_confidence, action_allowed, updated_at
		FROM security_policy_rules
		ORDER BY id ASC
	`).Scan(&rows).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Failed to load security policy rules"})
		return
	}
	if rows == nil {
		rows = []PolicyRow{}
	}
	c.JSON(http.StatusOK, rows)
}

func (h *Handler) SaveSecurityPolicy(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_config", "access_governance") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}

	currentUser := strings.TrimSpace(c.GetString("user"))
	if currentUser == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"status": "error", "message": "Authenticated user context required"})
		return
	}

	var body struct {
		RuleName      string  `json:"rule_name"`
		MinConfidence float64 `json:"min_confidence"`
		ActionAllowed string  `json:"action_allowed"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}

	body.RuleName = strings.ToUpper(strings.TrimSpace(body.RuleName))
	if !isValidSecurityRuleName(body.RuleName) {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "rule_name must be 2-64 chars using A-Z, 0-9, '_', '-', or '.'",
		})
		return
	}

	if math.IsNaN(body.MinConfidence) || math.IsInf(body.MinConfidence, 0) {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "min_confidence must be a finite number"})
		return
	}
	if body.MinConfidence > 1.0 {
		body.MinConfidence = body.MinConfidence / 100.0
	}
	if body.MinConfidence < 0.0 || body.MinConfidence > 1.0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "min_confidence must be between 0.0 and 1.0 (or 0 and 100%)"})
		return
	}
	body.MinConfidence = math.Round(body.MinConfidence*100) / 100

	body.ActionAllowed = strings.ToUpper(strings.TrimSpace(body.ActionAllowed))
	if body.ActionAllowed == "" || body.ActionAllowed == "ALLOW" {
		body.ActionAllowed = "AUTO_EXECUTE"
	}
	switch body.ActionAllowed {
	case "AUTO_EXECUTE", "REQUIRE_APPROVAL", "BLOCK":
	default:
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "action_allowed must be AUTO_EXECUTE, REQUIRE_APPROVAL, or BLOCK"})
		return
	}

	err := h.db.Exec(`
		INSERT INTO security_policy_rules (rule_name, min_confidence, action_allowed, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT (rule_name) DO UPDATE
		SET min_confidence = EXCLUDED.min_confidence,
		    action_allowed = EXCLUDED.action_allowed,
		    updated_at = CURRENT_TIMESTAMP
	`, body.RuleName, body.MinConfidence, body.ActionAllowed).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	recordSecurityPolicyAudit(h.db, "SECURITY_POLICY_UPDATE", currentUser, body.RuleName, body, c.ClientIP())

	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Policy updated successfully"})
}

func (h *Handler) DeleteSecurityPolicy(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_config", "access_governance") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}

	currentUser := strings.TrimSpace(c.GetString("user"))
	if currentUser == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"status": "error", "message": "Authenticated user context required"})
		return
	}

	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid policy rule ID"})
		return
	}

	var ruleName string
	_ = h.db.Raw(`SELECT rule_name FROM security_policy_rules WHERE id = ?`, id).Scan(&ruleName).Error
	res := h.db.Exec(`DELETE FROM security_policy_rules WHERE id = ?`, id)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": res.Error.Error()})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": "Security policy rule not found"})
		return
	}

	recordSecurityPolicyAudit(h.db, "SECURITY_POLICY_DELETE", currentUser, ruleName, gin.H{"id": id, "rule_name": ruleName}, c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Policy deleted successfully"})
}
