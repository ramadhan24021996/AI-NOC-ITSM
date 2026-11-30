package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type ExecutionTimelineRow struct {
	AuditID         uint      `json:"audit_id" gorm:"column:audit_id"`
	IncidentID      int       `json:"incident_id" gorm:"column:incident_id"`
	ApprovalID      uint      `json:"approval_id" gorm:"column:approval_id"`
	ApprovalStatus  string    `json:"approval_status" gorm:"column:approval_status"`
	IncidentStatus  string    `json:"incident_status" gorm:"column:incident_status"`
	EventID         string    `json:"event_id" gorm:"column:event_id"`
	DeviceName      string    `json:"device_name" gorm:"column:device_name"`
	IPAddress       string    `json:"ip_address" gorm:"column:ip_address"`
	Severity        string    `json:"severity" gorm:"column:severity"`
	RiskScore       int       `json:"risk_score" gorm:"column:risk_score"`
	Status          string    `json:"status" gorm:"column:status"`
	ActionExecuted  string    `json:"action_executed" gorm:"column:action_executed"`
	ConfidenceScore float64   `json:"confidence_score" gorm:"column:confidence_score"`
	RootCause       string    `json:"root_cause" gorm:"column:root_cause"`
	ReasoningDag    string    `json:"reasoning_dag" gorm:"column:reasoning_dag"`
	ReasoningTrace  string    `json:"reasoning_trace,omitempty" gorm:"column:reasoning_trace"`
	PolicyTrace     string    `json:"policy_trace,omitempty" gorm:"column:policy_trace"`
	MemoryTrace     string    `json:"memory_trace,omitempty" gorm:"column:memory_trace"`
	RAGVectors      string    `json:"rag_vectors_retrieved,omitempty" gorm:"column:rag_vectors_retrieved"`
	LLMResponse     string    `json:"llm_response,omitempty" gorm:"column:llm_response"`
	ExecutionTimeMs int       `json:"execution_time_ms" gorm:"column:execution_time_ms"`
	CreatedAt       time.Time `json:"created_at" gorm:"column:created_at"`
	SOPTitle        string    `json:"sop_title,omitempty" gorm:"column:sop_title"`
	SOPCategory     string    `json:"sop_category,omitempty" gorm:"column:sop_category"`
	PolicyName      string    `json:"policy_name,omitempty" gorm:"column:policy_name"`
}

func (h *Handler) GetExecutionTimeline(c *gin.Context) {
	stage := c.Query("stage")
	search := c.Query("search")
	limitStr := c.Query("limit")
	offsetStr := c.Query("offset")

	limit := 30
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 100 {
		limit = l
	}
	offset := 0
	if o, err := strconv.Atoi(offsetStr); err == nil && o >= 0 {
		offset = o
	}

	if h.db == nil {
		c.JSON(http.StatusOK, []map[string]interface{}{})
		return
	}

	isSQLite := h.db.Dialector != nil && h.db.Dialector.Name() == "sqlite"

	var selectClause string
	if isSQLite {
		selectClause = `
			a.audit_id,
			COALESCE(NULLIF(a.incident_id, 0), a.audit_id) as incident_id,
			COALESCE(aq.id, 0) as approval_id,
			COALESCE(NULLIF(aq.status, ''), '') as approval_status,
			COALESCE(NULLIF(s.status, ''), NULLIF(fi.status, ''), '') as incident_status,
			COALESCE(NULLIF(a.event_id, ''), 'EVT-' || a.audit_id) as event_id,
			COALESCE(NULLIF(fi.pc_name, ''), NULLIF(i.device_name, ''), 'System / AI Core') as device_name,
			COALESCE(NULLIF(d.ip, ''), '—') as ip_address,
			COALESCE(UPPER(NULLIF(fi.severity, '')), 'MEDIUM') as severity,
			75 as risk_score,
			COALESCE(NULLIF(s.status, ''), NULLIF(fi.status, ''), NULLIF(aq.status, ''), 'TRIGGERED') as status,
			a.action_executed,
			COALESCE(a.confidence_score, 0) as confidence_score,
			COALESCE(NULLIF(fi.description, ''), NULLIF(i.evidence, ''), NULLIF(a.action_executed, ''), 'Anomali Telemetri Terdeteksi pada Host') as root_cause,
			a.reasoning_dag as reasoning_dag,
			a.reasoning_trace as reasoning_trace,
			a.policy_trace as policy_trace,
			a.memory_trace as memory_trace,
			a.rag_vectors_retrieved as rag_vectors_retrieved,
			a.llm_response,
			COALESCE(a.execution_time_ms, 0) as execution_time_ms,
			a.created_at
		`
	} else {
		selectClause = `
			a.audit_id,
			COALESCE(NULLIF(a.incident_id, 0), a.audit_id) as incident_id,
			COALESCE(aq.id, 0) as approval_id,
			COALESCE(NULLIF(aq.status, ''), '') as approval_status,
			COALESCE(NULLIF(s.status, ''), NULLIF(fi.status, ''), NULLIF(i.raw_data->>'status', ''), '') as incident_status,
			COALESCE(NULLIF(a.event_id, ''), 'EVT-' || a.audit_id) as event_id,
			COALESCE(NULLIF(fi.pc_name, ''), NULLIF(i.device_name, ''), NULLIF(i.raw_data->>'device_name', ''), NULLIF(i.raw_data->>'pc_name', ''), 'System / AI Core') as device_name,
			COALESCE(NULLIF(d.ip, ''), NULLIF(i.raw_data->>'ip_address', ''), NULLIF(i.raw_data->>'ip', ''), '—') as ip_address,
			COALESCE(UPPER(NULLIF(i.raw_data->>'severity', '')), UPPER(NULLIF(fi.severity, '')), 'MEDIUM') as severity,
			COALESCE(CAST(NULLIF(i.raw_data->>'risk_score', '') AS INTEGER), 75) as risk_score,
			COALESCE(NULLIF(s.status, ''), NULLIF(fi.status, ''), NULLIF(i.raw_data->>'status', ''), NULLIF(aq.status, ''), 'TRIGGERED') as status,
			a.action_executed,
			COALESCE(a.confidence_score, 0) as confidence_score,
			COALESCE(NULLIF(i.raw_data->>'root_cause', ''), NULLIF(fi.description, ''), NULLIF(i.evidence, ''), NULLIF(a.action_executed, ''), 'Anomali Telemetri Terdeteksi pada Host') as root_cause,
			a.reasoning_dag::text as reasoning_dag,
			a.reasoning_trace::text as reasoning_trace,
			a.policy_trace::text as policy_trace,
			a.memory_trace::text as memory_trace,
			a.rag_vectors_retrieved::text as rag_vectors_retrieved,
			a.llm_response,
			COALESCE(a.execution_time_ms, 0) as execution_time_ms,
			a.created_at
		`
	}

	// Deduplicated approval_queue join prevents duplicate rows per incident_id;
	// governance_sops cross-join removed and resolved in-memory below.
	aqSubquery := `(SELECT incident_id, MAX(id) AS id, MAX(status) AS status FROM approval_queue WHERE incident_id > 0 GROUP BY incident_id) aq`

	query := h.db.Table("ai_audit_trail a").
		Select(selectClause).
		Joins("LEFT JOIN fleet_incidents fi ON a.incident_id = fi.incident_id").
		Joins("LEFT JOIN incidents i ON a.incident_id = i.incident_id").
		Joins("LEFT JOIN devices d ON (i.device_name = d.name OR fi.pc_name = d.name)").
		Joins("LEFT JOIN incident_states s ON a.incident_id = s.incident_id").
		Joins("LEFT JOIN " + aqSubquery + " ON a.incident_id = aq.incident_id")

	likeOp := "LIKE"
	if !isSQLite {
		likeOp = "ILIKE"
	}

	if stage != "" {
		s := "%" + stage + "%"
		switch stage {
		case "PENDING_APPROVAL":
			query = query.Where("a.action_executed "+likeOp+" ? OR aq.status = 'PENDING'", "%PENDING%")
		case "RCA":
			query = query.Where("a.action_executed "+likeOp+" ? OR a.reasoning_trace "+likeOp+" ?", "%rca%", "%hypothesis%")
		case "POLICY":
			query = query.Where("a.policy_trace "+likeOp+" ? OR a.action_executed "+likeOp+" ?", "%policy%", "%POLICY%")
		default:
			query = query.Where("a.action_executed "+likeOp+" ? OR a.reasoning_dag "+likeOp+" ?", s, s)
		}
	}

	if search != "" {
		s := "%" + search + "%"
		query = query.Where(
			"CAST(a.incident_id AS TEXT) "+likeOp+" ? OR COALESCE(a.event_id, '') "+likeOp+" ? OR COALESCE(a.action_executed, '') "+likeOp+" ? OR COALESCE(a.llm_response, '') "+likeOp+" ? OR COALESCE(fi.pc_name, '') "+likeOp+" ? OR COALESCE(i.device_name, '') "+likeOp+" ? OR COALESCE(d.ip, '') "+likeOp+" ?",
			s, s, s, s, s, s, s,
		)
	}

	var rows []ExecutionTimelineRow
	err := query.Order("a.created_at DESC").Limit(limit).Offset(offset).Scan(&rows).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Load active SOPs once to enrich timeline rows without SQL Cartesian product
	type sopRecord struct {
		Name    string `gorm:"column:name"`
		Title   string `gorm:"column:title"`
		Trigger string `gorm:"column:trigger"`
		Status  string `gorm:"column:status"`
	}
	var sops []sopRecord
	_ = h.db.Table("governance_sops").Select("name, title, trigger, status").Order("sop_id ASC").Limit(50).Scan(&sops).Error

	for i := range rows {
		// Normalize ConfidenceScore (if stored in 0..1 range, scale to 0..100)
		if rows[i].ConfidenceScore > 0 && rows[i].ConfidenceScore <= 1.0 {
			rows[i].ConfidenceScore *= 100.0
		}

		// [Governance Rule #6] Dual-Evidence Binding Status Normalization:
		// Never report an unverified incident as RESOLVED just because approval_queue is APPROVED.
		appSt := strings.ToUpper(strings.TrimSpace(rows[i].ApprovalStatus))
		incSt := strings.ToUpper(strings.TrimSpace(rows[i].IncidentStatus))
		actEx := strings.ToUpper(strings.TrimSpace(rows[i].ActionExecuted))

		switch {
		case appSt == "REJECTED" || incSt == "REJECTED":
			rows[i].Status = "REJECTED"
		case appSt == "PENDING" || (appSt == "" && strings.Contains(actEx, "PENDING")):
			rows[i].Status = "PENDING"
		case incSt == "RESOLVED" || incSt == "CLOSED":
			rows[i].Status = "RESOLVED"
		case incSt == "PENDING_VERIFICATION":
			rows[i].Status = "PENDING_VERIFICATION"
		case appSt == "APPROVED" || incSt == "IN_PROGRESS":
			rows[i].Status = "IN_PROGRESS"
		case incSt != "":
			rows[i].Status = incSt
		case rows[i].Status == "" || rows[i].Status == "APPROVED":
			rows[i].Status = "IN_PROGRESS"
		}

		// Match SOP based on action_executed / root_cause / trigger
		matchedSOP := sopRecord{
			Name:   "AIOPS-POL-DEFAULT-01",
			Title:  "Standard Autonomous Remediation SOP",
			Status: "ACTIVE",
		}
		combinedText := strings.ToUpper(rows[i].ActionExecuted + " " + rows[i].RootCause)
		for _, sp := range sops {
			trig := strings.ToUpper(strings.TrimSpace(sp.Trigger))
			nm := strings.ToUpper(strings.TrimSpace(sp.Name))
			if (trig != "" && strings.Contains(combinedText, trig)) || (nm != "" && strings.Contains(combinedText, nm)) {
				matchedSOP = sp
				break
			}
		}
		if matchedSOP.Name == "AIOPS-POL-DEFAULT-01" && len(sops) > 0 {
			// Check keyword heuristics (spooler/printer vs db/pool)
			for _, sp := range sops {
				nm := strings.ToUpper(sp.Name + " " + sp.Title)
				if (strings.Contains(combinedText, "SPOOL") || strings.Contains(combinedText, "PRINT")) && strings.Contains(nm, "SPOOL") {
					matchedSOP = sp
					break
				}
				if (strings.Contains(combinedText, "DB") || strings.Contains(combinedText, "POOL") || strings.Contains(combinedText, "SQL")) && (strings.Contains(nm, "DB") || strings.Contains(nm, "POOL")) {
					matchedSOP = sp
					break
				}
			}
		}
		rows[i].SOPTitle = matchedSOP.Title
		rows[i].SOPCategory = matchedSOP.Status
		rows[i].PolicyName = matchedSOP.Name

		if rows[i].ReasoningDag == "" || rows[i].ReasoningDag == "null" || rows[i].ReasoningDag == "{}" {
			fallbackDag, _ := json.Marshal(map[string]interface{}{
				"root_event": rows[i].RootCause,
				"stages":     []string{"normalizer", "correlate", "rag_retrieval", "llm_routing", "confidence_calibration", "self_reflection", "policy_evaluation", "AI Supervisor"},
				"timeline": []map[string]interface{}{
					{
						"timestamp": rows[i].CreatedAt.Format(time.RFC3339),
						"event":     fmt.Sprintf("%s (%s)", rows[i].ActionExecuted, rows[i].EventID),
						"source":    "AI_SUPERVISOR",
					},
				},
			})
			rows[i].ReasoningDag = string(fallbackDag)
		}
	}

	c.JSON(http.StatusOK, rows)
}
