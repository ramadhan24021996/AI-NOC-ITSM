package core

import (
	"time"

	"gorm.io/gorm"
)

func seedSOPsAndChatBaseline(db *gorm.DB, now time.Time) {
	// 8. Seed Learning Gate Logs & SOP Metadata
	var sopMetaCount int64
	db.Table("sop_metadata").Count(&sopMetaCount)
	if sopMetaCount == 0 {
		sopMetas := []map[string]interface{}{
			{
				"sop_id":                 "SOP-SPOOLER-RESTART",
				"sop_name":               "Print Spooler Service Remediation",
				"initial_weight":         1.0,
				"total_success":          42,
				"total_failure":          1,
				"last_success_timestamp": now.Add(-5 * time.Minute),
				"created_at":             now.Add(-30 * 24 * time.Hour),
				"updated_at":             now,
			},
			{
				"sop_id":                 "SOP-DB-POOL-RESET",
				"sop_name":               "Database Connection Pool Reset",
				"initial_weight":         0.95,
				"total_success":          18,
				"total_failure":          0,
				"last_success_timestamp": now.Add(-1 * time.Hour),
				"created_at":             now.Add(-15 * 24 * time.Hour),
				"updated_at":             now,
			},
		}
		for _, sm := range sopMetas {
			db.Table("sop_metadata").Create(&sm)
		}
	}

	// 9. Seed Governance SOPs
	var sopCount int64
	db.Table("governance_sops").Count(&sopCount)
	if sopCount == 0 {
		sops := []map[string]interface{}{
			{
				"name":       "SPOOLER_MEMORY_REMEDIATION",
				"title":      "Automated Print Spooler Recovery",
				"trigger":    "SPOOLER_MEMORY_LEAK",
				"desc":       "Clears print queue backlog and restarts print spooler service with telemetry verification.",
				"status":     "ACTIVE",
				"version":    "v2.1",
				"created_at": now.Add(-30 * 24 * time.Hour),
			},
			{
				"name":       "DB_POOL_OPTIMIZER",
				"title":      "Database Pool Reset & Lock Release",
				"trigger":    "DB_POOL_EXHAUSTION",
				"desc":       "Recycles idle connections in connection pool when lock contention exceeds SLA thresholds.",
				"status":     "ACTIVE",
				"version":    "v1.4",
				"created_at": now.Add(-15 * 24 * time.Hour),
			},
		}
		for _, s := range sops {
			db.Table("governance_sops").Create(&s)
		}
	}

	// 10. Seed Playbooks
	var pbCount int64
	db.Table("playbooks").Count(&pbCount)
	if pbCount == 0 {
		pbs := []map[string]interface{}{
			{
				"id":         "PB-001",
				"name":       "Print Spooler Autonomous Recovery",
				"category":   "SYSTEM_SERVICE",
				"steps":      `[{"step":1,"action":"stop_service","target":"spooler"},{"step":2,"action":"clear_temp_files","target":"/var/spool/cups"},{"step":3,"action":"start_service","target":"spooler"}]`,
				"status":     "ACTIVE",
				"created_at": now.Add(-30 * 24 * time.Hour),
			},
			{
				"id":         "PB-002",
				"name":       "Network Gateway Interface Bounce",
				"category":   "NETWORK",
				"steps":      `[{"step":1,"action":"flush_dns","target":"gateway"},{"step":2,"action":"ping_test","target":"8.8.8.8"}]`,
				"status":     "ACTIVE",
				"created_at": now.Add(-20 * 24 * time.Hour),
			},
		}
		for _, pb := range pbs {
			db.Table("playbooks").Create(&pb)
		}
	}

	// 11. Seed Live Chat Sessions & Messages
	var chatSessionCount int64
	db.Table("chat_sessions").Count(&chatSessionCount)
	if chatSessionCount == 0 {
		sessions := []map[string]interface{}{
			{
				"session_id":        "SESS-JKT-001",
				"client_id":         "LINUX-it-mkt-NUC12WSH-B",
				"pc_name":           "LINUX-it-mkt-NUC12WSH-B",
				"operator_username": "Admin NOC",
				"status":            "ACTIVE",
				"unread_count":      0,
				"created_at":        now.Add(-30 * time.Minute),
				"updated_at":        now,
			},
		}
		for _, cs := range sessions {
			db.Table("chat_sessions").Create(&cs)
		}

		msgs := []map[string]interface{}{
			{
				"session_id": "SESS-JKT-001",
				"client_id":  "LINUX-it-mkt-NUC12WSH-B",
				"sender":     "CLIENT",
				"message":    "Printer kasir di gedung A mengalami kendala koneksi jam.",
				"timestamp":  now.Add(-25 * time.Minute),
			},
			{
				"session_id": "SESS-JKT-001",
				"client_id":  "LINUX-it-mkt-NUC12WSH-B",
				"sender":     "AI_COPILOT",
				"message":    "AI System telah mengidentifikasi antrean spooler penuh. Playbook remediasi otomatis siap dijalankan.",
				"timestamp":  now.Add(-24 * time.Minute),
			},
			{
				"session_id": "SESS-JKT-001",
				"client_id":  "LINUX-it-mkt-NUC12WSH-B",
				"sender":     "NOC_OPERATOR",
				"message":    "Baik, persetujuan remediasi otomatis disetujui.",
				"timestamp":  now.Add(-20 * time.Minute),
			},
		}
		for _, m := range msgs {
			db.Table("chat_messages").Create(&m)
		}
	}

}
