package database

import (
	"fmt"
	"gorm.io/gorm"
	"strings"
)

// InitializeSchema sets up all required PostgreSQL tables, partitions, triggers, and indices.
func InitializeSchema(db *gorm.DB) error {
	_ = db.Exec("CREATE EXTENSION IF NOT EXISTS vector")

	tx := db.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	if err := tx.Exec("SELECT pg_advisory_xact_lock(74283921)").Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to acquire schema migration advisory lock: %w", err)
	}

	if err := initSchemaCoreTables(tx); err != nil {
		return err
	}

	var tableDDLs []tableDDL
	tableDDLs = append(tableDDLs, tableDDLsPart1()...)
	tableDDLs = append(tableDDLs, tableDDLsPart2()...)
	tableDDLs = append(tableDDLs, tableDDLsPart3()...)
	for _, item := range tableDDLs {
		tbl := item.Name
		ddl := item.DDL
		if tbl == "knowledge_vectors" {
			var vecExt int
			tx.Raw("SELECT COUNT(*) FROM pg_extension WHERE extname = 'vector'").Scan(&vecExt)
			if vecExt == 0 {
				ddl = strings.Replace(ddl, "vector(384)", "TEXT", 1)
			}
		}
		if err := tx.Exec(ddl).Error; err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to create table %s: %w", tbl, err)
		}
	}

	initSchemaPolicyAndRollbackSeeds(tx)
	if err := initSchemaPartitionsChatPhase3(tx); err != nil {
		return err
	}
	initSchemaAuditGovernanceAndRAG(tx)

	if err := tx.Commit().Error; err != nil {
		return fmt.Errorf("failed to commit DDL transaction: %w", err)
	}
	return nil
}

type tableDDL struct {
	Name string
	DDL  string
}

func initSchemaCoreTables(tx *gorm.DB) error {
	// Devices Table
	if err := tx.Exec(`
		CREATE TABLE IF NOT EXISTS devices (
			device_id SERIAL PRIMARY KEY,
			name TEXT UNIQUE NOT NULL,
			ip TEXT,
			layer INTEGER,
			location TEXT,
			status TEXT DEFAULT 'ONLINE',
			metadata JSONB,
			tenant_id TEXT DEFAULT 'default_tenant'
		)
	`).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to create devices table: %w", err)
	}

	// Check if telemetry_logs is already created and if it's partitioned
	var isPartitioned bool
	row := tx.Raw(`
		SELECT relkind FROM pg_class 
		WHERE relname = 'telemetry_logs' 
		AND relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = 'public')
	`).Row()
	var relkind string
	if err := row.Scan(&relkind); err == nil {
		if relkind != "p" {
			// Drop non-partitioned table
			if err := tx.Exec("DROP TABLE telemetry_logs CASCADE").Error; err != nil {
				tx.Rollback()
				return fmt.Errorf("failed to drop non-partitioned telemetry_logs: %w", err)
			}
		} else {
			isPartitioned = true
		}
	}

	if !isPartitioned {
		if err := tx.Exec(`
			CREATE TABLE IF NOT EXISTS telemetry_logs (
				log_id SERIAL,
				device_name TEXT REFERENCES devices(name) ON DELETE CASCADE,
				metric_type TEXT NOT NULL,
				metric_value FLOAT NOT NULL,
				timestamp TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
				metadata JSONB,
				tenant_id TEXT DEFAULT 'default_tenant',
				PRIMARY KEY (log_id, timestamp)
			) PARTITION BY RANGE (timestamp)
		`).Error; err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to create telemetry_logs table: %w", err)
		}
	}

	// Create notify trigger
	if err := tx.Exec(`
		CREATE OR REPLACE FUNCTION notify_telemetry_insert() RETURNS trigger AS $$
		DECLARE
			payload text;
		BEGIN
			payload := row_to_json(NEW)::text;
			IF length(payload) > 7500 THEN
				payload := json_build_object(
					'log_id', NEW.log_id,
					'device_name', NEW.device_name,
					'metric_type', NEW.metric_type,
					'metric_value', NEW.metric_value,
					'timestamp', NEW.timestamp,
					'tenant_id', NEW.tenant_id,
					'truncated_metadata', true
				)::text;
			END IF;
			BEGIN
				PERFORM pg_notify('telemetry_stream', payload);
			EXCEPTION WHEN OTHERS THEN
				-- Never fail the INSERT if notification stream fails
				NULL;
			END;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql;
	`).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to create notify_telemetry_insert function: %w", err)
	}

	// Check trigger
	var triggerExists int
	if err := tx.Raw(`
		SELECT COUNT(*) FROM pg_trigger 
		WHERE tgname = 'telemetry_notify_trigger' 
		  AND tgrelid = 'telemetry_logs'::regclass
	`).Scan(&triggerExists).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to check trigger: %w", err)
	}

	if triggerExists == 0 {
		if err := tx.Exec("DROP TRIGGER IF EXISTS telemetry_notify_trigger ON telemetry_logs").Error; err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to drop trigger: %w", err)
		}
		if err := tx.Exec(`
			CREATE TRIGGER telemetry_notify_trigger
			AFTER INSERT ON telemetry_logs
			FOR EACH ROW EXECUTE FUNCTION notify_telemetry_insert();
		`).Error; err != nil {
			tx.Rollback()
			return fmt.Errorf("failed to create trigger: %w", err)
		}
	}

	// Performance Optimization for API Dashboard queries
	if err := tx.Exec(`
		CREATE INDEX IF NOT EXISTS idx_telemetry_logs_dev_metric_time 
		ON telemetry_logs (device_name, metric_type, timestamp DESC);
	`).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to create index on telemetry_logs: %w", err)
	}

	// Performance Optimization: GIN index for fast AI and RCA queries on dynamic telemetry metadata
	if err := tx.Exec(`
		CREATE INDEX IF NOT EXISTS idx_telemetry_logs_metadata_gin 
		ON telemetry_logs USING GIN (metadata);
	`).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to create GIN index on telemetry_logs metadata: %w", err)
	}

	return nil
}
