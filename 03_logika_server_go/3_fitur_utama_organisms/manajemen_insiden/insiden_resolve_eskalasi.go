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

func (h *Handler) ResolveIncident(c *gin.Context) {
	var req struct {
		IncidentID uint `json:"incident_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid JSON payload"})
		return
	}

	operator := c.GetString("username")
	if operator == "" {
		operator = "NOC_Operator"
	}

	var exists bool
	h.db.Raw("SELECT EXISTS(SELECT 1 FROM incidents WHERE incident_id = ?)", req.IncidentID).Scan(&exists)

	if !exists {
		var fleetInc core.FleetIncident
		targetStatus := StateResolved
		transitionReason := "ALLOWED"

		err := h.db.Transaction(func(tx *gorm.DB) error {
			_ = tx.Where("incident_id = ?", req.IncidentID).First(&fleetInc)
			currentStatus := fleetInc.Status
			if currentStatus == "" {
				currentStatus = StateOpen
			}

			if allowed, reason := GuardTransition(tx, req.IncidentID, currentStatus, StateResolved); !allowed {
				// Rule #6: If dual-evidence is not yet verified, lock in PENDING_VERIFICATION
				targetStatus = StatePendingVerification
				transitionReason = reason
			}

			updates := map[string]interface{}{
				"status": targetStatus,
			}
			if targetStatus == StateResolved {
				now := time.Now()
				updates["resolved_at"] = &now
			}

			if err := tx.Model(&core.FleetIncident{}).Where("incident_id = ?", req.IncidentID).Updates(updates).Error; err != nil {
				return err
			}

			evPayload, _ := json.Marshal(map[string]interface{}{
				"actor":   operator,
				"details": "manual resolution request from dashboard (fleet)",
				"status":  targetStatus,
				"reason":  transitionReason,
			})
			if err := tx.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, ?, ?)",
				fmt.Sprintf("%d", req.IncidentID), targetStatus, string(evPayload)).Error; err != nil {
				return err
			}

			devName := "Unknown"
			if fleetInc.PCName != nil {
				devName = *fleetInc.PCName
			}
			auditPayload := map[string]interface{}{
				"incident_id": req.IncidentID,
				"status":      targetStatus,
				"device_name": devName,
				"reason":      transitionReason,
			}
			auditBytes, _ := json.Marshal(auditPayload)
			if err := tx.Exec("INSERT INTO immutable_audit_log (action_type, actor, target, payload, hash_signature) VALUES (?, ?, ?, ?, ?)",
				"INCIDENT_RESOLVE", operator, fmt.Sprintf("Incident %d", req.IncidentID), string(auditBytes), "MANUAL_RESOLVE_HMAC").Error; err != nil {
				return err
			}

			return nil
		})

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
			return
		}

		devName := "Unknown"
		if fleetInc.PCName != nil {
			devName = *fleetInc.PCName
		}
		websocket.BroadcastWSEvent("incident.status_changed", map[string]interface{}{
			"incident_id": req.IncidentID,
			"device_name": devName,
			"status":      targetStatus,
		})

		if h.rdb != nil {
			h.rdb.Del(c.Request.Context(), "cache:incidents")
		}

		if targetStatus == StatePendingVerification {
			c.JSON(http.StatusAccepted, gin.H{
				"status":  "PENDING_VERIFICATION",
				"message": "Execution evidence dicatat. Menunggu post-remediation telemetry verification sesuai Rule #6.",
				"reason":  transitionReason,
			})
			return
		}

		// Phase 3 Self-Learning: Auto-ingest Rule #6 verified Post-Mortem into knowledge_vectors + JARVIS EpisodicMemory
		go AutoIngestVerifiedPostMortem(h.db, h.natsConn, req.IncidentID, operator, "")

		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "message": "Incident resolved successfully"})
		return
	}

	var incidentInfo struct {
		DeviceName string `gorm:"column:device_name"`
		Flag       string `gorm:"column:flag"`
	}
	h.db.Table("incidents").Where("incident_id = ?", req.IncidentID).Select("device_name, flag").Scan(&incidentInfo)
	if incidentInfo.DeviceName == "" {
		incidentInfo.DeviceName = "Unknown"
	}
	if incidentInfo.Flag == "" {
		incidentInfo.Flag = "UNKNOWN"
	}

	targetStatus := StateResolved
	transitionReason := "ALLOWED"

	err := h.db.Transaction(func(tx *gorm.DB) error {
		var currentStatus string
		tx.Table("fleet_incidents").Where("incident_id = ?", req.IncidentID).Pluck("status", &currentStatus)
		if currentStatus == "" {
			currentStatus = StateOpen
		}
		if allowed, reason := GuardTransition(tx, req.IncidentID, currentStatus, StateResolved); !allowed {
			if strings.Contains(reason, "RULE_6_VIOLATION") {
				targetStatus = StatePendingVerification
				transitionReason = reason
			} else {
				_ = tx.Exec(`INSERT INTO incident_states (incident_id, from_state, to_state, result, reason, actor, flag, created_at) VALUES (?, ?, ?, 'REJECTED', ?, ?, 'REJECTED', NOW())`,
					req.IncidentID, currentStatus, StateResolved, reason, operator).Error
				return fmt.Errorf("STATE_MACHINE_REJECTED: %s -> RESOLVED: %s", currentStatus, reason)
			}
		}

		if err := tx.Model(&core.FleetIncident{}).Where("incident_id = ?", req.IncidentID).Update("status", targetStatus).Error; err != nil {
			return err
		}

		if err := tx.Exec("UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', to_jsonb(?::text)) WHERE incident_id = ?", targetStatus, req.IncidentID).Error; err != nil {
			return err
		}

		if err := tx.Exec(`
			INSERT INTO incident_states (incident_id, device_name, flag, status, resolved_at, last_updated)
			VALUES (?, ?, ?, ?, CASE WHEN ? = 'RESOLVED' THEN CURRENT_TIMESTAMP ELSE NULL END, CURRENT_TIMESTAMP)
			ON CONFLICT (incident_id) DO UPDATE
			SET status = EXCLUDED.status, resolved_at = EXCLUDED.resolved_at, last_updated = CURRENT_TIMESTAMP
		`, req.IncidentID, incidentInfo.DeviceName, incidentInfo.Flag, targetStatus, targetStatus).Error; err != nil {
			return err
		}

		auditPayload := map[string]interface{}{
			"incident_id": req.IncidentID,
			"status":      targetStatus,
			"device_name": incidentInfo.DeviceName,
			"reason":      transitionReason,
		}
		auditBytes, _ := json.Marshal(auditPayload)
		if err := tx.Exec("INSERT INTO immutable_audit_log (action_type, actor, target, payload, hash_signature) VALUES (?, ?, ?, ?, ?)",
			"INCIDENT_RESOLVE", operator, fmt.Sprintf("Incident %d", req.IncidentID), string(auditBytes), "MANUAL_RESOLVE_HMAC").Error; err != nil {
			return err
		}

		evPayload, _ := json.Marshal(map[string]interface{}{
			"actor":   operator,
			"details": "manual resolution request from dashboard",
			"status":  targetStatus,
			"reason":  transitionReason,
		})
		if err := tx.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, ?, ?)",
			fmt.Sprintf("%d", req.IncidentID), targetStatus, string(evPayload)).Error; err != nil {
			return err
		}

		if targetStatus == StateResolved {
			if err := tx.Exec("INSERT INTO approval_outbox (event_type, aggregate_id, payload, status, created_at) VALUES (?, ?, ?, 'PENDING', NOW())",
				"incident.resolved", req.IncidentID, string(auditBytes)).Error; err != nil {
				return err
			}
		}

		return nil
	})

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	websocket.BroadcastWSEvent("incident.status_changed", map[string]interface{}{
		"incident_id": req.IncidentID,
		"device_name": incidentInfo.DeviceName,
		"status":      targetStatus,
	})

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:incidents")
	}

	if targetStatus == StatePendingVerification {
		c.JSON(http.StatusAccepted, gin.H{
			"status":  "PENDING_VERIFICATION",
			"message": "Execution evidence dicatat. Menunggu post-remediation telemetry verification sesuai Rule #6.",
			"reason":  transitionReason,
		})
		return
	}

	// Phase 3 Self-Learning: Auto-ingest Rule #6 verified Post-Mortem into knowledge_vectors + JARVIS EpisodicMemory
	go AutoIngestVerifiedPostMortem(h.db, h.natsConn, req.IncidentID, operator, "")

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "message": "Incident resolved successfully"})
}

func (h *Handler) EscalateIncident(c *gin.Context) {
	var req struct {
		IncidentID uint `json:"incident_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid JSON payload"})
		return
	}

	var exists bool
	h.db.Raw("SELECT EXISTS(SELECT 1 FROM incidents WHERE incident_id = ?)", req.IncidentID).Scan(&exists)

	if !exists {
		err := h.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&core.FleetIncident{}).Where("incident_id = ?", req.IncidentID).Update("status", "ESCALATED").Error; err != nil {
				return err
			}
			if err := tx.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, 'ESCALATED', ?)",
				fmt.Sprintf("%d", req.IncidentID), `{"actor": "NOC_Operator", "details": "manual escalation from dashboard (fleet)"}`).Error; err != nil {
				return err
			}
			return nil
		})

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
			return
		}

		if h.rdb != nil {
			h.rdb.Del(c.Request.Context(), "cache:incidents")
		}

		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "message": "Incident escalated successfully"})
		return
	}

	var incidentInfo struct {
		DeviceName string `gorm:"column:device_name"`
		Flag       string `gorm:"column:flag"`
	}
	h.db.Table("incidents").Where("incident_id = ?", req.IncidentID).Select("device_name, flag").Scan(&incidentInfo)
	if incidentInfo.DeviceName == "" {
		incidentInfo.DeviceName = "Unknown"
	}
	if incidentInfo.Flag == "" {
		incidentInfo.Flag = "UNKNOWN"
	}

	_ = h.db.Model(&core.FleetIncident{}).Where("incident_id = ?", req.IncidentID).Update("status", "ESCALATED")
	_ = h.db.Exec("UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', '\"ESCALATED\"'::jsonb) WHERE incident_id = ?", req.IncidentID)
	_ = h.db.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, 'ESCALATED', ?)",
		fmt.Sprintf("%d", req.IncidentID), `{"actor": "NOC_Operator", "details": "manual escalation from dashboard"}`)

	err := h.db.Exec(`
		INSERT INTO incident_states (incident_id, device_name, flag, status, last_updated)
		VALUES (?, ?, ?, 'ESCALATED', CURRENT_TIMESTAMP)
		ON CONFLICT (incident_id) DO UPDATE
		SET status = 'ESCALATED', last_updated = CURRENT_TIMESTAMP
	`, req.IncidentID, incidentInfo.DeviceName, incidentInfo.Flag).Error

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:incidents")
	}

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "message": "Incident escalated successfully"})
}
