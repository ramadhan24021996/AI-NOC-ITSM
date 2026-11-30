package incident

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) GetRollbackHistory(c *gin.Context) {
	type RollbackRow struct {
		ID              uint      `json:"id" gorm:"column:id"`
		IncidentID      int       `json:"incident_id" gorm:"column:incident_id"`
		OriginalAction  string    `json:"original_action" gorm:"column:original_action"`
		RollbackCommand string    `json:"rollback_command" gorm:"column:rollback_command"`
		CommandHash     string    `json:"command_hash" gorm:"column:command_hash"`
		TriggerReason   string    `json:"trigger_reason" gorm:"column:trigger_reason"`
		StateMachine    string    `json:"state_machine" gorm:"column:state_machine"`
		Timeline        string    `json:"timeline" gorm:"column:timeline"`
		ExecutionRTTMs  int       `json:"execution_rtt_ms" gorm:"column:execution_rtt_ms"`
		RollbackResult  string    `json:"rollback_result" gorm:"column:rollback_result"`
		CorrelationID   string    `json:"correlation_id" gorm:"column:correlation_id"`
		TraceID         string    `json:"trace_id" gorm:"column:trace_id"`
		TargetHost      string    `json:"target_host" gorm:"column:target_host"`
		RetryCount      int       `json:"retry_count" gorm:"column:retry_count"`
		RollbackType    string    `json:"rollback_type" gorm:"column:rollback_type"`
		RunbookVersion  string    `json:"runbook_version" gorm:"column:runbook_version"`
		ScriptVersion   string    `json:"script_version" gorm:"column:script_version"`
		PolicyVersion   string    `json:"policy_version" gorm:"column:policy_version"`
		PrecheckPassed  bool      `json:"precheck_passed" gorm:"column:precheck_passed"`
		RequiresHITL    bool      `json:"requires_hitl" gorm:"column:requires_hitl"`
		CreatedAt       time.Time `json:"created_at" gorm:"column:created_at"`
	}

	search := strings.TrimSpace(c.Query("q"))
	if search == "" {
		search = strings.TrimSpace(c.Query("search"))
	}
	resultFilter := strings.TrimSpace(c.Query("result"))
	reasonFilter := strings.TrimSpace(c.Query("trigger_reason"))

	pageStr := c.DefaultQuery("page", "1")
	limitStr := c.DefaultQuery("limit", "50")
	page, _ := strconv.Atoi(pageStr)
	limit, _ := strconv.Atoi(limitStr)
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := (page - 1) * limit

	whereClauses := []string{"1=1"}
	args := []interface{}{}

	if search != "" {
		whereClauses = append(whereClauses, "(original_action ILIKE ? OR rollback_command ILIKE ? OR trigger_reason ILIKE ? OR target_host ILIKE ? OR CAST(incident_id AS TEXT) LIKE ?)")
		p := "%" + search + "%"
		args = append(args, p, p, p, p, p)
	}
	if resultFilter != "" {
		whereClauses = append(whereClauses, "rollback_result = ?")
		args = append(args, resultFilter)
	}
	if reasonFilter != "" {
		whereClauses = append(whereClauses, "trigger_reason = ?")
		args = append(args, reasonFilter)
	}

	whereSql := strings.Join(whereClauses, " AND ")
	var total int64
	rows := []RollbackRow{}

	if h.db != nil {
		h.db.Raw("SELECT COUNT(*) FROM rollback_logs WHERE "+whereSql, args...).Scan(&total)

		querySql := fmt.Sprintf(`
			SELECT id, incident_id, original_action, rollback_command, COALESCE(command_hash, '') as command_hash,
			       trigger_reason, COALESCE(state_machine, 'INITIATED') as state_machine, timeline::text,
			       execution_rtt_ms, COALESCE(rollback_result, 'PENDING') as rollback_result,
			       COALESCE(correlation_id, '') as correlation_id, COALESCE(trace_id, '') as trace_id,
			       COALESCE(target_host, '') as target_host, COALESCE(retry_count, 0) as retry_count,
			       COALESCE(rollback_type, 'AUTO') as rollback_type,
			       COALESCE(runbook_version, 'v1.0.0') as runbook_version,
			       COALESCE(script_version, 'v1.0.0') as script_version,
			       COALESCE(policy_version, 'v1.0.0') as policy_version,
			       COALESCE(precheck_passed, true) as precheck_passed,
			       COALESCE(requires_hitl, false) as requires_hitl,
			       created_at
			FROM rollback_logs
			WHERE %s
			ORDER BY id DESC LIMIT ? OFFSET ?
		`, whereSql)

		args = append(args, limit, offset)
		h.db.Raw(querySql, args...).Scan(&rows)
	}

	// Backward compatibility: if page param not explicitly passed, return raw slice
	if c.Query("page") == "" && c.Query("q") == "" && c.Query("result") == "" {
		c.JSON(http.StatusOK, rows)
		return
	}

	totalPages := (int(total) + limit - 1) / limit
	c.JSON(http.StatusOK, gin.H{
		"data":        rows,
		"page":        page,
		"limit":       limit,
		"total":       total,
		"total_pages": totalPages,
	})
}

// ExportRollbackHistory exports audit trail in CSV or JSON format with SHA256 integrity checksum
func (h *Handler) ExportRollbackHistory(c *gin.Context) {
	format := strings.ToLower(c.DefaultQuery("format", "csv"))

	type RollbackRow struct {
		ID              uint      `json:"id" gorm:"column:id"`
		IncidentID      int       `json:"incident_id" gorm:"column:incident_id"`
		OriginalAction  string    `json:"original_action" gorm:"column:original_action"`
		RollbackCommand string    `json:"rollback_command" gorm:"column:rollback_command"`
		CommandHash     string    `json:"command_hash" gorm:"column:command_hash"`
		TriggerReason   string    `json:"trigger_reason" gorm:"column:trigger_reason"`
		StateMachine    string    `json:"state_machine" gorm:"column:state_machine"`
		ExecutionRTTMs  int       `json:"execution_rtt_ms" gorm:"column:execution_rtt_ms"`
		RollbackResult  string    `json:"rollback_result" gorm:"column:rollback_result"`
		CorrelationID   string    `json:"correlation_id" gorm:"column:correlation_id"`
		TraceID         string    `json:"trace_id" gorm:"column:trace_id"`
		TargetHost      string    `json:"target_host" gorm:"column:target_host"`
		CreatedAt       time.Time `json:"created_at" gorm:"column:created_at"`
	}

	var rows []RollbackRow
	if h.db != nil {
		h.db.Raw(`
			SELECT id, incident_id, original_action, rollback_command, COALESCE(command_hash, '') as command_hash,
			       trigger_reason, COALESCE(state_machine, 'INITIATED') as state_machine,
			       execution_rtt_ms, COALESCE(rollback_result, 'PENDING') as rollback_result,
			       COALESCE(correlation_id, '') as correlation_id, COALESCE(trace_id, '') as trace_id,
			       COALESCE(target_host, '') as target_host, created_at
			FROM rollback_logs ORDER BY id DESC LIMIT 1000
		`).Scan(&rows)
	} else {
		rows = []RollbackRow{}
	}

	if format == "json" {
		jsonData, _ := json.MarshalIndent(rows, "", "  ")
		hash := fmt.Sprintf("%x", sha256.Sum256(jsonData))
		c.Header("Content-Type", "application/json")
		c.Header("Content-Disposition", "attachment; filename=rollback_audit_history.json")
		c.Header("X-Audit-Checksum-SHA256", hash)
		c.String(http.StatusOK, string(jsonData))
		return
	}

	// Default CSV format
	b := &bytes.Buffer{}
	b.WriteString("Rollback ID,Incident ID,Original Action,Rollback Command,Command Hash,Trigger Reason,State,Execution RTT (ms),Result,Correlation ID,Trace ID,Target Host,Created At\n")
	for _, r := range rows {
		b.WriteString(fmt.Sprintf("%d,%d,\"%s\",\"%s\",\"%s\",\"%s\",\"%s\",%d,\"%s\",\"%s\",\"%s\",\"%s\",\"%s\"\n",
			r.ID, r.IncidentID,
			strings.ReplaceAll(r.OriginalAction, "\"", "\"\""),
			strings.ReplaceAll(r.RollbackCommand, "\"", "\"\""),
			r.CommandHash,
			strings.ReplaceAll(r.TriggerReason, "\"", "\"\""),
			r.StateMachine, r.ExecutionRTTMs, r.RollbackResult,
			r.CorrelationID, r.TraceID, r.TargetHost, r.CreatedAt.Format(time.RFC3339)))
	}

	csvBytes := b.Bytes()
	hash := fmt.Sprintf("%x", sha256.Sum256(csvBytes))

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", "attachment; filename=rollback_audit_history.csv")
	c.Header("X-Audit-Checksum-SHA256", hash)
	c.String(http.StatusOK, b.String())
}
