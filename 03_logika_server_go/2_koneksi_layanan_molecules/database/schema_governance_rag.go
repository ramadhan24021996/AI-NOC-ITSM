package database

import (
	"gorm.io/gorm"
)

func initSchemaAuditGovernanceAndRAG(tx *gorm.DB) {
	// Phase 3: event sourcing — add trace_id + site_id to event tables
	tx.Exec(`ALTER TABLE incident_events    ADD COLUMN IF NOT EXISTS trace_id TEXT`)
	tx.Exec(`ALTER TABLE incident_events    ADD COLUMN IF NOT EXISTS site_id  TEXT DEFAULT 'global'`)
	tx.Exec(`ALTER TABLE incident_events    ADD COLUMN IF NOT EXISTS causal_chain TEXT[]`)
	tx.Exec(`ALTER TABLE approval_events    ADD COLUMN IF NOT EXISTS trace_id TEXT`)
	tx.Exec(`ALTER TABLE approval_events    ADD COLUMN IF NOT EXISTS site_id  TEXT DEFAULT 'global'`)
	tx.Exec(`ALTER TABLE rollback_events    ADD COLUMN IF NOT EXISTS trace_id TEXT`)
	tx.Exec(`ALTER TABLE rollback_events    ADD COLUMN IF NOT EXISTS site_id  TEXT DEFAULT 'global'`)
	tx.Exec(`ALTER TABLE verification_events ADD COLUMN IF NOT EXISTS trace_id TEXT`)
	tx.Exec(`ALTER TABLE verification_events ADD COLUMN IF NOT EXISTS site_id  TEXT DEFAULT 'global'`)
	tx.Exec(`ALTER TABLE ai_reflection_logs ADD COLUMN IF NOT EXISTS trace_id TEXT`)
	tx.Exec(`ALTER TABLE ai_reflection_logs ADD COLUMN IF NOT EXISTS span_id TEXT`)
	tx.Exec(`ALTER TABLE ai_reflection_logs ADD COLUMN IF NOT EXISTS parent_span TEXT`)
	tx.Exec(`ALTER TABLE incidents ADD COLUMN IF NOT EXISTS trace_id TEXT`)
	tx.Exec(`ALTER TABLE fleet_incidents ADD COLUMN IF NOT EXISTS trace_id TEXT`)
	tx.Exec(`ALTER TABLE immutable_audit_log ADD COLUMN IF NOT EXISTS trace_id TEXT`)

	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_incident_events_trace ON incident_events(trace_id) WHERE trace_id IS NOT NULL`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_approval_events_trace ON approval_events(trace_id) WHERE trace_id IS NOT NULL`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_rollback_events_trace ON rollback_events(trace_id) WHERE trace_id IS NOT NULL`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_ai_reflection_trace ON ai_reflection_logs(trace_id) WHERE trace_id IS NOT NULL`)

	// Phase 3: DLQ hardening — add site_id, event_id, resolved_at, OTel tracing, payload_hash, poison tag
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS site_id        TEXT DEFAULT 'global'`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS event_id       TEXT`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS resolved_at     TIMESTAMP`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS correlation_id TEXT`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS trace_id       TEXT`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS payload_hash   TEXT`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS replayed_by    TEXT`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS error_code     TEXT`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS stack_trace      TEXT`)
	tx.Exec(`ALTER TABLE dlq_hybrid ADD COLUMN IF NOT EXISTS is_poison        BOOLEAN DEFAULT FALSE`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_dlq_site ON dlq_hybrid(site_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_dlq_poison ON dlq_hybrid(is_poison, status)`)

	// Phase 6: Training Feedback Hardening — add OTel tracing, versioning, status, rejection_reason
	tx.Exec(`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS correlation_id   TEXT`)
	tx.Exec(`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS trace_id         TEXT`)
	tx.Exec(`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS knowledge_version INTEGER DEFAULT 1`)
	tx.Exec(`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS policy_version    INTEGER DEFAULT 1`)
	tx.Exec(`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS status            TEXT DEFAULT 'APPROVED'`)
	tx.Exec(`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS rejection_reason   TEXT`)
	tx.Exec(`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS ai_rca             TEXT`)
	tx.Exec(`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS human_rca          TEXT`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_feedback_status ON incident_feedback(status)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_feedback_trace ON incident_feedback(trace_id) WHERE trace_id IS NOT NULL`)

	// Phase 5: Policy Engine Hardening DDL
	tx.Exec(`ALTER TABLE fleet_sites ADD COLUMN IF NOT EXISTS criticality TEXT DEFAULT 'MEDIUM'`)
	tx.Exec(`CREATE TABLE IF NOT EXISTS policy_versions (
		id SERIAL PRIMARY KEY,
		version INTEGER NOT NULL UNIQUE,
		rules_json JSONB NOT NULL,
		description TEXT,
		is_active BOOLEAN DEFAULT FALSE,
		created_by TEXT DEFAULT 'system',
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_policy_versions_active ON policy_versions(is_active) WHERE is_active = TRUE`)

	tx.Exec(`CREATE TABLE IF NOT EXISTS policy_audit_trail (
		id SERIAL PRIMARY KEY,
		incident_id INTEGER,
		policy_version INTEGER,
		input_context JSONB NOT NULL,
		matched_rule TEXT,
		effect TEXT NOT NULL,
		evaluated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_policy_audit_incident ON policy_audit_trail(incident_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_policy_audit_effect ON policy_audit_trail(effect)`)

	tx.Exec(`CREATE TABLE IF NOT EXISTS rollback_policies (
		id SERIAL PRIMARY KEY,
		action_type TEXT NOT NULL UNIQUE,
		max_rollback_attempts INTEGER DEFAULT 1,
		trigger_on_verification_failure BOOLEAN DEFAULT TRUE,
		trigger_on_trust_drop BOOLEAN DEFAULT TRUE,
		trust_threshold NUMERIC(5,2) DEFAULT 70.0,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`)

	tx.Exec(`CREATE TABLE IF NOT EXISTS execution_ledger (
		execution_id TEXT PRIMARY KEY,
		incident_id INTEGER,
		decision_epoch BIGINT,
		command_hash TEXT,
		dispatch_state TEXT,
		agent_ack_state TEXT,
		verify_state TEXT,
		rollback_state TEXT,
		final_state TEXT,
		trace_hash TEXT,
		pre_state_hash TEXT,
		post_state_hash TEXT,
		nonce TEXT,
		agent_signature TEXT,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`)
	tx.Exec(`ALTER TABLE execution_ledger ADD COLUMN IF NOT EXISTS pre_state_hash TEXT`)
	tx.Exec(`ALTER TABLE execution_ledger ADD COLUMN IF NOT EXISTS post_state_hash TEXT`)
	tx.Exec(`ALTER TABLE execution_ledger ADD COLUMN IF NOT EXISTS nonce TEXT`)
	tx.Exec(`ALTER TABLE execution_ledger ADD COLUMN IF NOT EXISTS agent_signature TEXT`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_execution_ledger_incident ON execution_ledger(incident_id)`)

	tx.Exec(`CREATE TABLE IF NOT EXISTS host_execution_locks (
		host_name TEXT PRIMARY KEY,
		locked_by_execution_id TEXT,
		acquired_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		expires_at TIMESTAMP
	)`)

	// NOC IT AI v3.0 - Audit Governance Gaps (GAP 1 & GAP 6)
	tx.Exec(`CREATE TABLE IF NOT EXISTS decision_graphs (
		id SERIAL PRIMARY KEY,
		incident_id BIGINT,
		root_incident JSONB,
		consensus_output JSONB,
		critic_feedback JSONB,
		evidence_used JSONB,
		policy_applied JSONB,
		hitl_details JSONB,
		final_action_taken TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_decision_graphs_incident ON decision_graphs(incident_id)`)

	tx.Exec(`CREATE TABLE IF NOT EXISTS policy_snapshots (
		id SERIAL PRIMARY KEY,
		policy_snapshot_id TEXT UNIQUE NOT NULL,
		policy_version INTEGER NOT NULL,
		policy_content JSONB NOT NULL,
		signature_hash TEXT NOT NULL,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_policy_snapshots_sid ON policy_snapshots(policy_snapshot_id)`)

	tx.Exec(`ALTER TABLE incidents ADD COLUMN IF NOT EXISTS policy_snapshot_id TEXT`)
	tx.Exec(`ALTER TABLE incidents ADD COLUMN IF NOT EXISTS reasoning_trace JSONB`)
	tx.Exec(`ALTER TABLE incidents ADD COLUMN IF NOT EXISTS verification_time TIMESTAMP`)
	tx.Exec(`ALTER TABLE fleet_incidents ADD COLUMN IF NOT EXISTS policy_snapshot_id TEXT`)
	tx.Exec(`ALTER TABLE fleet_incidents ADD COLUMN IF NOT EXISTS state_version INTEGER DEFAULT 1`)

	// Harmonize incident_states columns across Go & Python pipelines
	tx.Exec(`ALTER TABLE incident_states ALTER COLUMN flag SET DEFAULT 'ACTIVE'`)
	tx.Exec(`ALTER TABLE incident_states ALTER COLUMN flag DROP NOT NULL`)
	tx.Exec(`ALTER TABLE incident_states ADD COLUMN IF NOT EXISTS from_state TEXT`)
	tx.Exec(`ALTER TABLE incident_states ADD COLUMN IF NOT EXISTS to_state TEXT`)
	tx.Exec(`ALTER TABLE incident_states ADD COLUMN IF NOT EXISTS result TEXT`)
	tx.Exec(`ALTER TABLE incident_states ADD COLUMN IF NOT EXISTS reason TEXT`)
	tx.Exec(`ALTER TABLE incident_states ADD COLUMN IF NOT EXISTS actor TEXT`)
	tx.Exec(`ALTER TABLE incident_states ADD COLUMN IF NOT EXISTS site_id TEXT DEFAULT 'global'`)
	tx.Exec(`ALTER TABLE incident_states ADD COLUMN IF NOT EXISTS context TEXT`)
	tx.Exec(`ALTER TABLE incident_states ADD COLUMN IF NOT EXISTS created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP`)

	// Evidence Explorer: AI evidence quality scoring table (previously only created by Python bootstrap script)
	tx.Exec(`CREATE TABLE IF NOT EXISTS ai_evidence_quality (
		id SERIAL PRIMARY KEY,
		incident_id VARCHAR(50),
		metrics_score FLOAT,
		logs_score FLOAT,
		topology_score FLOAT,
		overall_score FLOAT,
		evaluated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_ai_evidence_quality_evaluated ON ai_evidence_quality(evaluated_at DESC)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_incident_events_incident_created ON incident_events(incident_id, created_at)`)
	tx.Exec(`ALTER TABLE ai_evidence_logs ADD COLUMN IF NOT EXISTS created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP`)
	tx.Exec(`CREATE TABLE IF NOT EXISTS system_telemetry_events (
		id SERIAL PRIMARY KEY,
		agent_id VARCHAR(255) NOT NULL,
		event_type VARCHAR(100) NOT NULL,
		status VARCHAR(50) NOT NULL,
		layer INT NOT NULL,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_system_telemetry_events_created ON system_telemetry_events(created_at DESC)`)
	tx.Exec(`DO $$
	DECLARE
		parent_tbl TEXT;
		yr INT;
		mo INT;
		part_name TEXT;
		start_ts TIMESTAMP;
		end_ts TIMESTAMP;
	BEGIN
		FOREACH parent_tbl IN ARRAY ARRAY['incident_events', 'verification_logs', 'ai_audit_trail', 'chat_messages'] LOOP
			IF EXISTS (
				SELECT 1 FROM pg_partitioned_table p
				JOIN pg_class c ON c.oid = p.partrelid
				WHERE c.relname = parent_tbl
			) THEN
				FOR yr IN EXTRACT(YEAR FROM CURRENT_DATE)::INT .. (EXTRACT(YEAR FROM CURRENT_DATE)::INT + 1) LOOP
					FOR mo IN 1..12 LOOP
						part_name := format('%s_y%sm%s', parent_tbl, yr, lpad(mo::text, 2, '0'));
						start_ts := make_timestamp(yr, mo, 1, 0, 0, 0);
						end_ts := start_ts + INTERVAL '1 month';
						BEGIN
							EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF %I FOR VALUES FROM (%L) TO (%L)', part_name, parent_tbl, start_ts, end_ts);
						EXCEPTION WHEN OTHERS THEN
							NULL;
						END;
					END LOOP;
				END LOOP;
				BEGIN
					EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF %I DEFAULT', parent_tbl || '_default', parent_tbl);
				EXCEPTION WHEN OTHERS THEN
					NULL;
				END;
			END IF;
		END LOOP;
	END $$;`)

	// Schema drift migrations for devices, ai_audit_trail, policy_rules, knowledge_vectors, playbooks
	tx.Exec(`ALTER TABLE devices ADD COLUMN IF NOT EXISTS layer INTEGER DEFAULT 3`)
	tx.Exec(`ALTER TABLE ai_audit_trail ADD COLUMN IF NOT EXISTS confidence_score REAL DEFAULT 95.0`)
	tx.Exec(`ALTER TABLE policy_rules ADD COLUMN IF NOT EXISTS rule_name TEXT`)
	tx.Exec(`ALTER TABLE knowledge_vectors ADD COLUMN IF NOT EXISTS layer INTEGER DEFAULT 7`)
	tx.Exec(`ALTER TABLE playbooks ADD COLUMN IF NOT EXISTS category TEXT DEFAULT 'General Remediation'`)
	tx.Exec(`ALTER TABLE playbooks ADD COLUMN IF NOT EXISTS created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP`)

	// DAG Knowledge Lifecycle columns on device_dependencies / dependency_map
	tx.Exec(`ALTER TABLE device_dependencies ADD COLUMN IF NOT EXISTS confidence_score FLOAT DEFAULT 0.85`)
	tx.Exec(`ALTER TABLE device_dependencies ADD COLUMN IF NOT EXISTS prediction_accuracy FLOAT DEFAULT 0.90`)
	tx.Exec(`ALTER TABLE device_dependencies ADD COLUMN IF NOT EXISTS status VARCHAR(32) DEFAULT 'ACTIVE'`)

	// ── RAG Knowledge Engine Optimization (HNSW & GIN FTS Indexes) ──
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_kv_fts ON knowledge_vectors USING gin(to_tsvector('english', coalesce(title, '') || ' ' || coalesce(symptoms, '') || ' ' || coalesce(root_cause, '') || ' ' || coalesce(resolution, '')))`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_kv_hnsw ON knowledge_vectors USING hnsw (embedding vector_cosine_ops)`)

	// BAB 19: Causal Graph Learner - proposed_dag_changes table
	tx.Exec(`CREATE TABLE IF NOT EXISTS proposed_dag_changes (
		id SERIAL PRIMARY KEY,
		source_node VARCHAR(128) NOT NULL,
		target_node VARCHAR(128) NOT NULL,
		change_type VARCHAR(16) NOT NULL,
		statistical_score FLOAT NOT NULL,
		confidence FLOAT NOT NULL,
		current_status VARCHAR(32) DEFAULT 'PENDING_REVIEW',
		evidence_sampled_period VARCHAR(64),
		proposed_by VARCHAR(64) DEFAULT 'AI_DAG_Refresher',
		reviewer_notes TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		reviewed_at TIMESTAMPTZ,
		applied_at TIMESTAMPTZ
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_proposed_dag_changes_status ON proposed_dag_changes(current_status)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_proposed_dag_changes_nodes ON proposed_dag_changes(source_node, target_node)`)

}
