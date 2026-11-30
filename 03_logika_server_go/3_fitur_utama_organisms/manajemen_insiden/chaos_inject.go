package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) InjectChaos(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "run_chaos_test", "access_governance", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}
	ensureChaosTable(h.db)

	var body struct {
		Scenario string `json:"scenario"`
		RunID    string `json:"run_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	body.Scenario = strings.TrimSpace(body.Scenario)
	if body.Scenario == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "scenario is required"})
		return
	}
	var activeCnt int64
	h.db.Raw(`SELECT COUNT(*) FROM governance_chaos_runs WHERE status = 'ACTIVE'`).Scan(&activeCnt)
	if activeCnt > 0 {
		c.JSON(http.StatusConflict, gin.H{"status": "error", "message": "Chaos experiment is already ACTIVE; stop current experiment before injecting a new one"})
		return
	}

	runID := strings.TrimSpace(body.RunID)
	if runID == "" || runID == "CH-20260720-001" {
		runID = fmt.Sprintf("CH-%s", time.Now().Format("20060102-150405"))
	}
	actor := strings.TrimSpace(c.GetString("user"))
	if actor == "" {
		actor = "operator"
	}

	snap := captureChaosSnapshot(h.db)
	var totalRuns int64
	h.db.Raw(`SELECT COUNT(*) FROM governance_chaos_runs`).Scan(&totalRuns)
	readiness, breakdown := computeChaosReadiness(h.db, snap, totalRuns+1)
	baseBytes, _ := json.Marshal(snap)

	var insertedID uint
	err := h.db.Raw(`
		INSERT INTO governance_chaos_runs (run_id, scenario, status, started_by, baseline_snapshot, readiness_score, started_at)
		VALUES (?, ?, 'ACTIVE', ?, ?::jsonb, ?, NOW())
		RETURNING id
	`, runID, body.Scenario, actor, string(baseBytes), readiness).Scan(&insertedID).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	_ = core.WriteAuditLog(h.db, "CHAOS_INJECT", actor, runID, map[string]interface{}{
		"scenario": body.Scenario,
		"baseline": snap,
	})
	if h.natsConn != nil {
		evt, _ := json.Marshal(map[string]interface{}{
			"event":    "chaos.injected",
			"run_id":   runID,
			"scenario": body.Scenario,
			"actor":    actor,
		})
		_ = h.natsConn.Publish("chaos.experiment.started", evt)
	}
	websocket.BroadcastWSEvent("chaos_updated", map[string]interface{}{
		"status":   "ACTIVE",
		"run_id":   runID,
		"scenario": body.Scenario,
		"actor":    actor,
	})

	c.JSON(http.StatusOK, gin.H{
		"status":            "ACTIVE",
		"id":                insertedID,
		"run_id":            runID,
		"scenario":          body.Scenario,
		"readiness_score":   readiness,
		"baseline_snapshot": snap,
		"breakdown":         breakdown,
		"message":           fmt.Sprintf("Chaos experiment %s (%s) recorded & dispatched", runID, body.Scenario),
	})
}

func (h *Handler) StopChaos(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "run_chaos_test", "access_governance", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}
	ensureChaosTable(h.db)

	actor := strings.TrimSpace(c.GetString("user"))
	if actor == "" {
		actor = "operator"
	}

	afterSnap := captureChaosSnapshot(h.db)
	var totalRuns int64
	h.db.Raw(`SELECT COUNT(*) FROM governance_chaos_runs`).Scan(&totalRuns)
	readiness, breakdown := computeChaosReadiness(h.db, afterSnap, totalRuns)
	afterBytes, _ := json.Marshal(afterSnap)

	var stoppedRunID string
	_ = h.db.Raw(`SELECT run_id FROM governance_chaos_runs WHERE status = 'ACTIVE' ORDER BY id DESC LIMIT 1`).Scan(&stoppedRunID).Error

	res := h.db.Exec(`
		UPDATE governance_chaos_runs
		SET status = 'INACTIVE', stopped_by = ?, after_snapshot = ?::jsonb, readiness_score = ?, stopped_at = NOW()
		WHERE status = 'ACTIVE'
	`, actor, string(afterBytes), readiness)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": res.Error.Error()})
		return
	}

	_ = core.WriteAuditLog(h.db, "CHAOS_EMERGENCY_STOP", actor, stoppedRunID, map[string]interface{}{
		"rows_stopped":   res.RowsAffected,
		"after_snapshot": afterSnap,
	})
	if h.natsConn != nil {
		evt, _ := json.Marshal(map[string]interface{}{
			"event":  "chaos.stopped",
			"run_id": stoppedRunID,
			"actor":  actor,
		})
		_ = h.natsConn.Publish("chaos.experiment.stopped", evt)
	}
	websocket.BroadcastWSEvent("chaos_updated", map[string]interface{}{
		"status":         "INACTIVE",
		"run_id":         stoppedRunID,
		"after_snapshot": afterSnap,
		"actor":          actor,
	})

	c.JSON(http.StatusOK, gin.H{
		"status":          "INACTIVE",
		"run_id":          stoppedRunID,
		"rows_stopped":    res.RowsAffected,
		"readiness_score": readiness,
		"after_snapshot":  afterSnap,
		"breakdown":       breakdown,
		"message":         "Emergency abort executed; all active chaos simulations stopped",
	})
}
