package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetApprovalQueue(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "approval", "view_audit", "access_config") {
		return
	}
	type ApprovalRow struct {
		ID         uint      `json:"id" gorm:"column:id"`
		IncidentID int       `json:"incident_id" gorm:"column:incident_id"`
		ActionName string    `json:"action_name" gorm:"column:action_name"`
		RiskLevel  string    `json:"risk_level" gorm:"column:risk_level"`
		Status     string    `json:"status" gorm:"column:status"`
		Version    int       `json:"version" gorm:"column:version"`
		CreatedAt  time.Time `json:"created_at" gorm:"column:created_at"`
	}
	rows := make([]ApprovalRow, 0)
	var err error
	if h.db != nil {
		err = h.db.Raw(`
			SELECT id, incident_id, action_name, risk_level, status, version, created_at
			FROM approval_queue
			WHERE status = 'PENDING'
			ORDER BY id DESC
		`).Scan(&rows).Error
	} else {
		err = fmt.Errorf("db connection is nil")
	}
	if err != nil {
		c.JSON(http.StatusOK, []ApprovalRow{})
		return
	}
	c.JSON(http.StatusOK, rows)
}

func (h *Handler) ApproveMitigation(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "approval", "policy_override", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}

	var body struct {
		ID      uint `json:"id"`
		Version int  `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	if body.ID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Approval id is required"})
		return
	}

	currentUser := strings.TrimSpace(c.GetString("user"))
	if currentUser == "" {
		currentUser = strings.TrimSpace(c.GetString("username"))
	}
	if currentUser == "" {
		currentUser = "authenticated_operator"
	}
	currentRole := strings.TrimSpace(c.GetString("role"))
	if currentRole == "" {
		currentRole = "operator"
	}

	var approvedIncidentID int
	var approvedAction string
	var insertedApprovalLogID uint
	var outboxID uint
	var isConflict bool

	err := h.db.Transaction(func(tx *gorm.DB) error {
		var aq struct {
			ID         uint
			IncidentID int
			ActionName string
			Version    int
		}
		if err := tx.Raw(`SELECT id, incident_id, action_name, version FROM approval_queue WHERE id = ? AND status = 'PENDING' FOR UPDATE`, body.ID).Scan(&aq).Error; err != nil {
			return err
		}
		if aq.ID == 0 {
			isConflict = true
			return fmt.Errorf("approval request not found or already processed")
		}
		if body.Version > 0 && aq.Version != body.Version {
			isConflict = true
			return fmt.Errorf("optimistic locking failure: version mismatch (expected %d, got %d)", aq.Version, body.Version)
		}
		approvedIncidentID = aq.IncidentID
		approvedAction = aq.ActionName

		var incID *int
		if aq.IncidentID > 0 {
			var count int64
			tx.Raw(`SELECT COUNT(1) FROM incidents WHERE incident_id = ?`, aq.IncidentID).Scan(&count)
			_ = tx.Exec("UPDATE fleet_incidents SET status = 'IN_PROGRESS' WHERE incident_id = ?", aq.IncidentID).Error
			if count > 0 {
				incID = &aq.IncidentID
				// [Rule #6 Axiom] Transition incident to IN_PROGRESS upon HITL approval (never RESOLVED before execution & verification)
				if err := tx.Exec("UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', '\"IN_PROGRESS\"'::jsonb) WHERE incident_id = ?", aq.IncidentID).Error; err != nil {
					return err
				}
				if err := tx.Exec(`
					INSERT INTO incident_states (incident_id, status, flag, last_updated)
					VALUES (?, 'IN_PROGRESS', COALESCE((SELECT flag FROM incidents WHERE incident_id = ?), 'HITL_APPROVED'), NOW())
					ON CONFLICT (incident_id) DO UPDATE
					SET status = 'IN_PROGRESS', last_updated = NOW()
				`, aq.IncidentID, aq.IncidentID).Error; err != nil {
					return err
				}
			}
		}

		if err := tx.Raw(`
			INSERT INTO ai_approval_logs (incident_id, approved_by, approved_role, approval_status, action_name, approved_at)
			VALUES (?, ?, ?, 'APPROVED', ?, NOW())
			RETURNING id
		`, incID, currentUser, currentRole, aq.ActionName).Scan(&insertedApprovalLogID).Error; err != nil {
			return err
		}
		if insertedApprovalLogID == 0 {
			insertedApprovalLogID = body.ID
		}

		if err := tx.Exec(`DELETE FROM approval_queue WHERE id = ?`, body.ID).Error; err != nil {
			return err
		}

		payloadJSON, errMarshal := json.Marshal(map[string]interface{}{
			"approval_id": insertedApprovalLogID,
			"incident_id": aq.IncidentID,
			"action_name": aq.ActionName,
			"decision":    "APPROVED",
			"operator_id": currentUser,
			"status":      "APPROVED",
		})
		if errMarshal != nil {
			return errMarshal
		}

		initialOutboxStatus := "PENDING"
		if h.natsConn != nil {
			initialOutboxStatus = "PROCESSING"
		}
		if err := tx.Raw(`
			INSERT INTO approval_outbox (event_type, aggregate_id, payload, status, created_at)
			VALUES ('approval.decision', ?, ?::jsonb, ?, NOW())
			RETURNING id
		`, aq.IncidentID, string(payloadJSON), initialOutboxStatus).Scan(&outboxID).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		code := http.StatusInternalServerError
		if isConflict {
			code = http.StatusConflict
		}
		c.JSON(code, gin.H{"status": "error", "message": err.Error()})
		return
	}

	_ = core.WriteAuditLog(h.db, "HITL_APPROVE", currentUser, fmt.Sprintf("approval:%d/inc:%d", insertedApprovalLogID, approvedIncidentID), map[string]interface{}{
		"approval_id": insertedApprovalLogID,
		"incident_id": approvedIncidentID,
		"action_name": approvedAction,
		"role":        currentRole,
	})

	if h.natsConn != nil {
		msg1, _ := json.Marshal(map[string]interface{}{
			"incident_id": approvedIncidentID,
			"approval_id": insertedApprovalLogID,
		})
		msg2, _ := json.Marshal(map[string]interface{}{
			"incident_id": approvedIncidentID,
			"approval_id": insertedApprovalLogID,
			"decision":    "APPROVED",
			"operator_id": currentUser,
		})
		_ = h.natsConn.Publish("hitl.mitigation.approved", msg1)
		if pubErr := h.natsConn.Publish("approval.decision", msg2); pubErr == nil && outboxID > 0 {
			_ = h.db.Exec(`UPDATE approval_outbox SET status = 'SENT', publish_ack = TRUE, sent_at = NOW() WHERE id = ?`, outboxID).Error
		} else if pubErr != nil && outboxID > 0 {
			_ = h.db.Exec(`UPDATE approval_outbox SET status = 'PENDING', retry_count = retry_count + 1, last_error = ? WHERE id = ?`, pubErr.Error(), outboxID).Error
		}
	}

	invalidateGovernanceMetricsCache(c.Request.Context(), h.rdb)
	websocket.BroadcastWSEvent("approval_queue_updated", map[string]interface{}{
		"action":      "APPROVED",
		"approval_id": body.ID,
		"incident_id": approvedIncidentID,
		"actor":       currentUser,
	})

	c.JSON(http.StatusOK, gin.H{
		"status":          "success",
		"approval_id":     insertedApprovalLogID,
		"incident_id":     approvedIncidentID,
		"incident_status": "IN_PROGRESS",
		"message":         "Mitigation approved and dispatched for execution (Verification required per Rule #6)",
	})
}
