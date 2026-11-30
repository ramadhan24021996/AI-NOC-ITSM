package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"gorm.io/gorm"
	"net/http"
	"strings"
)

func (h *Handler) GetRecoveryMode(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "view_audit", "access_config") {
		return
	}
	var configData string
	var err error
	var maxRetry, cooldown int
	if h.db != nil {
		err = h.db.Raw(`SELECT config_data FROM config_versions WHERE is_active = true ORDER BY version_number DESC LIMIT 1`).Scan(&configData).Error
		h.db.Raw(`SELECT max_retry_attempts, cooldown_period_sec FROM recovery_mode_policy LIMIT 1`).Row().Scan(&maxRetry, &cooldown)
	} else {
		err = fmt.Errorf("db connection is nil")
	}

	if maxRetry == 0 {
		maxRetry = 3
	}
	if cooldown == 0 {
		cooldown = 300
	}

	if err != nil || configData == "" {
		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "recovery_mode": "Advisory", "consensus_pattern": "WEIGHTED CONFIDENCE", "max_retry_attempts": maxRetry, "cooldown_period_sec": cooldown})
		return
	}

	var parsed map[string]interface{}
	if errJson := json.Unmarshal([]byte(configData), &parsed); errJson == nil {
		rawMode, _ := parsed["recovery_mode"].(string)
		mode, ok := normalizeRecoveryMode(rawMode)
		if !ok {
			mode = "Advisory"
		}

		pattern, _ := parsed["consensus_pattern"].(string)
		if pattern == "" {
			pattern = "WEIGHTED CONFIDENCE"
		}

		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "recovery_mode": mode, "consensus_pattern": pattern, "max_retry_attempts": maxRetry, "cooldown_period_sec": cooldown})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "recovery_mode": "Advisory", "consensus_pattern": "WEIGHTED CONFIDENCE", "max_retry_attempts": maxRetry, "cooldown_period_sec": cooldown})
}

func (h *Handler) SaveRecoveryMode(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}

	var body struct {
		RecoveryMode      string `json:"recovery_mode"`
		ConsensusPattern  string `json:"consensus_pattern"`
		AutoRollback      *bool  `json:"auto_rollback"`
		MaxRetryAttempts  *int   `json:"max_retry_attempts"`
		CooldownPeriodSec *int   `json:"cooldown_period_sec"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}

	canonicalMode := ""
	if strings.TrimSpace(body.RecoveryMode) != "" {
		norm, ok := normalizeRecoveryMode(body.RecoveryMode)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid recovery_mode; allowed values: Advisory, HITL, Autonomous"})
			return
		}
		canonicalMode = norm
	} else if body.AutoRollback != nil {
		if *body.AutoRollback {
			canonicalMode = "Autonomous"
		} else {
			canonicalMode = "HITL"
		}
	}

	if body.MaxRetryAttempts != nil && (*body.MaxRetryAttempts < 1 || *body.MaxRetryAttempts > 20) {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "max_retry_attempts must be between 1 and 20"})
		return
	}
	if body.CooldownPeriodSec != nil && (*body.CooldownPeriodSec < 10 || *body.CooldownPeriodSec > 86400) {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "cooldown_period_sec must be between 10 and 86400"})
		return
	}

	consensusPattern := strings.ToUpper(strings.TrimSpace(body.ConsensusPattern))
	if consensusPattern != "" {
		switch consensusPattern {
		case "WEIGHTED CONFIDENCE", "MAJORITY", "RISK OVERRIDE":
		default:
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid consensus_pattern; allowed: WEIGHTED CONFIDENCE, MAJORITY, RISK OVERRIDE"})
			return
		}
	}

	if canonicalMode == "" && consensusPattern == "" && body.MaxRetryAttempts == nil && body.CooldownPeriodSec == nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "At least one recovery mode or policy field is required"})
		return
	}

	currentUser := strings.TrimSpace(c.GetString("user"))
	if currentUser == "" {
		currentUser = "admin"
	}

	appliedMode := canonicalMode
	err := h.db.Transaction(func(tx *gorm.DB) error {
		var configData string
		var versionNum int
		err := tx.Raw(`SELECT version_number, config_data FROM config_versions WHERE is_active = true ORDER BY version_number DESC LIMIT 1`).Row().Scan(&versionNum, &configData)
		if err != nil && err != gorm.ErrRecordNotFound && err.Error() != "sql: no rows in result set" {
			return err
		}

		var parsed map[string]interface{}
		if errJson := json.Unmarshal([]byte(configData), &parsed); errJson != nil || parsed == nil {
			parsed = make(map[string]interface{})
		}

		if canonicalMode != "" {
			parsed["recovery_mode"] = canonicalMode
		}
		if rm, ok := parsed["recovery_mode"].(string); ok {
			if norm, okNorm := normalizeRecoveryMode(rm); okNorm {
				appliedMode = norm
			}
		}
		if appliedMode == "" {
			appliedMode = "Advisory"
			parsed["recovery_mode"] = appliedMode
		}
		if consensusPattern != "" {
			parsed["consensus_pattern"] = consensusPattern
		}

		newBytes, errMarshal := json.Marshal(parsed)
		if errMarshal != nil {
			return errMarshal
		}

		if versionNum > 0 {
			if err := tx.Exec(`UPDATE config_versions SET config_data = ? WHERE version_number = ?`, string(newBytes), versionNum).Error; err != nil {
				return err
			}
		} else {
			var maxVer int
			_ = tx.Raw(`SELECT COALESCE(MAX(version_number), 0) FROM config_versions`).Row().Scan(&maxVer)
			newVer := maxVer + 1
			if err := tx.Exec(`INSERT INTO config_versions (version_number, config_data, is_active, description) VALUES (?, ?, true, 'Initialized by Governance Recovery Mode')`, newVer, string(newBytes)).Error; err != nil {
				return err
			}
		}

		autoRollbackDB := appliedMode == "Autonomous"

		maxRetry := 3
		if body.MaxRetryAttempts != nil {
			maxRetry = *body.MaxRetryAttempts
		}
		cooldown := 300
		if body.CooldownPeriodSec != nil {
			cooldown = *body.CooldownPeriodSec
		}

		return tx.Exec(`
			INSERT INTO recovery_mode_policy (id, auto_rollback, max_retry_attempts, cooldown_period_sec, updated_at)
			VALUES (1, ?, ?, ?, CURRENT_TIMESTAMP)
			ON CONFLICT (id) DO UPDATE SET 
				auto_rollback = EXCLUDED.auto_rollback,
				max_retry_attempts = CASE WHEN ? THEN EXCLUDED.max_retry_attempts ELSE recovery_mode_policy.max_retry_attempts END,
				cooldown_period_sec = CASE WHEN ? THEN EXCLUDED.cooldown_period_sec ELSE recovery_mode_policy.cooldown_period_sec END,
				updated_at = CURRENT_TIMESTAMP
		`, autoRollbackDB, maxRetry, cooldown, body.MaxRetryAttempts != nil, body.CooldownPeriodSec != nil).Error
	})

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	_ = core.WriteAuditLog(h.db, "RECOVERY_MODE_UPDATE", currentUser, appliedMode, map[string]interface{}{
		"recovery_mode":     appliedMode,
		"consensus_pattern": consensusPattern,
	})
	invalidateGovernanceMetricsCache(c.Request.Context(), h.rdb)
	websocket.BroadcastWSEvent("recovery_mode_updated", map[string]interface{}{
		"recovery_mode": appliedMode,
		"actor":         currentUser,
	})

	c.JSON(http.StatusOK, gin.H{
		"status":        "SUCCESS",
		"recovery_mode": appliedMode,
		"message":       "Recovery mode updated to " + appliedMode,
	})
}
