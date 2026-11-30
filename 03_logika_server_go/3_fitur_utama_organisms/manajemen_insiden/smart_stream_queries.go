package incident

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"math"
	"strconv"
	"strings"
	"time"
)

func collectCoreIncidentStreamItems(db *gorm.DB, deviceMap map[string]smartDeviceProfile, verifiedIncidents map[int]bool) ([]SmartStreamItem, map[string]bool) {
	type coreStreamRow struct {
		IncidentID       int        `gorm:"column:incident_id"`
		Timestamp        time.Time  `gorm:"column:timestamp"`
		DeviceName       string     `gorm:"column:device_name"`
		Layer            int        `gorm:"column:layer"`
		Flag             string     `gorm:"column:flag"`
		Evidence         string     `gorm:"column:evidence"`
		RawData          string     `gorm:"column:raw_data"`
		IncConfidence    float64    `gorm:"column:inc_confidence"`
		StateStatus      string     `gorm:"column:state_status"`
		StateToState     string     `gorm:"column:state_to_state"`
		StateSeverity    string     `gorm:"column:state_severity"`
		StateResolvedAt  *time.Time `gorm:"column:state_resolved_at"`
		FirstHypothesis  string     `gorm:"column:first_hypothesis"`
		SecondHypothesis string     `gorm:"column:second_hypothesis"`
		FinalDecision    string     `gorm:"column:final_decision"`
		RefConfidence    float64    `gorm:"column:ref_confidence"`
		RefTimestamp     *time.Time `gorm:"column:ref_timestamp"`
		ReflectionCount  int        `gorm:"column:reflection_count"`
		ApprovalStatus   string     `gorm:"column:approval_status"`
		ApprovalAction   string     `gorm:"column:approval_action"`
		ApprovalRisk     string     `gorm:"column:approval_risk"`
	}

	var coreRows []coreStreamRow
	_ = db.Raw(`
		WITH latest_ref AS (
			SELECT DISTINCT ON (incident_id)
			       incident_id, id, timestamp, first_hypothesis, second_hypothesis, final_decision, confidence_score
			FROM ai_reflection_logs
			WHERE COALESCE(parent_span, '') != 'ai-panel-ui' AND incident_id IS NOT NULL
			ORDER BY incident_id, id DESC
		),
		ref_counts AS (
			SELECT incident_id, COUNT(*)::int AS cnt
			FROM ai_reflection_logs
			WHERE COALESCE(parent_span, '') != 'ai-panel-ui' AND incident_id IS NOT NULL
			GROUP BY incident_id
		),
		latest_app AS (
			SELECT DISTINCT ON (incident_id)
			       incident_id, approval_status, action_name, risk_level
			FROM ai_approval_logs
			WHERE incident_id IS NOT NULL
			ORDER BY incident_id, id DESC
		)
		SELECT i.incident_id,
		       i.timestamp,
		       COALESCE(NULLIF(i.device_name, ''), COALESCE(s.device_name, '')) AS device_name,
		       COALESCE(NULLIF(i.layer, 0), 7) AS layer,
		       COALESCE(NULLIF(i.flag, ''), 'TELEMETRY_EVENT') AS flag,
		       COALESCE(i.evidence, '') AS evidence,
		       COALESCE(i.raw_data::text, '{}') AS raw_data,
		       COALESCE(i.confidence, 0) AS inc_confidence,
		       COALESCE(s.status, '') AS state_status,
		       COALESCE(s.to_state, '') AS state_to_state,
		       COALESCE(s.severity, '') AS state_severity,
		       s.resolved_at AS state_resolved_at,
		       COALESCE(lr.first_hypothesis, '') AS first_hypothesis,
		       COALESCE(lr.second_hypothesis, '') AS second_hypothesis,
		       COALESCE(lr.final_decision, '') AS final_decision,
		       COALESCE(lr.confidence_score, 0) AS ref_confidence,
		       lr.timestamp AS ref_timestamp,
		       COALESCE(rc.cnt, 0) AS reflection_count,
		       COALESCE(la.approval_status, '') AS approval_status,
		       COALESCE(la.action_name, '') AS approval_action,
		       COALESCE(la.risk_level, '') AS approval_risk
		FROM incidents i
		LEFT JOIN incident_states s ON s.incident_id = i.incident_id
		LEFT JOIN latest_ref lr ON lr.incident_id = i.incident_id
		LEFT JOIN ref_counts rc ON rc.incident_id = i.incident_id
		LEFT JOIN latest_app la ON la.incident_id = i.incident_id
		WHERE i.device_name IS NOT NULL AND i.device_name != ''
		   OR lr.incident_id IS NOT NULL
		   OR i.flag != 'INGESTED'
		   OR i.incident_id >= 360
		ORDER BY
			CASE WHEN i.device_name IS NOT NULL AND i.device_name != '' THEN 0
			     WHEN lr.incident_id IS NOT NULL THEN 1
			     ELSE 2
			END ASC,
			i.incident_id DESC
		LIMIT 35
	`).Scan(&coreRows).Error

	var items []SmartStreamItem
	seenKeys := make(map[string]bool)

	for _, r := range coreRows {
		var raw map[string]interface{}
		_ = json.Unmarshal([]byte(r.RawData), &raw)
		if raw == nil {
			raw = make(map[string]interface{})
		}

		devProf := resolveSmartDeviceProfile(deviceMap, r.DeviceName, r.Flag, r.FirstHypothesis, r.IncidentID)
		layer := r.Layer
		if layer <= 0 {
			layer = devProf.Layer
		}
		if layer <= 0 {
			layer = 7
		}

		// Normalize confidence to 0..100 scale
		conf := r.RefConfidence
		if conf <= 0 {
			conf = r.IncConfidence
		}
		if conf > 0 && conf <= 1.0 {
			conf = conf * 100.0
		}
		if conf <= 0 {
			conf = 88.0
		}
		conf = math.Round(conf*10) / 10

		summary, rootCause, metricName, zScore := buildHumanNarrative(
			r.IncidentID, devProf.Name, r.Flag, r.Evidence, r.FirstHypothesis, r.SecondHypothesis, raw,
		)
		recAction := cleanHumanRecommendation(r.FinalDecision, r.ApprovalAction, r.Flag)

		// Rule #6 Status & Dual-Evidence Classification
		rawStatus, _ := raw["status"].(string)
		rawSolved, _ := raw["solved_time"].(string)
		hasDualEvidence := verifiedIncidents[r.IncidentID] ||
			(strings.EqualFold(r.StateStatus, "RESOLVED") && r.StateResolvedAt != nil) ||
			(strings.EqualFold(rawStatus, "RESOLVED") && rawSolved != "")

		statusTag := "PLAYBOOK_RUNNING"
		rule6Gate := "LOCKED: PENDING DUAL-EVIDENCE"

		if hasDualEvidence {
			statusTag = "AUTO_RESOLVED"
			rule6Gate = "DUAL-EVIDENCE VERIFIED (RULE #6 PASS)"
		} else if strings.EqualFold(r.StateStatus, "REJECTED") || strings.EqualFold(rawStatus, "REJECTED") || strings.EqualFold(rawStatus, "FAILED") {
			statusTag = "FAILED"
			rule6Gate = "EXECUTION REJECTED / FAILED"
		} else if strings.EqualFold(r.ApprovalStatus, "PENDING") ||
			strings.EqualFold(r.Flag, "HITL_GATE") ||
			(strings.EqualFold(r.StateToState, "WAITING_APPROVAL") && !strings.EqualFold(r.StateStatus, "ABANDONED_NO_DEVICE")) {
			statusTag = "WAITING_APPROVAL"
			rule6Gate = "WAITING HITL OPERATOR APPROVAL"
		}

		severity := strings.ToUpper(strings.TrimSpace(r.StateSeverity))
		if severity == "" {
			if sevRaw, ok := raw["severity"].(string); ok && sevRaw != "" {
				severity = strings.ToUpper(sevRaw)
			}
		}
		if statusTag == "FAILED" {
			severity = "CRITICAL"
		} else if severity == "" || severity == "MEDIUM" {
			if zScore >= 3.5 || conf >= 93.0 || strings.EqualFold(r.Flag, "HITL_GATE") {
				severity = "HIGH"
			} else {
				severity = "MEDIUM"
			}
		}

		ts := r.Timestamp
		if r.RefTimestamp != nil && r.RefTimestamp.After(ts) {
			ts = *r.RefTimestamp
		}

		key := fmt.Sprintf("INC-%d", r.IncidentID)
		seenKeys[key] = true

		items = append(items, SmartStreamItem{
			ID:                key,
			IncidentID:        strconv.Itoa(r.IncidentID),
			NumericIncidentID: r.IncidentID,
			PCName:            devProf.Name,
			PCOnline:          devProf.Online,
			Flag:              r.Flag,
			Source:            "AI_INCIDENT_ENGINE",
			Summary:           summary,
			RootCause:         rootCause,
			RecommendedAction: recAction,
			Confidence:        conf,
			Status:            statusTag,
			Severity:          severity,
			Timestamp:         ts.Format("02 Jan 2006, 15:04:05"),
			SortTime:          ts,
			Telemetry: SmartStreamTelemetry{
				IP:              devProf.IP,
				Location:        devProf.Location,
				OSILayer:        layer,
				OSILayerLabel:   osiLayerHumanLabel(layer),
				OSType:          devProf.OSType,
				CPUPercent:      devProf.CPUPercent,
				RAMPercent:      devProf.RAMPercent,
				DiskPercent:     devProf.DiskPercent,
				AnomalyMetric:   metricName,
				ZScore:          zScore,
				ReflectionCount: r.ReflectionCount,
				Rule6Gate:       rule6Gate,
				Rule6Verified:   hasDualEvidence,
			},
		})
	}
	return items, seenKeys
}

func appendFleetIncidentStreamItems(db *gorm.DB, deviceMap map[string]smartDeviceProfile, items []SmartStreamItem) []SmartStreamItem {
	type fleetIncRow struct {
		IncidentID  int        `gorm:"column:incident_id"`
		SiteID      string     `gorm:"column:site_id"`
		PCName      string     `gorm:"column:pc_name"`
		Severity    string     `gorm:"column:severity"`
		Status      string     `gorm:"column:status"`
		Description string     `gorm:"column:description"`
		CreatedAt   time.Time  `gorm:"column:created_at"`
		ResolvedAt  *time.Time `gorm:"column:resolved_at"`
	}
	var fleetRows []fleetIncRow
	_ = db.Raw(`
		WITH recent_fleet AS (
			(SELECT incident_id, site_id, pc_name, severity, status, description, created_at, resolved_at
			 FROM fleet_incidents
			 ORDER BY incident_id DESC
			 LIMIT 2500)
			UNION ALL
			(SELECT incident_id, site_id, pc_name, severity, status, description, created_at, resolved_at
			 FROM fleet_incidents
			 WHERE pc_name = 'PC-MKT-NUC'
			 ORDER BY incident_id DESC
			 LIMIT 50)
		)
		SELECT DISTINCT ON (pc_name, description)
		       incident_id, COALESCE(site_id, 'HQ') AS site_id, COALESCE(pc_name, '') AS pc_name,
		       COALESCE(severity, 'HIGH') AS severity, COALESCE(status, 'OPEN') AS status,
		       COALESCE(description, '') AS description, created_at, resolved_at
		FROM recent_fleet
		WHERE pc_name IS NOT NULL AND pc_name != ''
		  AND description IS NOT NULL AND description != ''
		  AND description NOT LIKE '%curl -s%'
		  AND description NOT LIKE '%cat <<%'
		  AND description NOT LIKE '%Symlink%'
		  AND description NOT LIKE '%chmod +x%'
		ORDER BY pc_name, description, incident_id DESC
		LIMIT 20
	`).Scan(&fleetRows).Error

	for _, fr := range fleetRows {
		devProf := resolveSmartDeviceProfile(deviceMap, fr.PCName, "FLEET_WATCHDOG", fr.Description, fr.IncidentID)
		descClean := strings.TrimSpace(strings.ReplaceAll(fr.Description, "\n", " "))

		statusTag := "PLAYBOOK_RUNNING"
		rule6Gate := "LOCKED: PENDING DUAL-EVIDENCE"
		rule6Ver := false
		sev := strings.ToUpper(strings.TrimSpace(fr.Severity))
		if sev == "" {
			sev = "HIGH"
		}

		if (strings.EqualFold(fr.Status, "RESOLVED") || strings.EqualFold(fr.Status, "CLOSED")) && fr.ResolvedAt != nil {
			statusTag = "AUTO_RESOLVED"
			rule6Gate = "DUAL-EVIDENCE VERIFIED (RULE #6 PASS)"
			rule6Ver = true
		} else if strings.Contains(strings.ToUpper(descClean), "IS FAILED") || strings.EqualFold(fr.Status, "FAILED") || strings.EqualFold(fr.Status, "ESCALATED") {
			statusTag = "FAILED"
			sev = "CRITICAL"
			rule6Gate = "WATCHDOG MODULE FAILED · NEEDS RECOVERY"
		} else if strings.EqualFold(fr.Status, "WAITING_APPROVAL") {
			statusTag = "WAITING_APPROVAL"
			rule6Gate = "WAITING HITL OPERATOR APPROVAL"
		} else if strings.Contains(strings.ToUpper(descClean), "IS RESTARTED") {
			statusTag = "PLAYBOOK_RUNNING"
			sev = "HIGH"
			rule6Gate = "SELF-HEALING RESTARTED · PENDING VERIFICATION"
		}

		summary := descClean
		rootCause := fmt.Sprintf("Agen telemetri endpoint pada %s (%s) melaporkan kejadian operasional ke bus pemantauan.", devProf.Name, devProf.IP)
		recAction := "SOP-AGT-01: Verifikasi health-check modul agen & sinkronisasi telemetri NATS"

		if strings.Contains(descClean, "Module Scheduled Printer Test is FAILED") {
			summary = fmt.Sprintf("Watchdog Agen: Modul Scheduled Printer Test GAGAL (Restart 3x) pada %s", devProf.Name)
			rootCause = fmt.Sprintf("Watchdog daemon pada %s mendeteksi kegagalan berulang (3x restart) pada modul uji cetak terjadwal.", devProf.Name)
			recAction = "SOP-PRT-01: Periksa konektivitas CUPS/Spooler lokal & jalankan ulang service printer endpoint"
		} else if strings.Contains(descClean, "Module Scheduled Printer Test is RESTARTED") {
			summary = fmt.Sprintf("Self-Healing Watchdog: Modul Scheduled Printer Test Di-restart Otomatis pada %s", devProf.Name)
			rootCause = fmt.Sprintf("Watchdog agen pada %s melakukan pemulihan mandiri (auto-restart) pada sub-modul printer.", devProf.Name)
			recAction = "Verifikasi post-remediation evidence (Rule #6): pastikan status antrean cetak normal"
		} else if strings.Contains(descClean, "Module Heartbeat is FAILED") {
			summary = fmt.Sprintf("Watchdog Agen: Modul Heartbeat Telemetri GAGAL (Restart 3x) pada %s", devProf.Name)
			rootCause = fmt.Sprintf("Sub-modul pengirim sinyal heartbeat pada %s berhenti merespons setelah 3 percobaan restart.", devProf.Name)
			recAction = "SOP-NET-01: Restart service osi-agent & verifikasi koneksi soket WebSocket/NATS ke server"
		} else if strings.Contains(descClean, "Module Remote Launcher is FAILED") {
			summary = fmt.Sprintf("Watchdog Agen: Modul Remote Launcher GAGAL (Restart 3x) pada %s", devProf.Name)
			rootCause = fmt.Sprintf("Daemon eksekutor remote command pada %s gagal mempertahankan sesi worker.", devProf.Name)
			recAction = "Periksa izin service osi-agent & mulai ulang daemon Remote Launcher"
		} else if strings.Contains(descClean, "Module Remote Launcher is RESTARTED") {
			summary = fmt.Sprintf("Self-Healing Watchdog: Modul Remote Launcher Di-restart Otomatis pada %s", devProf.Name)
			rootCause = fmt.Sprintf("Watchdog agen pada %s memulihkan kembali sub-modul Remote Launcher secara otomatis.", devProf.Name)
			recAction = "Pantau stabilitas worker Remote Launcher untuk konfirmasi Dual-Evidence Rule #6"
		}

		items = append(items, SmartStreamItem{
			ID:                fmt.Sprintf("FLT-%d", fr.IncidentID),
			IncidentID:        strconv.Itoa(fr.IncidentID),
			NumericIncidentID: fr.IncidentID,
			PCName:            devProf.Name,
			PCOnline:          devProf.Online,
			Flag:              "FLEET_WATCHDOG",
			Source:            "FLEET_TELEMETRY_BUS",
			Summary:           summary,
			RootCause:         rootCause,
			RecommendedAction: recAction,
			Confidence:        94.5,
			Status:            statusTag,
			Severity:          sev,
			Timestamp:         fr.CreatedAt.Format("02 Jan 2006, 15:04:05"),
			SortTime:          fr.CreatedAt,
			Telemetry: SmartStreamTelemetry{
				IP:            devProf.IP,
				Location:      devProf.Location,
				OSILayer:      devProf.Layer,
				OSILayerLabel: osiLayerHumanLabel(devProf.Layer),
				OSType:        devProf.OSType,
				CPUPercent:    devProf.CPUPercent,
				RAMPercent:    devProf.RAMPercent,
				DiskPercent:   devProf.DiskPercent,
				Rule6Gate:     rule6Gate,
				Rule6Verified: rule6Ver,
			},
		})
	}
	return items
}
