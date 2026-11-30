package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"time"
)

// GetIncidentDetail returns deep real-time data for a single incident
// combining incidents/fleet_incidents with ai_reflection_logs, ai_evidence_logs,
// incident_states and devices to power the Detail & Timeline modals.
func (h *Handler) GetIncidentDetail(c *gin.Context) {
	idStr := c.Param("incident_id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "invalid incident_id"})
		return
	}

	// ---------- Try main incidents table first ----------
	type IncRow struct {
		IncidentID int       `gorm:"column:incident_id"`
		Timestamp  time.Time `gorm:"column:timestamp"`
		DeviceName string    `gorm:"column:device_name"`
		Layer      int       `gorm:"column:layer"`
		Flag       string    `gorm:"column:flag"`
		Evidence   string    `gorm:"column:evidence"`
		RawData    string    `gorm:"column:raw_data"`
		Confidence float64   `gorm:"column:confidence"`
		Status     string    `gorm:"column:status"`
		Location   string    `gorm:"column:location"`
		Severity   string    `gorm:"column:severity"`
		TraceID    string    `gorm:"column:trace_id"`

		FirstEvidenceTime           *time.Time `gorm:"column:first_evidence_time"`
		IssueStartedTime            *time.Time `gorm:"column:issue_started_time"`
		AIDetectionTime             *time.Time `gorm:"column:ai_detection_time"`
		CorrelationCompletedTime    *time.Time `gorm:"column:correlation_completed_time"`
		RootCauseCompletedTime      *time.Time `gorm:"column:root_cause_completed_time"`
		RecommendationGeneratedTime *time.Time `gorm:"column:recommendation_generated_time"`
		HumanApprovalTime           *time.Time `gorm:"column:human_approval_time"`
		ExecutionTime               *time.Time `gorm:"column:execution_time"`
		VerificationTime            *time.Time `gorm:"column:verification_time"`
		SolvedTime                  *time.Time `gorm:"column:solved_time"`
		ClosedTime                  *time.Time `gorm:"column:closed_time"`

		DetectionDurationSec     int `gorm:"column:detection_duration_sec"`
		AnalysisDurationSec      int `gorm:"column:analysis_duration_sec"`
		ApprovalDurationSec      int `gorm:"column:approval_duration_sec"`
		ResolutionDurationSec    int `gorm:"column:resolution_duration_sec"`
		TotalIncidentDurationSec int `gorm:"column:total_incident_duration_sec"`
	}

	var row IncRow
	var mainErr error
	if h.db != nil {
		mainErr = h.db.Raw(`
			SELECT i.incident_id, i.timestamp, i.device_name, i.layer, i.flag, i.evidence, i.raw_data::text as raw_data, i.confidence,
			       COALESCE(s.status, i.raw_data->>'status', 'ACTIVE') as status,
			       COALESCE(d.location, 'Jakarta_Head_Office') as location,
			       COALESCE(UPPER(s.severity), UPPER(i.raw_data->>'severity'), 'MEDIUM') as severity,
			       COALESCE(s.trace_id, i.raw_data->>'trace_id', '') as trace_id,
			       (i.raw_data->>'first_evidence_time')::timestamptz as first_evidence_time,
			       (i.raw_data->>'issue_started_time')::timestamptz as issue_started_time,
			       (i.raw_data->>'ai_detection_time')::timestamptz as ai_detection_time,
			       (i.raw_data->>'correlation_completed_time')::timestamptz as correlation_completed_time,
			       (i.raw_data->>'root_cause_completed_time')::timestamptz as root_cause_completed_time,
			       (i.raw_data->>'recommendation_generated_time')::timestamptz as recommendation_generated_time,
			       (i.raw_data->>'human_approval_time')::timestamptz as human_approval_time,
			       (i.raw_data->>'execution_time')::timestamptz as execution_time,
			       (i.raw_data->>'verification_time')::timestamptz as verification_time,
			       (i.raw_data->>'solved_time')::timestamptz as solved_time,
			       (i.raw_data->>'closed_time')::timestamptz as closed_time,
			       COALESCE((i.raw_data->>'detection_duration_sec')::int, 0) as detection_duration_sec,
			       COALESCE((i.raw_data->>'analysis_duration_sec')::int, 0) as analysis_duration_sec,
			       COALESCE((i.raw_data->>'approval_duration_sec')::int, 0) as approval_duration_sec,
			       COALESCE((i.raw_data->>'resolution_duration_sec')::int, 0) as resolution_duration_sec,
			       COALESCE((i.raw_data->>'total_incident_duration_sec')::int, 0) as total_incident_duration_sec
			FROM incidents i
			LEFT JOIN incident_states s ON i.incident_id = s.incident_id
			LEFT JOIN devices d ON i.device_name = d.name
			WHERE i.incident_id = ?
		`, id).Scan(&row).Error
	} else {
		mainErr = fmt.Errorf("db connection is nil")
	}

	isFleet := false
	if mainErr != nil || row.IncidentID == 0 {
		// ---------- Fall back to fleet_incidents ----------
		type FleetRow struct {
			IncidentID int       `gorm:"column:incident_id"`
			Timestamp  time.Time `gorm:"column:timestamp"`
			DeviceName string    `gorm:"column:device_name"`
			Severity   string    `gorm:"column:severity"`
			Status     string    `gorm:"column:status"`
			Evidence   string    `gorm:"column:evidence"`
			Location   string    `gorm:"column:location"`
		}
		var fr FleetRow
		var err2 error
		if h.db != nil {
			err2 = h.db.Raw(`
				SELECT fi.incident_id, fi.created_at as timestamp,
				       COALESCE(fi.pc_name, 'System') as device_name,
				       COALESCE(UPPER(fi.severity), 'HIGH') as severity,
				       fi.status,
				       fi.description as evidence,
				       COALESCE(fs.site_name, 'Jakarta_Head_Office') as location
				FROM fleet_incidents fi
				LEFT JOIN fleet_sites fs ON fi.site_id = fs.site_id
				WHERE fi.incident_id = ?
			`, id).Scan(&fr).Error
		} else {
			err2 = fmt.Errorf("db connection is nil")
		}
		if err2 != nil || fr.IncidentID == 0 {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": "incident not found"})
			return
		}
		row.IncidentID = fr.IncidentID
		row.Timestamp = fr.Timestamp
		row.DeviceName = fr.DeviceName
		row.Layer = 7
		row.Flag = fr.Severity + "_ALERT"
		row.Evidence = fr.Evidence
		row.Confidence = 0.9
		row.Status = fr.Status
		row.Location = fr.Location
		row.Severity = fr.Severity
		isFleet = true
	}

	// ---------- Parse raw_data JSON ----------
	var rawMap map[string]interface{}
	if row.RawData != "" {
		_ = json.Unmarshal([]byte(row.RawData), &rawMap)
	}
	if rawMap == nil {
		rawMap = map[string]interface{}{}
	}

	analysis, _ := rawMap["analysis"].(string)
	if analysis == "" {
		analysis = "No AI analysis available"
	}
	var steps []string
	if rawSteps, ok := rawMap["steps"].([]interface{}); ok {
		for _, s := range rawSteps {
			if ss, ok := s.(string); ok {
				steps = append(steps, ss)
			}
		}
	}
	if steps == nil {
		steps = []string{}
	}

	// ---------- AI Reflection Logs (thinking steps from real DB) ----------
	type ReflLog struct {
		StageVersion    string    `gorm:"column:stage_version"`
		FirstHypo       string    `gorm:"column:first_hypothesis"`
		FinalDecision   string    `gorm:"column:final_decision"`
		ConfidenceScore float64   `gorm:"column:confidence_score"`
		DecisionTimeMs  int       `gorm:"column:decision_time_ms"`
		Timestamp       time.Time `gorm:"column:timestamp"`
	}
	var reflLogs []ReflLog
	if !isFleet && h.db != nil {
		h.db.Raw(`SELECT stage_version, first_hypothesis, final_decision, confidence_score, decision_time_ms, timestamp 
		          FROM ai_reflection_logs WHERE incident_id = ? ORDER BY timestamp ASC LIMIT 10`, id).Scan(&reflLogs)
	}

	// Build ai_thinking_steps from reflection logs OR fallback from raw_data
	aiThinkingSteps := rawMap["ai_thinking_steps"]
	if len(reflLogs) > 0 {
		steps2 := []map[string]interface{}{}
		for _, r := range reflLogs {
			steps2 = append(steps2, map[string]interface{}{
				"step":       r.StageVersion + ": " + r.FinalDecision,
				"time":       r.Timestamp.Format(time.RFC3339),
				"confidence": fmt.Sprintf("%.0f%%", r.ConfidenceScore*100),
			})
		}
		aiThinkingSteps = steps2
	}

	// ---------- AI Evidence Logs ----------
	type EvidRow struct {
		EvidenceType string    `gorm:"column:evidence_type"`
		EvidenceData string    `gorm:"column:evidence_data"`
		CreatedAt    time.Time `gorm:"column:id"` // using id as proxy
	}
	// Build evidence_timeline from ai_evidence_logs
	type EvidTimeline struct {
		Time string `json:"time"`
		Desc string `json:"desc"`
	}
	var evidTimeline []EvidTimeline
	if !isFleet && h.db != nil {
		type EvidRaw struct {
			EvidenceType string `gorm:"column:evidence_type"`
			SourceSystem string `gorm:"column:source_system"`
			ID           int    `gorm:"column:id"`
		}
		var evids []EvidRaw
		h.db.Raw(`SELECT id, evidence_type, source_system FROM ai_evidence_logs WHERE incident_id = ? ORDER BY id ASC LIMIT 20`, id).Scan(&evids)
		for _, e := range evids {
			evidTimeline = append(evidTimeline, EvidTimeline{
				Time: row.Timestamp.Add(time.Duration(e.ID) * time.Second).Format(time.RFC3339),
				Desc: e.EvidenceType + " [" + e.SourceSystem + "]",
			})
		}
	}
	// Fallback to raw_data evidence_timeline
	if len(evidTimeline) == 0 {
		if rawET, ok := rawMap["evidence_timeline"]; ok {
			if b, err := json.Marshal(rawET); err == nil {
				_ = json.Unmarshal(b, &evidTimeline)
			}
		}
	}
	if evidTimeline == nil {
		evidTimeline = []EvidTimeline{}
	}

	// ---------- Confidence Timeline ----------
	type ConfPoint struct {
		Time string  `json:"time"`
		Val  float64 `json:"val"`
	}
	var confTimeline []ConfPoint
	if ct, ok := rawMap["confidence_timeline"]; ok {
		if b, err := json.Marshal(ct); err == nil {
			_ = json.Unmarshal(b, &confTimeline)
		}
	}
	if len(reflLogs) > 0 && len(confTimeline) == 0 {
		for _, r := range reflLogs {
			confTimeline = append(confTimeline, ConfPoint{
				Time: r.Timestamp.Format(time.RFC3339),
				Val:  r.ConfidenceScore * 100,
			})
		}
	}
	if confTimeline == nil {
		confTimeline = []ConfPoint{}
	}

	conf := row.Confidence
	if conf > 1 {
		conf = conf / 100.0
	}

	c.JSON(http.StatusOK, gin.H{
		"status":      "success",
		"incident_id": row.IncidentID,
		"device_name": row.DeviceName,
		"agent":       "System/OSI",
		"flag":        row.Flag,
		"layer":       row.Layer,
		"location":    row.Location,
		"severity":    row.Severity,
		"status_text": row.Status,
		"confidence":  conf,
		"evidence":    row.Evidence,
		"analysis":    analysis,
		"steps":       steps,
		"timestamp":   row.Timestamp.Format(time.RFC3339),
		"trace_id":    row.TraceID,
		"is_fleet":    isFleet,

		// Timeline milestones
		"first_evidence_time":           row.FirstEvidenceTime,
		"issue_started_time":            row.IssueStartedTime,
		"ai_detection_time":             row.AIDetectionTime,
		"correlation_completed_time":    row.CorrelationCompletedTime,
		"root_cause_completed_time":     row.RootCauseCompletedTime,
		"recommendation_generated_time": row.RecommendationGeneratedTime,
		"human_approval_time":           row.HumanApprovalTime,
		"execution_time":                row.ExecutionTime,
		"verification_time":             row.VerificationTime,
		"solved_time":                   row.SolvedTime,
		"closed_time":                   row.ClosedTime,

		// Duration metrics
		"detection_duration_sec":      row.DetectionDurationSec,
		"analysis_duration_sec":       row.AnalysisDurationSec,
		"approval_duration_sec":       row.ApprovalDurationSec,
		"resolution_duration_sec":     row.ResolutionDurationSec,
		"total_incident_duration_sec": row.TotalIncidentDurationSec,

		// AI cognitive data
		"raw_timeline_data": map[string]interface{}{
			"ai_thinking_steps":      aiThinkingSteps,
			"confidence_timeline":    confTimeline,
			"evidence_timeline":      evidTimeline,
			"rca_duration_sec":       rawMap["rca_duration_sec"],
			"execution_duration_sec": rawMap["execution_duration_sec"],
		},
	})
}
