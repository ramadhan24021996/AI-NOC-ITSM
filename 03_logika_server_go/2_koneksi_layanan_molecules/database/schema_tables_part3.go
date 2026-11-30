package database

func tableDDLsPart3() []tableDDL {
	return []tableDDL{
		{"rbac_session_policies", `
			CREATE TABLE IF NOT EXISTS rbac_session_policies (
				role_name TEXT PRIMARY KEY,
				session_timeout_minutes INT DEFAULT 30,
				max_concurrent_sessions INT DEFAULT 5,
				enforce_mfa BOOLEAN DEFAULT FALSE,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"governance_approvals", `
			CREATE TABLE IF NOT EXISTS governance_approvals (
				approval_id SERIAL PRIMARY KEY,
				audit_id INTEGER,
				required_role TEXT NOT NULL,
				approved_by TEXT,
				status TEXT DEFAULT 'PENDING',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				resolved_at TIMESTAMP
			)
		`},
		{"dlq_hybrid", `
			CREATE TABLE IF NOT EXISTS dlq_hybrid (
				dlq_id SERIAL PRIMARY KEY,
				payload JSONB NOT NULL,
				reason TEXT,
				retry_count INTEGER DEFAULT 0,
				last_attempt TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				status TEXT DEFAULT 'PENDING',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"chat_sessions", `
			CREATE TABLE IF NOT EXISTS chat_sessions (
				id SERIAL PRIMARY KEY,
				client_id TEXT UNIQUE NOT NULL,
				pc_name TEXT,
				status TEXT DEFAULT 'OPEN',
				metadata JSONB,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"chat_messages", `
			CREATE TABLE IF NOT EXISTS chat_messages (
				id SERIAL PRIMARY KEY,
				client_id TEXT NOT NULL,
				sender TEXT NOT NULL,
				message TEXT,
				attachment_path TEXT,
				read_status TEXT DEFAULT 'SENT',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"telegram_chat_mappings", `
			CREATE TABLE IF NOT EXISTS telegram_chat_mappings (
				id SERIAL PRIMARY KEY,
				telegram_message_id BIGINT UNIQUE NOT NULL,
				client_id TEXT NOT NULL,
				chat_message_id INTEGER,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"approval_outbox", `
			CREATE TABLE IF NOT EXISTS approval_outbox (
				id BIGSERIAL PRIMARY KEY,
				event_type TEXT NOT NULL,
				aggregate_id BIGINT NOT NULL,
				payload JSONB NOT NULL,
				status TEXT DEFAULT 'PENDING',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				sent_at TIMESTAMP NULL,
				retry_count INTEGER DEFAULT 0,
				publish_ack BOOLEAN DEFAULT FALSE,
				last_error TEXT NULL
			)
		`},
		{"verification_logs", `
			CREATE TABLE IF NOT EXISTS verification_logs (
				id SERIAL PRIMARY KEY,
				incident_id INTEGER,
				verification_status TEXT,
				service_alive BOOLEAN DEFAULT TRUE,
				port_open BOOLEAN DEFAULT TRUE,
				cpu_normalized BOOLEAN DEFAULT TRUE,
				memory_normalized BOOLEAN DEFAULT TRUE,
				logs_clean BOOLEAN DEFAULT TRUE,
				rollback_needed BOOLEAN DEFAULT FALSE,
				response_latency_ms INTEGER DEFAULT 0,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"rollback_logs", `
			CREATE TABLE IF NOT EXISTS rollback_logs (
				id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				original_action TEXT,
				rollback_command TEXT,
				trigger_reason TEXT,
				rollback_result TEXT,
				state_machine TEXT DEFAULT 'INITIATED',
				timeline JSONB NULL,
				execution_rtt_ms INTEGER DEFAULT 0,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"processed_messages", `
			CREATE TABLE IF NOT EXISTS processed_messages (
				message_id TEXT PRIMARY KEY,
				subject TEXT NOT NULL,
				processed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"approval_queue", `
			CREATE TABLE IF NOT EXISTS approval_queue (
				id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				action_name TEXT NOT NULL,
				risk_level TEXT NOT NULL,
				status TEXT DEFAULT 'PENDING',
				version INTEGER DEFAULT 1,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"agent_heartbeats", `
			CREATE TABLE IF NOT EXISTS agent_heartbeats (
				agent TEXT PRIMARY KEY,
				status TEXT NOT NULL,
				uptime BIGINT,
				queue_depth INTEGER,
				cpu NUMERIC(5,2),
				last_seen TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"learning_gate_policy", `
			CREATE TABLE IF NOT EXISTS learning_gate_policy (
				id INT PRIMARY KEY,
				confidence_threshold NUMERIC(4,2) DEFAULT 0.75,
				require_human_confirmation BOOLEAN DEFAULT TRUE,
				require_success_verification BOOLEAN DEFAULT TRUE,
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"security_policy_rules", `
			CREATE TABLE IF NOT EXISTS security_policy_rules (
				id SERIAL PRIMARY KEY,
				rule_name TEXT UNIQUE NOT NULL,
				min_confidence NUMERIC(4,2) DEFAULT 0.80,
				action_allowed TEXT DEFAULT 'AUTO_EXECUTE',
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"ai_execution_constraints", `
			CREATE TABLE IF NOT EXISTS ai_execution_constraints (
				id SERIAL PRIMARY KEY,
				constraint_key TEXT UNIQUE NOT NULL,
				constraint_value TEXT NOT NULL,
				description TEXT DEFAULT '',
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				updated_by TEXT DEFAULT 'system'
			)
		`},
		{"recovery_mode_policy", `
			CREATE TABLE IF NOT EXISTS recovery_mode_policy (
				id INT PRIMARY KEY,
				auto_rollback BOOLEAN DEFAULT TRUE,
				max_retry_attempts INTEGER DEFAULT 3,
				cooldown_period_sec INTEGER DEFAULT 300,
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"incident_events", `
			CREATE TABLE IF NOT EXISTS incident_events (
				event_id SERIAL PRIMARY KEY,
				incident_id TEXT NOT NULL,
				event_type TEXT NOT NULL,
				payload JSONB,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"approval_events", `
			CREATE TABLE IF NOT EXISTS approval_events (
				event_id SERIAL PRIMARY KEY,
				approval_id INTEGER NOT NULL REFERENCES governance_approvals(approval_id) ON DELETE CASCADE,
				event_type TEXT NOT NULL,
				actor TEXT,
				payload JSONB,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"verification_events", `
			CREATE TABLE IF NOT EXISTS verification_events (
				event_id SERIAL PRIMARY KEY,
				verification_id INTEGER NOT NULL,
				event_type TEXT NOT NULL,
				payload JSONB,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"rollback_events", `
			CREATE TABLE IF NOT EXISTS rollback_events (
				event_id SERIAL PRIMARY KEY,
				rollback_id INTEGER NOT NULL,
				event_type TEXT NOT NULL,
				payload JSONB,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"security_events", `
			CREATE TABLE IF NOT EXISTS security_events (
				event_id SERIAL PRIMARY KEY,
				rule_name TEXT NOT NULL,
				event_type TEXT NOT NULL,
				payload JSONB,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"opa_policy_rules", `
			CREATE TABLE IF NOT EXISTS opa_policy_rules (
				id SERIAL PRIMARY KEY,
				rule_name TEXT UNIQUE NOT NULL,
				condition_expr TEXT NOT NULL,
				effect TEXT NOT NULL,
				priority INTEGER DEFAULT 1,
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"idempotency_registry", `
			CREATE TABLE IF NOT EXISTS idempotency_registry (
				execution_id TEXT PRIMARY KEY,
				command TEXT NOT NULL,
				target TEXT NOT NULL,
				params JSONB,
				response JSONB,
				status TEXT DEFAULT 'COMPLETED',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
	}
}
