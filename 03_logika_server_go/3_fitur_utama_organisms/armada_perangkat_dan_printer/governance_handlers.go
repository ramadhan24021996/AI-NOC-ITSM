package api

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"math"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetTopResolutions(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_governance") && !middleware.CheckPermission(h.db, role, "view_audit") && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions"})
		return
	}
	type TopRes struct {
		Flag  string `json:"flag"`
		Count int    `json:"count"`
		Layer int    `json:"layer"`
	}
	results := make([]TopRes, 0)

	// Fetch from database where incident status is RESOLVED, grouped explicitly by i.flag
	if h.db != nil {
		if err := h.db.Raw(`
			SELECT COALESCE(NULLIF(i.flag, ''), NULLIF(s.flag, ''), 'UNKNOWN') AS flag,
			       COUNT(DISTINCT i.incident_id) AS count,
			       COALESCE(MAX(i.layer), 0) AS layer
			FROM incidents i
			LEFT JOIN incident_states s ON i.incident_id = s.incident_id
			WHERE s.status = 'RESOLVED' OR i.raw_data->>'status' = 'RESOLVED'
			GROUP BY COALESCE(NULLIF(i.flag, ''), NULLIF(s.flag, ''), 'UNKNOWN')
			ORDER BY count DESC
			LIMIT 10
		`).Scan(&results).Error; err != nil {
			results = make([]TopRes, 0)
		}
	}

	if results == nil {
		results = make([]TopRes, 0)
	}
	c.JSON(http.StatusOK, results)
}

// GetSLACompliance returns real SLA compliance percentages per monitored site from fleet_devices.
func (h *Handler) GetSLACompliance(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_governance") && !middleware.CheckPermission(h.db, role, "view_audit") && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions"})
		return
	}
	slaMap := make(map[string]float64)

	if h.db != nil {
		type SiteSLA struct {
			SiteName   string `gorm:"column:site_name"`
			TotalDevs  int64  `gorm:"column:total_devs"`
			OnlineDevs int64  `gorm:"column:online_devs"`
		}
		var rows []SiteSLA
		err := h.db.Raw(`
			SELECT
				COALESCE(NULLIF(s.site_name, ''), NULLIF(d.site_id, ''), 'DEFAULT') AS site_name,
				COUNT(d.pc_name) AS total_devs,
				COUNT(CASE WHEN UPPER(COALESCE(d.status, '')) = 'ONLINE' OR d.online = true THEN 1 END) AS online_devs
			FROM fleet_devices d
			LEFT JOIN fleet_sites s ON (d.site_id = s.site_id OR d.site_id = s.site_name)
			GROUP BY COALESCE(NULLIF(s.site_name, ''), NULLIF(d.site_id, ''), 'DEFAULT')
		`).Scan(&rows).Error

		if err == nil {
			for _, r := range rows {
				if r.TotalDevs > 0 {
					pct := (float64(r.OnlineDevs) / float64(r.TotalDevs)) * 100.0
					if pct < 0.0 {
						pct = 0.0
					}
					if pct > 100.0 {
						pct = 100.0
					}
					slaMap[r.SiteName] = math.Round(pct*10) / 10
				}
			}
		}
	}

	c.JSON(http.StatusOK, slaMap)
}

// GetCounterfactualSimulation returns simulated alternative recovery paths (A/B/C) and blast radius matrix.
func (h *Handler) GetLearningGatePolicy(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_governance") && !middleware.CheckPermission(h.db, role, "view_audit") && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions"})
		return
	}
	type PolicyRow struct {
		PolicyID       uint      `json:"policy_id" gorm:"column:policy_id"`
		PolicyName     string    `json:"policy_name" gorm:"column:policy_name"`
		TargetModule   string    `json:"target_module" gorm:"column:target_module"`
		MinPostCheck   float64   `json:"min_post_check" gorm:"column:min_post_check"`
		CurrentVersion string    `json:"current_version" gorm:"column:current_version"`
		CanaryPercent  int       `json:"canary_percent" gorm:"column:canary_percent"`
		ActiveWeights  string    `json:"active_weights" gorm:"column:active_weights"`
		UpdatedAt      time.Time `json:"updated_at" gorm:"column:updated_at"`
	}

	if h.db != nil {
		h.db.Exec(`CREATE TABLE IF NOT EXISTS learning_gate_policies (
			policy_id SERIAL PRIMARY KEY,
			policy_name VARCHAR(100),
			target_module VARCHAR(100),
			min_post_check FLOAT DEFAULT 95.0,
			current_version VARCHAR(20) DEFAULT 'v1.0.0',
			canary_percent INT DEFAULT 10,
			active_weights TEXT,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`)
		h.db.Exec(`CREATE TABLE IF NOT EXISTS rag_weight_history (
			history_id SERIAL PRIMARY KEY,
			policy_id INT,
			version VARCHAR(20),
			active_weights TEXT,
			accuracy_score FLOAT,
			status VARCHAR(30),
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			created_by VARCHAR(50) DEFAULT 'AI_GOVERNANCE_ENGINE'
		)`)
	}

	var policies []PolicyRow
	if h.db != nil {
		h.db.Raw(`SELECT policy_id, policy_name, target_module, min_post_check, COALESCE(current_version, 'v1.0.0') as current_version, COALESCE(canary_percent, 10) as canary_percent, COALESCE(active_weights, '{"vector_similarity": 0.5, "bm25_text": 0.3, "recency": 0.2}') as active_weights, updated_at FROM learning_gate_policies ORDER BY policy_id`).Scan(&policies)
	}

	if len(policies) == 0 {
		// Return empty array with status indicator — no hardcoded dummy policies
		c.JSON(http.StatusOK, gin.H{
			"status":   "success",
			"notice":   "NO_POLICIES_CONFIGURED",
			"message":  "No learning gate policies found. Create policies via the AI Governance Center.",
			"policies": []PolicyRow{},
			"risk_tier_thresholds": gin.H{
				"tier_1_low_risk":    gin.H{"threshold": "75%", "category": "Browser/Printer/GUI", "mode": "Auto-Fix"},
				"tier_2_medium_risk": gin.H{"threshold": "85%", "category": "Nginx/Web/Process", "mode": "Semi-Auto"},
				"tier_3_high_risk":   gin.H{"threshold": "92%", "category": "Database/Kernel/Network", "mode": "Mandatory HITL"},
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":   "success",
		"policies": policies,
		"risk_tier_thresholds": gin.H{
			"tier_1_low_risk":    gin.H{"threshold": "75%", "category": "Browser/Printer/GUI", "mode": "Auto-Fix"},
			"tier_2_medium_risk": gin.H{"threshold": "85%", "category": "Nginx/Web/Process", "mode": "Semi-Auto"},
			"tier_3_high_risk":   gin.H{"threshold": "92%", "category": "Database/Kernel/Network", "mode": "Mandatory HITL"},
		},
	})
}

// UpdateLearningGatePolicy updates RAG weights with canary A/B rollout & version snapshotting.
func (h *Handler) UpdateLearningGatePolicy(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_governance") && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions to update learning gate policy"})
		return
	}
	actor := c.GetString("user")
	if actor == "" {
		actor = "AI_GOVERNANCE_ENGINE"
	}

	var req struct {
		PolicyID      int     `json:"policy_id"`
		Weights       string  `json:"weights"`
		CanaryPercent int     `json:"canary_percent"`
		PostCheck     float64 `json:"post_check"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	if req.CanaryPercent < 0 || req.CanaryPercent > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "canary_percent must be between 0 and 100"})
		return
	}

	version := fmt.Sprintf("v1.%d.0-canary", time.Now().Unix()%1000)
	if h.db != nil {
		// Snapshot current version to history
		if err := h.db.Exec(`INSERT INTO rag_weight_history (policy_id, version, active_weights, accuracy_score, status, created_at, created_by)
			VALUES (?, ?, ?, ?, 'CANARY_ACTIVE', NOW(), ?)`, req.PolicyID, version, req.Weights, req.PostCheck, actor).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
			return
		}

		// Update active policy
		_ = h.db.Exec(`UPDATE learning_gate_policies SET current_version = ?, active_weights = ?, canary_percent = ?, updated_at = NOW() WHERE policy_id = ?`,
			version, req.Weights, req.CanaryPercent, req.PolicyID)
		_ = core.WriteAuditLog(h.db, "LEARNING_GATE_WEIGHTS_UPDATE", actor, fmt.Sprintf("policy:%d", req.PolicyID), map[string]interface{}{
			"version":        version,
			"canary_percent": req.CanaryPercent,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"status":          "success",
		"version":         version,
		"canary_percent":  req.CanaryPercent,
		"message":         fmt.Sprintf("RAG weights updated to version %s with %d%% Canary A/B testing rollout.", version, req.CanaryPercent),
		"rollback_status": "AVAILABLE",
	})
}

// RollbackLearningGatePolicy performs one-click rollback to a target version.
func (h *Handler) RollbackLearningGatePolicy(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_governance") && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions to rollback learning gate policy"})
		return
	}
	actor := c.GetString("user")
	if actor == "" {
		actor = "AI_GOVERNANCE_ENGINE"
	}

	var req struct {
		PolicyID      int    `json:"policy_id"`
		TargetVersion string `json:"target_version"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	req.TargetVersion = strings.TrimSpace(req.TargetVersion)
	if req.TargetVersion == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "target_version is required"})
		return
	}

	var hist struct {
		ActiveWeights string `gorm:"column:active_weights"`
	}
	if h.db != nil {
		h.db.Raw(`SELECT active_weights FROM rag_weight_history WHERE policy_id = ? AND version = ? ORDER BY history_id DESC LIMIT 1`, req.PolicyID, req.TargetVersion).Scan(&hist)
		if hist.ActiveWeights == "" {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": "Target version snapshot not found in rag_weight_history"})
			return
		}
		h.db.Exec(`UPDATE learning_gate_policies SET current_version = ?, active_weights = ?, canary_percent = 100, updated_at = NOW() WHERE policy_id = ?`,
			req.TargetVersion, hist.ActiveWeights, req.PolicyID)
		h.db.Exec(`INSERT INTO rag_weight_history (policy_id, version, active_weights, status, created_at, created_by) VALUES (?, ?, ?, 'ROLLED_BACK_ACTIVE', NOW(), ?)`,
			req.PolicyID, req.TargetVersion, hist.ActiveWeights, actor)
		_ = core.WriteAuditLog(h.db, "LEARNING_GATE_ROLLBACK", actor, fmt.Sprintf("policy:%d", req.PolicyID), map[string]interface{}{
			"target_version": req.TargetVersion,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"status":         "success",
		"policy_id":      req.PolicyID,
		"target_version": req.TargetVersion,
		"message":        fmt.Sprintf("Successfully performed 1-click rollback of Learning Gate Policy to version %s.", req.TargetVersion),
	})
}

// GetLearningGateHistory returns audit trail of all RAG weight versions.
func (h *Handler) GetLearningGateHistory(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_governance") && !middleware.CheckPermission(h.db, role, "view_audit") && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions"})
		return
	}
	type HistRow struct {
		HistoryID     uint      `json:"history_id" gorm:"column:history_id"`
		PolicyID      int       `json:"policy_id" gorm:"column:policy_id"`
		Version       string    `json:"version" gorm:"column:version"`
		ActiveWeights string    `json:"active_weights" gorm:"column:active_weights"`
		AccuracyScore float64   `json:"accuracy_score" gorm:"column:accuracy_score"`
		Status        string    `json:"status" gorm:"column:status"`
		CreatedAt     time.Time `json:"created_at" gorm:"column:created_at"`
		CreatedBy     string    `json:"created_by" gorm:"column:created_by"`
	}
	history := make([]HistRow, 0)
	if h.db != nil {
		h.db.Raw(`SELECT history_id, policy_id, version, active_weights, COALESCE(accuracy_score, 0) as accuracy_score, status, created_at, created_by FROM rag_weight_history ORDER BY history_id DESC LIMIT 20`).Scan(&history)
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"history": history,
	})
}
