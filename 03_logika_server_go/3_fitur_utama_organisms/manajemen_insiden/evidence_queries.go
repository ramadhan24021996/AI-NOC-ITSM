package incident

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"time"
)

func collectRule6AndQualityEvidence(db *gorm.DB, rule6 map[string]*rule6State, logs []evidenceLogItem, warnings []string) ([]evidenceLogItem, []string) {
	// A. Rule #6 evidence events (incident_events)
	type evRow struct {
		EventID    int       `gorm:"column:event_id"`
		IncidentID string    `gorm:"column:incident_id"`
		EventType  string    `gorm:"column:event_type"`
		Payload    string    `gorm:"column:payload"`
		IncHost    string    `gorm:"column:inc_host"`
		IncConf    float64   `gorm:"column:inc_conf"`
		CreatedAt  time.Time `gorm:"column:created_at"`
	}
	var evRows []evRow
	if err := db.Raw(`
		SELECT e.event_id, e.incident_id, e.event_type,
		       COALESCE(CAST(e.payload AS TEXT), '{}') AS payload,
		       COALESCE(i.device_name, '') AS inc_host,
		       COALESCE(i.confidence, 0) AS inc_conf,
		       e.created_at
		FROM incident_events e
		LEFT JOIN incidents i ON CAST(i.incident_id AS TEXT) = e.incident_id
		WHERE e.event_type IN ?
		ORDER BY e.created_at DESC
		LIMIT 25
	`, append(append([]string{}, execEvidenceTypes...), postEvidenceTypes...)).Scan(&evRows).Error; err != nil {
		warnings = append(warnings, "incident_events: "+err.Error())
	}
	for _, e := range evRows {
		st := rule6[e.IncidentID]
		if st == nil {
			st = &rule6State{Verdict: "NO REMEDIATION EVIDENCE"}
		}
		evHost, evConf := evExtractPayloadAssetAndConf(e.Payload)
		host := evHost
		if host == "" {
			host = e.IncHost
		}
		conf := evConf
		if conf <= 0 {
			conf = e.IncConf
		}
		isPost := isPostEvidenceType(e.EventType)
		item := evidenceLogItem{
			TraceID:    fmt.Sprintf("EVT-%d", e.EventID),
			IncidentID: e.IncidentID,
			Source:     "incident_events · " + e.EventType,
			Host:       host,
			Confidence: evNormalizeConfidence(conf),
			ObservedAt: e.CreatedAt,
		}
		switch {
		case st.AssetMismatch:
			item.Status, item.Quality = evStatusConflict, 15
		case st.satisfied():
			item.Status, item.Quality = evStatusPass, 100
		case isPost:
			item.Status, item.Quality = evStatusConflict, 30
		default:
			item.Status, item.Quality = evStatusNeedMore, 60
		}
		item.DecisionReason = "Rule #6: " + st.Verdict
		logs = append(logs, item)
	}

	// B. AI evidence quality scoring (ai_evidence_quality)
	type qRow struct {
		IncidentID   string    `gorm:"column:incident_id"`
		MetricsScore float64   `gorm:"column:metrics_score"`
		LogsScore    float64   `gorm:"column:logs_score"`
		TopoScore    float64   `gorm:"column:topology_score"`
		OverallScore float64   `gorm:"column:overall_score"`
		Host         string    `gorm:"column:host"`
		Conf         float64   `gorm:"column:conf"`
		EvaluatedAt  time.Time `gorm:"column:evaluated_at"`
	}
	var qRows []qRow
	if err := db.Raw(`
		SELECT q.incident_id, COALESCE(q.metrics_score, 0) AS metrics_score, COALESCE(q.logs_score, 0) AS logs_score,
		       COALESCE(q.topology_score, 0) AS topology_score, COALESCE(q.overall_score, 0) AS overall_score,
		       COALESCE(i.device_name, '') AS host, COALESCE(i.confidence, q.overall_score, 0) AS conf, q.evaluated_at
		FROM ai_evidence_quality q
		LEFT JOIN incidents i ON CAST(i.incident_id AS TEXT) = q.incident_id
		ORDER BY q.evaluated_at DESC
		LIMIT 15
	`).Scan(&qRows).Error; err != nil {
		warnings = append(warnings, "ai_evidence_quality: "+err.Error())
	}
	for _, q := range qRows {
		metricsPct := evNormalizeScorePct(q.MetricsScore)
		logsPct := evNormalizeScorePct(q.LogsScore)
		topoPct := evNormalizeScorePct(q.TopoScore)
		overallPct := evNormalizeScorePct(q.OverallScore)
		status := evStatusPass
		switch {
		case overallPct < 50.0:
			status = evStatusRejected
		case overallPct < 70.0:
			status = evStatusNeedMore
		}
		logs = append(logs, evidenceLogItem{
			TraceID:        "EQ-" + q.IncidentID,
			IncidentID:     q.IncidentID,
			Source:         "ai_evidence_quality",
			Host:           q.Host,
			Status:         status,
			DecisionReason: fmt.Sprintf("Skor evidence %.0f%% (metrics %.0f%% · logs %.0f%% · topology %.0f%%)", overallPct, metricsPct, logsPct, topoPct),
			Quality:        overallPct,
			Confidence:     evNormalizeConfidence(q.Conf),
			ObservedAt:     q.EvaluatedAt,
		})
	}
	return logs, warnings
}

func collectIncidentAnomalyEvidence(db *gorm.DB, rule6 map[string]*rule6State, lastTelemetry map[string]time.Time, logs []evidenceLogItem, warnings []string) ([]evidenceLogItem, []string) {
	// C. Incident anomaly evidence (incidents)
	type incRow struct {
		IncidentID  int       `gorm:"column:incident_id"`
		DeviceName  string    `gorm:"column:device_name"`
		Flag        string    `gorm:"column:flag"`
		Evidence    string    `gorm:"column:evidence"`
		RawData     string    `gorm:"column:raw_data"`
		Confidence  float64   `gorm:"column:confidence"`
		Layer       int       `gorm:"column:layer"`
		StateStatus string    `gorm:"column:state_status"`
		Timestamp   time.Time `gorm:"column:timestamp"`
	}
	var incRows []incRow
	if err := db.Raw(`
		SELECT i.incident_id, COALESCE(i.device_name, '') AS device_name, COALESCE(i.flag, '') AS flag,
		       COALESCE(i.evidence, '') AS evidence, COALESCE(CAST(i.raw_data AS TEXT), '') AS raw_data,
		       COALESCE(i.confidence, 0) AS confidence, COALESCE(i.layer, 0) AS layer,
		       COALESCE(s.status, '') AS state_status,
		       i.timestamp
		FROM incidents i
		LEFT JOIN incident_states s ON s.incident_id = i.incident_id
		ORDER BY CASE WHEN UPPER(COALESCE(s.status, '')) = 'RESOLVED' OR UPPER(COALESCE(i.flag, '')) = 'RESOLVED' THEN 0 ELSE 1 END, i.timestamp DESC
		LIMIT 20
	`).Scan(&incRows).Error; err != nil {
		warnings = append(warnings, "incidents: "+err.Error())
	}
	for _, inc := range incRows {
		idStr := strconv.Itoa(inc.IncidentID)
		conf := evNormalizeConfidence(inc.Confidence)
		devTrim := strings.TrimSpace(inc.DeviceName)
		lastTel, hasTel := lastTelemetry[devTrim]
		fresh := devTrim != "" && hasTel && time.Since(lastTel) <= evTelemetryFreshness

		rawStatus := ""
		hasRaw := strings.TrimSpace(inc.RawData) != "" && strings.TrimSpace(inc.RawData) != "null"
		if hasRaw {
			var rm map[string]interface{}
			if json.Unmarshal([]byte(inc.RawData), &rm) == nil {
				if rs, ok := rm["status"]; ok && rs != nil {
					rawStatus = strings.TrimSpace(fmt.Sprint(rs))
				}
			}
		}
		resolved := strings.EqualFold(inc.Flag, "RESOLVED") || strings.EqualFold(rawStatus, "RESOLVED") || strings.EqualFold(inc.StateStatus, "RESOLVED")

		quality := 0.0
		if strings.TrimSpace(inc.Evidence) != "" {
			quality += 35
		}
		if hasRaw {
			quality += 15
		}
		if fresh {
			quality += 25
		}
		if conf >= 70 {
			quality += 25
		}

		dedup := ""
		if devTrim != "" {
			dedup = strings.ToLower(devTrim) + "|" + strings.ToUpper(strings.TrimSpace(inc.Flag))
		}

		st := rule6[idStr]
		item := evidenceLogItem{
			TraceID:    "INC-" + idStr,
			IncidentID: idStr,
			Source:     "incidents",
			Host:       devTrim,
			Quality:    quality,
			Confidence: conf,
			ObservedAt: inc.Timestamp,
			dedupKey:   dedup,
		}
		switch {
		case st != nil && st.AssetMismatch:
			item.Status = evStatusConflict
			item.DecisionReason = "Rule #6: " + st.Verdict
		case resolved && (st == nil || !st.satisfied()):
			item.Status = evStatusConflict
			if st != nil && st.Verdict != "" && st.Verdict != "NO REMEDIATION EVIDENCE" {
				item.DecisionReason = "RESOLVED tanpa dual-evidence Rule #6 (" + st.Verdict + ")"
			} else {
				item.DecisionReason = "RESOLVED tanpa dual-evidence Rule #6 (execution + post-remediation)"
			}
		case conf > 0 && conf < 50:
			item.Status = evStatusNeedMore
			item.DecisionReason = fmt.Sprintf("Confidence %.0f%% di bawah ambang 50%% — butuh bukti tambahan (%s)", conf, inc.Flag)
		case !resolved && !fresh:
			item.Status = evStatusStale
			hostLabel := devTrim
			if hostLabel == "" {
				hostLabel = "tanpa-host"
			}
			item.DecisionReason = fmt.Sprintf("Telemetri %s tidak segar (> 15 menit) — anomali: %s", hostLabel, inc.Flag)
		default:
			item.Status = evStatusPass
			if resolved {
				item.DecisionReason = "RESOLVED · Rule #6: " + st.Verdict
			} else {
				item.DecisionReason = "Anomali tervalidasi dengan telemetri segar: " + inc.Flag
			}
		}
		logs = append(logs, item)
	}
	return logs, warnings
}

func collectAIForensicEvidence(db *gorm.DB, logs []evidenceLogItem, warnings []string) ([]evidenceLogItem, []string) {
	// D1. Forensic logs (ai_evidence_logs — use authentic created_at / incident timestamp without fabricating NOW())
	type aiEvRow struct {
		ID               int        `gorm:"column:id"`
		IncidentID       int        `gorm:"column:incident_id"`
		EvidenceType     string     `gorm:"column:evidence_type"`
		ValidationStatus string     `gorm:"column:validation_status"`
		SourceSystem     string     `gorm:"column:source_system"`
		EvidenceHash     string     `gorm:"column:evidence_hash"`
		Host             string     `gorm:"column:host"`
		Timestamp        *time.Time `gorm:"column:ts"`
	}
	var aiEvRows []aiEvRow
	if err := db.Raw(`
		SELECT a.id, COALESCE(a.incident_id, 0) AS incident_id,
		       COALESCE(a.evidence_type, 'FORENSIC_LOG') AS evidence_type,
		       COALESCE(a.validation_status, 'VALIDATED') AS validation_status,
		       COALESCE(a.source_system, 'ai_evidence_logs') AS source_system,
		       COALESCE(a.evidence_hash, '') AS evidence_hash,
		       COALESCE(i.device_name, '') AS host,
		       COALESCE(a.created_at, i.timestamp) AS ts
		FROM ai_evidence_logs a
		LEFT JOIN incidents i ON i.incident_id = a.incident_id
		ORDER BY a.id DESC
		LIMIT 15
	`).Scan(&aiEvRows).Error; err != nil {
		// Fallback if legacy test schema lacks a.created_at
		if err2 := db.Raw(`
			SELECT a.id, COALESCE(a.incident_id, 0) AS incident_id,
			       COALESCE(a.evidence_type, 'FORENSIC_LOG') AS evidence_type,
			       COALESCE(a.validation_status, 'VALIDATED') AS validation_status,
			       COALESCE(a.source_system, 'ai_evidence_logs') AS source_system,
			       COALESCE(a.evidence_hash, '') AS evidence_hash,
			       COALESCE(i.device_name, '') AS host,
			       i.timestamp AS ts
			FROM ai_evidence_logs a
			LEFT JOIN incidents i ON i.incident_id = a.incident_id
			ORDER BY a.id DESC
			LIMIT 15
		`).Scan(&aiEvRows).Error; err2 != nil {
			warnings = append(warnings, "ai_evidence_logs: "+err2.Error())
		}
	}
	for _, a := range aiEvRows {
		st := evStatusPass
		qScore := 92.0
		up := strings.ToUpper(a.ValidationStatus)
		switch {
		case strings.Contains(up, "CONFLICT") || strings.Contains(up, "INVALID"):
			st, qScore = evStatusConflict, 25.0
		case strings.Contains(up, "REJECT"):
			st, qScore = evStatusRejected, 20.0
		case strings.Contains(up, "STALE"):
			st, qScore = evStatusStale, 55.0
		case strings.Contains(up, "PENDING") || strings.Contains(up, "NEED"):
			st, qScore = evStatusNeedMore, 65.0
		}
		incStr := ""
		if a.IncidentID > 0 {
			incStr = strconv.Itoa(a.IncidentID)
		}
		hashShort := a.EvidenceHash
		if len(hashShort) > 12 {
			hashShort = hashShort[:12]
		}
		var obsAt time.Time
		if a.Timestamp != nil {
			obsAt = *a.Timestamp
		}
		logs = append(logs, evidenceLogItem{
			TraceID:        fmt.Sprintf("AEL-%d", a.ID),
			IncidentID:     incStr,
			Source:         "ai_evidence_logs · " + a.EvidenceType,
			Host:           a.Host,
			Status:         st,
			DecisionReason: fmt.Sprintf("Forensic %s (%s) [hash:%s]", a.EvidenceType, a.ValidationStatus, hashShort),
			Quality:        qScore,
			Confidence:     qScore,
			ObservedAt:     obsAt,
		})
	}
	return logs, warnings
}
