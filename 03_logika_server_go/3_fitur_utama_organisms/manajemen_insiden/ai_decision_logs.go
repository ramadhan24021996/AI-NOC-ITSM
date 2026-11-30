package incident

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type aiDecisionFilterParams struct {
	WhereClause string
	Args        []interface{}
	Limit       int
	Offset      int
	Source      string
	Search      string
}

func parseAIDecisionFilterParams(c *gin.Context, defaultLimit int, maxLimit int) aiDecisionFilterParams {
	limitStr := c.DefaultQuery("limit", strconv.Itoa(defaultLimit))
	limit, _ := strconv.Atoi(limitStr)
	if limit <= 0 || limit > maxLimit {
		limit = defaultLimit
	}
	offsetStr := c.DefaultQuery("offset", "0")
	offset, _ := strconv.Atoi(offsetStr)
	if offset < 0 {
		offset = 0
	}
	search := strings.TrimSpace(c.Query("search"))
	if search == "" {
		search = strings.TrimSpace(c.Query("q"))
	}
	source := strings.TrimSpace(c.DefaultQuery("source", "incident"))
	confFilter := strings.TrimSpace(c.DefaultQuery("conf", ""))

	var clauses []string
	var args []interface{}

	switch source {
	case "incident":
		clauses = append(clauses, "COALESCE(r.parent_span, '') != 'ai-panel-ui'")
	case "ai-supervisor":
		clauses = append(clauses, "r.parent_span = 'ai-supervisor'")
	case "enterprise":
		clauses = append(clauses, "(r.stage_version = 'V2.4 Enterprise' OR COALESCE(r.parent_span, '') LIKE 'sp-root-%')")
	case "ai-panel-ui":
		clauses = append(clauses, "r.parent_span = 'ai-panel-ui'")
	case "all":
		// no source filter
	default:
		clauses = append(clauses, "COALESCE(r.parent_span, '') != 'ai-panel-ui'")
	}
	if rcaOnly := strings.TrimSpace(c.Query("rca_only")); rcaOnly == "true" || rcaOnly == "1" {
		clauses = append(clauses, "COALESCE(r.trace_id, '') != '' AND LENGTH(TRIM(COALESCE(r.first_hypothesis, ''))) >= 16 AND COALESCE(r.incident_id, 0) > 0")
	}

	normConfExpr := "(CASE WHEN COALESCE(r.confidence_score, 0) <= 1 THEN COALESCE(r.confidence_score, 0) * 100.0 ELSE COALESCE(r.confidence_score, 0) END)"
	switch confFilter {
	case "high":
		clauses = append(clauses, normConfExpr+" >= 80.0")
	case "medium":
		clauses = append(clauses, normConfExpr+" >= 50.0")
	case "low":
		clauses = append(clauses, normConfExpr+" < 50.0")
	}

	if search != "" {
		likePattern := "%" + strings.ToLower(search) + "%"
		clauses = append(clauses, `(
			LOWER(COALESCE(r.first_hypothesis, '')) LIKE ? OR
			LOWER(COALESCE(r.second_hypothesis, '')) LIKE ? OR
			LOWER(COALESCE(r.final_decision, '')) LIKE ? OR
			LOWER(COALESCE(r.ai_models_used, '')) LIKE ? OR
			LOWER(COALESCE(r.trace_id, '')) LIKE ? OR
			LOWER(COALESCE(r.span_id, '')) LIKE ? OR
			LOWER(COALESCE(r.parent_span, '')) LIKE ? OR
			LOWER(CAST(r.incident_id AS TEXT)) LIKE ? OR
			LOWER(COALESCE(i.device_name, '')) LIKE ? OR
			LOWER(COALESCE(i.flag, '')) LIKE ?
		)`)
		for k := 0; k < 10; k++ {
			args = append(args, likePattern)
		}
	}

	whereClause := "1=1"
	if len(clauses) > 0 {
		whereClause = strings.Join(clauses, " AND ")
	}
	return aiDecisionFilterParams{
		WhereClause: whereClause,
		Args:        args,
		Limit:       limit,
		Offset:      offset,
		Source:      source,
		Search:      search,
	}
}

type ReflectionRow struct {
	ID               uint      `json:"id" gorm:"column:id"`
	IncidentID       int       `json:"incident_id" gorm:"column:incident_id"`
	Timestamp        time.Time `json:"timestamp" gorm:"column:timestamp"`
	FirstHypothesis  string    `json:"first_hypothesis" gorm:"column:first_hypothesis"`
	SecondHypothesis string    `json:"second_hypothesis" gorm:"column:second_hypothesis"`
	FinalDecision    string    `json:"final_decision" gorm:"column:final_decision"`
	ConfidenceScore  float64   `json:"confidence_score" gorm:"column:confidence_score"`
	AIModelsUsed     string    `json:"ai_models_used" gorm:"column:ai_models_used"`
	DecisionTimeMs   int       `json:"decision_time_ms" gorm:"column:decision_time_ms"`
	TraceID          string    `json:"trace_id" gorm:"column:trace_id"`
	SpanID           string    `json:"span_id" gorm:"column:span_id"`
	ParentSpan       string    `json:"parent_span" gorm:"column:parent_span"`
	StageVersion     string    `json:"stage_version" gorm:"column:stage_version"`
	DeviceName       string    `json:"device_name" gorm:"column:device_name"`
	IncidentFlag     string    `json:"incident_flag" gorm:"column:incident_flag"`
	IsFallback       bool      `json:"is_fallback" gorm:"column:is_fallback"`
}

func (h *Handler) GetAIDecisionLogs(c *gin.Context) {
	if h.db != nil && !requireGovernancePermission(h.db, c, "view_decision_record", "access_governance", "view_audit", "access_config") {
		return
	}
	params := parseAIDecisionFilterParams(c, 50, 500)
	rows := []ReflectionRow{}
	if h.db == nil {
		c.Header("X-Total-Count", "0")
		c.JSON(http.StatusOK, rows)
		return
	}

	var totalCount int64
	countSQL := `SELECT COUNT(*) FROM ai_reflection_logs r LEFT JOIN incidents i ON r.incident_id = i.incident_id WHERE ` + params.WhereClause
	if err := h.db.Raw(countSQL, params.Args...).Scan(&totalCount).Error; err != nil {
		fmt.Printf("[WARN] GetAIDecisionLogs count error: %v\n", err)
	}
	c.Header("X-Total-Count", strconv.FormatInt(totalCount, 10))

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
		LIMIT ? OFFSET ?
	`
	queryArgs := append(append([]interface{}{}, params.Args...), params.Limit, params.Offset)
	if err := h.db.Raw(dataSQL, queryArgs...).Scan(&rows).Error; err != nil {
		fmt.Printf("[WARN] GetAIDecisionLogs query error: %v\n", err)
		c.JSON(http.StatusOK, []ReflectionRow{})
		return
	}
	if rows == nil {
		rows = []ReflectionRow{}
	}
	c.JSON(http.StatusOK, rows)
}

// GetAIDecisionLogStats returns aggregated metrics and audit correlation counts for AI Decision Logs.
func (h *Handler) GetAIDecisionLogStats(c *gin.Context) {
	params := parseAIDecisionFilterParams(c, 50, 500)
	resp := gin.H{
		"total_filtered":        int64(0),
		"total_incident_logs":   int64(0),
		"total_chat_logs":       int64(0),
		"avg_confidence":        0.0,
		"avg_decision_ms":       0.0,
		"fallback_count":        int64(0),
		"consensus_count":       int64(0),
		"ai_audit_trail_count":  int64(0),
		"immutable_audit_count": int64(0),
	}
	if h.db == nil {
		c.JSON(http.StatusOK, resp)
		return
	}

	var agg struct {
		TotalFiltered int64   `gorm:"column:total_filtered"`
		AvgConfidence float64 `gorm:"column:avg_confidence"`
		AvgDecisionMs float64 `gorm:"column:avg_decision_ms"`
		FallbackCount int64   `gorm:"column:fallback_count"`
	}
	aggSQL := `
		SELECT COUNT(*) AS total_filtered,
		       COALESCE(AVG(CASE WHEN COALESCE(r.confidence_score, 0) <= 1 THEN COALESCE(r.confidence_score, 0) * 100.0 ELSE COALESCE(r.confidence_score, 0) END), 0.0) AS avg_confidence,
		       COALESCE(AVG(NULLIF(r.decision_time_ms, 0)), 0.0) AS avg_decision_ms,
		       COUNT(*) FILTER (WHERE COALESCE(r.second_hypothesis, '') LIKE '%OFFLINE RULE ENGINE FALLBACK%' OR COALESCE(r.final_decision, '') LIKE '%OFFLINE RULE ENGINE FALLBACK%') AS fallback_count
		FROM ai_reflection_logs r
		LEFT JOIN incidents i ON r.incident_id = i.incident_id
		WHERE ` + params.WhereClause
	_ = h.db.Raw(aggSQL, params.Args...).Scan(&agg).Error

	var totalIncidentLogs, totalChatLogs, aiAuditCount, immAuditCount int64
	_ = h.db.Raw(`SELECT COUNT(*) FROM ai_reflection_logs WHERE COALESCE(parent_span, '') != 'ai-panel-ui'`).Scan(&totalIncidentLogs).Error
	_ = h.db.Raw(`SELECT COUNT(*) FROM ai_reflection_logs WHERE parent_span = 'ai-panel-ui'`).Scan(&totalChatLogs).Error
	_ = h.db.Raw(`SELECT COUNT(*) FROM ai_audit_trail`).Scan(&aiAuditCount).Error
	_ = h.db.Raw(`SELECT COUNT(*) FROM immutable_audit_log`).Scan(&immAuditCount).Error

	consensusCount := agg.TotalFiltered - agg.FallbackCount
	if consensusCount < 0 {
		consensusCount = 0
	}

	resp["total_filtered"] = agg.TotalFiltered
	resp["total_incident_logs"] = totalIncidentLogs
	resp["total_chat_logs"] = totalChatLogs
	resp["avg_confidence"] = agg.AvgConfidence
	resp["avg_decision_ms"] = agg.AvgDecisionMs
	resp["fallback_count"] = agg.FallbackCount
	resp["consensus_count"] = consensusCount
	resp["ai_audit_trail_count"] = aiAuditCount
	resp["immutable_audit_count"] = immAuditCount
	c.JSON(http.StatusOK, resp)
}
