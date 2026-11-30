package database

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"time"
)

func initSchemaPartitionsChatPhase3(tx *gorm.DB) error {
	// Create monthly partitions for telemetry_logs for the current year only (default partition handles out-of-bounds)
	currentYear := time.Now().Year()
	for year := currentYear; year <= currentYear; year++ {
		for m := 1; m <= 12; m++ {
			partitionName := fmt.Sprintf("telemetry_logs_y%dm%02d", year, m)
			startVal := fmt.Sprintf("%d-%02d-01 00:00:00", year, m)

			ny := year
			nm := m + 1
			if nm > 12 {
				ny = year + 1
				nm = 1
			}
			endVal := fmt.Sprintf("%d-%02d-01 00:00:00", ny, nm)

			partitionDDL := fmt.Sprintf(`
				CREATE TABLE IF NOT EXISTS %s 
				PARTITION OF telemetry_logs
				FOR VALUES FROM ('%s') TO ('%s')
			`, partitionName, startVal, endVal)

			if partErr := tx.Exec(partitionDDL).Error; partErr != nil {
				fmt.Printf("[Schema] Partition DDL failed: %v | DDL: %s\n", partErr, partitionDDL)
			}
		}
	}

	// Create DEFAULT partition for out-of-bounds dates to ensure NO INSERT EVER FAILS
	tx.Exec("CREATE TABLE IF NOT EXISTS telemetry_logs_default PARTITION OF telemetry_logs DEFAULT")

	// Create indices for chat tables
	tx.Exec("CREATE INDEX IF NOT EXISTS idx_chat_messages_client_id ON chat_messages (client_id)")
	tx.Exec("CREATE INDEX IF NOT EXISTS idx_telegram_chat_mappings_telegram_message_id ON telegram_chat_mappings (telegram_message_id)")

	// 7. Seed initial default config if empty
	var configCount int64
	tx.Table("config_versions").Count(&configCount)
	if configCount == 0 {
		defaultConfig := map[string]interface{}{
			"orchestrator_host":       "127.0.0.1",
			"orchestrator_port":       18800,
			"dashboard_port":          9999,
			"nats_host":               "127.0.0.1",
			"nats_port":               4222,
			"db_host":                 "localhost",
			"db_port":                 5432,
			"db_name":                 "osi_system",
			"latency_threshold":       200,
			"packet_loss_threshold":   20,
			"printer_queue_threshold": 10,
			"check_interval":          300,
			"recovery_mode":           "Semi-Auto",
			"netdata_master_url":      "http://127.0.0.1:19999",
		}
		configBytes, _ := json.Marshal(defaultConfig)
		if err := tx.Exec(`
			INSERT INTO config_versions (version_number, config_data, is_active, description)
			VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING
		`, 1, configBytes, true, "Initial Default Configuration").Error; err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to seed initial config: %w", err)
		}
	}

	// --- ENTERPRISE LIVE CHAT ENGINE SCHEMA (cloude.md) ---

	// operator_presence: real-time presence tracking (Redis TTL mirrors this)
	if err := tx.Exec(`
		CREATE TABLE IF NOT EXISTS operator_presence (
			operator_id    TEXT PRIMARY KEY,
			status         TEXT NOT NULL DEFAULT 'OFFLINE',
			last_seen      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			typing_to      TEXT DEFAULT ''
		)
	`).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to create operator_presence table: %w", err)
	}

	// chat_feedback: session resolution & AI suggestion tracking
	if err := tx.Exec(`
		CREATE TABLE IF NOT EXISTS chat_feedback (
			id                      SERIAL PRIMARY KEY,
			session_client_id       TEXT NOT NULL,
			resolution_status       TEXT DEFAULT 'PENDING',
			operator_notes          TEXT DEFAULT '',
			ai_recommendation_used  BOOLEAN DEFAULT FALSE,
			successful              BOOLEAN DEFAULT FALSE,
			escalation_level        TEXT DEFAULT 'L1',
			created_at              TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)
	`).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to create chat_feedback table: %w", err)
	}

	// Enhance chat_sessions with missing enterprise fields
	tx.Exec(`ALTER TABLE chat_sessions ADD COLUMN IF NOT EXISTS priority TEXT DEFAULT 'NORMAL'`)
	tx.Exec(`ALTER TABLE chat_sessions ADD COLUMN IF NOT EXISTS issue_category TEXT DEFAULT ''`)
	tx.Exec(`ALTER TABLE chat_sessions ADD COLUMN IF NOT EXISTS assigned_operator TEXT DEFAULT ''`)
	tx.Exec(`ALTER TABLE chat_sessions ADD COLUMN IF NOT EXISTS closed_at TIMESTAMP`)
	tx.Exec(`ALTER TABLE chat_sessions ADD COLUMN IF NOT EXISTS escalation_level TEXT DEFAULT 'L1'`)
	tx.Exec(`ALTER TABLE chat_sessions ADD COLUMN IF NOT EXISTS unread_count INTEGER DEFAULT 0`)

	// Enhance chat_messages with delivery/read receipt fields
	tx.Exec(`ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS delivered_at TIMESTAMP`)
	tx.Exec(`ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS read_at TIMESTAMP`)
	tx.Exec(`ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS attachment_type TEXT DEFAULT ''`)
	tx.Exec(`ALTER TABLE chat_messages ADD COLUMN IF NOT EXISTS attachment_url TEXT DEFAULT ''`)

	// Enhance approval_queue with version column for versioned optimistic locking
	tx.Exec(`ALTER TABLE approval_queue ADD COLUMN IF NOT EXISTS version INTEGER DEFAULT 1`)

	// Indices for performance
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_chat_sessions_status ON chat_sessions(status)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_chat_sessions_operator ON chat_sessions(assigned_operator)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_chat_messages_client_created ON chat_messages(client_id, created_at DESC)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_chat_messages_read_status ON chat_messages(read_status)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_operator_presence_status ON operator_presence(status)`)

	// ================================================================
	// PHASE 3: DATABASE HARDENING
	// ================================================================

	// retry_history: full audit trail of DLQ retry attempts
	tx.Exec(`CREATE TABLE IF NOT EXISTS retry_history (
		id              BIGSERIAL PRIMARY KEY,
		dlq_id          INTEGER REFERENCES dlq_hybrid(dlq_id) ON DELETE CASCADE,
		attempt_number  INTEGER NOT NULL DEFAULT 1,
		attempted_at    TIMESTAMP NOT NULL DEFAULT NOW(),
		success         BOOLEAN NOT NULL DEFAULT FALSE,
		error_reason    TEXT,
		response_code   TEXT,
		retry_strategy  TEXT DEFAULT 'exponential_backoff',
		site_id         TEXT DEFAULT 'global',
		event_id        TEXT,
		created_at      TIMESTAMP NOT NULL DEFAULT NOW()
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_retry_history_dlq_id    ON retry_history(dlq_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_retry_history_site_id   ON retry_history(site_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_retry_history_event_id  ON retry_history(event_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_retry_history_attempted ON retry_history(attempted_at DESC)`)

	// trace_integrity_reports: output of automated trace orphan auditor (Phase 11)
	tx.Exec(`CREATE TABLE IF NOT EXISTS trace_integrity_reports (
		id                  BIGSERIAL PRIMARY KEY,
		report_type         TEXT NOT NULL,
		trace_id            TEXT,
		parent_trace_id     TEXT,
		event_id            TEXT,
		incident_id         INTEGER,
		site_id             TEXT DEFAULT 'global',
		severity            TEXT DEFAULT 'WARNING',
		description         TEXT,
		detected_at         TIMESTAMP NOT NULL DEFAULT NOW(),
		resolved            BOOLEAN DEFAULT FALSE,
		resolved_at         TIMESTAMP,
		resolver            TEXT,
		scan_run_id         TEXT,
		raw_data            JSONB DEFAULT '{}'
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_trace_reports_trace_id   ON trace_integrity_reports(trace_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_trace_reports_type       ON trace_integrity_reports(report_type)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_trace_reports_site       ON trace_integrity_reports(site_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_trace_reports_detected   ON trace_integrity_reports(detected_at DESC)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_trace_reports_unresolved ON trace_integrity_reports(resolved) WHERE resolved = FALSE`)

	// agent_trust_scores: per-agent trust scoring for policy decisions (Phase 6)
	tx.Exec(`CREATE TABLE IF NOT EXISTS agent_trust_scores (
		id                         BIGSERIAL PRIMARY KEY,
		agent_name                 TEXT NOT NULL UNIQUE,
		site_id                    TEXT DEFAULT 'global',
		trust_score                NUMERIC(5,2) NOT NULL DEFAULT 100.0,
		heartbeat_score            NUMERIC(5,2) DEFAULT 100.0,
		false_positive_penalty     NUMERIC(5,2) DEFAULT 0.0,
		execution_success_bonus    NUMERIC(5,2) DEFAULT 0.0,
		rollback_frequency_penalty NUMERIC(5,2) DEFAULT 0.0,
		telemetry_integrity_score  NUMERIC(5,2) DEFAULT 100.0,
		spoof_detection_flag       BOOLEAN DEFAULT FALSE,
		total_events_processed     INTEGER DEFAULT 0,
		total_false_positives      INTEGER DEFAULT 0,
		total_rollbacks            INTEGER DEFAULT 0,
		total_successes            INTEGER DEFAULT 0,
		last_seen_at               TIMESTAMP,
		last_scored_at             TIMESTAMP NOT NULL DEFAULT NOW(),
		score_version              INTEGER DEFAULT 1,
		notes                      TEXT,
		created_at                 TIMESTAMP NOT NULL DEFAULT NOW(),
		updated_at                 TIMESTAMP NOT NULL DEFAULT NOW()
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_trust_scores_agent ON agent_trust_scores(agent_name)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_trust_scores_site  ON agent_trust_scores(site_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_trust_scores_score ON agent_trust_scores(trust_score)`)

	// anomaly_predictions: predictive intelligence output (Phase 10)
	tx.Exec(`CREATE TABLE IF NOT EXISTS anomaly_predictions (
		id                  BIGSERIAL PRIMARY KEY,
		device_id           TEXT NOT NULL,
		site_id             TEXT DEFAULT 'global',
		risk_score          NUMERIC(5,2) NOT NULL DEFAULT 0.0,
		predicted_failure   TEXT NOT NULL,
		confidence          NUMERIC(5,2) NOT NULL DEFAULT 0.0,
		recommended_action  TEXT,
		evidence_window_hrs INTEGER DEFAULT 24,
		prediction_horizon  INTEGER DEFAULT 4,
		model_version       TEXT DEFAULT '1.0',
		feature_snapshot    JSONB DEFAULT '{}',
		status              TEXT DEFAULT 'ACTIVE',
		predicted_at        TIMESTAMP NOT NULL DEFAULT NOW(),
		resolved_at         TIMESTAMP,
		acknowledged_by     TEXT,
		created_at          TIMESTAMP NOT NULL DEFAULT NOW()
	)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_anomaly_device    ON anomaly_predictions(device_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_anomaly_site      ON anomaly_predictions(site_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_anomaly_risk      ON anomaly_predictions(risk_score DESC)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_anomaly_status    ON anomaly_predictions(status)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_anomaly_predicted ON anomaly_predictions(predicted_at DESC)`)

	// Phase 3: hardening indexes on critical tables
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_approval_queue_status   ON approval_queue(status)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_approval_queue_incident ON approval_queue(incident_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_processed_messages_id   ON processed_messages(message_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_dlq_status_retry        ON dlq_hybrid(status, retry_count) WHERE status = 'PENDING'`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_rollback_logs_incident  ON rollback_logs(incident_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_verification_logs_incid ON verification_logs(incident_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_incident_events_incident ON incident_events(incident_id)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_incident_events_type     ON incident_events(event_type)`)
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_ai_audit_trail_created_at ON ai_audit_trail(created_at DESC)`)

	return nil
}
