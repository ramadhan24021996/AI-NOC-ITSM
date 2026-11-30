package incident

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"sort"
	"strconv"
	"strings"
	"time"
)

func collectVerificationAndFleetEvidence(db *gorm.DB, rule6 map[string]*rule6State, logs []evidenceLogItem, warnings []string) ([]evidenceLogItem, []string) {
	// D2. Verification logs (verification_logs)
	type verLogRow struct {
		ID                 int       `gorm:"column:id"`
		IncidentID         int       `gorm:"column:incident_id"`
		VerificationStatus string    `gorm:"column:verification_status"`
		ServiceAlive       bool      `gorm:"column:service_alive"`
		RollbackNeeded     bool      `gorm:"column:rollback_needed"`
		LatencyMs          int       `gorm:"column:response_latency_ms"`
		Host               string    `gorm:"column:host"`
		CreatedAt          time.Time `gorm:"column:created_at"`
	}
	var verRows []verLogRow
	if err := db.Raw(`
		SELECT v.id, COALESCE(v.incident_id, 0) AS incident_id,
		       COALESCE(v.verification_status, 'PASSED') AS verification_status,
		       COALESCE(v.service_alive, true) AS service_alive,
		       COALESCE(v.rollback_needed, false) AS rollback_needed,
		       COALESCE(v.response_latency_ms, 0) AS response_latency_ms,
		       COALESCE(i.device_name, '') AS host,
		       v.created_at
		FROM verification_logs v
		LEFT JOIN incidents i ON i.incident_id = v.incident_id
		ORDER BY v.created_at DESC
		LIMIT 15
	`).Scan(&verRows).Error; err != nil {
		warnings = append(warnings, "verification_logs: "+err.Error())
	}
	for _, v := range verRows {
		incStr := ""
		if v.IncidentID > 0 {
			incStr = strconv.Itoa(v.IncidentID)
		}
		st := evStatusPass
		qScore := 95.0
		r6 := rule6[incStr]
		reason := fmt.Sprintf("Verification %s · service_alive=%t · rollback=%t · latency=%dms", v.VerificationStatus, v.ServiceAlive, v.RollbackNeeded, v.LatencyMs)
		switch {
		case v.RollbackNeeded || !v.ServiceAlive || strings.EqualFold(v.VerificationStatus, "FAILED"):
			st, qScore = evStatusConflict, 35.0
		case r6 != nil && r6.AssetMismatch:
			st, qScore = evStatusConflict, 25.0
			reason += " · " + r6.Verdict
		case r6 == nil || !r6.satisfied():
			st, qScore = evStatusNeedMore, 70.0
			reason += " · Menunggu ikatan execution_evidence (Rule #6)"
		}
		logs = append(logs, evidenceLogItem{
			TraceID:        fmt.Sprintf("VER-%d", v.ID),
			IncidentID:     incStr,
			Source:         "verification_logs",
			Host:           v.Host,
			Status:         st,
			DecisionReason: reason,
			Quality:        qScore,
			Confidence:     qScore,
			ObservedAt:     v.CreatedAt,
		})
	}

	// D3. Fleet evidence artifacts (fleet_evidence)
	type fleetEvRow struct {
		EvidenceID   int       `gorm:"column:evidence_id"`
		IncidentID   int       `gorm:"column:incident_id"`
		EvidenceType string    `gorm:"column:evidence_type"`
		S3Path       string    `gorm:"column:s3_path"`
		Host         string    `gorm:"column:host"`
		Timestamp    time.Time `gorm:"column:ts"`
	}
	var fleetRows []fleetEvRow
	if err := db.Raw(`
		SELECT f.evidence_id, COALESCE(f.incident_id, 0) AS incident_id,
		       COALESCE(f.evidence_type, 'FLEET_EVIDENCE') AS evidence_type,
		       COALESCE(f.s3_path, '') AS s3_path,
		       COALESCE(i.device_name, '') AS host,
		       f.timestamp AS ts
		FROM fleet_evidence f
		LEFT JOIN incidents i ON i.incident_id = f.incident_id
		ORDER BY f.evidence_id DESC
		LIMIT 15
	`).Scan(&fleetRows).Error; err != nil {
		warnings = append(warnings, "fleet_evidence: "+err.Error())
	}
	for _, f := range fleetRows {
		incStr := ""
		if f.IncidentID > 0 {
			incStr = strconv.Itoa(f.IncidentID)
		}
		logs = append(logs, evidenceLogItem{
			TraceID:        fmt.Sprintf("FLT-%d", f.EvidenceID),
			IncidentID:     incStr,
			Source:         "fleet_evidence · " + f.EvidenceType,
			Host:           f.Host,
			Status:         evStatusPass,
			DecisionReason: fmt.Sprintf("Artifact %s (%s)", f.EvidenceType, f.S3Path),
			Quality:        90.0,
			Confidence:     90.0,
			ObservedAt:     f.Timestamp,
		})
	}
	return logs, warnings
}

func summarizeEvidenceLogsAndLayers(db *gorm.DB, logs []evidenceLogItem, cut1d, cut7d time.Time) ([]evidenceLogItem, map[string]int, map[string]int, int, float64, float64, int, int64, int64, []string) {
	sort.SliceStable(logs, func(i, j int) bool { return logs[i].ObservedAt.After(logs[j].ObservedAt) })

	// Duplicate detection (only when non-empty host + flag already represented by a newer incident)
	seen := make(map[string]bool)
	for i := range logs {
		if logs[i].dedupKey == "" {
			continue
		}
		if seen[logs[i].dedupKey] && logs[i].Status != evStatusConflict && logs[i].Status != evStatusRejected {
			logs[i].Status = evStatusDup
			logs[i].DecisionReason = "Duplikat dari insiden lebih baru pada host & flag yang sama"
		}
		seen[logs[i].dedupKey] = true
	}
	if len(logs) > 40 {
		logs = logs[:40]
	}
	for i := range logs {
		logs[i].Age = evHumanAge(logs[i].ObservedAt)
		if logs[i].Host == "" {
			logs[i].Host = "—"
		}
	}

	// Statistics & pipeline counters:
	// - allCounts tracks every item in `logs` so clicking any Pipeline pill matches the Decision Log table 1:1.
	// - windowCounts tracks items within the rolling 24h window. When 24h has activity, KPI percentages use 24h;
	//   when 24h has 0 activity but historical logs exist, KPI percentages reflect the evaluated batch with an explicit scope label.
	allCounts := map[string]int{}
	windowCounts := map[string]int{}
	windowTotal := 0
	var qualitySum, confSum float64
	confN := 0
	for _, l := range logs {
		allCounts[l.Status]++
		if !l.ObservedAt.IsZero() && time.Since(l.ObservedAt) <= evStatsWindow {
			windowCounts[l.Status]++
			windowTotal++
		}
		qualitySum += l.Quality
		if l.Confidence > 0 {
			confSum += l.Confidence
			confN++
		}
	}

	var raw24h int64
	_ = db.Raw(`
		SELECT (SELECT COUNT(*) FROM incidents WHERE timestamp >= ?)
		     + (SELECT COUNT(*) FROM incident_events WHERE created_at >= ?)
	`, cut1d, cut1d).Scan(&raw24h).Error

	var rawAll int64
	_ = db.Raw(`
		SELECT (SELECT COUNT(*) FROM incidents)
		     + (SELECT COUNT(*) FROM incident_events)
		     + (SELECT COUNT(*) FROM ai_evidence_quality)
		     + (SELECT COUNT(*) FROM verification_logs)
		     + (SELECT COUNT(*) FROM ai_evidence_logs)
		     + (SELECT COUNT(*) FROM fleet_evidence)
	`).Scan(&rawAll).Error

	type layerRow struct {
		Layer int `gorm:"column:layer"`
		Cnt   int `gorm:"column:cnt"`
	}
	var layers []layerRow
	_ = db.Raw(`SELECT COALESCE(layer, 0) AS layer, COUNT(*) AS cnt FROM incidents WHERE timestamp >= ? GROUP BY COALESCE(layer, 0) ORDER BY layer`, cut7d).Scan(&layers).Error
	layerScope := "7d"
	if len(layers) == 0 {
		_ = db.Raw(`SELECT COALESCE(layer, 0) AS layer, COUNT(*) AS cnt FROM incidents GROUP BY COALESCE(layer, 0) ORDER BY layer`).Scan(&layers).Error
		if len(layers) > 0 {
			layerScope = "all"
		}
	}
	layerTotal := 0
	for _, l := range layers {
		layerTotal += l.Cnt
	}
	osiDist := []string{}
	for _, l := range layers {
		name, ok := osiLayerNames[l.Layer]
		if !ok {
			name = "Unclassified"
		}
		suffix := ""
		if layerScope == "all" {
			suffix = " · Historis"
		}
		osiDist = append(osiDist, fmt.Sprintf("%s (%s · %d%s)", name, evPct(l.Cnt, layerTotal), l.Cnt, suffix))
	}
	return logs, allCounts, windowCounts, windowTotal, qualitySum, confSum, confN, raw24h, rawAll, osiDist
}

func appendNumericIncidentEvidence(db *gorm.DB, incID int, incident gin.H, timeline []evidenceTimelineEntry) ([]evidenceTimelineEntry, int64, bool) {
	foundAny := false
	var approvals int64
	type vRow struct {
		Status    string    `gorm:"column:verification_status"`
		Alive     bool      `gorm:"column:service_alive"`
		Rollback  bool      `gorm:"column:rollback_needed"`
		Latency   int       `gorm:"column:response_latency_ms"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}
	var vRows []vRow
	db.Raw(`SELECT COALESCE(verification_status, '') AS verification_status, COALESCE(service_alive, true) AS service_alive, COALESCE(rollback_needed, false) AS rollback_needed, COALESCE(response_latency_ms, 0) AS response_latency_ms, created_at FROM verification_logs WHERE incident_id = ? ORDER BY created_at ASC LIMIT 50`, incID).Scan(&vRows)
	for _, v := range vRows {
		foundAny = true
		if incident["flag"] == "" {
			incident["flag"] = "VERIFICATION_" + strings.ToUpper(v.Status)
		}
		timeline = append(timeline, evidenceTimelineEntry{
			At:      v.CreatedAt,
			Source:  "verification_logs",
			Type:    "VERIFICATION_" + strings.ToUpper(v.Status),
			Summary: fmt.Sprintf("service_alive=%t · rollback_needed=%t · latency=%dms", v.Alive, v.Rollback, v.Latency),
		})
	}

	type aelRow struct {
		EvidenceType     string     `gorm:"column:evidence_type"`
		ValidationStatus string     `gorm:"column:validation_status"`
		EvidenceHash     string     `gorm:"column:evidence_hash"`
		CreatedAt        *time.Time `gorm:"column:created_at"`
	}
	var aelRows []aelRow
	if err := db.Raw(`SELECT COALESCE(evidence_type, 'FORENSIC_LOG') AS evidence_type, COALESCE(validation_status, 'VALIDATED') AS validation_status, COALESCE(evidence_hash, '') AS evidence_hash, created_at FROM ai_evidence_logs WHERE incident_id = ? ORDER BY id ASC LIMIT 30`, incID).Scan(&aelRows).Error; err == nil {
		for _, a := range aelRows {
			foundAny = true
			var ts time.Time
			if a.CreatedAt != nil {
				ts = *a.CreatedAt
			}
			timeline = append(timeline, evidenceTimelineEntry{
				At:      ts,
				Source:  "ai_evidence_logs",
				Type:    a.EvidenceType,
				Summary: fmt.Sprintf("status=%s · hash=%s", a.ValidationStatus, a.EvidenceHash),
			})
		}
	}

	type aRow struct {
		Action    string    `gorm:"column:action_executed"`
		EventID   string    `gorm:"column:event_id"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}
	var aRows []aRow
	db.Raw(`SELECT COALESCE(action_executed, '') AS action_executed, COALESCE(event_id, '') AS event_id, created_at FROM ai_audit_trail WHERE incident_id = ? ORDER BY created_at ASC LIMIT 50`, incID).Scan(&aRows)
	for _, a := range aRows {
		foundAny = true
		timeline = append(timeline, evidenceTimelineEntry{At: a.CreatedAt, Source: "ai_audit_trail", Type: a.Action, Summary: "event_id=" + a.EventID})
	}

	type fRow struct {
		EvidenceType string    `gorm:"column:evidence_type"`
		S3Path       string    `gorm:"column:s3_path"`
		Timestamp    time.Time `gorm:"column:timestamp"`
	}
	var fRows []fRow
	db.Raw(`SELECT COALESCE(evidence_type, 'FLEET_EVIDENCE') AS evidence_type, COALESCE(s3_path, '') AS s3_path, timestamp FROM fleet_evidence WHERE incident_id = ? ORDER BY timestamp ASC LIMIT 30`, incID).Scan(&fRows)
	for _, f := range fRows {
		foundAny = true
		timeline = append(timeline, evidenceTimelineEntry{At: f.Timestamp, Source: "fleet_evidence", Type: f.EvidenceType, Summary: "artifact=" + f.S3Path})
	}

	db.Raw(`SELECT COUNT(*) FROM ai_approval_logs WHERE incident_id = ? AND approval_status = 'APPROVED'`, incID).Scan(&approvals)
	return timeline, approvals, foundAny
}
