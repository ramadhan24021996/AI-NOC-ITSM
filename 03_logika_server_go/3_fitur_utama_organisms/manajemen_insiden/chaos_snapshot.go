package incident

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"math"
	"net/http"
	"time"
)

func ensureChaosTable(db *gorm.DB) {
	if db == nil {
		return
	}
	_ = db.Exec(`CREATE TABLE IF NOT EXISTS governance_chaos_runs (
		id SERIAL PRIMARY KEY,
		run_id VARCHAR(64) NOT NULL,
		scenario VARCHAR(200) NOT NULL,
		status VARCHAR(32) NOT NULL DEFAULT 'INACTIVE',
		started_by VARCHAR(100),
		stopped_by VARCHAR(100),
		baseline_snapshot JSONB,
		after_snapshot JSONB,
		readiness_score DOUBLE PRECISION DEFAULT 0,
		started_at TIMESTAMP DEFAULT NOW(),
		stopped_at TIMESTAMP
	)`).Error
}

type chaosSnapshotData struct {
	PendingApprovals    int64 `json:"pending_approvals"`
	DLQCount            int64 `json:"dlq_count"`
	AutonomousDecisions int64 `json:"autonomous_decisions"`
	PendingVerification int64 `json:"pending_verification"`
	AgentsOnline        int64 `json:"agents_online"`
	AgentsTotal         int64 `json:"agents_total"`
}

func captureChaosSnapshot(db *gorm.DB) chaosSnapshotData {
	var snap chaosSnapshotData
	snap.AgentsTotal = 4
	if db == nil {
		return snap
	}
	db.Raw(`SELECT COUNT(*) FROM approval_queue WHERE status = 'PENDING'`).Scan(&snap.PendingApprovals)
	db.Raw(`SELECT COUNT(*) FROM dlq_hybrid WHERE status = 'PENDING'`).Scan(&snap.DLQCount)
	db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records`).Scan(&snap.AutonomousDecisions)
	db.Raw(`SELECT COUNT(*) FROM verification_logs WHERE verification_status IN ('PARTIAL','PENDING','FAILED')`).Scan(&snap.PendingVerification)
	db.Raw(`SELECT COUNT(*) FROM agent_heartbeats WHERE UPPER(COALESCE(status, '')) = 'ONLINE' AND last_seen > NOW() - INTERVAL '15 seconds'`).Scan(&snap.AgentsOnline)
	return snap
}

func computeChaosReadiness(db *gorm.DB, snap chaosSnapshotData, totalRuns int64) (float64, []gin.H) {
	detectionScore := 0
	if snap.AgentsOnline >= 4 {
		detectionScore = 25
	} else if snap.AgentsOnline > 0 {
		detectionScore = int(math.Round(float64(snap.AgentsOnline) / 4.0 * 25.0))
	}

	recoveryScore := 25
	if snap.DLQCount > 100 {
		recoveryScore = 10
	} else if snap.DLQCount > 0 {
		recoveryScore = 18
	}

	verifyScore := 25
	if db != nil {
		var verifyTotal, verifyPass int64
		db.Raw(`SELECT COUNT(*) FROM verification_logs`).Scan(&verifyTotal)
		db.Raw(`SELECT COUNT(*) FROM verification_logs WHERE UPPER(COALESCE(verification_status, '')) IN ('PASSED','SUCCESS') AND COALESCE(rollback_needed, false) = false`).Scan(&verifyPass)
		if verifyTotal > 0 {
			verifyScore = int(math.Round(float64(verifyPass) / float64(verifyTotal) * 25.0))
		} else {
			verifyScore = 15
		}
	}

	auditScore := 15
	if totalRuns > 0 {
		auditScore = 25
	} else if db != nil {
		var auditCnt int64
		db.Raw(`SELECT COUNT(*) FROM immutable_audit_log`).Scan(&auditCnt)
		if auditCnt > 0 {
			auditScore = 22
		}
	}

	totalPct := float64(detectionScore + recoveryScore + verifyScore + auditScore)
	breakdown := []gin.H{
		{"label": "Detection Score (Agent Heartbeat < 15s)", "score": detectionScore, "max": 25},
		{"label": "Recovery Score (DLQ Backlog Hygiene)", "score": recoveryScore, "max": 25},
		{"label": "Verification Score (Rule #6 Guard)", "score": verifyScore, "max": 25},
		{"label": "Audit Score (Chaos & Immutable Tracked)", "score": auditScore, "max": 25},
	}
	return totalPct, breakdown
}

func (h *Handler) GetChaosStatus(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "view_audit", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":               "INACTIVE",
			"readiness_score":      0.0,
			"active_experiments":   0,
			"last_run":             nil,
			"active_run":           nil,
			"breakdown":            []gin.H{},
			"supported_injections": []string{"Heartbeat Loss (Canary Agent)", "Netdata Delay", "Agent Offline"},
		})
		return
	}

	ensureChaosTable(h.db)
	snap := captureChaosSnapshot(h.db)

	var totalRuns, activeCount int64
	h.db.Raw(`SELECT COUNT(*) FROM governance_chaos_runs`).Scan(&totalRuns)
	h.db.Raw(`SELECT COUNT(*) FROM governance_chaos_runs WHERE status = 'ACTIVE'`).Scan(&activeCount)

	type ChaosRow struct {
		ID               uint       `json:"id" gorm:"column:id"`
		RunID            string     `json:"run_id" gorm:"column:run_id"`
		Scenario         string     `json:"scenario" gorm:"column:scenario"`
		Status           string     `json:"status" gorm:"column:status"`
		StartedBy        string     `json:"started_by" gorm:"column:started_by"`
		StoppedBy        string     `json:"stopped_by" gorm:"column:stopped_by"`
		BaselineSnapshot string     `json:"-" gorm:"column:baseline_snapshot"`
		AfterSnapshot    string     `json:"-" gorm:"column:after_snapshot"`
		ReadinessScore   float64    `json:"readiness_score" gorm:"column:readiness_score"`
		StartedAt        time.Time  `json:"started_at" gorm:"column:started_at"`
		StoppedAt        *time.Time `json:"stopped_at" gorm:"column:stopped_at"`
	}
	var latest ChaosRow
	h.db.Raw(`SELECT id, run_id, scenario, status, COALESCE(started_by, '') as started_by, COALESCE(stopped_by, '') as stopped_by, COALESCE(baseline_snapshot::text, '{}') as baseline_snapshot, COALESCE(after_snapshot::text, '{}') as after_snapshot, readiness_score, started_at, stopped_at FROM governance_chaos_runs ORDER BY id DESC LIMIT 1`).Scan(&latest)

	readinessScore, breakdown := computeChaosReadiness(h.db, snap, totalRuns)
	statusStr := "INACTIVE"
	if activeCount > 0 {
		statusStr = "ACTIVE"
	}

	var latestPayload gin.H
	var lastRunTime interface{}
	if latest.ID > 0 {
		var baseObj, afterObj map[string]interface{}
		_ = json.Unmarshal([]byte(latest.BaselineSnapshot), &baseObj)
		_ = json.Unmarshal([]byte(latest.AfterSnapshot), &afterObj)
		lastRunTime = latest.StartedAt.Format(time.RFC3339)
		latestPayload = gin.H{
			"id":                latest.ID,
			"run_id":            latest.RunID,
			"scenario":          latest.Scenario,
			"status":            latest.Status,
			"started_by":        latest.StartedBy,
			"stopped_by":        latest.StoppedBy,
			"baseline_snapshot": baseObj,
			"after_snapshot":    afterObj,
			"started_at":        latest.StartedAt.Format(time.RFC3339),
			"stopped_at":        latest.StoppedAt,
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":               statusStr,
		"readiness_score":      readinessScore,
		"active_experiments":   activeCount,
		"total_runs":           totalRuns,
		"last_run":             lastRunTime,
		"latest_run":           latestPayload,
		"live_snapshot":        snap,
		"breakdown":            breakdown,
		"supported_injections": []string{"Heartbeat Loss (Canary Agent)", "Netdata Delay", "Agent Offline"},
	})
}
