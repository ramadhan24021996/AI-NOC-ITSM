package incident

import (
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
)

func (h *Handler) GetAiConstraints(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "view_audit", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusOK, map[string]string{})
		return
	}

	type ConstraintRow struct {
		Key         string `json:"key" gorm:"column:constraint_key"`
		Value       string `json:"value" gorm:"column:constraint_value"`
		Description string `json:"description" gorm:"column:description"`
	}
	var rows []ConstraintRow
	err := h.db.Raw(`SELECT constraint_key, constraint_value, description FROM ai_execution_constraints ORDER BY id ASC`).Scan(&rows).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Failed to load AI execution constraints"})
		return
	}
	result := make(map[string]string, len(rows))
	for _, r := range rows {
		result[r.Key] = r.Value
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) SaveAiConstraints(c *gin.Context) {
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

	var body map[string]string
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	if len(body) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "No constraints provided"})
		return
	}

	// Validate allowed keys and value bounds
	validated := make(map[string]string, len(body))
	for k, rawVal := range body {
		val := strings.TrimSpace(rawVal)
		switch k {
		case "min_confidence":
			v, err := strconv.Atoi(val)
			if err != nil || v < 0 || v > 100 {
				c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "min_confidence must be an integer between 0 and 100"})
				return
			}
			validated[k] = strconv.Itoa(v)
		case "max_retry":
			v, err := strconv.Atoi(val)
			if err != nil || v < 1 || v > 20 {
				c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "max_retry must be an integer between 1 and 20"})
				return
			}
			validated[k] = strconv.Itoa(v)
		case "max_auto_severity":
			upper := strings.ToUpper(val)
			switch upper {
			case "INFO", "LOW", "WARNING", "MEDIUM", "HIGH", "CRITICAL":
				validated[k] = upper
			default:
				c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "max_auto_severity must be one of INFO, LOW, WARNING, MEDIUM, HIGH, CRITICAL"})
				return
			}
		case "required_freshness_sec":
			v, err := strconv.Atoi(val)
			if err != nil || v < 1 || v > 86400 {
				c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "required_freshness_sec must be between 1 and 86400"})
				return
			}
			validated[k] = strconv.Itoa(v)
		case "verification_timeout_sec":
			v, err := strconv.Atoi(val)
			if err != nil || v < 5 || v > 86400 {
				c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "verification_timeout_sec must be between 5 and 86400"})
				return
			}
			validated[k] = strconv.Itoa(v)
		case "min_evidence_count":
			v, err := strconv.Atoi(val)
			if err != nil || v < 1 || v > 100 {
				c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "min_evidence_count must be between 1 and 100"})
				return
			}
			validated[k] = strconv.Itoa(v)
		default:
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": fmt.Sprintf("Unknown AI constraint key: %s", k)})
			return
		}
	}

	err := h.db.Transaction(func(tx *gorm.DB) error {
		for k, v := range validated {
			if err := tx.Exec(`
				INSERT INTO ai_execution_constraints (constraint_key, constraint_value, updated_at, updated_by)
				VALUES (?, ?, CURRENT_TIMESTAMP, ?)
				ON CONFLICT (constraint_key) DO UPDATE
				SET constraint_value = EXCLUDED.constraint_value,
				    updated_at = CURRENT_TIMESTAMP,
				    updated_by = EXCLUDED.updated_by
			`, k, v, currentUser).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	recordSecurityPolicyAudit(h.db, "AI_CONSTRAINTS_UPDATE", currentUser, "ai_execution_constraints", validated, c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "AI constraints saved successfully"})
}

// normalizeRecoveryMode maps UI/legacy recovery mode aliases to canonical ExecutionMode names.
func normalizeRecoveryMode(raw string) (string, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "ADVISORY":
		return "Advisory", true
	case "HITL", "SEMI-AUTO", "SEMI_AUTO":
		return "HITL", true
	case "AUTONOMOUS", "FULL-AUTO", "FULL_AUTO":
		return "Autonomous", true
	default:
		return "", false
	}
}

func invalidateGovernanceMetricsCache(ctx context.Context, rdb *redis.Client) {
	if rdb != nil {
		_ = rdb.Del(ctx, "cache:governance_metrics").Err()
	}
}
