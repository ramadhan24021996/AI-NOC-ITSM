package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"time"
)

type GoIncidentResponse struct {
	IncidentID       uint     `json:"incident_id"`
	Timestamp        string   `json:"timestamp"`
	Agent            string   `json:"agent"`
	DeviceName       string   `json:"device_name"`
	Layer            int      `json:"layer"`
	Location         string   `json:"location"`
	Flag             string   `json:"flag"`
	Analysis         string   `json:"analysis"`
	Steps            []string `json:"steps"`
	Confidence       float64  `json:"confidence"`
	TelegramMessage  string   `json:"telegram_message"`
	TelegramResponse string   `json:"telegram_response"`
	BusinessImpact   *string  `json:"business_impact"`
	Status           string   `json:"status"`
	Evidence         string   `json:"evidence"`
	ModelUsed        string   `json:"model_used"`
	Severity         string   `json:"severity"`

	// Sprint L: Timeline
	FirstEvidenceTime           *time.Time `json:"first_evidence_time"`
	IssueStartedTime            *time.Time `json:"issue_started_time"`
	AIDetectionTime             *time.Time `json:"ai_detection_time"`
	CorrelationCompletedTime    *time.Time `json:"correlation_completed_time"`
	RootCauseCompletedTime      *time.Time `json:"root_cause_completed_time"`
	RecommendationGeneratedTime *time.Time `json:"recommendation_generated_time"`
	HumanApprovalTime           *time.Time `json:"human_approval_time"`
	ExecutionTime               *time.Time `json:"execution_time"`
	VerificationTime            *time.Time `json:"verification_time"`
	SolvedTime                  *time.Time `json:"solved_time"`
	ClosedTime                  *time.Time `json:"closed_time"`

	DetectionDurationSec     int `json:"detection_duration_sec"`
	AnalysisDurationSec      int `json:"analysis_duration_sec"`
	ApprovalDurationSec      int `json:"approval_duration_sec"`
	ResolutionDurationSec    int `json:"resolution_duration_sec"`
	TotalIncidentDurationSec int `json:"total_incident_duration_sec"`

	TraceID string `json:"trace_id"`

	// Sprint L+ Extended Timeline Data
	FullRawData map[string]interface{} `json:"raw_timeline_data,omitempty"`
}

func (h *Handler) GetIncidents(c *gin.Context) {
	if h.rdb != nil {
		if cachedVal, err := h.rdb.Get(c.Request.Context(), "cache:incidents").Result(); err == nil && cachedVal != "" {
			var cachedFormatted []GoIncidentResponse
			if errJson := json.Unmarshal([]byte(cachedVal), &cachedFormatted); errJson == nil {
				c.JSON(http.StatusOK, cachedFormatted)
				return
			}
		}
	}

	type DbIncidentRow struct {
		IncidentID uint      `gorm:"column:incident_id"`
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

		DetectionDurationSec     int    `gorm:"column:detection_duration_sec"`
		AnalysisDurationSec      int    `gorm:"column:analysis_duration_sec"`
		ApprovalDurationSec      int    `gorm:"column:approval_duration_sec"`
		ResolutionDurationSec    int    `gorm:"column:resolution_duration_sec"`
		TotalIncidentDurationSec int    `gorm:"column:total_incident_duration_sec"`
		TraceID                  string `gorm:"column:trace_id"`
	}

	var rows []DbIncidentRow
	var err error
	if h.db != nil {
		err = h.db.Raw(`
		SELECT * FROM (
			(SELECT i.incident_id::text as incident_id, i.timestamp, i.device_name, i.layer, i.flag, i.evidence, i.raw_data, i.confidence,
			       COALESCE(s.status, i.raw_data->>'status', 'OPEN') as status,
			       COALESCE(d.location, 'Jakarta_Head_Office') as location,
			       COALESCE(UPPER(s.severity), UPPER(i.raw_data->>'severity'), 'LOW') as severity,
			       (i.raw_data->>'first_evidence_time')::timestamp WITH TIME ZONE as first_evidence_time,
			       (i.raw_data->>'issue_started_time')::timestamp WITH TIME ZONE as issue_started_time,
			       (i.raw_data->>'ai_detection_time')::timestamp WITH TIME ZONE as ai_detection_time,
			       (i.raw_data->>'correlation_completed_time')::timestamp WITH TIME ZONE as correlation_completed_time,
			       (i.raw_data->>'root_cause_completed_time')::timestamp WITH TIME ZONE as root_cause_completed_time,
			       (i.raw_data->>'recommendation_generated_time')::timestamp WITH TIME ZONE as recommendation_generated_time,
			       (i.raw_data->>'human_approval_time')::timestamp WITH TIME ZONE as human_approval_time,
			       (i.raw_data->>'execution_time')::timestamp WITH TIME ZONE as execution_time,
			       (i.raw_data->>'verification_time')::timestamp WITH TIME ZONE as verification_time,
			       (i.raw_data->>'solved_time')::timestamp WITH TIME ZONE as solved_time,
			       (i.raw_data->>'closed_time')::timestamp WITH TIME ZONE as closed_time,
			       COALESCE((i.raw_data->>'detection_duration_sec')::integer, 0) as detection_duration_sec,
			       COALESCE((i.raw_data->>'analysis_duration_sec')::integer, 0) as analysis_duration_sec,
			       COALESCE((i.raw_data->>'approval_duration_sec')::integer, 0) as approval_duration_sec,
			       COALESCE((i.raw_data->>'resolution_duration_sec')::integer, 0) as resolution_duration_sec,
			       COALESCE((i.raw_data->>'total_incident_duration_sec')::integer, 0) as total_incident_duration_sec,
			       COALESCE(s.trace_id, i.raw_data->>'trace_id', '') as trace_id
			FROM incidents i
			LEFT JOIN incident_states s ON i.incident_id = s.incident_id
			LEFT JOIN devices d ON i.device_name = d.name
			WHERE i.device_name IS NOT NULL AND i.device_name != ''
			ORDER BY i.incident_id DESC LIMIT 100)
			UNION ALL
			(SELECT fi.incident_id::text as incident_id, fi.created_at as timestamp,
			       COALESCE(fi.pc_name, 'System') as device_name,
			       7 as layer,
			       COALESCE(fi.severity, 'HIGH') || '_ALERT' as flag,
			       fi.description as evidence,
			       '{}'::jsonb as raw_data,
			       0.9 as confidence,
			       fi.status,
			       COALESCE(fs.site_name, 'Jakarta_Head_Office') as location,
			       COALESCE(UPPER(fi.severity), 'HIGH') as severity,
			       NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL,
			       0, 0, 0, 0, 0, '' as trace_id
			FROM fleet_incidents fi
			LEFT JOIN fleet_sites fs ON fi.site_id = fs.site_id
			WHERE fi.status IN ('OPEN', 'ACTIVE')
			  AND fi.description IS NOT NULL AND fi.description != ''
			ORDER BY fi.incident_id DESC LIMIT 100)
		) combine_incidents
		ORDER BY 
			CASE severity
				WHEN 'CRITICAL' THEN 1
				WHEN 'HIGH' THEN 2
				WHEN 'MEDIUM' THEN 3
				WHEN 'LOW' THEN 4
				ELSE 5
			END ASC,
			timestamp DESC LIMIT 100
	`).Scan(&rows).Error
	} else {
		err = fmt.Errorf("db connection is nil")
	}

	if err != nil {
		c.JSON(http.StatusOK, []interface{}{})
		return
	}

	var formatted []GoIncidentResponse
	for _, r := range rows {
		var raw map[string]interface{}
		if r.RawData != "" {
			_ = json.Unmarshal([]byte(r.RawData), &raw)
		}
		if raw == nil {
			raw = make(map[string]interface{})
		}

		analysis, _ := raw["analysis"].(string)
		if analysis == "" {
			analysis = "No AI analysis available"
		}

		var steps []string
		if rawSteps, ok := raw["steps"].([]interface{}); ok {
			for _, stepVal := range rawSteps {
				if stepStr, ok := stepVal.(string); ok {
					steps = append(steps, stepStr)
				}
			}
		}
		if len(steps) == 0 {
			steps = []string{}
		}

		telMsg, _ := raw["telegram_message"].(string)
		if telMsg == "" {
			telMsg = "N/A"
		}

		telResp, _ := raw["telegram_response"].(string)
		if telResp == "" {
			telResp = "SENT TO TELEGRAM. Waiting for operator click: Verify / Solve."
		}

		var busImpact *string
		if val, ok := raw["business_impact"].(string); ok && val != "" {
			busImpact = &val
		}

		conf := r.Confidence
		if conf > 1 {
			conf = conf / 100.0
		}

		formatted = append(formatted, GoIncidentResponse{
			IncidentID:       r.IncidentID,
			Timestamp:        r.Timestamp.Format(time.RFC3339),
			Agent:            "System/OSI",
			DeviceName:       r.DeviceName,
			Layer:            r.Layer,
			Location:         r.Location,
			Flag:             r.Flag,
			Analysis:         analysis,
			Steps:            steps,
			Confidence:       conf,
			TelegramMessage:  telMsg,
			TelegramResponse: telResp,
			BusinessImpact:   busImpact,
			Status:           r.Status,
			Evidence:         r.Evidence,
			ModelUsed:        "hybrid-ensemble",
			Severity:         r.Severity,

			// Sprint L Timeline
			FirstEvidenceTime:           r.FirstEvidenceTime,
			IssueStartedTime:            r.IssueStartedTime,
			AIDetectionTime:             r.AIDetectionTime,
			CorrelationCompletedTime:    r.CorrelationCompletedTime,
			RootCauseCompletedTime:      r.RootCauseCompletedTime,
			RecommendationGeneratedTime: r.RecommendationGeneratedTime,
			HumanApprovalTime:           r.HumanApprovalTime,
			ExecutionTime:               r.ExecutionTime,
			VerificationTime:            r.VerificationTime,
			SolvedTime:                  r.SolvedTime,
			ClosedTime:                  r.ClosedTime,

			DetectionDurationSec:     r.DetectionDurationSec,
			AnalysisDurationSec:      r.AnalysisDurationSec,
			ApprovalDurationSec:      r.ApprovalDurationSec,
			ResolutionDurationSec:    r.ResolutionDurationSec,
			TotalIncidentDurationSec: r.TotalIncidentDurationSec,

			TraceID: r.TraceID,

			FullRawData: raw,
		})
	}

	if h.rdb != nil && len(formatted) > 0 {
		if formattedBytes, errJson := json.Marshal(formatted); errJson == nil {
			h.rdb.Set(c.Request.Context(), "cache:incidents", string(formattedBytes), 30*time.Second)
		}
	}

	c.JSON(http.StatusOK, formatted)
}

func (h *Handler) GetDashboardStats(c *gin.Context) {
	c.JSON(200, gin.H{
		"active_incidents": 5,
		"resolved_today":   12,
		"ai_confidence":    92,
	})
}
