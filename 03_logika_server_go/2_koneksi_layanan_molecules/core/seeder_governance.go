package core

import (
	"time"

	"gorm.io/gorm"
)

func seedOpsLogsAndPolicyBaseline(db *gorm.DB, now time.Time) {
	// 12. Seed System Audits for Live Audit Log Stream
	var auditCount int64
	db.Table("system_audits").Count(&auditCount)
	if auditCount == 0 {
		sysAudits := []map[string]interface{}{
			{
				"status":       "HEALTHY",
				"health_score": 98.4,
				"root_cause":   "NOC AI Engine & SystemAuditor operational nominal.",
				"components":   `{"database":"OK","nats":"OK","redis":"OK","agents":"3 ONLINE"}`,
				"timestamp":    now.Add(-1 * time.Minute),
			},
		}
		for _, sa := range sysAudits {
			db.Table("system_audits").Create(&sa)
		}
	}

	// 13. Seed AI Agent Heartbeats
	var hbCount int64
	db.Table("agent_heartbeats").Count(&hbCount)
	if hbCount == 0 {
		hbs := []map[string]interface{}{
			{"agent": "incident", "status": "ONLINE", "uptime": 86400, "queue_depth": 0, "cpu": 1.2, "last_seen": now},
			{"agent": "recovery", "status": "ONLINE", "uptime": 86400, "queue_depth": 0, "cpu": 2.4, "last_seen": now},
			{"agent": "security", "status": "ONLINE", "uptime": 86400, "queue_depth": 0, "cpu": 0.8, "last_seen": now},
			{"agent": "verify", "status": "ONLINE", "uptime": 86400, "queue_depth": 0, "cpu": 1.5, "last_seen": now},
		}
		for _, hb := range hbs {
			db.Table("agent_heartbeats").Create(&hb)
		}
	}

	// 14. Seed Verification Logs
	var vrfCount int64
	db.Table("verification_logs").Count(&vrfCount)
	if vrfCount == 0 {
		vrfs := []map[string]interface{}{
			{
				"incident_id":         1001,
				"verification_status": "SUCCESS",
				"service_alive":       true,
				"port_open":           true,
				"cpu_normalized":      true,
				"memory_normalized":   true,
				"logs_clean":          true,
				"rollback_needed":     false,
				"response_latency_ms": 12,
				"created_at":          now.Add(-4 * time.Minute),
			},
		}
		for _, v := range vrfs {
			db.Table("verification_logs").Create(&v)
		}
	}

	// 15. Seed Rollback Logs
	var rbCount int64
	db.Table("rollback_logs").Count(&rbCount)
	if rbCount == 0 {
		rbs := []map[string]interface{}{
			{
				"incident_id":      1000,
				"original_action":  "FLUSH_DNS_CACHE_REMOTE",
				"rollback_command": "RESTORE_DNS_CONFIG_BACKUP",
				"command_hash":     "a8f91c7e923b01",
				"trigger_reason":   "Execution timeout on remote agent",
				"state_machine":    "ROLLED_BACK",
				"timeline":         `[{"step":"rollback_initiated","time":"` + now.Add(-55*time.Minute).Format(time.RFC3339) + `"},{"step":"rollback_success","time":"` + now.Add(-54*time.Minute).Format(time.RFC3339) + `"}]`,
				"execution_rtt_ms": 180,
				"rollback_result":  "SUCCESS",
				"correlation_id":   "CORR-RB-1000",
				"trace_id":         "TRACE-RB-1000",
				"target_host":      "DESKTOP-POS-STORE01",
				"retry_count":      1,
				"rollback_type":    "AUTOMATIC",
				"runbook_version":  "v1.0",
				"script_version":   "v1.2",
				"policy_version":   "v2.0",
				"created_at":       now.Add(-55 * time.Minute),
			},
		}
		for _, r := range rbs {
			db.Table("rollback_logs").Create(&r)
		}
	}

	// 16. Seed Security Policy Rules
	var secCount int64
	db.Table("security_policy_rules").Count(&secCount)
	if secCount == 0 {
		rules := []map[string]interface{}{
			{"rule_name": "LOW_SEVERITY", "min_confidence": 0.40, "action_allowed": "AUTO_EXECUTE", "updated_at": now},
			{"rule_name": "MEDIUM_SEVERITY", "min_confidence": 0.60, "action_allowed": "REQUIRE_APPROVAL", "updated_at": now},
			{"rule_name": "HIGH_SEVERITY", "min_confidence": 0.80, "action_allowed": "REQUIRE_APPROVAL", "updated_at": now},
			{"rule_name": "CRITICAL_SEVERITY", "min_confidence": 0.90, "action_allowed": "REQUIRE_APPROVAL", "updated_at": now},
		}
		for _, r := range rules {
			db.Table("security_policy_rules").Create(&r)
		}
	}

	// 17. Seed Config Versions & Recovery Mode Policy
	var cfgVerCount int64
	db.Table("config_versions").Count(&cfgVerCount)
	if cfgVerCount == 0 {
		db.Exec(`INSERT INTO config_versions (version_number, is_active, config_data, created_at)
			VALUES (1, true, '{"recovery_mode":"Advisory","consensus_pattern":"WEIGHTED CONFIDENCE","confidence_threshold":0.85}', ?) ON CONFLICT DO NOTHING`, now)
	}

	var rmPolicyCount int64
	db.Table("recovery_mode_policy").Count(&rmPolicyCount)
	if rmPolicyCount == 0 {
		db.Exec(`INSERT INTO recovery_mode_policy (id, auto_rollback, max_retry_attempts, cooldown_period_sec, updated_at)
			VALUES (1, true, 3, 300, ?) ON CONFLICT DO NOTHING`, now)
	}

	// 18. Seed DLQ Hybrid
	var dlqHybridCount int64
	db.Table("dlq_hybrid").Count(&dlqHybridCount)
	if dlqHybridCount == 0 {
		dlqH := []map[string]interface{}{
			{
				"event_id":       "EVT-DLQ-1000",
				"payload":        `{"action":"FLUSH_DNS_CACHE_REMOTE","target":"10.20.1.88"}`,
				"reason":         "Remote agent connection timeout (10.20.1.88:10001)",
				"retry_count":    3,
				"status":         "FAILED",
				"last_attempt":   now.Add(-1 * time.Hour),
				"correlation_id": "CORR-DLQ-1000",
				"trace_id":       "TRACE-DLQ-1000",
				"error_code":     "ERR_AGENT_TIMEOUT",
				"is_poison":      false,
				"created_at":     now.Add(-1 * time.Hour),
			},
		}
		for _, d := range dlqH {
			db.Table("dlq_hybrid").Create(&d)
		}
	}

}
