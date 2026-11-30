package websocket

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *Handler) GetServerLogs(c *gin.Context) {
	logs := GetInternalLogs()
	limit := 500
	if l := c.Query("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			if n > 5000 {
				n = 5000
			}
			limit = n
		}
	}
	perTableLimit := limit / 5
	if perTableLimit < 40 {
		perTableLimit = 40
	}
	if perTableLimit > 1000 {
		perTableLimit = 1000
	}

	if h.db != nil {
		logs = collectAuditAndRBACLogs(h.db, logs, perTableLimit)
		logs = collectAITrailLogs(h.db, logs, perTableLimit)
		logs = collectIncidentLogs(h.db, logs, perTableLimit)
		logs = collectFleetAndSystemLogs(h.db, logs, perTableLimit)
	}

	sort.Slice(logs, func(i, j int) bool {
		t1, _ := logs[i]["timestamp"].(string)
		t2, _ := logs[j]["timestamp"].(string)
		return t1 > t2
	})
	if len(logs) > limit {
		logs = logs[:limit]
	}
	c.JSON(http.StatusOK, logs)
}

func collectAuditAndRBACLogs(db *gorm.DB, logs []map[string]interface{}, perTableLimit int) []map[string]interface{} {
	// 1. AUDIT (system_audits — cap at 15 so periodic health checks don't crowd out other sources)
	type auditLog struct {
		Timestamp   time.Time `gorm:"column:timestamp"`
		Status      string    `gorm:"column:status"`
		HealthScore float64   `gorm:"column:health_score"`
		RootCause   string    `gorm:"column:root_cause"`
	}
	var audits []auditLog
	if err := db.Table("system_audits").Select("timestamp, status, health_score, root_cause").Order("timestamp DESC").Limit(15).Find(&audits).Error; err == nil {
		for _, a := range audits {
			var logType string
			switch strings.ToUpper(strings.TrimSpace(a.Status)) {
			case "CRITICAL", "ERROR", "DOWN":
				logType = "ERROR"
			case "DEGRADED", "WARNING", "WARN":
				logType = "WARN"
			case "HEALTHY", "OK", "ONLINE":
				logType = "OK"
			default:
				logType = "INFO"
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": a.Timestamp.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  "AUDIT",
				"message":   fmt.Sprintf("System Audit %s (Score: %.1f): %s", a.Status, a.HealthScore, a.RootCause),
			})
		}
	}

	// 1b. AI RUNTIME STATE & ORCHESTRATOR REMEDIATION RESULTS (ai_runtime_state + remediation_results)
	type runtimeStateRow struct {
		WorkerID       string    `gorm:"column:worker_id"`
		State          string    `gorm:"column:state"`
		PreviousState  string    `gorm:"column:previous_state"`
		TransitionedAt time.Time `gorm:"column:transitioned_at"`
	}
	var rtRows []runtimeStateRow
	if err := db.Table("ai_runtime_state").Select("worker_id, state, COALESCE(previous_state, 'INIT') as previous_state, transitioned_at").Order("transitioned_at DESC").Limit(20).Find(&rtRows).Error; err == nil {
		for _, rt := range rtRows {
			stU := strings.ToUpper(strings.TrimSpace(rt.State))
			logType := "INFO"
			if stU == "READY" || stU == "ONLINE" || stU == "ACTIVE" {
				logType = "OK"
			} else if stU == "DEGRADED" || stU == "SYNCING" || stU == "BOOTING" {
				logType = "WARN"
			} else if stU == "FAILED" || stU == "ERROR" {
				logType = "ERROR"
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": rt.TransitionedAt.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  "AI",
				"message":   fmt.Sprintf("AI Runtime [%s] State Transition: %s → %s", rt.WorkerID, rt.PreviousState, rt.State),
			})
		}
	}

	type remResultRow struct {
		IncidentID      string    `gorm:"column:incident_id"`
		ServiceRestored bool      `gorm:"column:service_restored"`
		OutcomeVerified bool      `gorm:"column:outcome_verified"`
		Evidence        string    `gorm:"column:evidence"`
		CreatedAt       time.Time `gorm:"column:created_at"`
	}
	var remRows []remResultRow
	if err := db.Table("remediation_results").Select("COALESCE(CAST(incident_id AS TEXT), '') as incident_id, service_restored, outcome_verified, COALESCE(evidence, '') as evidence, created_at").Order("created_at DESC").Limit(20).Find(&remRows).Error; err == nil {
		for _, rm := range remRows {
			logType := "WARN"
			if rm.OutcomeVerified && rm.ServiceRestored {
				logType = "OK"
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": rm.CreatedAt.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  "ORCH",
				"message":   fmt.Sprintf("Orchestrator Remediation [INC-%s] Verified=%v Restored=%v · %s", rm.IncidentID, rm.OutcomeVerified, rm.ServiceRestored, rm.Evidence),
			})
		}
	}

	// 2. IMMUTABLE GOVERNANCE & ORCHESTRATOR AUDIT (immutable_audit_log uses `timestamp` column)
	type immAudit struct {
		ActionType string    `gorm:"column:action_type"`
		Actor      string    `gorm:"column:actor"`
		Target     string    `gorm:"column:target"`
		Timestamp  time.Time `gorm:"column:timestamp"`
	}
	var immLogs []immAudit
	if err := db.Table("immutable_audit_log").Select("action_type, actor, target, timestamp").Order("timestamp DESC").Limit(perTableLimit).Find(&immLogs).Error; err == nil {
		for _, im := range immLogs {
			actU := strings.ToUpper(im.ActionType)
			logType := "INFO"
			cat := "AUDIT"
			if strings.Contains(actU, "APPROVE") || strings.Contains(actU, "RESOLVE") || strings.Contains(actU, "REMEDI") || strings.Contains(actU, "EXECUTE") || strings.Contains(actU, "SANDBOX") {
				logType = "OK"
				cat = "ORCH"
			} else if strings.Contains(actU, "REJECT") || strings.Contains(actU, "DELETE") || strings.Contains(actU, "ROLLBACK") || strings.Contains(actU, "MUTATION") {
				logType = "WARN"
				cat = "ORCH"
			} else if strings.Contains(actU, "FAIL") || strings.Contains(actU, "BLOCK") {
				logType = "ERROR"
				cat = "AUDIT"
			}
			ts := im.Timestamp
			if ts.IsZero() {
				ts = time.Now()
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": ts.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  cat,
				"message":   fmt.Sprintf("[%s] Actor: %s → Target: %s", im.ActionType, im.Actor, im.Target),
			})
		}
	}

	// 3. RBAC & SECURITY AUDIT (rbac_audit_logs)
	type rbacLog struct {
		Username  string    `gorm:"column:username"`
		Action    string    `gorm:"column:action"`
		Target    string    `gorm:"column:target"`
		Details   string    `gorm:"column:details"`
		IPAddress string    `gorm:"column:ip_address"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}
	var rLogs []rbacLog
	if err := db.Table("rbac_audit_logs").Select("username, action, target, details, ip_address, created_at").Order("created_at DESC").Limit(30).Find(&rLogs).Error; err == nil {
		for _, rl := range rLogs {
			logType := "INFO"
			actU := strings.ToUpper(rl.Action)
			if strings.Contains(actU, "DENIED") || strings.Contains(actU, "FAIL") {
				logType = "ERROR"
			} else if strings.Contains(actU, "RESET") || strings.Contains(actU, "CHANGE") || strings.Contains(actU, "UPDATE") {
				logType = "WARN"
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": rl.CreatedAt.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  "AUDIT",
				"message":   fmt.Sprintf("RBAC [%s] user=%s ip=%s target=%s: %s", rl.Action, rl.Username, rl.IPAddress, rl.Target, rl.Details),
			})
		}
	}

	return logs
}

func collectAITrailLogs(db *gorm.DB, logs []map[string]interface{}, perTableLimit int) []map[string]interface{} {
	// 4. AI AUDIT TRAIL & JARVIS COGNITIVE AUDIT (ai_audit_trail + jarvis_audit_trail + incidents)
	type aiAudit struct {
		CreatedAt      time.Time `gorm:"column:created_at"`
		IncidentID     uint      `gorm:"column:incident_id"`
		ActionExecuted string    `gorm:"column:action_executed"`
		LLMResponse    string    `gorm:"column:llm_response"`
	}
	var aiAudits []aiAudit
	if err := db.Table("ai_audit_trail").Select("created_at, incident_id, action_executed, llm_response").Order("created_at DESC").Limit(perTableLimit).Find(&aiAudits).Error; err == nil {
		for _, a := range aiAudits {
			actUpper := strings.ToUpper(a.ActionExecuted + " " + a.LLMResponse)
			logType := "INFO"
			switch {
			case strings.Contains(actUpper, "FAIL") || strings.Contains(actUpper, "ERROR") || strings.Contains(actUpper, "BLOCK") || strings.Contains(actUpper, "REJECT") || strings.Contains(actUpper, "INVALID"):
				logType = "ERROR"
			case strings.Contains(actUpper, "PENDING") || strings.Contains(actUpper, "WAIT") || strings.Contains(actUpper, "HIGH_RISK") || strings.Contains(actUpper, "WARN"):
				logType = "WARN"
			case strings.Contains(actUpper, "APPROVED") || strings.Contains(actUpper, "RESOLVED") || strings.Contains(actUpper, "VERIFIED") || strings.Contains(actUpper, "SOP_EXECUTED") || strings.Contains(actUpper, "SOP_PROMOTED") || strings.Contains(actUpper, "PLAYBOOK") || strings.Contains(actUpper, "REMEDIATION_DISPATCHED"):
				logType = "OK"
			}
			cat := "AI"
			if strings.Contains(actUpper, "PLAYBOOK") || strings.Contains(actUpper, "REMEDIATION") || strings.Contains(actUpper, "SOP_EXECUTED") {
				cat = "ORCH"
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": a.CreatedAt.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  cat,
				"message":   fmt.Sprintf("[Incident #%d] Executed: %s - %s", a.IncidentID, a.ActionExecuted, a.LLMResponse),
			})
		}
	}

	type jarvisAudit struct {
		MemoryLayer string    `gorm:"column:memory_layer"`
		Operation   string    `gorm:"column:operation"`
		Operator    string    `gorm:"column:operator"`
		Status      string    `gorm:"column:status"`
		Details     string    `gorm:"column:details"`
		Timestamp   time.Time `gorm:"column:timestamp"`
	}
	var jAudits []jarvisAudit
	if err := db.Table("jarvis_audit_trail").Select("memory_layer, operation, operator, status, details, timestamp").Order("timestamp DESC").Limit(30).Find(&jAudits).Error; err == nil {
		for _, ja := range jAudits {
			logType := "OK"
			if strings.ToUpper(ja.Status) != "SUCCESS" && strings.ToUpper(ja.Status) != "OK" {
				logType = "WARN"
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": ja.Timestamp.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  "AI",
				"message":   fmt.Sprintf("JARVIS [%s/%s] by %s (%s): %s", ja.MemoryLayer, ja.Operation, ja.Operator, ja.Status, ja.Details),
			})
		}
	}

	return logs
}
