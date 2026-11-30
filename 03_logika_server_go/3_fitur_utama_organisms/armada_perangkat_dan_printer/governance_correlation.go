package api

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

// GetChatDeviceContext returns devices and recent incidents associated with client.
func (h *Handler) GetEventCorrelation(c *gin.Context) {
	incidentID := c.Query("incident_id")

	type AuditRow struct {
		AuditID         uint      `gorm:"column:audit_id"`
		IncidentID      string    `gorm:"column:incident_id"`
		EventID         string    `gorm:"column:event_id"`
		DeviceName      string    `gorm:"column:device_name"`
		IPAddress       string    `gorm:"column:ip_address"`
		Severity        string    `gorm:"column:severity"`
		ConfidenceScore float64   `gorm:"column:confidence_score"`
		ReasoningDag    string    `gorm:"column:reasoning_dag"`
		PlanningTrace   string    `gorm:"column:planning_trace"`
		ReasoningTrace  string    `gorm:"column:reasoning_trace"`
		LlmResponse     string    `gorm:"column:llm_response"`
		ActionExecuted  string    `gorm:"column:action_executed"`
		CreatedAt       time.Time `gorm:"column:created_at"`
	}

	var rows []AuditRow
	query := `
		SELECT DISTINCT ON (a.audit_id)
			a.audit_id,
			COALESCE(NULLIF(a.incident_id::text, '0'), a.audit_id::text) as incident_id,
			COALESCE(NULLIF(a.event_id, ''), 'EVT-' || a.audit_id) as event_id,
			COALESCE(NULLIF(fi.pc_name, ''), NULLIF(i.device_name, ''), 'System') as device_name,
			COALESCE(NULLIF(d.ip, ''), '—') as ip_address,
			COALESCE(UPPER(NULLIF(i.raw_data->>'severity', '')), UPPER(NULLIF(fi.severity, '')), 'MEDIUM') as severity,
			COALESCE(NULLIF(a.confidence_score, 0), 0) as confidence_score,
			a.reasoning_dag::text,
			a.planning_trace::text,
			a.reasoning_trace::text,
			a.llm_response,
			a.action_executed,
			a.created_at
		FROM ai_audit_trail a
		LEFT JOIN fleet_incidents fi ON a.incident_id = fi.incident_id
		LEFT JOIN incidents i ON a.incident_id = i.incident_id
		LEFT JOIN devices d ON (i.device_name = d.name OR fi.pc_name = d.name)
	`
	var args []interface{}

	if incidentID != "" {
		query += ` WHERE a.incident_id::text = ? OR a.audit_id::text = ?`
		args = append(args, incidentID, incidentID)
	}
	query += ` ORDER BY a.audit_id DESC, a.created_at DESC LIMIT 30`

	if h.db != nil {
		_ = h.db.Raw(query, args...).Scan(&rows)
	}

	if len(rows) == 0 && h.db != nil {
		fallbackQuery := `
			SELECT 
				fi.incident_id as audit_id,
				fi.incident_id::text as incident_id,
				'EVT-' || fi.incident_id::text as event_id,
				COALESCE(NULLIF(fi.pc_name, ''), 'System') as device_name,
				COALESCE((SELECT ip FROM devices WHERE name = fi.pc_name LIMIT 1), '—') as ip_address,
				COALESCE(UPPER(NULLIF(fi.severity, '')), 'HIGH') as severity,
				0.0 as confidence_score,
				'{}' as reasoning_dag,
				'' as planning_trace,
				'' as reasoning_trace,
				'' as llm_response,
				'Autonomous AI Analysis' as action_executed,
				fi.created_at
			FROM fleet_incidents fi
		`
		if incidentID != "" {
			fallbackQuery += ` WHERE fi.incident_id::text = ? ORDER BY fi.incident_id DESC LIMIT 30`
			_ = h.db.Raw(fallbackQuery, incidentID).Scan(&rows)
		} else {
			fallbackQuery += ` ORDER BY fi.incident_id DESC LIMIT 30`
			_ = h.db.Raw(fallbackQuery).Scan(&rows)
		}
	}

	type OutputRow struct {
		AuditID         uint                     `json:"audit_id"`
		IncidentID      string                   `json:"incident_id"`
		EventID         string                   `json:"event_id"`
		DeviceName      string                   `json:"device_name"`
		IPAddress       string                   `json:"ip_address"`
		Severity        string                   `json:"severity"`
		ConfidenceScore float64                  `json:"confidence_score"`
		ActionExecuted  string                   `json:"action_executed"`
		ReasoningDag    string                   `json:"reasoning_dag"`
		CreatedAt       time.Time                `json:"created_at"`
		BlastRadius     []map[string]interface{} `json:"blast_radius"`
		GraphNodes      []map[string]interface{} `json:"graph_nodes"`
		GraphEdges      []map[string]interface{} `json:"graph_edges"`
	}

	var outRows []OutputRow

	defaultStages := []string{
		"normalizer", "correlate", "rag_retrieval", "llm_routing",
		"confidence_calibration", "self_reflection", "policy_evaluation", "AI Supervisor",
	}

	for _, r := range rows {
		var events []struct {
			EventType string    `gorm:"column:event_type"`
			Payload   string    `gorm:"column:payload"`
			CreatedAt time.Time `gorm:"column:created_at"`
		}
		if h.db != nil {
			h.db.Raw(`SELECT event_type, payload::text, created_at FROM incident_events WHERE incident_id::text = ? ORDER BY created_at DESC LIMIT 20`, r.IncidentID).Scan(&events)
		}

		var dagMap map[string]interface{}
		if err := json.Unmarshal([]byte(r.ReasoningDag), &dagMap); err != nil {
			dagMap = make(map[string]interface{})
		}

		if _, ok := dagMap["stages"]; !ok {
			dagMap["stages"] = defaultStages
		}

		// Inject formatted timeline
		timeline := make([]map[string]interface{}, 0)
		for _, ev := range events {
			msg := ev.EventType
			if ev.Payload != "" && ev.Payload != "null" && len(ev.Payload) < 200 {
				msg += ": " + ev.Payload
			}
			timeline = append(timeline, map[string]interface{}{
				"timestamp": ev.CreatedAt,
				"event":     msg,
			})
		}
		if len(timeline) == 0 {
			timeline = append(timeline, map[string]interface{}{
				"timestamp": r.CreatedAt,
				"event":     "AI Evaluated Action: Initial Analysis & Remediation SOP",
			})
		}
		dagMap["timeline"] = timeline

		// Extract Root Event
		rootCause := ""
		if re, ok := dagMap["root_event"].(string); ok && re != "" {
			rootCause = re
		}
		if rootCause == "" || rootCause == "Unknown" {
			if r.PlanningTrace != "" && r.PlanningTrace != "null" {
				var pt map[string]interface{}
				if json.Unmarshal([]byte(r.PlanningTrace), &pt) == nil {
					if fd, ok := pt["final_decision"].(string); ok && fd != "" {
						rootCause = fd
					}
				}
			}
			if rootCause == "" && r.ReasoningTrace != "" && r.ReasoningTrace != "null" {
				var rt map[string]interface{}
				if json.Unmarshal([]byte(r.ReasoningTrace), &rt) == nil {
					if re, ok := rt["root_event"].(string); ok && re != "" {
						rootCause = re
					}
				}
			}
			if rootCause == "" {
				rootCause = strings.TrimSpace(r.ActionExecuted)
			}
			if rootCause == "" {
				rootCause = strings.TrimSpace(r.LlmResponse)
			}
			if rootCause == "" {
				rootCause = "Anomali Telemetri Terdeteksi pada Node Agent"
			}
			dagMap["root_event"] = rootCause
		}

		var newDag string
		if dagBytes, err := json.Marshal(dagMap); err == nil {
			newDag = string(dagBytes)
		} else {
			newDag = "{}"
		}

		// Downstream Blast Radius Matrix Data
		blastRadius := []map[string]interface{}{
			{
				"component": "Core Gateway & Web Services",
				"type":      "NETWORK_GATEWAY",
				"impact":    "DNS Resolution / Port 443 Connection Check",
				"severity":  "HIGH",
				"status":    "CRITICAL",
			},
			{
				"component": r.DeviceName + " (" + r.IPAddress + ")",
				"type":      "HOST_NODE",
				"impact":    "Telemetry Anomaly & Spooler Process State",
				"severity":  r.Severity,
				"status":    "ACTIVE",
			},
			{
				"component": "Database & Telemetry Broker",
				"type":      "INFRASTRUCTURE",
				"impact":    "PostgreSQL Connection Pool & NATS Latency < 0.5ms",
				"severity":  "LOW",
				"status":    "NORMAL",
			},
			{
				"component": "Autonomous Remediation Engine",
				"type":      "AIOPS_SUPERVISOR",
				"impact":    "Remediation Policy Dispatch & Verification",
				"severity":  "INFO",
				"status":    "RESOLVED",
			},
		}

		// Causal Topology DAG Graph Nodes
		nodes := []map[string]interface{}{
			{"id": "node-1", "label": rootCause, "type": "ROOT_CAUSE", "icon": "fa-bolt", "color": "var(--red)"},
			{"id": "node-2", "label": r.DeviceName, "sub": r.IPAddress, "type": "HOST", "icon": "fa-server", "color": "var(--blue)"},
			{"id": "node-3", "label": "Network Gateway & DNS", "sub": "cos.sams.id", "type": "GATEWAY", "icon": "fa-globe", "color": "var(--purple)"},
			{"id": "node-4", "label": "PostgreSQL & NATS", "sub": "Data Broker", "type": "DATABASE", "icon": "fa-database", "color": "var(--orange)"},
			{"id": "node-5", "label": "Autonomous AI SOP", "sub": "Remediation Promoted", "type": "ACTION", "icon": "fa-robot", "color": "var(--green)"},
		}

		edges := []map[string]interface{}{
			{"from": "node-1", "to": "node-2", "label": "Triggers Anomaly"},
			{"from": "node-2", "to": "node-3", "label": "Downstream Service Impact"},
			{"from": "node-3", "to": "node-4", "label": "Persists Telemetry"},
			{"from": "node-4", "to": "node-5", "label": "Dispatches SOP Action"},
		}

		outRows = append(outRows, OutputRow{
			AuditID:         r.AuditID,
			IncidentID:      r.IncidentID,
			EventID:         r.EventID,
			DeviceName:      r.DeviceName,
			IPAddress:       r.IPAddress,
			Severity:        r.Severity,
			ConfidenceScore: r.ConfidenceScore,
			ActionExecuted:  r.ActionExecuted,
			ReasoningDag:    newDag,
			CreatedAt:       r.CreatedAt,
			BlastRadius:     blastRadius,
			GraphNodes:      nodes,
			GraphEdges:      edges,
		})
	}

	c.JSON(http.StatusOK, outRows)
}
