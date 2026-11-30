package metrics

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"math"
	"net/http"
	"time"
)

func (h *Handler) GetGovernanceMetrics(c *gin.Context) {
	if h.rdb != nil {
		if cachedVal, err := h.rdb.Get(c.Request.Context(), "cache:governance_metrics").Result(); err == nil && cachedVal != "" {
			var cachedResp map[string]interface{}
			if errJson := json.Unmarshal([]byte(cachedVal), &cachedResp); errJson == nil {
				c.JSON(http.StatusOK, cachedResp)
				return
			}
		}
	}

	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{
			"pending_approvals":         0,
			"pending_verification":      0,
			"rollback_count":            0,
			"dlq_count":                 0,
			"dlq_resolved_count":        0,
			"learning_block_count":      0,
			"schema_validation_fails":   0,
			"autonomous_decisions":      0,
			"resolved_decisions":        0,
			"verified_passed":           0,
			"autonomous_success_rate":   0.0,
			"verification_success_rate": 0.0,
			"verification_logs_passed":  0,
			"verification_logs_total":   0,
			"verification_logs_rate":    0.0,
			"average_confidence":        0.0,
			"abort_count":               0,
			"escalation_rate":           0.0,
			"policy_override_count":     0,
			"hitl_count":                0,
			"hitl_approved_count":       0,
			"hitl_rejected_count":       0,
			"hitl_approval_rate":        0.0,
		})
		return
	}

	var pendingApprovals, pendingVerification, rollbackCount, dlqCount, dlqResolved, learningBlocked, schemaFail int64
	h.db.Raw(`SELECT COUNT(*) FROM approval_queue WHERE status = 'PENDING'`).Scan(&pendingApprovals)
	h.db.Raw(`SELECT COUNT(*) FROM verification_logs WHERE verification_status IN ('PARTIAL','PENDING','FAILED')`).Scan(&pendingVerification)
	h.db.Raw(`SELECT COUNT(*) FROM rollback_logs`).Scan(&rollbackCount)
	h.db.Raw(`SELECT COUNT(*) FROM ai_audit_trail WHERE action_executed = 'LEARNING_BLOCKED'`).Scan(&learningBlocked)
	h.db.Raw(`SELECT COUNT(*) FROM ai_audit_trail WHERE action_executed LIKE 'SCHEMA_INVALID%'`).Scan(&schemaFail)
	h.db.Raw(`SELECT COUNT(*) FROM dlq_hybrid WHERE status = 'PENDING'`).Scan(&dlqCount)
	h.db.Raw(`SELECT COUNT(*) FROM dlq_hybrid WHERE status = 'RESOLVED'`).Scan(&dlqResolved)

	// --- RULE #6 STRICT GOVERNANCE METRICS (Zero Assumption of Success) ---
	var autonomousDecisions, resolvedDecisions, verifiedPass, escalateCount, hitlQueueCount, overrideCount int64
	var avgConfidence float64
	var abortCount int64

	h.db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records`).Scan(&autonomousDecisions)
	h.db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records WHERE final_outcome = 'RESOLVED'`).Scan(&resolvedDecisions)
	h.db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records WHERE verification_result IN ('PASSED', 'SUCCESS')`).Scan(&verifiedPass)
	h.db.Raw(`SELECT COALESCE(AVG(CASE WHEN average_confidence <= 1 THEN average_confidence * 100.0 ELSE average_confidence END), 0) FROM autonomous_decision_records WHERE average_confidence > 0`).Scan(&avgConfidence)

	if avgConfidence == 0 {
		h.db.Raw(`SELECT COALESCE(AVG(CASE WHEN confidence_score <= 1 THEN confidence_score * 100.0 ELSE confidence_score END), 0) FROM ai_reflection_logs WHERE confidence_score > 0`).Scan(&avgConfidence)
	}
	if avgConfidence > 100.0 {
		avgConfidence = 100.0
	}

	var verifyLogsTotal, verifyLogsPassed int64
	h.db.Raw(`SELECT COUNT(*) FROM verification_logs`).Scan(&verifyLogsTotal)
	h.db.Raw(`SELECT COUNT(*) FROM verification_logs WHERE UPPER(COALESCE(verification_status, '')) IN ('PASSED', 'SUCCESS') AND COALESCE(rollback_needed, false) = false`).Scan(&verifyLogsPassed)
	verifyLogsRate := 0.0
	if verifyLogsTotal > 0 {
		verifyLogsRate = math.Round((float64(verifyLogsPassed)/float64(verifyLogsTotal))*1000) / 10
	}

	// Abort conditions & escalation
	h.db.Raw(`SELECT COUNT(*) FROM incident_events WHERE event_type LIKE '%ABORT%'`).Scan(&abortCount)
	h.db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records WHERE final_outcome = 'ESCALATED'`).Scan(&escalateCount)
	h.db.Raw(`SELECT COUNT(*) FROM hitl_audit_logs`).Scan(&overrideCount)
	h.db.Raw(`SELECT COUNT(*) FROM approval_queue`).Scan(&hitlQueueCount)

	// Genuine HITL approval decision rate from ai_approval_logs (APPROVED vs REJECTED)
	var hitlApproved, hitlRejected int64
	h.db.Raw(`SELECT COUNT(*) FROM ai_approval_logs WHERE UPPER(COALESCE(approval_status, '')) = 'APPROVED'`).Scan(&hitlApproved)
	h.db.Raw(`SELECT COUNT(*) FROM ai_approval_logs WHERE UPPER(COALESCE(approval_status, '')) = 'REJECTED'`).Scan(&hitlRejected)
	hitlDecided := hitlApproved + hitlRejected
	hitlApprovalRate := 0.0
	if hitlDecided > 0 {
		hitlApprovalRate = math.Round((float64(hitlApproved)/float64(hitlDecided))*1000) / 10
	}

	autoSuccessRate := 0.0
	verifySuccessRate := 0.0
	escalationRate := 0.0
	if autonomousDecisions > 0 {
		autoSuccessRate = math.Round((float64(resolvedDecisions)/float64(autonomousDecisions))*1000) / 10
		verifySuccessRate = math.Round((float64(verifiedPass)/float64(autonomousDecisions))*1000) / 10
		escalationRate = math.Round((float64(escalateCount)/float64(autonomousDecisions))*1000) / 10
	}

	respPayload := gin.H{
		"pending_approvals":         pendingApprovals,
		"pending_verification":      pendingVerification,
		"rollback_count":            rollbackCount,
		"dlq_count":                 dlqCount,
		"dlq_resolved_count":        dlqResolved,
		"learning_block_count":      learningBlocked,
		"schema_validation_fails":   schemaFail,
		"autonomous_decisions":      autonomousDecisions,
		"resolved_decisions":        resolvedDecisions,
		"verified_passed":           verifiedPass,
		"autonomous_success_rate":   autoSuccessRate,
		"verification_success_rate": verifySuccessRate,
		"verification_logs_passed":  verifyLogsPassed,
		"verification_logs_total":   verifyLogsTotal,
		"verification_logs_rate":    verifyLogsRate,
		"average_confidence":        math.Round(avgConfidence*10) / 10,
		"abort_count":               abortCount,
		"escalation_rate":           escalationRate,
		"policy_override_count":     overrideCount,
		"hitl_count":                hitlQueueCount,
		"hitl_approved_count":       hitlApproved,
		"hitl_rejected_count":       hitlRejected,
		"hitl_approval_rate":        hitlApprovalRate,
	}

	if h.rdb != nil {
		if bytesVal, errJson := json.Marshal(respPayload); errJson == nil {
			h.rdb.Set(c.Request.Context(), "cache:governance_metrics", string(bytesVal), 10*time.Second)
		}
	}

	c.JSON(http.StatusOK, respPayload)
}
