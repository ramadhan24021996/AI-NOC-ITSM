package incident

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	evStatusPass     = "PASS"
	evStatusConflict = "CONFLICT"
	evStatusStale    = "STALE"
	evStatusDup      = "DUPLICATE"
	evStatusNeedMore = "NEED MORE"
	evStatusRejected = "REJECTED"

	evStatsWindow        = 24 * time.Hour
	evTelemetryFreshness = 15 * time.Minute
	evCollectorWarnAfter = 2 * time.Minute
	evCollectorErrAfter  = 5 * time.Minute
)

var execEvidenceTypes = []string{"EXECUTION_EVIDENCE", "AUTO_MITIGATE", "ACTION_EXECUTED"}

var postEvidenceTypes = []string{"POST_REMEDIATION_EVIDENCE", "VERIFICATION_SUCCESS"}

var validIncidentIDRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

// EnsureEvidenceSchema guarantees that tables, columns, and monthly/default partitions
// required by Evidence Explorer and Rule #6 exist on live PostgreSQL instances.
func EnsureEvidenceSchema(db *gorm.DB) {
	if db == nil {
		return
	}
	_ = db.Exec(`ALTER TABLE ai_evidence_logs ADD COLUMN IF NOT EXISTS created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP`).Error
	_ = db.Exec(`CREATE TABLE IF NOT EXISTS system_telemetry_events (
		id SERIAL PRIMARY KEY,
		agent_id VARCHAR(255) NOT NULL,
		event_type VARCHAR(100) NOT NULL,
		status VARCHAR(50) NOT NULL,
		layer INT NOT NULL,
		payload JSONB NOT NULL,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	)`).Error
	_ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_system_telemetry_events_created ON system_telemetry_events(created_at DESC)`).Error
	_ = db.Exec(`CREATE TABLE IF NOT EXISTS ai_evidence_quality (
		id SERIAL PRIMARY KEY,
		incident_id VARCHAR(50),
		metrics_score FLOAT,
		logs_score FLOAT,
		topology_score FLOAT,
		overall_score FLOAT,
		evaluated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`).Error

	if db.Dialector != nil && db.Dialector.Name() == "postgres" {
		_ = db.Exec(`UPDATE rbac_policies
			SET permissions = jsonb_set(COALESCE(permissions, '{}'::jsonb), '{view_evidence}',
				CASE WHEN LOWER(role_name) IN ('superadmin', 'admin', 'noc_engineering') THEN 'true'::jsonb ELSE 'false'::jsonb END, true)
			WHERE permissions IS NULL OR NOT (permissions ? 'view_evidence')`).Error
		_ = db.Exec(`UPDATE rbac_policies
			SET permissions = jsonb_set(COALESCE(permissions, '{}'::jsonb), '{view_kgraph}',
				CASE WHEN LOWER(role_name) IN ('superadmin', 'admin', 'noc_engineering') THEN 'true'::jsonb ELSE 'false'::jsonb END, true)
			WHERE permissions IS NULL OR NOT (permissions ? 'view_kgraph')`).Error
		_ = db.Exec(`DO $$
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
		END $$;`).Error
	}
}

type evidenceCollector struct {
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	SuccessRate float64 `json:"success_rate"`
	LastSeen    string  `json:"last_seen"`
	Detail      string  `json:"detail"`
}

type evidenceLogItem struct {
	TraceID        string    `json:"trace_id"`
	IncidentID     string    `json:"incident_id"`
	Source         string    `json:"source"`
	Host           string    `json:"host"`
	Status         string    `json:"status"`
	DecisionReason string    `json:"decision_reason"`
	Quality        float64   `json:"quality"`
	Confidence     float64   `json:"confidence"`
	Age            string    `json:"age"`
	ObservedAt     time.Time `json:"observed_at"`
	dedupKey       string
}

type rule6State struct {
	ExecAt         *time.Time `json:"exec_at"`
	PostAt         *time.Time `json:"post_at"`
	Bound          bool       `json:"bound"`
	AssetMismatch  bool       `json:"asset_mismatch"`
	TargetAsset    string     `json:"target_asset,omitempty"`
	DecisionPassed bool       `json:"decision_passed"`
	Verdict        string     `json:"verdict"`
}

// satisfied enforces Rule #6 strictly: both execution_evidence and post_remediation_evidence
// must be bound with T_post >= T_exec and zero target_asset causal conflict.
func (r rule6State) satisfied() bool { return r.Bound && !r.AssetMismatch }

func evHumanAge(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	secs := int(time.Since(t).Seconds())
	if secs < 0 {
		secs = 0
	}
	switch {
	case secs < 60:
		return fmt.Sprintf("%d detik", secs)
	case secs < 3600:
		return fmt.Sprintf("%d menit", secs/60)
	case secs < 86400:
		return fmt.Sprintf("%d jam", secs/3600)
	default:
		return fmt.Sprintf("%d hari", secs/86400)
	}
}

// evNormalizeScorePct normalizes either [0..1] fraction scores or [0..100] percentage scores
// into canonical [0..100] percentage scale.
func evNormalizeScorePct(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v <= 1.0 {
		return v * 100.0
	}
	if v > 100.0 {
		return 100.0
	}
	return v
}

func evNormalizeConfidence(v float64) float64 {
	return evNormalizeScorePct(v)
}

func evPct(n, total int) string {
	if total == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", float64(n)*100.0/float64(total))
}

func evExtractPayloadAssetAndConf(rawPayload string) (string, float64) {
	rawPayload = strings.TrimSpace(rawPayload)
	if rawPayload == "" || rawPayload == "{}" {
		return "", 0
	}
	var pm map[string]interface{}
	if err := json.Unmarshal([]byte(rawPayload), &pm); err != nil {
		return "", 0
	}
	asset := ""
	for _, k := range []string{"target_asset", "device_name", "pc_name", "device", "host"} {
		if v, ok := pm[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				asset = s
				break
			}
		}
	}
	var conf float64
	for _, k := range []string{"verification_confidence", "confidence", "confidence_score"} {
		if v, ok := pm[k]; ok && v != nil {
			switch tv := v.(type) {
			case float64:
				conf = tv
			case string:
				if f, err := strconv.ParseFloat(strings.TrimSpace(tv), 64); err == nil {
					conf = f
				}
			}
			if conf > 0 {
				break
			}
		}
	}
	return asset, conf
}

var osiLayerNames = map[int]string{
	1: "L1 Physical", 2: "L2 Data Link", 3: "L3 Network", 4: "L4 Transport",
	5: "L5 Session", 6: "L6 Presentation", 7: "L7 Application",
}

func isExecEvidenceType(t string) bool {
	for _, x := range execEvidenceTypes {
		if strings.EqualFold(x, t) {
			return true
		}
	}
	return false
}

func isPostEvidenceType(t string) bool {
	for _, x := range postEvidenceTypes {
		if strings.EqualFold(x, t) {
			return true
		}
	}
	return false
}

// parseEvidenceIncidentParam normalizes trace/incident identifiers.
// Supports both numeric IDs (e.g., "38", "INC-38", "VER-1001") and alphanumeric IDs (e.g., "INC-TEST-01", "EQ-INC-TEST-01").
func parseEvidenceIncidentParam(raw string) (incID int, idStr string, ok bool) {
	s := strings.TrimSpace(raw)
	for _, p := range []string{"EQ-", "TRC-INC-", "TRC-", "EVT-", "AEL-", "VER-", "FLT-"} {
		if strings.HasPrefix(strings.ToUpper(s), p) {
			s = s[len(p):]
			break
		}
	}
	s = strings.TrimSpace(s)
	if s == "" || !validIncidentIDRe.MatchString(s) {
		return 0, "", false
	}
	if strings.HasPrefix(strings.ToUpper(s), "INC-") {
		tail := strings.TrimSpace(s[4:])
		if n, err := strconv.Atoi(tail); err == nil && n > 0 {
			return n, strconv.Itoa(n), true
		}
		if tail == "" {
			return 0, "", false
		}
		return 0, s, true
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n <= 0 {
			return 0, "", false
		}
		return n, strconv.Itoa(n), true
	}
	return 0, s, true
}
