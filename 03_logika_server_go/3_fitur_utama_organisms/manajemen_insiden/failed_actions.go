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

func (h *Handler) GetFailedActions(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "approval", "view_audit", "access_config") {
		return
	}
	type DLQRow struct {
		DlqID         uint      `json:"dlq_id" gorm:"column:dlq_id"`
		EventID       string    `json:"event_id" gorm:"column:event_id"`
		Payload       string    `json:"payload" gorm:"column:payload"`
		Reason        string    `json:"reason" gorm:"column:reason"`
		RetryCount    int       `json:"retry_count" gorm:"column:retry_count"`
		Status        string    `json:"status" gorm:"column:status"`
		LastAttempt   time.Time `json:"last_attempt" gorm:"column:last_attempt"`
		CorrelationID string    `json:"correlation_id" gorm:"column:correlation_id"`
		TraceID       string    `json:"trace_id" gorm:"column:trace_id"`
		PayloadHash   string    `json:"payload_hash" gorm:"column:payload_hash"`
		ReplayedBy    string    `json:"replayed_by" gorm:"column:replayed_by"`
		ErrorCode     string    `json:"error_code" gorm:"column:error_code"`
		StackTrace    string    `json:"stack_trace" gorm:"column:stack_trace"`
		IsPoison      bool      `json:"is_poison" gorm:"column:is_poison"`
		CreatedAt     time.Time `json:"created_at" gorm:"column:created_at"`
	}

	search := strings.TrimSpace(c.Query("q"))
	if search == "" {
		search = strings.TrimSpace(c.Query("search"))
	}
	statusFilter := strings.TrimSpace(c.Query("status"))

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

	isSQLite := h.db != nil && h.db.Dialector != nil && h.db.Dialector.Name() == "sqlite"
	likeOp := "ILIKE"
	castText := "::text"
	if isSQLite {
		likeOp = "LIKE"
		castText = ""
	}

	whereClauses := []string{"1=1"}
	args := []interface{}{}

	if search != "" {
		whereClauses = append(whereClauses, fmt.Sprintf("(reason %s ? OR error_code %s ? OR payload%s %s ? OR event_id %s ? OR CAST(dlq_id AS TEXT) LIKE ?)", likeOp, likeOp, castText, likeOp, likeOp))
		p := "%" + search + "%"
		args = append(args, p, p, p, p, p)
	}
	if statusFilter != "" {
		whereClauses = append(whereClauses, "status = ?")
		args = append(args, statusFilter)
	}

	whereSql := strings.Join(whereClauses, " AND ")

	var total int64
	var rows []DLQRow
	if h.db != nil {
		h.db.Raw("SELECT COUNT(*) FROM dlq_hybrid WHERE "+whereSql, args...).Scan(&total)
		if total == 0 {
			h.db.Raw("SELECT COUNT(*) FROM dead_letter_queue WHERE "+whereSql, args...).Scan(&total)
		}

		querySql := fmt.Sprintf(`
			SELECT dlq_id, COALESCE(event_id, '') as event_id, payload%s as payload, COALESCE(reason, '') as reason,
			       COALESCE(retry_count, 0) as retry_count, COALESCE(status, 'PENDING') as status, last_attempt,
			       COALESCE(correlation_id, '') as correlation_id, COALESCE(trace_id, '') as trace_id,
			       COALESCE(payload_hash, '') as payload_hash, COALESCE(replayed_by, '') as replayed_by,
			       COALESCE(error_code, 'DLQ_ERR') as error_code, COALESCE(stack_trace, '') as stack_trace,
			       COALESCE(is_poison, false) as is_poison, created_at
			FROM dlq_hybrid
			WHERE %s
			ORDER BY dlq_id DESC LIMIT %d OFFSET %d
		`, castText, whereSql, limit, offset)

		_ = h.db.Raw(querySql, args...).Scan(&rows).Error
	}
	if len(rows) == 0 && h.db != nil {
		fallbackSql := fmt.Sprintf(`
			SELECT id as dlq_id, 'EVT-DLQ' as event_id, '' as payload, COALESCE(error_message, '') as reason,
			       COALESCE(retry_count, 0) as retry_count, COALESCE(status, 'FAILED') as status, created_at as last_attempt,
			       '' as correlation_id, '' as trace_id, '' as payload_hash, '' as replayed_by,
			       'ERR_AGENT_TIMEOUT' as error_code, '' as stack_trace, false as is_poison, created_at
			FROM dead_letter_queue
			ORDER BY id DESC
			LIMIT %d OFFSET %d
		`, limit, offset)
		h.db.Raw(fallbackSql).Scan(&rows)
	}
	if rows == nil {
		rows = make([]DLQRow, 0)
	}

	if c.Query("page") == "" && c.Query("q") == "" && c.Query("status") == "" {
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

// ExportFailedActions exports DLQ audit logs in CSV/JSON with SHA256 integrity checksum
func (h *Handler) ExportFailedActions(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "view_audit", "access_config") {
		return
	}
	format := strings.ToLower(c.DefaultQuery("format", "csv"))

	type DLQRow struct {
		DlqID       uint      `json:"dlq_id" gorm:"column:dlq_id"`
		EventID     string    `json:"event_id" gorm:"column:event_id"`
		Reason      string    `json:"reason" gorm:"column:reason"`
		ErrorCode   string    `json:"error_code" gorm:"column:error_code"`
		RetryCount  int       `json:"retry_count" gorm:"column:retry_count"`
		Status      string    `json:"status" gorm:"column:status"`
		IsPoison    bool      `json:"is_poison" gorm:"column:is_poison"`
		TraceID     string    `json:"trace_id" gorm:"column:trace_id"`
		LastAttempt time.Time `json:"last_attempt" gorm:"column:last_attempt"`
	}

	var rows []DLQRow
	if h.db != nil {
		_ = h.db.Raw(`
			SELECT dlq_id, COALESCE(event_id, '') as event_id, COALESCE(reason, '') as reason,
			       COALESCE(error_code, '') as error_code, COALESCE(retry_count, 0) as retry_count,
			       COALESCE(status, 'PENDING') as status, COALESCE(is_poison, false) as is_poison,
			       COALESCE(trace_id, '') as trace_id, last_attempt
			FROM dlq_hybrid ORDER BY dlq_id DESC LIMIT 1000
		`).Scan(&rows).Error
	} else {
		rows = []DLQRow{}
	}

	if format == "json" {
		jsonData, _ := json.MarshalIndent(rows, "", "  ")
		hash := fmt.Sprintf("%x", sha256.Sum256(jsonData))
		c.Header("Content-Type", "application/json")
		c.Header("Content-Disposition", "attachment; filename=dlq_failed_actions.json")
		c.Header("X-Audit-Checksum-SHA256", hash)
		c.String(http.StatusOK, string(jsonData))
		return
	}

	b := &bytes.Buffer{}
	b.WriteString("DLQ ID,Event ID,Reason,Error Code,Retry Count,Status,Is Poison,Trace ID,Last Attempt\n")
	for _, r := range rows {
		b.WriteString(fmt.Sprintf("%d,\"%s\",\"%s\",\"%s\",%d,\"%s\",%t,\"%s\",\"%s\"\n",
			r.DlqID, r.EventID,
			strings.ReplaceAll(r.Reason, "\"", "\"\""),
			r.ErrorCode, r.RetryCount, r.Status, r.IsPoison, r.TraceID,
			r.LastAttempt.Format(time.RFC3339)))
	}

	csvBytes := b.Bytes()
	hash := fmt.Sprintf("%x", sha256.Sum256(csvBytes))

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", "attachment; filename=dlq_failed_actions.csv")
	c.Header("X-Audit-Checksum-SHA256", hash)
	c.String(http.StatusOK, b.String())
}
