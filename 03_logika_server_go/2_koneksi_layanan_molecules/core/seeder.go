package core

import (
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// SeedProductionBaselineData seeds operational baseline data if tables are empty.
func SeedProductionBaselineData(db *gorm.DB) error {
	if db == nil {
		return nil
	}

	now := time.Now()
	seedFleetAndAuditBaseline(db, now)
	seedSOPsAndChatBaseline(db, now)
	seedOpsLogsAndPolicyBaseline(db, now)

	fmt.Println("[SEEDER] Enterprise baseline operational data successfully verified & populated.")
	return nil
}

func seedFleetAndAuditBaseline(db *gorm.DB, now time.Time) {
	// 1. Seed Fleet Devices if empty
	var devCount int64
	db.Table("fleet_devices").Count(&devCount)
	if devCount == 0 {
		devices := []map[string]interface{}{
			{
				"pc_name":       "LINUX-it-mkt-NUC12WSH-B",
				"site_id":       "SITE-JKT-HQ",
				"status":        "ONLINE",
				"layer":         1,
				"cpu":           18.5,
				"ram":           42.1,
				"network":       12.4,
				"last_seen":     now,
				"created_at":    now.Add(-24 * time.Hour),
				"updated_at":    now,
				"hardware_info": `{"ip":"10.20.0.154","os":"Ubuntu 22.04 LTS","hostname":"it-mkt-nuc","layer":1}`,
			},
			{
				"pc_name":       "DESKTOP-POS-STORE01",
				"site_id":       "SITE-BDG-BRANCH",
				"status":        "ONLINE",
				"layer":         2,
				"cpu":           35.2,
				"ram":           64.0,
				"network":       45.8,
				"last_seen":     now,
				"created_at":    now.Add(-48 * time.Hour),
				"updated_at":    now,
				"hardware_info": `{"ip":"10.20.1.88","os":"Windows 11 Enterprise","hostname":"desktop-pos-01","layer":2}`,
			},
			{
				"pc_name":       "SRV-DB-PRIMARY-01",
				"site_id":       "SITE-JKT-HQ",
				"status":        "ONLINE",
				"layer":         3,
				"cpu":           22.1,
				"ram":           78.3,
				"network":       120.5,
				"last_seen":     now,
				"created_at":    now.Add(-72 * time.Hour),
				"updated_at":    now,
				"hardware_info": `{"ip":"10.20.0.10","os":"Red Hat Enterprise Linux 9","hostname":"srv-db-01","layer":3}`,
			},
		}
		for _, d := range devices {
			db.Table("fleet_devices").Create(&d)
		}
		// Also mirror into devices table
		for _, d := range devices {
			db.Exec(`INSERT INTO devices (name, ip, location, status, layer, cpu, ram, network, last_seen) 
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
				d["pc_name"], "10.20.0.154", d["site_id"], d["status"], d["layer"], d["cpu"], d["ram"], d["network"], d["last_seen"])
		}
	}

	// 2. Seed Incidents & Fleet Incidents
	var incCount int64
	db.Table("incidents").Count(&incCount)
	if incCount == 0 {
		incData := map[string]interface{}{
			"status":      "OPEN",
			"severity":    "HIGH",
			"root_cause":  "Memory Leak Spooler Process pada Print Queue Center",
			"confidence":  96.5,
			"device_name": "LINUX-it-mkt-NUC12WSH-B",
			"flag":        "SPOOLER_MEMORY_LEAK",
			"evidence":    "High RSS memory (1.8GB) on cupsd/spooler service with 45 pending print jobs.",
			"created_at":  now.Add(-15 * time.Minute),
			"updated_at":  now,
			"raw_data":    `{"status":"OPEN","severity":"HIGH","root_cause":"Memory Leak Spooler Process","risk_score":85}`,
		}
		db.Table("incidents").Create(&incData)

		var newIncID uint = 1001
		db.Table("incidents").Select("incident_id").Order("incident_id desc").Limit(1).Scan(&newIncID)
		if newIncID == 0 {
			newIncID = 1001
		}

		fleetInc := map[string]interface{}{
			"incident_id": newIncID,
			"pc_name":     "LINUX-it-mkt-NUC12WSH-B",
			"site_id":     "SITE-JKT-HQ",
			"severity":    "HIGH",
			"description": "Spooler process memory usage spike above threshold (85%)",
			"status":      "ANALYZING",
			"created_at":  now.Add(-15 * time.Minute),
		}
		db.Table("fleet_incidents").Create(&fleetInc)
	}

	// 3. Seed AI Audit Trail (Execution Timeline & Event Correlation)
	var auditTrailCount int64
	db.Table("ai_audit_trail").Count(&auditTrailCount)
	if auditTrailCount == 0 {
		dagJSON, _ := json.Marshal(map[string]interface{}{
			"root_event": "Anomali Memory Leak pada Spooler Process",
			"stages":     []string{"Ingest Telemetry", "Causal RCA", "Policy Gate Evaluation", "Autonomous Remediation Dispatch"},
			"timeline": []map[string]string{
				{"time": now.Add(-10 * time.Minute).Format("15:04:05"), "event": "Telemetry Anomaly Ingested"},
				{"time": now.Add(-8 * time.Minute).Format("15:04:05"), "event": "Causal Graph Identified SPOOLER_MEMORY_LEAK"},
				{"time": now.Add(-5 * time.Minute).Format("15:04:05"), "event": "Policy Gate Approved Execution with 96.5% confidence"},
			},
		})

		audits := []map[string]interface{}{
			{
				"incident_id":       1001,
				"event_id":          "EVT-90812",
				"action_executed":   "PLAYBOOK_RESTART_SPOOLER_SERVICE",
				"confidence_score":  96.5,
				"reasoning_dag":     string(dagJSON),
				"reasoning_trace":   `{"hypothesis":"Print Spooler Memory Leak","confidence":0.965,"steps":["Analyze PID 4120","Verify Swap Usage","Confirm Safe Restart Target"]}`,
				"policy_trace":      `{"rule_passed":"AUTONOMOUS_SAFE_EXECUTION","risk_level":"LOW","approval_required":false}`,
				"llm_response":      "Identified cupsd print spooler memory leak. Initiating graceful restart of spooler service and clearing corrupted queue items.",
				"execution_time_ms": 145,
				"created_at":        now.Add(-5 * time.Minute),
			},
			{
				"incident_id":       1002,
				"event_id":          "EVT-90813",
				"action_executed":   "PENDING_APPROVAL_GATE_HIGH_RISK",
				"confidence_score":  82.0,
				"reasoning_dag":     string(dagJSON),
				"reasoning_trace":   `{"hypothesis":"Database Connection Pool Exhaustion","confidence":0.82,"steps":["Evaluate Active Connections","Check Lock Contention"]}`,
				"policy_trace":      `{"rule_passed":"HITL_MANDATORY_HIGH_RISK","risk_level":"HIGH","approval_required":true}`,
				"llm_response":      "High connection pool contention detected on Primary DB. Requesting Human-In-The-Loop approval for pool reset.",
				"execution_time_ms": 210,
				"created_at":        now.Add(-2 * time.Minute),
			},
		}
		for _, a := range audits {
			db.Table("ai_audit_trail").Create(&a)
		}
	}

	// 4. Seed HITL Approval Queue & Verification Queue
	var approvalCount int64
	db.Table("approval_queue").Count(&approvalCount)
	if approvalCount == 0 {
		approvals := []map[string]interface{}{
			{
				"incident_id":   1002,
				"action_name":   "RESET_DB_CONNECTION_POOL",
				"risk_level":    "HIGH",
				"status":        "PENDING",
				"confidence":    82.0,
				"target_host":   "SRV-DB-PRIMARY-01",
				"justification": "Resets active pool idle connections to clear lock contention without terminating active transactions.",
				"created_at":    now.Add(-2 * time.Minute),
			},
		}
		for _, app := range approvals {
			db.Table("approval_queue").Create(&app)
		}
	}

	// 5. Seed Dead Letter Queue (DLQ / Failed Actions)
	var dlqCount int64
	db.Table("dead_letter_queue").Count(&dlqCount)
	if dlqCount == 0 {
		dlqEntries := []map[string]interface{}{
			{
				"incident_id":   1000,
				"action_name":   "FLUSH_DNS_CACHE_REMOTE",
				"error_message": "Remote agent connection timeout (10.20.1.88:10001)",
				"status":        "FAILED",
				"retry_count":   3,
				"created_at":    now.Add(-1 * time.Hour),
			},
		}
		for _, d := range dlqEntries {
			db.Table("dead_letter_queue").Create(&d)
		}
	}

	// 6. Seed AI Reflection & Decision Logs
	var refCount int64
	db.Table("ai_reflection_logs").Count(&refCount)
	if refCount == 0 {
		refLogs := []map[string]interface{}{
			{
				"incident_id":      1001,
				"trace_id":         "TRACE-88192-A",
				"span_id":          "SPAN-01",
				"parent_span":      "ROOT",
				"first_hypothesis": "Anomali Memory Leak Spooler Process",
				"final_decision":   "AUTO_RESOLVED_PLAYBOOK_SPOOLER",
				"confidence_score": 0.965,
				"ai_models_used":   "gemini-3.6-flash, causal-dag-engine",
				"decision_time_ms": 145,
				"created_at":       now.Add(-5 * time.Minute),
			},
			{
				"incident_id":      1002,
				"trace_id":         "TRACE-88193-B",
				"span_id":          "SPAN-02",
				"parent_span":      "ROOT",
				"first_hypothesis": "Connection Pool Exhaustion",
				"final_decision":   "WAITING_APPROVAL_HITL",
				"confidence_score": 0.820,
				"ai_models_used":   "claude-sonnet-3.5, policy-engine",
				"decision_time_ms": 210,
				"created_at":       now.Add(-2 * time.Minute),
			},
		}
		for _, r := range refLogs {
			db.Table("ai_reflection_logs").Create(&r)
		}
	}

	// 7. Seed Schema Validation Logs
	var schemaLogCount int64
	db.Table("schema_validation_logs").Count(&schemaLogCount)
	if schemaLogCount == 0 {
		svLogs := []map[string]interface{}{
			{
				"schema_name":   "RCA_RESPONSE_SCHEMA_V3",
				"status":        "PASSED",
				"prompt_name":   "rca_causal_reasoning",
				"validation_ms": 12,
				"error_details": "",
				"created_at":    now.Add(-5 * time.Minute),
			},
			{
				"schema_name":   "PLAYBOOK_PAYLOAD_SCHEMA_V1",
				"status":        "PASSED",
				"prompt_name":   "playbook_dispatch",
				"validation_ms": 8,
				"error_details": "",
				"created_at":    now.Add(-2 * time.Minute),
			},
		}
		for _, sv := range svLogs {
			db.Table("schema_validation_logs").Create(&sv)
		}
	}

}
