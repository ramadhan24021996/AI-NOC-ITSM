package database

func tableDDLsPart2() []tableDDL {
	return []tableDDL{
		{"immutable_audit_log", `
			CREATE TABLE IF NOT EXISTS immutable_audit_log (
				log_id SERIAL PRIMARY KEY,
				timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				action_type TEXT NOT NULL,
				actor TEXT NOT NULL,
				target TEXT,
				payload JSONB,
				prev_hash TEXT,
				hash_signature TEXT NOT NULL
			)
		`},
		{"system_audits", `
			CREATE TABLE IF NOT EXISTS system_audits (
				id SERIAL PRIMARY KEY,
				timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				health_score INTEGER,
				status VARCHAR(50),
				failed_components TEXT,
				root_cause TEXT,
				confidence INTEGER,
				recommendation TEXT,
				raw_json TEXT,
				audit_duration_ms INTEGER,
				auditor_version VARCHAR(50),
				audit_hash TEXT,
				previous_audit_hash TEXT,
				audit_type VARCHAR(100),
				component VARCHAR(100),
				action VARCHAR(100),
				details TEXT,
				metadata JSONB DEFAULT '{}'::jsonb
			)
		`},
		{"ai_reflection_logs", `
			CREATE TABLE IF NOT EXISTS ai_reflection_logs (
				id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				stage_version TEXT,
				first_hypothesis TEXT,
				second_hypothesis TEXT,
				final_decision TEXT,
				confidence_score REAL,
				ai_models_used TEXT,
				decision_time_ms INTEGER
			)
		`},
		{"ai_evidence_logs", `
			CREATE TABLE IF NOT EXISTS ai_evidence_logs (
				id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				evidence_type TEXT,
				evidence_data JSONB,
				validation_status TEXT,
				source_system TEXT,
				evidence_hash TEXT,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"ai_approval_logs", `
			CREATE TABLE IF NOT EXISTS ai_approval_logs (
				id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				risk_level TEXT,
				action_name TEXT,
				approved_by TEXT,
				approved_role TEXT,
				approved_at TIMESTAMP,
				approval_expiry TIMESTAMP,
				approval_status TEXT
			)
		`},
		{"ai_blast_radius_logs", `
			CREATE TABLE IF NOT EXISTS ai_blast_radius_logs (
				id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				impacted_sites INTEGER,
				impacted_pcs INTEGER,
				impacted_printers INTEGER,
				impacted_dashboards INTEGER,
				impact_level TEXT
			)
		`},
		{"fleet_services", `
			CREATE TABLE IF NOT EXISTS fleet_services (
				service_id SERIAL PRIMARY KEY,
				pc_name TEXT REFERENCES fleet_devices(pc_name) ON DELETE CASCADE,
				service_name TEXT NOT NULL,
				status TEXT DEFAULT 'UNKNOWN',
				start_type TEXT,
				last_updated TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				UNIQUE(pc_name, service_name)
			)
		`},
		{"fleet_processes", `
			CREATE TABLE IF NOT EXISTS fleet_processes (
				process_id SERIAL PRIMARY KEY,
				pc_name TEXT REFERENCES fleet_devices(pc_name) ON DELETE CASCADE,
				pid INTEGER,
				name TEXT NOT NULL,
				cpu_percent FLOAT,
				memory_mb FLOAT,
				last_updated TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				UNIQUE(pc_name, pid, name)
			)
		`},
		{"fleet_networks", `
			CREATE TABLE IF NOT EXISTS fleet_networks (
				network_id SERIAL PRIMARY KEY,
				pc_name TEXT REFERENCES fleet_devices(pc_name) ON DELETE CASCADE,
				interface_name TEXT NOT NULL,
				ip_address TEXT,
				status TEXT,
				rx_bytes BIGINT,
				tx_bytes BIGINT,
				last_updated TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				UNIQUE(pc_name, interface_name)
			)
		`},
		{"fleet_incidents", `
			CREATE TABLE IF NOT EXISTS fleet_incidents (
				incident_id SERIAL PRIMARY KEY,
				site_id TEXT REFERENCES fleet_sites(site_id) ON DELETE SET NULL,
				pc_name TEXT REFERENCES fleet_devices(pc_name) ON DELETE SET NULL,
				severity TEXT DEFAULT 'LOW',
				status TEXT DEFAULT 'OPEN',
				description TEXT,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				resolved_at TIMESTAMP
			)
		`},
		{"fleet_evidence", `
			CREATE TABLE IF NOT EXISTS fleet_evidence (
				evidence_id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES fleet_incidents(incident_id) ON DELETE CASCADE,
				evidence_type TEXT,
				s3_path TEXT,
				timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"incident_acknowledgements", `
			CREATE TABLE IF NOT EXISTS incident_acknowledgements (
				id SERIAL PRIMARY KEY,
				timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				agent_name TEXT,
				incident TEXT,
				rca TEXT,
				evidence TEXT,
				handling_steps TEXT,
				incharge TEXT,
				status TEXT
			)
		`},
		{"ai_confidence_calibration", `
			CREATE TABLE IF NOT EXISTS ai_confidence_calibration (
				root_cause_detail TEXT PRIMARY KEY,
				penalty REAL DEFAULT 0,
				consecutive_failures INTEGER DEFAULT 0,
				last_updated TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"remote_sessions", `
			CREATE TABLE IF NOT EXISTS remote_sessions (
				session_id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE SET NULL,
				device_id TEXT NOT NULL,
				operator TEXT NOT NULL,
				start_time TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				end_time TIMESTAMP,
				duration INTEGER,
				status TEXT DEFAULT 'ACTIVE',
				reason TEXT,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"ai_audit_trail", `
			CREATE TABLE IF NOT EXISTS ai_audit_trail (
				audit_id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				event_id TEXT UNIQUE NOT NULL,
				reasoning_dag JSONB,
				rag_vectors_retrieved JSONB,
				raw_prompt TEXT,
				llm_response TEXT,
				confidence_score REAL,
				action_executed TEXT,
				operator_feedback TEXT,
				reasoning_trace JSONB,
				planning_trace JSONB,
				policy_trace JSONB,
				memory_trace JSONB,
				worker_state TEXT,
				execution_time_ms INTEGER,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"ai_runtime_state", `
			CREATE TABLE IF NOT EXISTS ai_runtime_state (
				id SERIAL PRIMARY KEY,
				worker_id TEXT NOT NULL,
				state TEXT NOT NULL,
				previous_state TEXT,
				metadata JSONB,
				transitioned_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"ai_metrics", `
			CREATE TABLE IF NOT EXISTS ai_metrics (
				metric_id SERIAL PRIMARY KEY,
				event_id TEXT NOT NULL,
				model_used TEXT NOT NULL,
				latency_ms INTEGER,
				prompt_tokens INTEGER,
				completion_tokens INTEGER,
				hallucination_score REAL,
				cache_hit BOOLEAN,
				vector_recall_count INTEGER,
				confidence REAL,
				timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"rbac_policies", `
			CREATE TABLE IF NOT EXISTS rbac_policies (
				role_id SERIAL PRIMARY KEY,
				role_name TEXT UNIQUE NOT NULL,
				permissions JSONB NOT NULL,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"rbac_users", `
			CREATE TABLE IF NOT EXISTS rbac_users (
				user_id SERIAL PRIMARY KEY,
				username TEXT UNIQUE NOT NULL,
				password TEXT NOT NULL, -- Stored as bcrypt hash
				role_name TEXT NOT NULL,
				display_name TEXT DEFAULT '',
				avatar TEXT DEFAULT '',
				api_token TEXT DEFAULT '',
				dashboard_settings JSONB NOT NULL DEFAULT '{}',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"rbac_dashboard_templates", `
			CREATE TABLE IF NOT EXISTS rbac_dashboard_templates (
				role_name TEXT PRIMARY KEY,
				layout JSONB NOT NULL,
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"rbac_user_dashboard_overrides", `
			CREATE TABLE IF NOT EXISTS rbac_user_dashboard_overrides (
				username TEXT PRIMARY KEY,
				layout JSONB NOT NULL,
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"rbac_audit_logs", `
			CREATE TABLE IF NOT EXISTS rbac_audit_logs (
				log_id SERIAL PRIMARY KEY,
				username TEXT NOT NULL,
				action TEXT NOT NULL,
				target TEXT NOT NULL,
				details TEXT NOT NULL,
				ip_address TEXT DEFAULT '',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
	}
}
