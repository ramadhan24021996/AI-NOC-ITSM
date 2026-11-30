package database

func tableDDLsPart1() []tableDDL {
	return []tableDDL{
		{"fleet_sites", `
			CREATE TABLE IF NOT EXISTS fleet_sites (
				site_id TEXT PRIMARY KEY,
				site_name TEXT NOT NULL,
				router_ip TEXT,
				router_port INTEGER DEFAULT 10001,
				dns_primary TEXT,
				dns_secondary TEXT,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				default_remote_tool TEXT DEFAULT 'rustdesk'
			)
		`},
		{"fleet_printers", `
			CREATE TABLE IF NOT EXISTS fleet_printers (
				printer_id SERIAL PRIMARY KEY,
				site_id TEXT REFERENCES fleet_sites(site_id) ON DELETE CASCADE,
				pc_name TEXT,
				name TEXT NOT NULL,
				ip TEXT NOT NULL,
				status TEXT NOT NULL DEFAULT 'ONLINE',
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"incidents", `
			CREATE TABLE IF NOT EXISTS incidents (
				incident_id SERIAL PRIMARY KEY,
				timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				device_name TEXT REFERENCES devices(name) ON DELETE SET NULL,
				layer INTEGER,
				flag TEXT,
				evidence TEXT,
				raw_data JSONB,
				confidence FLOAT,
				rag_status TEXT DEFAULT 'GREEN',
				verification_time TIMESTAMP
			)
		`},
		{"golden_solutions", `
			CREATE TABLE IF NOT EXISTS golden_solutions (
				solution_id SERIAL PRIMARY KEY,
				tag TEXT NOT NULL,
				solution_data JSONB NOT NULL,
				confidence FLOAT DEFAULT 1.0,
				status TEXT DEFAULT 'GOLDEN'
			)
		`},
		{"golden_resolutions", `
			CREATE TABLE IF NOT EXISTS golden_resolutions (
				resolution_id SERIAL PRIMARY KEY,
				incident_layer INTEGER,
				incident_flag TEXT NOT NULL,
				resolution_data JSONB NOT NULL,
				execution_count INTEGER DEFAULT 1,
				confidence FLOAT DEFAULT 1.0,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				verified_by TEXT DEFAULT 'SYSTEM_ORCHESTRATOR'
			)
		`},
		{"incident_states", `
			CREATE TABLE IF NOT EXISTS incident_states (
				state_id SERIAL PRIMARY KEY,
				incident_id INTEGER UNIQUE REFERENCES incidents(incident_id) ON DELETE CASCADE,
				device_name TEXT REFERENCES devices(name) ON DELETE CASCADE,
				flag TEXT DEFAULT 'ACTIVE',
				status TEXT NOT NULL DEFAULT 'TRIGGERED',
				from_state TEXT,
				to_state TEXT,
				result TEXT,
				reason TEXT,
				actor TEXT,
				site_id TEXT DEFAULT 'global',
				context TEXT,
				severity TEXT DEFAULT 'MEDIUM',
				sla_minutes INTEGER DEFAULT 60,
				sla_deadline TIMESTAMP,
				sla_breached BOOLEAN DEFAULT FALSE,
				reopen_window_end TIMESTAMP,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				last_updated TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				resolved_at TIMESTAMP,
				rag_status TEXT DEFAULT 'GREEN'
			)
		`},
		{"post_incident_debriefs", `
			CREATE TABLE IF NOT EXISTS post_incident_debriefs (
				id SERIAL PRIMARY KEY,
				incident_id TEXT NOT NULL,
				is_rca_correct BOOLEAN DEFAULT TRUE,
				external_factors TEXT,
				operator_feedback TEXT,
				submitted_by TEXT DEFAULT 'NOC_OPERATOR',
				submitted_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"pdp_audit_logs", `
			CREATE TABLE IF NOT EXISTS pdp_audit_logs (
				log_id SERIAL PRIMARY KEY,
				policy_version TEXT DEFAULT 'v2.1.0',
				profile_name TEXT NOT NULL,
				total_steps INTEGER DEFAULT 1,
				max_risk_score FLOAT DEFAULT 0.0,
				decision TEXT NOT NULL,
				explainability JSONB NOT NULL,
				evaluated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"preapproved_action_catalog", `
			CREATE TABLE IF NOT EXISTS preapproved_action_catalog (
				action_id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				category TEXT NOT NULL,
				command_template TEXT NOT NULL,
				is_preapproved BOOLEAN DEFAULT TRUE,
				added_by TEXT DEFAULT 'NOC_SYSADMIN',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"rag_historical_logs", `
			CREATE TABLE IF NOT EXISTS rag_historical_logs (
				log_id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				old_rag_status TEXT,
				new_rag_status TEXT,
				reason TEXT,
				changed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"config_versions", `
			CREATE TABLE IF NOT EXISTS config_versions (
				version_id SERIAL PRIMARY KEY,
				version_number INTEGER UNIQUE NOT NULL,
				config_data JSONB NOT NULL,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				is_active BOOLEAN DEFAULT FALSE,
				description TEXT
			)
		`},
		{"incident_post_mortems", `
			CREATE TABLE IF NOT EXISTS incident_post_mortems (
				post_mortem_id SERIAL PRIMARY KEY,
				incident_id INTEGER UNIQUE REFERENCES incidents(incident_id) ON DELETE CASCADE,
				device_name TEXT REFERENCES devices(name) ON DELETE CASCADE,
				flag TEXT,
				mttr_seconds INTEGER,
				blast_radius TEXT,
				rca_summary TEXT,
				remediation_effectiveness TEXT,
				prevention_steps TEXT[],
				report_data JSONB,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"knowledge_vectors", `
			CREATE TABLE IF NOT EXISTS knowledge_vectors (
				incident_id TEXT PRIMARY KEY,
				title TEXT,
				symptoms TEXT,
				root_cause TEXT,
				resolution TEXT,
				embedding vector(768),
				confidence FLOAT,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				tags TEXT[]
			)
		`},
		{"knowledge_edges", `
			CREATE TABLE IF NOT EXISTS knowledge_edges (
				source_id TEXT REFERENCES knowledge_vectors(incident_id) ON DELETE CASCADE,
				target_id TEXT REFERENCES knowledge_vectors(incident_id) ON DELETE CASCADE,
				relationship_type VARCHAR(50) NOT NULL,
				weight DOUBLE PRECISION DEFAULT 1.0,
				co_occurrence_count INTEGER DEFAULT 1,
				last_reinforced_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				PRIMARY KEY (source_id, target_id, relationship_type)
			)
		`},
		{"incident_feedback", `
			CREATE TABLE IF NOT EXISTS incident_feedback (
				feedback_id SERIAL PRIMARY KEY,
				incident_id INTEGER REFERENCES incidents(incident_id) ON DELETE CASCADE,
				ai_root_cause TEXT,
				human_root_cause TEXT,
				score FLOAT,
				reviewer TEXT,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"dependency_map", `
			CREATE TABLE IF NOT EXISTS dependency_map (
				dependency_id SERIAL PRIMARY KEY,
				source_node TEXT NOT NULL REFERENCES devices(name) ON DELETE CASCADE,
				target_node TEXT NOT NULL REFERENCES devices(name) ON DELETE CASCADE,
				dependency_type TEXT
			)
		`},
		{"cmdb_assets", `
			CREATE TABLE IF NOT EXISTS cmdb_assets (
				asset_id TEXT PRIMARY KEY,
				parent_id TEXT REFERENCES cmdb_assets(asset_id) ON DELETE SET NULL,
				site_id TEXT REFERENCES fleet_sites(site_id) ON DELETE CASCADE,
				asset_type TEXT NOT NULL,
				name TEXT NOT NULL,
				status TEXT DEFAULT 'ONLINE',
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"health_scores", `
			CREATE TABLE IF NOT EXISTS health_scores (
				site_id TEXT PRIMARY KEY REFERENCES fleet_sites(site_id) ON DELETE CASCADE,
				score FLOAT NOT NULL,
				status TEXT NOT NULL,
				updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
		{"fleet_devices", `
			CREATE TABLE IF NOT EXISTS fleet_devices (
				pc_name TEXT PRIMARY KEY,
				site_id TEXT REFERENCES fleet_sites(site_id) ON DELETE SET NULL,
				status TEXT DEFAULT 'PENDING',
				is_approved BOOLEAN DEFAULT FALSE,
				hardware_info JSONB,
				last_seen TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				config_version INTEGER DEFAULT 0,
				rustdesk_id TEXT,
				rustdesk_version TEXT,
				rustdesk_running BOOLEAN DEFAULT FALSE
			)
		`},
		{"fleet_usbs", `
			CREATE TABLE IF NOT EXISTS fleet_usbs (
				usb_id SERIAL PRIMARY KEY,
				site_id TEXT REFERENCES fleet_sites(site_id) ON DELETE CASCADE,
				pc_name TEXT,
				name TEXT NOT NULL,
				manufacturer TEXT,
				fingerprint TEXT UNIQUE,
				status TEXT DEFAULT 'UNKNOWN',
				risk_level TEXT,
				first_seen TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				last_seen TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)
		`},
	}
}
