package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"gorm.io/gorm"
	"net/http"
	"time"
)

func (h *Handler) DirectApproveTimeline(c *gin.Context) {
	if !requireIncidentPermission(h.db, c, "approve_hitl", "execute_remediation", "access_governance") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database connection unavailable"})
		return
	}
	var req struct {
		IncidentID uint `json:"incident_id"`
		ApprovalID uint `json:"approval_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid payload"})
		return
	}

	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	if currentUser == "" {
		currentUser = "authenticated_operator"
	}
	roleVal, _ := c.Get("role")
	currentRole, _ := roleVal.(string)
	if currentRole == "" {
		currentRole = "operator"
	}

	var insertedApprovalID uint
	err := h.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		actionName := "DIRECT_APPROVE"
		tx.Raw("SELECT COALESCE(action_name, 'DIRECT_APPROVE') FROM approval_queue WHERE incident_id = ? OR id = ? ORDER BY id DESC LIMIT 1", req.IncidentID, req.ApprovalID).Scan(&actionName)
		if actionName == "" {
			actionName = "DIRECT_APPROVE"
		}

		if err := tx.Exec("UPDATE approval_queue SET status = 'APPROVED' WHERE incident_id = ? OR id = ?", req.IncidentID, req.ApprovalID).Error; err != nil {
			return err
		}

		// [Rule #6 Axiom] Zero Assumption of Success: HITL Approval transitions to IN_PROGRESS.
		// An incident is NEVER transitioned to RESOLVED or RLOF-trained without execution and post-remediation evidence.
		if err := tx.Exec("UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', '\"IN_PROGRESS\"'::jsonb) WHERE incident_id = ?", req.IncidentID).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE fleet_incidents SET status = 'IN_PROGRESS' WHERE incident_id = ?", req.IncidentID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
			INSERT INTO incident_states (incident_id, status, flag, last_updated)
			VALUES (?, 'IN_PROGRESS', COALESCE((SELECT flag FROM incidents WHERE incident_id = ?), 'DIRECT_APPROVE'), ?)
			ON CONFLICT (incident_id) DO UPDATE
			SET status = 'IN_PROGRESS', last_updated = EXCLUDED.last_updated
		`, req.IncidentID, req.IncidentID, now).Error; err != nil {
			return err
		}

		if err := tx.Raw(`
			INSERT INTO ai_approval_logs (incident_id, approved_by, approved_role, approval_status, action_name, approved_at)
			VALUES (?, ?, ?, 'APPROVED', ?, NOW())
			RETURNING id
		`, req.IncidentID, currentUser, currentRole, actionName).Scan(&insertedApprovalID).Error; err != nil {
			return err
		}
		if insertedApprovalID == 0 {
			insertedApprovalID = req.ApprovalID
		}

		payloadBytes, _ := json.Marshal(map[string]interface{}{
			"incident_id": req.IncidentID,
			"approval_id": insertedApprovalID,
			"action":      actionName,
			"decision":    "APPROVED",
			"operator_id": currentUser,
			"actor":       currentUser,
			"role":        currentRole,
			"timestamp":   now.Format(time.RFC3339),
		})
		auditPayload := string(payloadBytes)
		if err := tx.Exec("INSERT INTO immutable_audit_log (action_type, actor, target, payload, hash_signature) VALUES (?, ?, ?, ?::jsonb, ?)",
			"DIRECT_APPROVE", currentUser, fmt.Sprintf("Incident %d", req.IncidentID), auditPayload, "TIMELINE_DIRECT_APPROVE_HMAC").Error; err != nil {
			return err
		}

		if err := tx.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, 'DIRECT_APPROVE', ?::jsonb)",
			fmt.Sprintf("%d", req.IncidentID), auditPayload).Error; err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO approval_outbox (event_type, aggregate_id, payload, status, created_at) VALUES (?, ?, ?::jsonb, 'PENDING', NOW())",
			"approval.decision", req.IncidentID, auditPayload).Error; err != nil {
			return err
		}

		// [Axiom Rule #6] RLOF positive learning is strictly deferred to VerifyOutcome / ClosedLoopObserver
		// after execution_evidence and post_remediation_evidence are verified.

		return nil
	})

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:incidents")
		keys, _ := h.rdb.Keys(c.Request.Context(), "exec_timeline:*").Result()
		if len(keys) > 0 {
			h.rdb.Del(c.Request.Context(), keys...)
		}
	}

	if h.natsConn != nil {
		b1, _ := json.Marshal(map[string]interface{}{"incident_id": req.IncidentID, "approval_id": insertedApprovalID})
		b2, _ := json.Marshal(map[string]interface{}{"incident_id": req.IncidentID, "approval_id": insertedApprovalID, "decision": "APPROVED", "operator_id": currentUser})
		_ = h.natsConn.Publish("hitl.mitigation.approved", b1)
		_ = h.natsConn.Publish("approval.decision", b2)
	}

	websocket.BroadcastWSEvent("incident.status_changed", map[string]interface{}{
		"incident_id":     req.IncidentID,
		"approval_id":     insertedApprovalID,
		"status":          "IN_PROGRESS",
		"approval_status": "APPROVED",
	})
	websocket.BroadcastWSEvent("timeline_update", map[string]interface{}{
		"incident_id":     req.IncidentID,
		"approval_id":     insertedApprovalID,
		"event_type":      "DIRECT_APPROVE",
		"status":          "IN_PROGRESS",
		"approval_status": "APPROVED",
	})

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "incident_status": "IN_PROGRESS", "message": fmt.Sprintf("Incident #%d approved and queued for execution & verification", req.IncidentID)})
}

func (h *Handler) DirectRejectTimeline(c *gin.Context) {
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database connection unavailable"})
		return
	}
	var req struct {
		IncidentID        uint   `json:"incident_id"`
		ApprovalID        uint   `json:"approval_id"`
		Reason            string `json:"reason"`
		EvidenceMissing   bool   `json:"evidence_missing"`
		AlternativeChosen string `json:"alternative_chosen"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid payload"})
		return
	}
	if req.Reason == "" {
		req.Reason = "Rejected by Operator from Execution Timeline"
	}

	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	if currentUser == "" {
		currentUser = "authenticated_operator"
	}
	roleVal, _ := c.Get("role")
	currentRole, _ := roleVal.(string)
	if currentRole == "" {
		currentRole = "operator"
	}

	err := h.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		if err := tx.Exec("UPDATE approval_queue SET status = 'REJECTED' WHERE incident_id = ? OR id = ?", req.IncidentID, req.ApprovalID).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', '\"REJECTED\"'::jsonb) WHERE incident_id = ?", req.IncidentID).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE fleet_incidents SET status = 'REJECTED' WHERE incident_id = ?", req.IncidentID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
			INSERT INTO incident_states (incident_id, status, flag, last_updated)
			VALUES (?, 'REJECTED', COALESCE((SELECT flag FROM incidents WHERE incident_id = ?), 'DIRECT_REJECT'), ?)
			ON CONFLICT (incident_id) DO UPDATE
			SET status = 'REJECTED', last_updated = EXCLUDED.last_updated
		`, req.IncidentID, req.IncidentID, now).Error; err != nil {
			return err
		}

		if err := tx.Exec(`
			INSERT INTO ai_approval_logs (incident_id, approved_by, approved_role, approval_status, action_name, approved_at)
			VALUES (?, ?, ?, 'REJECTED', 'DIRECT_REJECT', NOW())
		`, req.IncidentID, currentUser, currentRole).Error; err != nil {
			return err
		}

		if err := tx.Exec(`
			INSERT INTO rollback_logs (incident_id, original_action, rollback_command, trigger_reason, state_machine, created_at)
			VALUES (?, 'MITIGATION_EXECUTION', 'TRIGGER_SAFETY_ROLLBACK', ?, 'REJECTED', NOW())
		`, req.IncidentID, req.Reason).Error; err != nil {
			return err
		}

		payloadBytes, _ := json.Marshal(map[string]interface{}{
			"incident_id":      req.IncidentID,
			"approval_id":      req.ApprovalID,
			"action":           "DIRECT_REJECT",
			"reason":           req.Reason,
			"evidence_missing": req.EvidenceMissing,
			"actor":            currentUser,
			"role":             currentRole,
			"timestamp":        now.Format(time.RFC3339),
		})
		auditPayload := string(payloadBytes)
		if err := tx.Exec("INSERT INTO immutable_audit_log (action_type, actor, target, payload, hash_signature) VALUES (?, ?, ?, ?::jsonb, ?)",
			"DIRECT_REJECT", currentUser, fmt.Sprintf("Incident %d", req.IncidentID), auditPayload, "TIMELINE_DIRECT_REJECT_HMAC").Error; err != nil {
			return err
		}

		if err := tx.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, 'DIRECT_REJECT', ?::jsonb)",
			fmt.Sprintf("%d", req.IncidentID), auditPayload).Error; err != nil {
			return err
		}

		// -- START RLOF (Human-Validated Learning Pipeline - NEGATIVE FEEDBACK) --
		var pm struct {
			RootCause string
			Flag      string
		}
		tx.Raw(`
			SELECT p.root_cause, COALESCE(i.flag, 'UNKNOWN') as flag
			FROM incident_post_mortems p
			JOIN incidents i ON p.incident_id = i.incident_id
			WHERE p.incident_id = ? LIMIT 1
		`, req.IncidentID).Scan(&pm)

		if pm.RootCause != "" {
			tx.Exec(`
				UPDATE validated_knowledge_base 
				SET fail_count = fail_count + 1, 
				    success_rate = (success_count::float / (success_count + fail_count + 1)) * 100,
				    last_validated_by = 'NOC_Operator',
				    updated_at = NOW()
				WHERE issue_type = ? AND root_cause = ?
			`, pm.Flag, pm.RootCause)
		}
		// -- END RLOF --

		return nil
	})

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:incidents")
		keys, _ := h.rdb.Keys(c.Request.Context(), "exec_timeline:*").Result()
		if len(keys) > 0 {
			h.rdb.Del(c.Request.Context(), keys...)
		}
	}

	if h.natsConn != nil {
		b, _ := json.Marshal(map[string]interface{}{"incident_id": req.IncidentID, "reason": req.Reason})
		_ = h.natsConn.Publish("hitl.mitigation.rejected", b)
	}

	websocket.BroadcastWSEvent("incident.rejected", map[string]interface{}{
		"incident_id": req.IncidentID,
		"approval_id": req.ApprovalID,
		"status":      "REJECTED",
		"reason":      req.Reason,
	})
	websocket.BroadcastWSEvent("timeline_update", map[string]interface{}{
		"incident_id": req.IncidentID,
		"approval_id": req.ApprovalID,
		"event_type":  "DIRECT_REJECT",
		"status":      "REJECTED",
	})

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "message": fmt.Sprintf("Incident #%d action rejected", req.IncidentID)})
}
