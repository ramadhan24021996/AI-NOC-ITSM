package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	feedbackSchemaMu  sync.Mutex
	feedbackSchemaDBs = map[*gorm.DB]bool{}
)

// EnsureFeedbackSchema guarantees that all feedback tracking, HITL state, and OTel columns exist on live DBs.
func EnsureFeedbackSchema(db *gorm.DB) {
	if db == nil {
		return
	}
	feedbackSchemaMu.Lock()
	if feedbackSchemaDBs[db] {
		feedbackSchemaMu.Unlock()
		return
	}
	feedbackSchemaMu.Unlock()

	stmts := []string{
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS correlation_id TEXT`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS trace_id TEXT`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS knowledge_version INTEGER DEFAULT 1`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS policy_version INTEGER DEFAULT 1`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS status TEXT`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS rejection_reason TEXT`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS feedback_state TEXT DEFAULT 'PENDING'`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS review_result TEXT`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS ai_rca TEXT`,
		`ALTER TABLE incident_feedback ADD COLUMN IF NOT EXISTS human_rca TEXT`,
		`CREATE INDEX IF NOT EXISTS idx_feedback_status ON incident_feedback(status)`,
		`CREATE INDEX IF NOT EXISTS idx_feedback_trace ON incident_feedback(trace_id) WHERE trace_id IS NOT NULL`,
		`UPDATE incident_feedback SET status = CASE
			WHEN UPPER(COALESCE(review_result, '')) = 'CORRECT' OR UPPER(COALESCE(feedback_state, '')) IN ('PROCESSED', 'APPROVED') THEN 'APPROVED'
			WHEN UPPER(COALESCE(review_result, '')) IN ('INCORRECT', 'REJECTED') OR UPPER(COALESCE(feedback_state, '')) = 'REJECTED' THEN 'REJECTED'
			ELSE 'PENDING_APPROVAL'
		END WHERE status IS NULL OR status = ''`,
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			fmt.Printf("[WARN] EnsureFeedbackSchema stmt failed (%s): %v\n", stmt, err)
		}
	}

	feedbackSchemaMu.Lock()
	feedbackSchemaDBs[db] = true
	feedbackSchemaMu.Unlock()
}

// ApproveFeedback approves a pending feedback and publishes it to NATS JetStream RAG loop.
func (h *Handler) ApproveFeedback(c *gin.Context) {
	var req struct {
		IncidentID int    `json:"incident_id"`
		Reviewer   string `json:"reviewer"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": err.Error()})
		return
	}
	if req.IncidentID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Valid incident_id is required"})
		return
	}

	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "error": "Insufficient permissions to approve feedback"})
		return
	}

	if actor := c.GetString("username"); actor != "" && (req.Reviewer == "" || req.Reviewer == "SUPERVISOR" || req.Reviewer == "NOC_SUPERVISOR" || req.Reviewer == "Dashboard Supervisor") {
		req.Reviewer = actor
	}
	if req.Reviewer == "" {
		req.Reviewer = "SUPERVISOR"
	}

	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "error": "Database unavailable"})
		return
	}

	EnsureFeedbackSchema(h.db)
	res := h.db.Exec(`UPDATE incident_feedback SET status = 'APPROVED', feedback_state = 'APPROVED', review_result = 'Approved', reviewer = ? WHERE incident_id = ?`, req.Reviewer, req.IncidentID)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "error": res.Error.Error()})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "error": fmt.Sprintf("No feedback record found for Incident ID %d", req.IncidentID)})
		return
	}

	_ = core.WriteAuditLog(h.db, "FEEDBACK_APPROVED", req.Reviewer, fmt.Sprintf("incident:%d", req.IncidentID), gin.H{
		"incident_id": req.IncidentID,
		"reviewer":    req.Reviewer,
	})

	if h.natsConn != nil {
		var incData struct {
			Flag     string `gorm:"column:flag"`
			Evidence string `gorm:"column:evidence"`
		}
		h.db.Raw(`SELECT COALESCE(flag, '') AS flag, COALESCE(evidence, '') AS evidence FROM incidents WHERE incident_id = ? LIMIT 1`, req.IncidentID).Scan(&incData)

		var fbData struct {
			AiRootCause    string `gorm:"column:ai_root_cause"`
			HumanRootCause string `gorm:"column:human_root_cause"`
			CorrelationID  string `gorm:"column:correlation_id"`
			TraceID        string `gorm:"column:trace_id"`
		}
		h.db.Raw(`SELECT COALESCE(ai_root_cause, '') AS ai_root_cause, COALESCE(human_root_cause, '') AS human_root_cause, COALESCE(correlation_id, '') AS correlation_id, COALESCE(trace_id, '') AS trace_id FROM incident_feedback WHERE incident_id = ? ORDER BY feedback_id DESC LIMIT 1`, req.IncidentID).Scan(&fbData)

		humanRCA := fbData.HumanRootCause
		if humanRCA == "" {
			humanRCA = incData.Flag
		}

		learningPayload := map[string]interface{}{
			"incident_id":         fmt.Sprintf("%d", req.IncidentID),
			"title":               incData.Flag,
			"symptoms":            incData.Evidence,
			"root_cause":          humanRCA,
			"ai_root_cause":       fbData.AiRootCause,
			"human_root_cause":    humanRCA,
			"successful_action":   humanRCA,
			"resolution":          humanRCA,
			"confidence":          1.0,
			"verification_status": "SUCCESS",
			"human_confirmed":     true,
			"rollback_needed":     false,
			"reviewer":            req.Reviewer,
			"approved_by":         req.Reviewer,
			"approved_at":         time.Now().Format(time.RFC3339),
			"correlation_id":      fbData.CorrelationID,
			"trace_id":            fbData.TraceID,
		}
		if payloadBytes, jerr := json.Marshal(learningPayload); jerr == nil {
			_ = h.natsConn.Publish("rag.learn", payloadBytes)
		}
	}

	websocket.BroadcastWSEvent("feedback_updated", map[string]interface{}{
		"incident_id": req.IncidentID,
		"status":      "APPROVED",
		"reviewer":    req.Reviewer,
		"source":      "hitl_four_eyes_approval",
	})
	websocket.BroadcastWSEvent("system_log", map[string]interface{}{
		"type":    "OK",
		"src":     "HITL-GATE",
		"message": fmt.Sprintf("Four-Eyes Approval granted by %s for Incident #%d -> Published to RAG loop", req.Reviewer, req.IncidentID),
	})

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": fmt.Sprintf("Feedback for Incident ID %d approved successfully.", req.IncidentID),
	})
}

// RejectFeedback rejects a feedback item.
func (h *Handler) RejectFeedback(c *gin.Context) {
	var req struct {
		IncidentID      int    `json:"incident_id"`
		RejectionReason string `json:"rejection_reason"`
		Reviewer        string `json:"reviewer"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": err.Error()})
		return
	}
	if req.IncidentID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Valid incident_id is required"})
		return
	}

	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "error": "Insufficient permissions to reject feedback"})
		return
	}

	if actor := c.GetString("username"); actor != "" && (req.Reviewer == "" || req.Reviewer == "SUPERVISOR") {
		req.Reviewer = actor
	}
	if req.Reviewer == "" {
		req.Reviewer = "SUPERVISOR"
	}

	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "error": "Database unavailable"})
		return
	}

	EnsureFeedbackSchema(h.db)
	res := h.db.Exec(`UPDATE incident_feedback SET status = 'REJECTED', feedback_state = 'REJECTED', review_result = 'Rejected', rejection_reason = ?, reviewer = ? WHERE incident_id = ?`,
		req.RejectionReason, req.Reviewer, req.IncidentID)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "error": res.Error.Error()})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "error": fmt.Sprintf("No feedback record found for Incident ID %d", req.IncidentID)})
		return
	}

	_ = core.WriteAuditLog(h.db, "FEEDBACK_REJECTED", req.Reviewer, fmt.Sprintf("incident:%d", req.IncidentID), gin.H{
		"incident_id":      req.IncidentID,
		"rejection_reason": req.RejectionReason,
		"reviewer":         req.Reviewer,
	})

	websocket.BroadcastWSEvent("feedback_updated", map[string]interface{}{
		"incident_id": req.IncidentID,
		"status":      "REJECTED",
		"reviewer":    req.Reviewer,
		"source":      "hitl_four_eyes_rejection",
	})
	websocket.BroadcastWSEvent("system_log", map[string]interface{}{
		"type":    "WARN",
		"src":     "HITL-GATE",
		"message": fmt.Sprintf("Feedback Incident #%d rejected by %s: %s", req.IncidentID, req.Reviewer, req.RejectionReason),
	})

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": fmt.Sprintf("Feedback for Incident ID %d rejected successfully.", req.IncidentID),
	})
}

func sanitizeCSVCell(val interface{}) string {
	if val == nil {
		return ""
	}
	s := fmt.Sprintf("%v", val)
	if s == "<nil>" {
		return ""
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + s
	}
	return s
}

// ExportFeedbackHistory returns CSV or JSON audit export of feedback logs with SHA256 checksum.
func (h *Handler) ExportFeedbackHistory(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "error": "Insufficient permissions to export feedback history"})
		return
	}

	format := c.DefaultQuery("format", "csv")
	feedbacks := make([]map[string]interface{}, 0)

	if h.db != nil {
		EnsureFeedbackSchema(h.db)
		h.db.Table("incident_feedback").Order("created_at DESC").Limit(500).Find(&feedbacks)
	}

	if format == "json" {
		data, err := json.MarshalIndent(feedbacks, "", "  ")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		hash := sha256.Sum256(data)
		checksum := hex.EncodeToString(hash[:])
		c.Header("X-Audit-Checksum-SHA256", checksum)
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=training_feedback_%d.json", time.Now().Unix()))
		c.Data(http.StatusOK, "application/json", data)
		return
	}

	// CSV Export
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	_ = writer.Write([]string{"ID", "IncidentID", "Score", "Status", "Reviewer", "RejectionReason", "CorrelationID", "TraceID", "CreatedAt"})

	for _, f := range feedbacks {
		idVal := f["feedback_id"]
		if idVal == nil {
			idVal = f["id"]
		}
		_ = writer.Write([]string{
			sanitizeCSVCell(idVal),
			sanitizeCSVCell(f["incident_id"]),
			sanitizeCSVCell(f["score"]),
			sanitizeCSVCell(f["status"]),
			sanitizeCSVCell(f["reviewer"]),
			sanitizeCSVCell(f["rejection_reason"]),
			sanitizeCSVCell(f["correlation_id"]),
			sanitizeCSVCell(f["trace_id"]),
			sanitizeCSVCell(f["created_at"]),
		})
	}
	writer.Flush()

	csvBytes := buf.Bytes()
	hash := sha256.Sum256(csvBytes)
	checksum := hex.EncodeToString(hash[:])
	c.Header("X-Audit-Checksum-SHA256", checksum)
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=training_feedback_%d.csv", time.Now().Unix()))
	c.Data(http.StatusOK, "text/csv", csvBytes)
}
