package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/pengawas_dan_pengetahuan/knowledge"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetFeedback(c *gin.Context) {
	feedbacks := make([]map[string]interface{}, 0)
	if h.db != nil {
		EnsureFeedbackSchema(h.db)
		h.db.Table("incident_feedback").Order("created_at DESC").Limit(50).Find(&feedbacks)
	}
	c.JSON(http.StatusOK, feedbacks)
}

// GetFeedbackStats returns rating aggregated stats.
func (h *Handler) GetFeedbackStats(c *gin.Context) {
	var correctCount, incorrectCount, ragCount, pendingCount, approvedCount, rejectedCount int64

	if h.db != nil {
		EnsureFeedbackSchema(h.db)
		h.db.Table("incident_feedback").Where("(score >= 0.8 OR status = 'APPROVED') AND COALESCE(status, '') != 'REJECTED'").Count(&correctCount)
		h.db.Table("incident_feedback").Where("(score < 0.8 AND COALESCE(status, '') != 'APPROVED') OR status = 'REJECTED'").Count(&incorrectCount)
		h.db.Table("incident_feedback").Where("status = 'PENDING_APPROVAL'").Count(&pendingCount)
		h.db.Table("incident_feedback").Where("status = 'APPROVED'").Count(&approvedCount)
		h.db.Table("incident_feedback").Where("status = 'REJECTED'").Count(&rejectedCount)
		h.db.Table("knowledge_vectors").Count(&ragCount)
	}

	var queue []gin.H
	if h.db != nil {
		statusFilter := strings.TrimSpace(c.Query("status"))
		searchFilter := strings.TrimSpace(strings.ToLower(c.Query("q")))
		likePattern := "%" + searchFilter + "%"
		rows, err := h.db.Raw(`
			SELECT i.incident_id, 
			       COALESCE(NULLIF(i.device_name, ''), 'SYSTEM') AS device_name, 
			       COALESCE(NULLIF(i.flag, ''), 'UNKNOWN') AS flag, 
			       COALESCE(CASE WHEN i.confidence > 1 THEN i.confidence / 100.0 ELSE i.confidence END, 0.0) AS confidence,
			       COALESCE(i.evidence, '') AS evidence,
			       COALESCE((SELECT COALESCE(final_decision, first_hypothesis) FROM ai_reflection_logs WHERE incident_id = i.incident_id ORDER BY id DESC LIMIT 1), 'Autonomous Analysis') AS action,
			       COALESCE(f.status, 'PENDING_REVIEW') AS feedback_status,
			       COALESCE(f.correlation_id, '') AS correlation_id,
			       COALESCE(f.trace_id, '') AS trace_id
			FROM incidents i
			LEFT JOIN (
				SELECT DISTINCT ON (incident_id) incident_id, status, correlation_id, trace_id
				FROM incident_feedback
				ORDER BY incident_id, feedback_id DESC
			) f ON i.incident_id = f.incident_id
			WHERE (? = '' OR COALESCE(f.status, 'PENDING_REVIEW') = ?)
			  AND (? = '' OR LOWER(CAST(i.incident_id AS TEXT)) LIKE ? OR LOWER(COALESCE(i.device_name, '')) LIKE ? OR LOWER(COALESCE(i.flag, '')) LIKE ? OR LOWER(COALESCE(i.evidence, '')) LIKE ?)
			ORDER BY i.timestamp DESC
			LIMIT 50
		`, statusFilter, statusFilter, searchFilter, likePattern, likePattern, likePattern, likePattern).Rows()

		if err != nil {
			fmt.Printf("[WARN] GetFeedbackStats query error: %v\n", err)
		} else {
			defer rows.Close()
			for rows.Next() {
				var id int
				var device, flag, evidence, action, fbStatus, corrID, traceID string
				var conf float64
				if scanErr := rows.Scan(&id, &device, &flag, &conf, &evidence, &action, &fbStatus, &corrID, &traceID); scanErr != nil {
					fmt.Printf("[WARN] GetFeedbackStats scan error: %v\n", scanErr)
					continue
				}
				if corrID == "" {
					corrID = fmt.Sprintf("corr_fb_%d", id)
				}
				if traceID == "" {
					traceID = fmt.Sprintf("trace_fb_%d", id)
				}
				queue = append(queue, gin.H{
					"incident_id":    id,
					"device_name":    device,
					"flag":           flag,
					"confidence":     conf,
					"evidence":       evidence,
					"action":         action,
					"status":         fbStatus,
					"correlation_id": corrID,
					"trace_id":       traceID,
				})
			}
		}
	}

	if queue == nil {
		queue = []gin.H{}
	}

	totalEvaluated := correctCount + incorrectCount
	var accuracyRate float64 = 0.0
	if totalEvaluated > 0 {
		accuracyRate = float64(correctCount) / float64(totalEvaluated) * 100.0
	}

	var kbCount int64
	if knowledge.GlobalEngine != nil {
		kbCount = int64(len(knowledge.GlobalEngine.GetItems()))
	}

	c.JSON(http.StatusOK, gin.H{
		"correct_count":   correctCount,
		"incorrect_count": incorrectCount,
		"pending_count":   pendingCount,
		"approved_count":  approvedCount,
		"rejected_count":  rejectedCount,
		"accuracy_rate":   accuracyRate,
		"rag_count":       ragCount,
		"kb_count":        kbCount,
		"total_knowledge": ragCount + kbCount,
		"queue":           queue,
	})
}

// GetSystemAudits returns compliance check logs.
func (h *Handler) SubmitFeedback(c *gin.Context) {
	var req struct {
		IncidentID      int     `json:"incident_id"`
		AiRca           string  `json:"ai_rca"`
		HumanRca        string  `json:"human_rca"`
		Score           float64 `json:"score"`
		Reviewer        string  `json:"reviewer"`
		RejectionReason string  `json:"rejection_reason"`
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
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "error": "Insufficient permissions to submit training feedback"})
		return
	}

	if actor := c.GetString("username"); actor != "" && (req.Reviewer == "" || req.Reviewer == "NOC_OPERATOR" || req.Reviewer == "Dashboard Operator") {
		req.Reviewer = actor
	}
	if req.Reviewer == "" {
		req.Reviewer = "NOC_OPERATOR"
	}
	if req.HumanRca == "" && req.RejectionReason != "" {
		req.HumanRca = req.RejectionReason
	}
	if req.HumanRca == "" {
		req.HumanRca = "Manual Verification"
	}

	corrID := fmt.Sprintf("corr_fb_%d_%d", req.IncidentID, time.Now().UnixNano())
	traceID := fmt.Sprintf("trace_fb_%d_%d", req.IncidentID, time.Now().Unix())

	// Determine status: If score >= 0.8 status is APPROVED, if score < 0.8 status is PENDING_APPROVAL for Four-Eyes review
	status := "APPROVED"
	reviewResult := "Correct"
	feedbackState := "APPROVED"
	if req.Score < 0.8 {
		status = "PENDING_APPROVAL"
		reviewResult = "Pending"
		feedbackState = "PENDING"
	}

	if h.db != nil {
		EnsureFeedbackSchema(h.db)
		var incExists int64
		h.db.Table("incidents").Where("incident_id = ?", req.IncidentID).Count(&incExists)
		if incExists == 0 {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "error": fmt.Sprintf("Incident ID %d not found", req.IncidentID)})
			return
		}

		tx := h.db.Begin()
		if tx.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "error": tx.Error.Error()})
			return
		}

		res := tx.Exec(`
			UPDATE incident_feedback
			SET ai_root_cause = ?, human_root_cause = ?, score = ?, reviewer = ?, status = ?, review_result = ?, feedback_state = ?, rejection_reason = ?, correlation_id = ?, trace_id = ?,
			    knowledge_version = COALESCE(knowledge_version, 0) + 1
			WHERE incident_id = ?
		`, req.AiRca, req.HumanRca, req.Score, req.Reviewer, status, reviewResult, feedbackState, req.RejectionReason, corrID, traceID, req.IncidentID)
		err := res.Error
		if err == nil && res.RowsAffected == 0 {
			err = tx.Exec(`
				INSERT INTO incident_feedback (incident_id, ai_root_cause, human_root_cause, score, reviewer, status, review_result, feedback_state, rejection_reason, correlation_id, trace_id, knowledge_version, policy_version, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, NOW())
			`, req.IncidentID, req.AiRca, req.HumanRca, req.Score, req.Reviewer, status, reviewResult, feedbackState, req.RejectionReason, corrID, traceID).Error
		}

		if err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "error": err.Error()})
			return
		}

		// Per-incident FP/FN tracking
		isCorrect := req.Score >= 0.8
		isFalsePositive := false
		isFalseNegative := false
		if !isCorrect {
			if req.AiRca == "UNKNOWN" || req.AiRca == "" || req.AiRca == "N/A" {
				isFalseNegative = true
			} else {
				isFalsePositive = true
			}
		}

		// Ensure benchmark table exists
		tx.Exec(`CREATE TABLE IF NOT EXISTS ai_engineer_benchmark (
			id SERIAL PRIMARY KEY, incident_id VARCHAR(50),
			ai_diagnosis TEXT, human_diagnosis TEXT, ai_rca TEXT, human_rca TEXT,
			ai_solution TEXT, human_solution TEXT, final_resolution TEXT,
			ai_diagnosis_correct BOOLEAN, ai_rca_correct BOOLEAN, ai_solution_correct BOOLEAN,
			false_positive BOOLEAN, false_negative BOOLEAN,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`)

		err = tx.Exec(`
			INSERT INTO ai_engineer_benchmark (
				incident_id, ai_diagnosis, human_diagnosis, ai_rca, human_rca,
				ai_diagnosis_correct, ai_rca_correct, ai_solution_correct,
				false_positive, false_negative, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW())
		`, fmt.Sprintf("%d", req.IncidentID), req.AiRca, req.HumanRca, req.AiRca, req.HumanRca,
			isCorrect, isCorrect, isCorrect, isFalsePositive, isFalseNegative).Error

		if err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "error": "Failed to update benchmark: " + err.Error()})
			return
		}

		if err := tx.Commit().Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "error": err.Error()})
			return
		}
		_ = core.WriteAuditLog(h.db, "FEEDBACK_SUBMITTED", req.Reviewer, fmt.Sprintf("incident:%d", req.IncidentID), gin.H{
			"incident_id":    req.IncidentID,
			"score":          req.Score,
			"status":         status,
			"correlation_id": corrID,
			"trace_id":       traceID,
		})

		// ── Publish to NATS rag.learn ONLY if APPROVED ──
		if status == "APPROVED" && h.natsConn != nil {
			var incData struct {
				Flag     string `gorm:"column:flag"`
				Evidence string `gorm:"column:evidence"`
			}
			h.db.Raw(`SELECT flag, evidence FROM incidents WHERE incident_id = ? LIMIT 1`, req.IncidentID).Scan(&incData)

			learningPayload := map[string]interface{}{
				"incident_id":         fmt.Sprintf("%d", req.IncidentID),
				"title":               incData.Flag,
				"symptoms":            incData.Evidence,
				"root_cause":          req.HumanRca,
				"ai_root_cause":       req.AiRca,
				"human_root_cause":    req.HumanRca,
				"successful_action":   req.HumanRca,
				"resolution":          req.HumanRca,
				"confidence":          req.Score,
				"verification_status": "SUCCESS",
				"human_confirmed":     true,
				"rollback_needed":     false,
				"reviewer":            req.Reviewer,
				"correlation_id":      corrID,
				"trace_id":            traceID,
				"rejection_reason":    req.RejectionReason,
			}
			if payloadBytes, jerr := json.Marshal(learningPayload); jerr == nil {
				_ = h.natsConn.Publish("rag.learn", payloadBytes)
			}
		}
	}

	websocket.BroadcastWSEvent("feedback_updated", map[string]interface{}{
		"incident_id": req.IncidentID,
		"status":      status,
		"score":       req.Score,
		"reviewer":    req.Reviewer,
		"source":      "training_feedback",
	})
	websocket.BroadcastWSEvent("system_log", map[string]interface{}{
		"type":    "INFO",
		"src":     "RLOF-FEEDBACK",
		"message": fmt.Sprintf("Feedback Incident #%d (%s) -> %s (score=%.2f)", req.IncidentID, req.Reviewer, status, req.Score),
	})

	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"status":         status,
		"correlation_id": corrID,
		"trace_id":       traceID,
		"message":        fmt.Sprintf("Feedback submitted with status %s", status),
	})
}
