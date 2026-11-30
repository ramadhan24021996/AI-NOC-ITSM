package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

// VerifyOutcome handles post-execution verification (Closed-loop AIOps)
// Called by the OSI Agent after it executes the remediation script.
func (h *Handler) VerifyOutcome(c *gin.Context) {
	var req struct {
		IncidentID        uint   `json:"incident_id"`
		IsSuccessful      bool   `json:"is_successful"`
		TelemetryEvidence string `json:"telemetry_evidence"`
		VerifiedBy        string `json:"verified_by"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid payload"})
		return
	}

	finalStatus := "PENDING_VERIFICATION"
	err := h.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		hasPostEvidence := strings.TrimSpace(req.TelemetryEvidence) != ""
		status := "RESOLVED"
		if !req.IsSuccessful {
			status = "FAILED"
		} else if !hasPostEvidence {
			// [Axiom Rule #6] Cannot transition to RESOLVED without post_remediation_evidence
			status = "PENDING_VERIFICATION"
		}

		// 1. Update incident statuses
		if err := tx.Exec("UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', ?::jsonb) WHERE incident_id = ?",
			fmt.Sprintf(`"%s"`, status), req.IncidentID).Error; err != nil {
			return err
		}
		if status == "RESOLVED" {
			if err := tx.Exec("UPDATE fleet_incidents SET status = ?, resolved_at = ? WHERE incident_id = ?", status, now, req.IncidentID).Error; err != nil {
				return err
			}
			_ = tx.Exec("UPDATE autonomous_decision_records SET verification_result = 'PASSED', final_outcome = 'RESOLVED' WHERE incident_id = ?", req.IncidentID).Error
		} else {
			if err := tx.Exec("UPDATE fleet_incidents SET status = ? WHERE incident_id = ?", status, req.IncidentID).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec(`
			INSERT INTO incident_states (incident_id, status, flag, resolved_at, last_updated)
			VALUES (?, ?, COALESCE((SELECT flag FROM incidents WHERE incident_id = ?), 'VERIFY_OUTCOME'), ?, ?)
			ON CONFLICT (incident_id) DO UPDATE
			SET status = EXCLUDED.status, resolved_at = EXCLUDED.resolved_at, last_updated = EXCLUDED.last_updated
		`, req.IncidentID, status, req.IncidentID, now, now).Error; err != nil {
			return err
		}

		// 2. Audit Trail & Rule #6 Post-Remediation Evidence Binding (with causal target_asset correlation)
		var targetAsset string
		_ = tx.Raw(`SELECT COALESCE(NULLIF(device_name, ''), '') FROM incidents WHERE incident_id = ?`, req.IncidentID).Scan(&targetAsset).Error
		if targetAsset == "" {
			_ = tx.Raw(`SELECT COALESCE(NULLIF(pc_name, ''), '') FROM fleet_incidents WHERE incident_id = ?`, req.IncidentID).Scan(&targetAsset).Error
		}
		actionType := "VERIFICATION_SUCCESS"
		if !req.IsSuccessful {
			actionType = "VERIFICATION_FAILED"
		} else if !hasPostEvidence {
			actionType = "VERIFICATION_PENDING_EVIDENCE"
		}
		auditMap := map[string]interface{}{
			"incident_id":  req.IncidentID,
			"target_asset": targetAsset,
			"action":       actionType,
			"evidence":     req.TelemetryEvidence,
			"actor":        req.VerifiedBy,
			"timestamp":    now.Format(time.RFC3339),
		}
		auditBytes, _ := json.Marshal(auditMap)
		auditPayload := string(auditBytes)

		if err := tx.Exec("INSERT INTO immutable_audit_log (action_type, actor, target, payload, hash_signature) VALUES (?, ?, ?, ?::jsonb, ?)",
			actionType, req.VerifiedBy, fmt.Sprintf("Incident %d", req.IncidentID), auditPayload, "VERIFY_HMAC").Error; err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, ?, ?::jsonb)",
			fmt.Sprintf("%d", req.IncidentID), actionType, auditPayload).Error; err != nil {
			return err
		}
		if req.IsSuccessful && hasPostEvidence {
			_ = tx.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, 'POST_REMEDIATION_EVIDENCE', ?::jsonb)",
				fmt.Sprintf("%d", req.IncidentID), auditPayload).Error
		}

		// Re-verify Rule #6 dual-evidence binding (T_post >= T_exec); lock in PENDING_VERIFICATION if execution_evidence is missing
		if status == "RESOLVED" {
			if allowed, _ := GuardTransition(tx, req.IncidentID, StatePendingVerification, StateResolved); !allowed {
				status = "PENDING_VERIFICATION"
				_ = tx.Exec("UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', '\"PENDING_VERIFICATION\"'::jsonb) WHERE incident_id = ?", req.IncidentID).Error
				_ = tx.Exec("UPDATE fleet_incidents SET status = 'PENDING_VERIFICATION', resolved_at = NULL WHERE incident_id = ?", req.IncidentID).Error
				_ = tx.Exec("UPDATE incident_states SET status = 'PENDING_VERIFICATION', resolved_at = NULL, last_updated = ? WHERE incident_id = ?", now, req.IncidentID).Error
			}
		}
		finalStatus = status

		// 3. RLOF (Reinforcement Learning from Operational Feedback) - Only positive learn if post_remediation_evidence exists (Rule #6)
		var pm struct {
			RootCause  string
			Resolution string
			Flag       string
			Issue      string
		}
		tx.Raw(`
			SELECT p.root_cause, p.resolution, COALESCE(i.flag, 'UNKNOWN') as flag, COALESCE(i.issue, '') as issue
			FROM incident_post_mortems p
			JOIN incidents i ON p.incident_id = i.incident_id
			WHERE p.incident_id = ? LIMIT 1
		`, req.IncidentID).Scan(&pm)

		if pm.RootCause != "" {
			if req.IsSuccessful && hasPostEvidence {
				// POSITIVE REINFORCEMENT
				res := tx.Exec(`
					UPDATE validated_knowledge_base 
					SET success_count = success_count + 1, 
					    success_rate = ((success_count + 1)::float / (success_count + fail_count + 1)) * 100,
					    last_validated_by = ?,
						last_verified = NOW(),
					    updated_at = NOW()
					WHERE issue_type = ? AND root_cause = ?
				`, req.VerifiedBy, pm.Flag, pm.RootCause)

				if res.RowsAffected == 0 {
					issueSafe := strings.ReplaceAll(pm.Issue, "\"", "\\\"")
					resSafe := strings.ReplaceAll(pm.Resolution, "\"", "\\\"")
					tx.Exec(`
						INSERT INTO validated_knowledge_base 
						(issue_type, symptoms, root_cause, evidence, remediation_steps, verification, success_count, fail_count, success_rate, last_validated_by, last_verified, created_at, updated_at)
						VALUES (?, ?::jsonb, ?, '[]'::jsonb, ?::jsonb, ?::jsonb, 1, 0, 100.0, ?, NOW(), NOW(), NOW())
					`, pm.Flag, fmt.Sprintf(`["%s"]`, issueSafe), pm.RootCause, fmt.Sprintf(`["%s"]`, resSafe),
						fmt.Sprintf(`{"evidence": "%s"}`, req.TelemetryEvidence), req.VerifiedBy)
				}
			} else {
				// NEGATIVE REINFORCEMENT
				tx.Exec(`
					UPDATE validated_knowledge_base 
					SET fail_count = fail_count + 1, 
					    success_rate = (success_count::float / (success_count + fail_count + 1)) * 100,
					    last_validated_by = ?,
					    updated_at = NOW()
					WHERE issue_type = ? AND root_cause = ?
				`, req.VerifiedBy, pm.Flag, pm.RootCause)
			}
		}
		return nil
	})

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	if h.natsConn != nil {
		event := "incident.verified.success"
		if !req.IsSuccessful {
			event = "incident.verified.failed"
		}
		_ = h.natsConn.Publish(event, fmt.Appendf(nil, `{"incident_id":%d}`, req.IncidentID))
	}

	if finalStatus == "RESOLVED" {
		// Phase 3 Self-Learning: Auto-ingest Rule #6 verified Post-Mortem into knowledge_vectors + JARVIS EpisodicMemory
		go AutoIngestVerifiedPostMortem(h.db, h.natsConn, req.IncidentID, req.VerifiedBy, req.TelemetryEvidence)
	}

	c.JSON(http.StatusOK, gin.H{
		"status":       "SUCCESS",
		"final_status": finalStatus,
		"message":      "Outcome verified and RLOF updated",
	})
}
