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

func (h *Handler) RejectMitigation(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "approval", "policy_override", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}

	var body struct {
		ID                uint   `json:"id"`
		Version           int    `json:"version"`
		WhyRejected       string `json:"why_rejected"`
		EvidenceMissing   bool   `json:"evidence_missing"`
		AlternativeChosen string `json:"alternative_chosen"`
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

	var rejectedIncidentID int
	var rejectedAction string
	var insertedRejectLogID uint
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
		rejectedIncidentID = aq.IncidentID
		rejectedAction = aq.ActionName

		var incID *int
		if aq.IncidentID > 0 {
			var count int64
			tx.Raw(`SELECT COUNT(1) FROM incidents WHERE incident_id = ?`, aq.IncidentID).Scan(&count)
			_ = tx.Exec("UPDATE fleet_incidents SET status = 'ESCALATED' WHERE incident_id = ?", aq.IncidentID).Error
			if count > 0 {
				incID = &aq.IncidentID
				// Escalate to manual intervention upon HITL rejection (never falsely RESOLVED)
				if err := tx.Exec("UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', '\"ESCALATED\"'::jsonb) WHERE incident_id = ?", aq.IncidentID).Error; err != nil {
					return err
				}
				if err := tx.Exec(`
					INSERT INTO incident_states (incident_id, status, flag, last_updated)
					VALUES (?, 'ESCALATED', COALESCE((SELECT flag FROM incidents WHERE incident_id = ?), 'HITL_REJECTED'), NOW())
					ON CONFLICT (incident_id) DO UPDATE
					SET status = 'ESCALATED', last_updated = NOW()
				`, aq.IncidentID, aq.IncidentID).Error; err != nil {
					return err
				}
			}
		}

		reasonText := strings.TrimSpace(body.WhyRejected)
		if reasonText == "" {
			reasonText = "Operator rejected automated mitigation"
		}
		altText := strings.TrimSpace(body.AlternativeChosen)
		comments := fmt.Sprintf("Rejected: %s. Alternative: %s", reasonText, altText)
		if err := tx.Raw(`
			INSERT INTO ai_approval_logs (incident_id, approved_by, approved_role, approval_status, action_name, approved_at)
			VALUES (?, ?, ?, 'REJECTED', ?, NOW())
			RETURNING id
		`, incID, currentUser, currentRole, fmt.Sprintf("%s (%s)", aq.ActionName, comments)).Scan(&insertedRejectLogID).Error; err != nil {
			return err
		}
		if insertedRejectLogID == 0 {
			insertedRejectLogID = body.ID
		}

		if err := tx.Exec(`DELETE FROM approval_queue WHERE id = ?`, body.ID).Error; err != nil {
			return err
		}

		payloadJSON, errMarshal := json.Marshal(map[string]interface{}{
			"approval_id":        insertedRejectLogID,
			"incident_id":        aq.IncidentID,
			"action_name":        aq.ActionName,
			"decision":           "REJECTED",
			"operator_id":        currentUser,
			"status":             "REJECTED",
			"why_rejected":       reasonText,
			"alternative_chosen": altText,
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

	_ = core.WriteAuditLog(h.db, "HITL_REJECT", currentUser, fmt.Sprintf("approval:%d/inc:%d", insertedRejectLogID, rejectedIncidentID), map[string]interface{}{
		"approval_id":  insertedRejectLogID,
		"incident_id":  rejectedIncidentID,
		"action_name":  rejectedAction,
		"why_rejected": body.WhyRejected,
		"role":         currentRole,
	})

	if h.natsConn != nil {
		msg1, _ := json.Marshal(map[string]interface{}{
			"incident_id": rejectedIncidentID,
			"approval_id": insertedRejectLogID,
		})
		msg2, _ := json.Marshal(map[string]interface{}{
			"incident_id":  rejectedIncidentID,
			"approval_id":  insertedRejectLogID,
			"decision":     "REJECTED",
			"operator_id":  currentUser,
			"why_rejected": body.WhyRejected,
		})
		_ = h.natsConn.Publish("hitl.mitigation.rejected", msg1)
		if pubErr := h.natsConn.Publish("approval.decision", msg2); pubErr == nil && outboxID > 0 {
			_ = h.db.Exec(`UPDATE approval_outbox SET status = 'SENT', publish_ack = TRUE, sent_at = NOW() WHERE id = ?`, outboxID).Error
		} else if pubErr != nil && outboxID > 0 {
			_ = h.db.Exec(`UPDATE approval_outbox SET status = 'PENDING', retry_count = retry_count + 1, last_error = ? WHERE id = ?`, pubErr.Error(), outboxID).Error
		}
	}

	invalidateGovernanceMetricsCache(c.Request.Context(), h.rdb)
	websocket.BroadcastWSEvent("approval_queue_updated", map[string]interface{}{
		"action":      "REJECTED",
		"approval_id": body.ID,
		"incident_id": rejectedIncidentID,
		"actor":       currentUser,
	})

	c.JSON(http.StatusOK, gin.H{
		"status":          "success",
		"approval_id":     insertedRejectLogID,
		"incident_id":     rejectedIncidentID,
		"incident_status": "ESCALATED",
		"message":         "Mitigation rejected and incident escalated for manual review",
	})
}

func (h *Handler) GetVerificationQueue(c *gin.Context) {
	type VerificationRow struct {
		ID                 uint      `json:"id" gorm:"column:id"`
		IncidentID         int       `json:"incident_id" gorm:"column:incident_id"`
		VerificationStatus string    `json:"verification_status" gorm:"column:verification_status"`
		ServiceAlive       bool      `json:"service_alive" gorm:"column:service_alive"`
		PortOpen           bool      `json:"port_open" gorm:"column:port_open"`
		CPUNormalized      bool      `json:"cpu_normalized" gorm:"column:cpu_normalized"`
		MemoryNormalized   bool      `json:"memory_normalized" gorm:"column:memory_normalized"`
		LogsClean          bool      `json:"logs_clean" gorm:"column:logs_clean"`
		RollbackNeeded     bool      `json:"rollback_needed" gorm:"column:rollback_needed"`
		ResponseLatencyMs  int       `json:"response_latency_ms" gorm:"column:response_latency_ms"`
		CreatedAt          time.Time `json:"created_at" gorm:"column:created_at"`
	}
	var rows []VerificationRow
	var err error
	if h.db != nil {
		err = h.db.Raw(`
			SELECT id, incident_id, verification_status, service_alive, port_open, cpu_normalized, memory_normalized, logs_clean, rollback_needed, response_latency_ms, created_at
			FROM verification_logs
			ORDER BY id DESC LIMIT 50
		`).Scan(&rows).Error
	} else {
		err = fmt.Errorf("db connection is nil")
	}
	if err != nil {
		c.JSON(http.StatusOK, []VerificationRow{})
		return
	}
	c.JSON(http.StatusOK, rows)
}
