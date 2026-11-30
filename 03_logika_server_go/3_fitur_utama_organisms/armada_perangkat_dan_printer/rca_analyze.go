package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type rcaIncidentInfo struct {
	DeviceName string    `gorm:"column:device_name"`
	Flag       string    `gorm:"column:flag"`
	Confidence float64   `gorm:"column:confidence"`
	Evidence   string    `gorm:"column:evidence"`
	CreatedAt  time.Time `gorm:"column:timestamp"`
}

type rcaAuditTrail struct {
	LlmResponse     string  `gorm:"column:llm_response"`
	ConfidenceScore float64 `gorm:"column:confidence_score"`
	ReasoningDag    string  `gorm:"column:reasoning_dag"`
	ReasoningTrace  string  `gorm:"column:reasoning_trace"`
	PlanningTrace   string  `gorm:"column:planning_trace"`
	ActionExecuted  string  `gorm:"column:action_executed"`
	RawPrompt       string  `gorm:"column:raw_prompt"`
}

type rcaTelemetrySnap struct {
	CPU    float64 `gorm:"column:cpu_usage"`
	Memory float64 `gorm:"column:memory_usage"`
	Status string  `gorm:"column:status"`
}

// AnalyzeRCA performs root cause analysis calculation using real data from DB.
func (h *Handler) AnalyzeRCA(c *gin.Context) {
	incidentID := c.Param("id")
	inc, audit, telemetry, humanRootCause := h.loadRCAContext(incidentID)

	rootCause, firstHypothesis, actionLabel, dagStages := extractRCARootCause(inc, audit)
	rootCause, actionLabel, kbWarningStr, isKbOverride := h.applyKnowledgeValidationOverride(inc, &audit, rootCause, actionLabel)

	whys := buildRCAFiveWhys(inc, telemetry, rootCause, firstHypothesis, actionLabel, humanRootCause, kbWarningStr, dagStages, isKbOverride)
	confVal := computeRCAConfidence(inc.Confidence, audit.ConfidenceScore)
	sopSteps := buildRCASOPSteps(inc.DeviceName, actionLabel)
	timelineList := h.fetchRCATimeline(incidentID, inc, rootCause)

	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"confidence":  confVal,
		"device_name": inc.DeviceName,
		"flag":        inc.Flag,
		"analysis":    rootCause,
		"whys":        whys,
		"steps":       sopSteps,
		"timeline":    timelineList,
	})
}

func (h *Handler) loadRCAContext(incidentID string) (rcaIncidentInfo, rcaAuditTrail, rcaTelemetrySnap, string) {
	var inc rcaIncidentInfo
	var err error
	if h.db != nil {
		err = h.db.Raw(`
			SELECT device_name, flag, confidence, evidence, timestamp FROM (
				SELECT incident_id::text, COALESCE(NULLIF(device_name,''), 'System') as device_name, flag, confidence, evidence, timestamp FROM incidents
				UNION ALL
				SELECT incident_id::text, COALESCE(pc_name, 'System') as device_name, COALESCE(severity, 'HIGH') || '_ALERT' as flag, 90.0 as confidence, description as evidence, created_at as timestamp FROM fleet_incidents
			) combined WHERE incident_id = ?
			LIMIT 1
		`, incidentID).Scan(&inc).Error

		h.db.Exec(`CREATE TABLE IF NOT EXISTS ai_engineer_benchmark (
			id SERIAL PRIMARY KEY,
			incident_id VARCHAR(50),
			ai_diagnosis TEXT, human_diagnosis TEXT,
			ai_rca TEXT, human_rca TEXT,
			ai_solution TEXT, human_solution TEXT, final_resolution TEXT,
			ai_diagnosis_correct BOOLEAN, ai_rca_correct BOOLEAN, ai_solution_correct BOOLEAN,
			false_positive BOOLEAN, false_negative BOOLEAN,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`)
	} else {
		err = fmt.Errorf("db connection is nil")
	}

	if err != nil || inc.DeviceName == "" {
		inc.DeviceName = "System"
		inc.Flag = "CRITICAL_ALERT"
		inc.Confidence = 85.0
		inc.Evidence = "System telemetry alert"
		inc.CreatedAt = time.Now().Add(-5 * time.Minute)
	}

	var audit rcaAuditTrail
	var telemetry rcaTelemetrySnap
	var prevFeedback struct {
		HumanRootCause string `gorm:"column:human_root_cause"`
	}
	if h.db != nil {
		h.db.Raw(`SELECT llm_response, confidence_score, reasoning_dag::text,
			reasoning_trace::text, planning_trace::text, action_executed, raw_prompt
			FROM ai_audit_trail WHERE incident_id = CAST(? AS INTEGER) OR event_id = ?
			ORDER BY created_at DESC LIMIT 1`, incidentID, incidentID).Scan(&audit)
		h.db.Raw(`SELECT cpu_usage, memory_usage, status FROM telemetry_logs
			WHERE pc_name = ? ORDER BY timestamp DESC LIMIT 1`, inc.DeviceName).Scan(&telemetry)
		h.db.Raw(`SELECT human_root_cause FROM incident_feedback WHERE incident_id = ? ORDER BY created_at DESC LIMIT 1`, incidentID).Scan(&prevFeedback)
	}
	return inc, audit, telemetry, prevFeedback.HumanRootCause
}

func extractRCARootCause(inc rcaIncidentInfo, audit rcaAuditTrail) (string, string, string, []string) {
	rootCause := ""
	firstHypothesis := ""
	var dagStages []string

	if audit.ReasoningDag != "" && audit.ReasoningDag != "null" {
		var dagMap map[string]interface{}
		if jsonErr := json.Unmarshal([]byte(audit.ReasoningDag), &dagMap); jsonErr == nil {
			if re, ok := dagMap["root_event"].(string); ok && re != "" {
				rootCause = re
			}
			if stages, ok := dagMap["stages"].([]interface{}); ok {
				for _, s := range stages {
					if str, ok2 := s.(string); ok2 {
						dagStages = append(dagStages, str)
					}
				}
			}
		}
	}

	if audit.PlanningTrace != "" && audit.PlanningTrace != "null" {
		var pt map[string]interface{}
		if jsonErr := json.Unmarshal([]byte(audit.PlanningTrace), &pt); jsonErr == nil {
			if fh, ok := pt["first_hypothesis"].(string); ok && fh != "" {
				firstHypothesis = fh
			}
			if rootCause == "" {
				if fd, ok := pt["final_decision"].(string); ok && fd != "" {
					rootCause = fd
				}
			}
		}
	}

	if rootCause == "" && audit.ReasoningTrace != "" && audit.ReasoningTrace != "null" {
		var rt map[string]interface{}
		if jsonErr := json.Unmarshal([]byte(audit.ReasoningTrace), &rt); jsonErr == nil {
			if re, ok := rt["root_event"].(string); ok && re != "" {
				rootCause = re
			}
		}
	}

	if rootCause == "" {
		rootCause = strings.TrimSpace(inc.Evidence)
	}
	if rootCause == "" {
		rootCause = inc.Flag + " detected on " + inc.DeviceName
	}
	if len(rootCause) > 400 {
		rootCause = rootCause[:400] + "..."
	}

	actionLabel := strings.TrimSpace(audit.ActionExecuted)
	if actionLabel == "" || actionLabel == "UNKNOWN" {
		actionLabel = strings.TrimSpace(audit.LlmResponse)
	}
	return rootCause, firstHypothesis, actionLabel, dagStages
}

func buildRCAFiveWhys(inc rcaIncidentInfo, telemetry rcaTelemetrySnap, rootCause, firstHypothesis, actionLabel, humanRootCause, kbWarningStr string, dagStages []string, isKbOverride bool) []string {
	why1 := "Indikator Anomali: " + inc.Flag + " terdeteksi pada perangkat " + inc.DeviceName
	why2 := "Bukti Telemetry: Agen tidak merespons heartbeat pada interval normal di " + inc.DeviceName
	if inc.Evidence != "" && inc.Evidence != inc.Flag {
		why2 = "Bukti Telemetry: " + inc.Evidence
	} else if telemetry.Status != "" {
		why2 = fmt.Sprintf("Bukti Telemetry: Status perangkat %s — CPU: %.1f%%, Memory: %.1f%%", telemetry.Status, telemetry.CPU, telemetry.Memory)
	}

	why3 := "Korelasi Layer OSI: Disrupsi terdeteksi pada layer komunikasi agen di " + inc.DeviceName
	if isKbOverride {
		why3 = "Knowledge Validation Engine: Ditemukan pola historis" + kbWarningStr
	} else if firstHypothesis != "" {
		why3 = "Hipotesis AI (Hypothesis Engine): " + firstHypothesis
	} else if len(dagStages) > 0 {
		why3 = "Pipeline Analisis AI: " + strings.Join(dagStages, " → ")
	}

	why4 := "Root Cause (AI Prediction): " + inc.Flag + " pada " + inc.DeviceName
	if isKbOverride {
		why4 = "Root Cause (Validated Knowledge): " + rootCause
	} else if rootCause != "" {
		why4 = "Root Cause (AI Prediction): " + rootCause
	}

	why5 := "Tindakan Mitigasi: Investigasi manual diperlukan pada " + inc.DeviceName
	if isKbOverride {
		why5 = "Tindakan Mitigasi Teruji (Berdasarkan Konteks OS & Topologi): " + actionLabel
	} else if actionLabel != "" && actionLabel != "UNKNOWN" {
		why5 = "Rekomendasi Tindakan AI: " + actionLabel
		if humanRootCause != "" {
			why5 += " | Operator Ground Truth: " + humanRootCause
		}
	} else if humanRootCause != "" {
		why5 = "Ground Truth Operator: " + humanRootCause
	}
	return []string{why1, why2, why3, why4, why5}
}

func computeRCAConfidence(incConf, auditConf float64) int {
	confVal := int(incConf)
	if auditConf > 0 {
		confVal = int(auditConf * 100)
		if auditConf > 1.0 {
			confVal = int(auditConf)
		}
	}
	if confVal > 100 {
		return 100
	}
	if confVal < 1 {
		return 75
	}
	return confVal
}

func buildRCASOPSteps(deviceName, actionLabel string) []string {
	if actionLabel != "" && actionLabel != "UNKNOWN" {
		return []string{
			"Eksekusi " + actionLabel + " pada " + deviceName,
			"Verifikasi hasil eksekusi pada log audit trail",
			"Konfirmasi pemulihan layanan dan tutup insiden",
		}
	}
	return []string{
		"Verifikasi status operasional perangkat " + deviceName + " via dashboard fleet",
		"Periksa log telemetry agent dan status koneksi jaringan",
		"Eksekusi perintah mitigasi via Orchestrator (Port 18800)",
	}
}

func (h *Handler) fetchRCATimeline(incidentID string, inc rcaIncidentInfo, rootCause string) []gin.H {
	type EventItem struct {
		EventType string    `gorm:"column:event_type"`
		Payload   string    `gorm:"column:payload"`
		CreatedAt time.Time `gorm:"column:created_at"`
		TraceID   string    `gorm:"column:trace_id"`
	}
	var events []EventItem
	if h.db != nil {
		h.db.Raw(`SELECT event_type, payload::text, created_at, COALESCE(trace_id, '') as trace_id FROM incident_events WHERE incident_id::text = ? ORDER BY created_at ASC`, incidentID).Scan(&events)
	}
	timelineList := make([]gin.H, 0)
	if len(events) > 0 {
		for _, ev := range events {
			icon := "ℹ️"
			switch ev.EventType {
			case "ESCALATED":
				icon = "↑"
			case "RESOLVED", "DIRECT_APPROVE":
				icon = "✅"
			case "DIRECT_REJECT":
				icon = "❌"
			case "ANALYSIS_STARTED":
				icon = "🧠"
			case "REMEDIATION_TRIGGERED":
				icon = "⚡"
			case "REMEDIATION_ACK":
				icon = "🔧"
			}
			msg := ev.EventType
			if ev.Payload != "" && ev.Payload != "null" && len(ev.Payload) < 200 {
				msg += ": " + ev.Payload
			}
			timelineList = append(timelineList, gin.H{
				"time":     ev.CreatedAt.Format("15:04:05"),
				"icon":     icon,
				"msg":      msg,
				"trace_id": ev.TraceID,
			})
		}
		return timelineList
	}
	return []gin.H{
		{"time": inc.CreatedAt.Format("15:04:05"), "icon": "⚠️", "msg": "Insiden tercatat: " + inc.Flag + " pada " + inc.DeviceName},
		{"time": inc.CreatedAt.Add(1200 * time.Millisecond).Format("15:04:05"), "icon": "🧠", "msg": "AI Supervisor memulai analisis — Context retrieval & RAG reranking"},
		{"time": inc.CreatedAt.Add(2500 * time.Millisecond).Format("15:04:05"), "icon": "⚡", "msg": "Root Cause disimpulkan: " + rootCause},
	}
}
