package incident

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// GetAIDecisionLogDetailAudit returns correlated incident, ai_audit_trail, approval, and immutable_audit_log records.
func (h *Handler) GetAIDecisionLogDetailAudit(c *gin.Context) {
	logID, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || logID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid decision log id"})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Database unavailable"})
		return
	}

	var ref ReflectionRow
	refErr := h.db.Raw(`
		SELECT r.id,
		       COALESCE(r.incident_id, 0) AS incident_id,
		       r.timestamp,
		       COALESCE(r.first_hypothesis, '') AS first_hypothesis,
		       COALESCE(r.second_hypothesis, '') AS second_hypothesis,
		       COALESCE(r.final_decision, '') AS final_decision,
		       COALESCE(r.confidence_score, 0.0) AS confidence_score,
		       COALESCE(r.ai_models_used, '') AS ai_models_used,
		       COALESCE(r.decision_time_ms, 0) AS decision_time_ms,
		       COALESCE(r.trace_id, '') AS trace_id,
		       COALESCE(r.span_id, '') AS span_id,
		       COALESCE(r.parent_span, '') AS parent_span,
		       COALESCE(r.stage_version, '') AS stage_version,
		       COALESCE(NULLIF(i.device_name, ''), '') AS device_name,
		       COALESCE(NULLIF(i.flag, ''), '') AS incident_flag,
		       (COALESCE(r.second_hypothesis, '') LIKE '%OFFLINE RULE ENGINE FALLBACK%' OR COALESCE(r.final_decision, '') LIKE '%OFFLINE RULE ENGINE FALLBACK%') AS is_fallback
		FROM ai_reflection_logs r
		LEFT JOIN incidents i ON r.incident_id = i.incident_id
		WHERE r.id = ?
		LIMIT 1
	`, logID).Scan(&ref).Error
	if refErr != nil || ref.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": fmt.Sprintf("Decision log #%d not found", logID)})
		return
	}

	var incDetail struct {
		IncidentID int    `json:"incident_id" gorm:"column:incident_id"`
		DeviceName string `json:"device_name" gorm:"column:device_name"`
		Layer      int    `json:"layer" gorm:"column:layer"`
		Flag       string `json:"flag" gorm:"column:flag"`
		Evidence   string `json:"evidence" gorm:"column:evidence"`
		RagStatus  string `json:"rag_status" gorm:"column:rag_status"`
	}
	if ref.IncidentID > 0 {
		_ = h.db.Raw(`
			SELECT incident_id,
			       COALESCE(device_name, '') AS device_name,
			       COALESCE(layer, 0) AS layer,
			       COALESCE(flag, '') AS flag,
			       COALESCE(evidence, '') AS evidence,
			       COALESCE(rag_status, '') AS rag_status
			FROM incidents WHERE incident_id = ? LIMIT 1
		`, ref.IncidentID).Scan(&incDetail).Error
	}

	type AuditTrailEntry struct {
		AuditID         int       `json:"audit_id" gorm:"column:audit_id"`
		EventID         string    `json:"event_id" gorm:"column:event_id"`
		ActionExecuted  string    `json:"action_executed" gorm:"column:action_executed"`
		WorkerState     string    `json:"worker_state" gorm:"column:worker_state"`
		ExecutionTimeMs int       `json:"execution_time_ms" gorm:"column:execution_time_ms"`
		ReasoningTrace  string    `json:"reasoning_trace" gorm:"column:reasoning_trace"`
		PlanningTrace   string    `json:"planning_trace" gorm:"column:planning_trace"`
		PolicyTrace     string    `json:"policy_trace" gorm:"column:policy_trace"`
		MemoryTrace     string    `json:"memory_trace" gorm:"column:memory_trace"`
		CreatedAt       time.Time `json:"created_at" gorm:"column:created_at"`
	}
	auditEntries := []AuditTrailEntry{}
	_ = h.db.Raw(`
		SELECT audit_id,
		       COALESCE(event_id, '') AS event_id,
		       COALESCE(action_executed, '') AS action_executed,
		       COALESCE(worker_state, '') AS worker_state,
		       COALESCE(execution_time_ms, 0) AS execution_time_ms,
		       COALESCE(CAST(reasoning_trace AS TEXT), '{}') AS reasoning_trace,
		       COALESCE(CAST(planning_trace AS TEXT), '{}') AS planning_trace,
		       COALESCE(CAST(policy_trace AS TEXT), '{}') AS policy_trace,
		       COALESCE(CAST(memory_trace AS TEXT), '{}') AS memory_trace,
		       created_at
		FROM ai_audit_trail
		WHERE (? != '' AND event_id = ?) OR (? > 0 AND incident_id = ?)
		ORDER BY created_at DESC
		LIMIT 5
	`, ref.TraceID, ref.TraceID, ref.IncidentID, ref.IncidentID).Scan(&auditEntries).Error

	type ImmutableLogEntry struct {
		LogID         int       `json:"log_id" gorm:"column:log_id"`
		Timestamp     time.Time `json:"timestamp" gorm:"column:timestamp"`
		ActionType    string    `json:"action_type" gorm:"column:action_type"`
		Actor         string    `json:"actor" gorm:"column:actor"`
		Target        string    `json:"target" gorm:"column:target"`
		HashSignature string    `json:"hash_signature" gorm:"column:hash_signature"`
	}
	immLogs := []ImmutableLogEntry{}
	tracePattern := "%" + ref.TraceID + "%"
	incIDStr := strconv.Itoa(ref.IncidentID)
	_ = h.db.Raw(`
		SELECT log_id,
		       timestamp,
		       COALESCE(action_type, '') AS action_type,
		       COALESCE(actor, '') AS actor,
		       COALESCE(target, '') AS target,
		       COALESCE(hash_signature, '') AS hash_signature
		FROM immutable_audit_log
		WHERE (? != '' AND (target = ? OR CAST(payload AS TEXT) LIKE ?))
		   OR (? > 0 AND target IN (?, ?, ?, ?, ?))
		ORDER BY log_id DESC
		LIMIT 8
	`, ref.TraceID, ref.TraceID, tracePattern, ref.IncidentID, "incident:"+incIDStr, "incident_"+incIDStr, "Incident "+incIDStr, "INC-"+incIDStr, incIDStr).Scan(&immLogs).Error

	var verificationCount, approvalCount int64
	if ref.IncidentID > 0 {
		_ = h.db.Raw(`SELECT COUNT(*) FROM verification_logs WHERE incident_id = ? AND UPPER(COALESCE(verification_status, '')) IN ('SUCCESS', 'PASSED', 'VERIFIED') AND COALESCE(rollback_needed, FALSE) = FALSE`, ref.IncidentID).Scan(&verificationCount).Error
		_ = h.db.Raw(`SELECT COUNT(*) FROM ai_approval_logs WHERE incident_id = ? AND COALESCE(approval_status, '') = 'APPROVED'`, ref.IncidentID).Scan(&approvalCount).Error
	}

	c.JSON(http.StatusOK, gin.H{
		"reflection":          ref,
		"incident":            incDetail,
		"ai_audit_trail":      auditEntries,
		"immutable_audit_log": immLogs,
		"verification_count":  verificationCount,
		"approval_count":      approvalCount,
		"rule6_verified":      verificationCount > 0,
	})
}

func sanitizeDecisionCSVCell(val string) string {
	trimmed := strings.TrimLeft(val, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + val
	}
	return val
}

// ExportAIDecisionLogs exports filtered AI Decision Logs as CSV or JSON with SHA-256 integrity checksum.
func (h *Handler) ExportAIDecisionLogs(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "view_audit") && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Insufficient permissions to export AI decision logs"})
		return
	}

	params := parseAIDecisionFilterParams(c, 250, 1000)
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "csv")))

	rows := []ReflectionRow{}
	if h.db != nil {
		dataSQL := `
			SELECT r.id,
			       COALESCE(r.incident_id, 0) AS incident_id,
			       r.timestamp,
			       COALESCE(r.first_hypothesis, '') AS first_hypothesis,
			       COALESCE(r.second_hypothesis, '') AS second_hypothesis,
			       COALESCE(r.final_decision, '') AS final_decision,
			       COALESCE(r.confidence_score, 0.0) AS confidence_score,
			       COALESCE(r.ai_models_used, '') AS ai_models_used,
			       COALESCE(r.decision_time_ms, 0) AS decision_time_ms,
			       COALESCE(r.trace_id, '') AS trace_id,
			       COALESCE(r.span_id, '') AS span_id,
			       COALESCE(r.parent_span, '') AS parent_span,
			       COALESCE(r.stage_version, '') AS stage_version,
			       COALESCE(NULLIF(i.device_name, ''), '') AS device_name,
			       COALESCE(NULLIF(i.flag, ''), '') AS incident_flag,
			       (COALESCE(r.second_hypothesis, '') LIKE '%OFFLINE RULE ENGINE FALLBACK%' OR COALESCE(r.final_decision, '') LIKE '%OFFLINE RULE ENGINE FALLBACK%') AS is_fallback
			FROM ai_reflection_logs r
			LEFT JOIN incidents i ON r.incident_id = i.incident_id
			WHERE ` + params.WhereClause + `
			ORDER BY r.id DESC
			LIMIT ?
		`
		queryArgs := append(append([]interface{}{}, params.Args...), params.Limit)
		_ = h.db.Raw(dataSQL, queryArgs...).Scan(&rows).Error
		if rows == nil {
			rows = []ReflectionRow{}
		}
	}

	if format == "json" {
		data, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		sum := sha256.Sum256(data)
		c.Header("X-Audit-Checksum-SHA256", hex.EncodeToString(sum[:]))
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=ai_decision_logs_%d.json", time.Now().Unix()))
		c.Data(http.StatusOK, "application/json", data)
		return
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{
		"ID", "IncidentID", "DeviceName", "IncidentFlag", "Timestamp",
		"StageVersion", "TraceID", "SpanID", "ParentSpan",
		"ConfidenceScore", "DecisionTimeMs", "ModelsUsed", "IsFallback",
		"FirstHypothesis", "FinalDecision",
	})
	for _, r := range rows {
		_ = w.Write([]string{
			strconv.FormatUint(uint64(r.ID), 10),
			strconv.Itoa(r.IncidentID),
			sanitizeDecisionCSVCell(r.DeviceName),
			sanitizeDecisionCSVCell(r.IncidentFlag),
			r.Timestamp.Format(time.RFC3339),
			sanitizeDecisionCSVCell(r.StageVersion),
			sanitizeDecisionCSVCell(r.TraceID),
			sanitizeDecisionCSVCell(r.SpanID),
			sanitizeDecisionCSVCell(r.ParentSpan),
			fmt.Sprintf("%.2f", r.ConfidenceScore),
			strconv.Itoa(r.DecisionTimeMs),
			sanitizeDecisionCSVCell(r.AIModelsUsed),
			strconv.FormatBool(r.IsFallback),
			sanitizeDecisionCSVCell(r.FirstHypothesis),
			sanitizeDecisionCSVCell(r.FinalDecision),
		})
	}
	w.Flush()

	csvBytes := buf.Bytes()
	sum := sha256.Sum256(csvBytes)
	c.Header("X-Audit-Checksum-SHA256", hex.EncodeToString(sum[:]))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=ai_decision_logs_%d.csv", time.Now().Unix()))
	c.Data(http.StatusOK, "text/csv", csvBytes)
}
