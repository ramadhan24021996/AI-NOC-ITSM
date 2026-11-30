package database

import (
	"gorm.io/gorm"
)

func initSchemaPolicyAndRollbackSeeds(tx *gorm.DB) {
	// Seed default values for policies
	tx.Exec("INSERT INTO learning_gate_policy (id, confidence_threshold) VALUES (1, 0.75) ON CONFLICT (id) DO NOTHING")
	tx.Exec("INSERT INTO recovery_mode_policy (id, auto_rollback) VALUES (1, true) ON CONFLICT (id) DO NOTHING")
	tx.Exec("INSERT INTO security_policy_rules (rule_name, min_confidence, action_allowed) VALUES ('LOW_SEVERITY', 0.40, 'AUTO_EXECUTE') ON CONFLICT (rule_name) DO NOTHING")
	tx.Exec("INSERT INTO security_policy_rules (rule_name, min_confidence, action_allowed) VALUES ('MEDIUM_SEVERITY', 0.60, 'REQUIRE_APPROVAL') ON CONFLICT (rule_name) DO NOTHING")
	tx.Exec("INSERT INTO security_policy_rules (rule_name, min_confidence, action_allowed) VALUES ('HIGH_SEVERITY', 0.80, 'REQUIRE_APPROVAL') ON CONFLICT (rule_name) DO NOTHING")
	tx.Exec("INSERT INTO security_policy_rules (rule_name, min_confidence, action_allowed) VALUES ('CRITICAL_SEVERITY', 0.90, 'REQUIRE_APPROVAL') ON CONFLICT (rule_name) DO NOTHING")
	tx.Exec("INSERT INTO ai_execution_constraints (constraint_key, constraint_value, description) VALUES ('min_confidence', '85', 'Batas minimal skor AI (0-100)') ON CONFLICT (constraint_key) DO NOTHING")
	tx.Exec("INSERT INTO ai_execution_constraints (constraint_key, constraint_value, description) VALUES ('max_retry', '3', 'Maksimal recovery worker retry') ON CONFLICT (constraint_key) DO NOTHING")
	tx.Exec("INSERT INTO ai_execution_constraints (constraint_key, constraint_value, description) VALUES ('max_auto_severity', 'WARNING', 'Severity maksimal eksekusi otomatis') ON CONFLICT (constraint_key) DO NOTHING")
	tx.Exec("INSERT INTO ai_execution_constraints (constraint_key, constraint_value, description) VALUES ('required_freshness_sec', '30', 'Usia maksimum telemetri valid (detik)') ON CONFLICT (constraint_key) DO NOTHING")
	tx.Exec("INSERT INTO ai_execution_constraints (constraint_key, constraint_value, description) VALUES ('verification_timeout_sec', '120', 'Verification timeout dalam detik') ON CONFLICT (constraint_key) DO NOTHING")
	tx.Exec("INSERT INTO ai_execution_constraints (constraint_key, constraint_value, description) VALUES ('min_evidence_count', '2', 'Jumlah minimum bukti pendukung') ON CONFLICT (constraint_key) DO NOTHING")
	tx.Exec("INSERT INTO opa_policy_rules (rule_name, condition_expr, effect, priority) VALUES ('Force HITL on high risk and low confidence', 'risk >= HIGH and confidence < 0.85', 'FORCE_HITL', 10) ON CONFLICT (rule_name) DO UPDATE SET condition_expr = EXCLUDED.condition_expr")
	tx.Exec("INSERT INTO opa_policy_rules (rule_name, condition_expr, effect, priority) VALUES ('Force HITL on critical severity', 'severity == CRITICAL', 'FORCE_HITL', 9) ON CONFLICT (rule_name) DO UPDATE SET condition_expr = EXCLUDED.condition_expr")
	tx.Exec("INSERT INTO opa_policy_rules (rule_name, condition_expr, effect, priority) VALUES ('Auto execution default', 'confidence >= 0.90 and risk == LOW', 'AUTO_EXECUTE', 1) ON CONFLICT (rule_name) DO UPDATE SET condition_expr = EXCLUDED.condition_expr")

	// Seed default RBAC policies
	tx.Exec(`INSERT INTO rbac_policies (role_name, permissions) VALUES ('superadmin', '{"all": true}') ON CONFLICT (role_name) DO UPDATE SET permissions = EXCLUDED.permissions`)
	tx.Exec(`INSERT INTO rbac_policies (role_name, permissions) VALUES ('admin', '{"all": true, "access_config": true, "remote_access": true, "access_governance": true, "restart_containers": true, "user_management": true, "monitoring": true, "incident": true, "approval": true, "dashboard": true, "ai": true, "report": true, "configuration": true, "view_audit": true, "view_evidence": true, "view_kgraph": true, "server_health": true, "device_management": true, "rca": true, "live_logs": true}') ON CONFLICT (role_name) DO UPDATE SET permissions = EXCLUDED.permissions`)
	tx.Exec(`INSERT INTO rbac_policies (role_name, permissions) VALUES ('noc_engineering', '{"all": true, "access_config": true, "remote_access": true, "access_governance": true, "restart_containers": true, "user_management": true, "monitoring": true, "incident": true, "approval": true, "dashboard": true, "ai": true, "report": true, "configuration": true, "view_audit": true, "view_evidence": true, "view_kgraph": true, "server_health": true, "device_management": true, "rca": true, "live_logs": true}') ON CONFLICT (role_name) DO UPDATE SET permissions = EXCLUDED.permissions`)
	tx.Exec(`INSERT INTO rbac_policies (role_name, permissions) VALUES ('operator', '{"monitoring": true, "incident_create": true, "incident_update": true, "live_logs": true, "approval_request": true}') ON CONFLICT (role_name) DO UPDATE SET permissions = EXCLUDED.permissions`)
	tx.Exec(`INSERT INTO rbac_policies (role_name, permissions) VALUES ('viewer', '{"read_only": true, "monitoring": true, "report": true, "incident_history": true}') ON CONFLICT (role_name) DO UPDATE SET permissions = EXCLUDED.permissions`)

	// Apply schema migrations for existing tables
	tx.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS display_name TEXT DEFAULT ''")
	tx.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS avatar TEXT DEFAULT ''")
	tx.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS api_token TEXT DEFAULT ''")

	// [WS-1/K-05] Weak default accounts are no longer seeded (the first admin comes from
	// OSI_INITIAL_ADMIN_PASSWORD in the dashboard auth bootstrap).
	// [WS-1/S-04] Legacy non-bcrypt passwords are NOT re-hashed (that would preserve a weak/known
	// secret). They are locked so the account must reset its password.
	tx.Exec("UPDATE rbac_users SET password = '!LOCKED-RESET-REQUIRED' WHERE password NOT LIKE '$2%' AND password <> '!LOCKED-RESET-REQUIRED'")

	// Seed session policies
	tx.Exec("INSERT INTO rbac_session_policies (role_name, session_timeout_minutes, max_concurrent_sessions, enforce_mfa) VALUES ('superadmin', 15, 2, true) ON CONFLICT (role_name) DO NOTHING")
	tx.Exec("INSERT INTO rbac_session_policies (role_name, session_timeout_minutes, max_concurrent_sessions, enforce_mfa) VALUES ('admin', 30, 3, false) ON CONFLICT (role_name) DO NOTHING")
	tx.Exec("INSERT INTO rbac_session_policies (role_name, session_timeout_minutes, max_concurrent_sessions, enforce_mfa) VALUES ('noc_engineering', 60, 5, false) ON CONFLICT (role_name) DO NOTHING")
	tx.Exec("INSERT INTO rbac_session_policies (role_name, session_timeout_minutes, max_concurrent_sessions, enforce_mfa) VALUES ('operator', 120, 10, false) ON CONFLICT (role_name) DO NOTHING")
	tx.Exec("INSERT INTO rbac_session_policies (role_name, session_timeout_minutes, max_concurrent_sessions, enforce_mfa) VALUES ('viewer', 240, 99, false) ON CONFLICT (role_name) DO NOTHING")
	tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_processed_msg_id ON processed_messages(message_id)")
	tx.Exec("ALTER TABLE approval_outbox ADD COLUMN IF NOT EXISTS retry_count INTEGER DEFAULT 0")
	tx.Exec("ALTER TABLE approval_outbox ADD COLUMN IF NOT EXISTS publish_ack BOOLEAN DEFAULT FALSE")
	tx.Exec("ALTER TABLE approval_outbox ADD COLUMN IF NOT EXISTS last_error TEXT")
	tx.Exec("ALTER TABLE verification_logs ADD COLUMN IF NOT EXISTS response_latency_ms INTEGER DEFAULT 0")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS state_machine TEXT DEFAULT 'INITIATED'")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS timeline JSONB")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS execution_rtt_ms INTEGER DEFAULT 0")
	// [C-01] Security: command hash for integrity + allowlist enforcement
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS command_hash TEXT")
	// [H-01] OTel: correlation & trace propagation
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS correlation_id TEXT")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS trace_id TEXT")
	// [H-02] Verification: target host + retry tracking
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS target_host TEXT")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS retry_count INTEGER DEFAULT 0")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS rollback_type TEXT DEFAULT 'AUTO'")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS completion_time TIMESTAMP")
	// [M-01] State Machine: full transition history
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS state_history JSONB")
	// Enterprise Audit Focus: Version Control, Failure Analysis, Precheck Safety & HITL Governance
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS runbook_version TEXT DEFAULT '1.0.0'")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS script_version TEXT DEFAULT '1.0.0'")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS policy_version TEXT DEFAULT 'v1'")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS failure_analysis JSONB")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS precheck_passed BOOLEAN DEFAULT TRUE")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS precheck_details JSONB")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS requires_hitl BOOLEAN DEFAULT FALSE")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS hitl_approved_by TEXT")
	tx.Exec("ALTER TABLE rollback_logs ADD COLUMN IF NOT EXISTS hitl_approval_time TIMESTAMP")
	// [C-01] Allowlist table for rollback commands
	tx.Exec(`CREATE TABLE IF NOT EXISTS rollback_command_allowlist (
		id SERIAL PRIMARY KEY,
		command_pattern TEXT NOT NULL UNIQUE,
		description TEXT,
		risk_level TEXT DEFAULT 'MEDIUM',
		requires_approval BOOLEAN DEFAULT TRUE,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`)
	tx.Exec(`INSERT INTO rollback_command_allowlist (command_pattern, description, risk_level, requires_approval)
		VALUES
		('net start %', 'Windows Service Start', 'LOW', false),
		('net stop %', 'Windows Service Stop', 'MEDIUM', true),
		('Restore % backup config', 'Network Device Config Restore', 'HIGH', true),
		('systemctl restart %', 'Linux Service Restart', 'MEDIUM', true),
		('docker restart %', 'Container Restart', 'LOW', false),
		('kubectl rollout undo %', 'Kubernetes Rollout Undo', 'HIGH', true)
		ON CONFLICT (command_pattern) DO NOTHING`)
	// [M-01] State transition log table
	tx.Exec(`CREATE TABLE IF NOT EXISTS rollback_state_transitions (
		id SERIAL PRIMARY KEY,
		rollback_id INTEGER REFERENCES rollback_logs(id) ON DELETE CASCADE,
		from_state TEXT NOT NULL,
		to_state TEXT NOT NULL,
		reason TEXT,
		operator TEXT,
		transitioned_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`)
	tx.Exec("CREATE INDEX IF NOT EXISTS idx_rollback_state_transitions_rollback_id ON rollback_state_transitions(rollback_id)")
	tx.Exec("ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS feedback_state TEXT DEFAULT 'PENDING'")
	tx.Exec("CREATE INDEX IF NOT EXISTS idx_fleet_incidents_status_created ON fleet_incidents (status, created_at DESC)")
	tx.Exec("INSERT INTO dependency_map (source_node, target_node, dependency_type) SELECT 'agents', 'ingestion', 'telemetry' WHERE NOT EXISTS (SELECT 1 FROM dependency_map)")

}
