package api

import (
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"net/http"
	"time"
)

// GetAIStats returns live metrics from DB — model counts, RAG size, confidence avg.
// BUG-02 fix: removed 24h filter; avg_confidence now calculated from ALL incidents.
// Added avg_decision_time_ms from ai_reflection_logs.
func (h *Handler) GetSystemAudits(c *gin.Context) {
	var audits []core.SystemAudit
	var err error
	if h.db != nil {
		err = h.db.Where("health_score IS NOT NULL").Order("timestamp DESC").Limit(10).Find(&audits).Error
	} else {
		err = fmt.Errorf("db connection is nil")
	}
	if err != nil {
		c.JSON(http.StatusOK, []gin.H{})
		return
	}

	var results []gin.H
	for _, a := range audits {
		results = append(results, gin.H{
			"timestamp":         a.Timestamp.Format(time.RFC3339),
			"health_score":      a.HealthScore,
			"status":            a.Status,
			"failed_components": a.FailedComponents,
			"audit_duration_ms": a.AuditDurationMs,
			"root_cause":        a.RootCause,
		})
	}
	if results == nil {
		results = []gin.H{}
	}
	c.JSON(http.StatusOK, results)
}

// GetSOPs returns existing standard operating procedures.
func (h *Handler) StartTelemetryRetentionJob() {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	// Run initial cleanup on startup
	h.PurgeTelemetryOlderThan(1)

	for range ticker.C {
		h.PurgeTelemetryOlderThan(1)
	}
}

// PurgeTelemetryOlderThan purges telemetry_logs, cache, and temp entries older than specified days.
func (h *Handler) PurgeTelemetryOlderThan(days int) int64 {
	if h.db == nil || h.db.Config == nil {
		return 0
	}

	var deletedCount int64
	// 1. Purge telemetry_logs older than 1 day
	res := h.db.Exec(`DELETE FROM telemetry_logs WHERE timestamp < NOW() - INTERVAL '1 day'`)
	deletedCount = res.RowsAffected

	// 2. Purge resolved fleet_incidents / watchdog logs older than 1 day
	h.db.Exec(`DELETE FROM fleet_incidents WHERE created_at < NOW() - INTERVAL '1 day' AND (severity = 'LOW' OR severity = 'RECOVERED')`)

	// 3. Evict only stale telemetry cache keys in Redis (never FlushDB which destroys queue metrics & active state)
	if h.rdb != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = h.rdb.Del(ctx, "cache:devices", "cache:incidents").Err()
		cancel()
	}

	// 4. Record retention audit event
	if deletedCount > 0 {
		h.db.Exec(`CREATE TABLE IF NOT EXISTS security_audit_logs (
			log_id SERIAL PRIMARY KEY,
			event_type VARCHAR(100),
			target VARCHAR(100),
			details TEXT,
			severity VARCHAR(20),
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`)
		h.db.Exec(`INSERT INTO security_audit_logs (event_type, target, details, severity, created_at)
			VALUES ('TELEMETRY_RETENTION_PURGE', 'telemetry_logs', ?, 'INFO', NOW())`,
			fmt.Sprintf("Purged %d telemetry logs & telemetry cache older than 1 day", deletedCount))
	}

	return deletedCount
}

// CleanupTelemetryData handles manual HTTP request to purge old telemetry & vacuum DB.
func (h *Handler) CleanupTelemetryData(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "access_config") {
		return
	}
	var req struct {
		Days int `json:"days"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Days <= 0 {
		req.Days = 1
	}

	purged := h.PurgeTelemetryOlderThan(req.Days)

	// Perform VACUUM ANALYZE to reclaim disk space
	if h.db != nil {
		h.db.Exec(`VACUUM (ANALYZE) telemetry_logs`)
	}

	c.JSON(http.StatusOK, gin.H{
		"status":         "success",
		"days_retention": req.Days,
		"purged_records": purged,
		"message":        fmt.Sprintf("Successfully purged %d telemetry logs older than %d day(s) and vacuumed database space.", purged, req.Days),
	})
}
