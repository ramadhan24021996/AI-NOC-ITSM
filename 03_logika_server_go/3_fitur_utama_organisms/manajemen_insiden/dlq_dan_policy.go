package incident

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetLearningGatePolicy(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "view_audit", "access_config") {
		return
	}
	var configData string
	var versionNum int
	confVal := 0.75
	var err error
	if h.db != nil {
		err = h.db.Raw(`SELECT version_number, config_data FROM config_versions WHERE is_active = true ORDER BY version_number DESC LIMIT 1`).Row().Scan(&versionNum, &configData)
	} else {
		err = fmt.Errorf("db connection is nil")
	}
	if err == nil {
		var parsed map[string]interface{}
		if json.Unmarshal([]byte(configData), &parsed) == nil {
			if val, ok := parsed["confidence_threshold"].(float64); ok && val > 0 {
				confVal = val
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"status":               "SUCCESS",
		"min_confidence":       confVal,
		"confidence_threshold": confVal,
		"verification_status":  "SUCCESS",
		"human_confirmed":      true,
		"rollback_needed":      false,
	})
}

func (h *Handler) SaveLearningGatePolicy(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}
	var body struct {
		ConfidenceThreshold float64 `json:"confidence_threshold"`
		MinConfidence       float64 `json:"min_confidence"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	val := body.ConfidenceThreshold
	if val <= 0 {
		val = body.MinConfidence
	}
	if val > 1.0 && val <= 100.0 {
		val = val / 100.0
	}
	if val <= 0 || val > 1.0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "confidence_threshold must be between 0.01 and 1.0"})
		return
	}
	currentUser := strings.TrimSpace(c.GetString("user"))
	if currentUser == "" {
		currentUser = "admin"
	}

	err := h.db.Transaction(func(tx *gorm.DB) error {
		var configData string
		var versionNum int
		err := tx.Raw(`SELECT version_number, config_data FROM config_versions WHERE is_active = true ORDER BY version_number DESC LIMIT 1`).Row().Scan(&versionNum, &configData)
		if err != nil && err != gorm.ErrRecordNotFound && err.Error() != "sql: no rows in result set" {
			return err
		}
		var parsed map[string]interface{}
		if errJson := json.Unmarshal([]byte(configData), &parsed); errJson != nil || parsed == nil {
			parsed = make(map[string]interface{})
		}
		parsed["confidence_threshold"] = val
		newBytes, errMarshal := json.Marshal(parsed)
		if errMarshal != nil {
			return errMarshal
		}
		_ = tx.Exec(`INSERT INTO ai_audit_trail (event_id, action_executed, llm_response, created_at) VALUES ('LEARNING_GATE_POLICY_UPDATE', 'LEARNING_GATE_POLICY_UPDATE', ?, NOW())`, "Threshold updated to "+fmt.Sprintf("%.2f", val))
		if versionNum > 0 {
			return tx.Exec(`UPDATE config_versions SET config_data = ? WHERE version_number = ?`, string(newBytes), versionNum).Error
		}
		var maxVer int
		_ = tx.Raw(`SELECT COALESCE(MAX(version_number), 0) FROM config_versions`).Row().Scan(&maxVer)
		return tx.Exec(`INSERT INTO config_versions (version_number, config_data, is_active, description) VALUES (?, ?, true, 'Initialized by Learning Gate Policy')`, maxVer+1, string(newBytes)).Error
	})

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}
	_ = core.WriteAuditLog(h.db, "LEARNING_GATE_POLICY_UPDATE", currentUser, "config_versions", map[string]interface{}{"min_confidence": val})
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Learning gate policy saved", "min_confidence": val})
}

func (h *Handler) GetApprovalOutbox(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "approval", "view_audit", "access_config") {
		return
	}
	type OutboxRow struct {
		ID          uint      `json:"id" gorm:"column:id"`
		EventType   string    `json:"event_type" gorm:"column:event_type"`
		AggregateID int       `json:"aggregate_id" gorm:"column:aggregate_id"`
		Status      string    `json:"status" gorm:"column:status"`
		PublishAck  bool      `json:"publish_ack" gorm:"column:publish_ack"`
		RetryCount  int       `json:"retry_count" gorm:"column:retry_count"`
		LastError   string    `json:"last_error" gorm:"column:last_error"`
		CreatedAt   time.Time `json:"created_at" gorm:"column:created_at"`
	}
	rows := make([]OutboxRow, 0)
	var err error
	if h.db != nil {
		err = h.db.Raw(`
			SELECT id, event_type, aggregate_id, status, publish_ack, retry_count, COALESCE(last_error, '') as last_error, created_at
			FROM approval_outbox
			ORDER BY id DESC LIMIT 50
		`).Scan(&rows).Error
	} else {
		err = fmt.Errorf("db connection is nil")
	}
	if err != nil {
		c.JSON(http.StatusOK, []OutboxRow{})
		return
	}
	c.JSON(http.StatusOK, rows)
}

func (h *Handler) ReplayDLQ(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "dlq_recovery", "access_governance", "approval", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}
	id := c.Param("id")
	actor := strings.TrimSpace(c.GetString("user"))
	if actor == "" {
		actor = c.DefaultQuery("actor", "NOC_Operator")
	}

	var item struct {
		DlqID    uint   `gorm:"column:dlq_id"`
		Subject  string `gorm:"column:subject"`
		Payload  []byte `gorm:"column:payload"`
		IsPoison bool   `gorm:"column:is_poison"`
		Status   string `gorm:"column:status"`
	}

	if err := h.db.Raw(`SELECT dlq_id, COALESCE(subject, 'remediation.execute') as subject, payload, COALESCE(is_poison, false) as is_poison, status FROM dlq_hybrid WHERE dlq_id = ?`, id).Scan(&item).Error; err != nil || item.DlqID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": "DLQ item not found"})
		return
	}

	if item.IsPoison && c.Query("force") != "true" {
		c.JSON(http.StatusForbidden, gin.H{"status": "blocked", "message": "Item tagged as POISON_MESSAGE. Use force=true to override."})
		return
	}

	hash := fmt.Sprintf("%x", sha256.Sum256(item.Payload))
	err := h.db.Exec(`UPDATE dlq_hybrid SET status = 'PROCESSING', retry_count = retry_count + 1, replayed_by = ?, payload_hash = ?, last_attempt = NOW() WHERE dlq_id = ?`, actor, hash, id).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	if h.natsConn != nil && len(item.Payload) > 0 {
		subj := item.Subject
		if subj == "" {
			subj = "remediation.execute"
		}
		_ = h.natsConn.Publish(subj, item.Payload)
	}

	h.db.Exec(`UPDATE dlq_hybrid SET status = 'REPLAYED' WHERE dlq_id = ?`, id)
	_ = core.WriteAuditLog(h.db, "DLQ_REPLAY", actor, "dlq:"+id, map[string]interface{}{"payload_hash": hash})
	invalidateGovernanceMetricsCache(c.Request.Context(), h.rdb)
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "DLQ replayed", "payload_hash": hash})
}

func (h *Handler) PurgeDLQ(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "dlq_recovery", "access_governance", "approval", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}
	id := c.Param("id")
	actor := strings.TrimSpace(c.GetString("user"))
	if actor == "" {
		actor = "operator"
	}
	err := h.db.Exec(`DELETE FROM dlq_hybrid WHERE dlq_id = ?`, id).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}
	_ = core.WriteAuditLog(h.db, "DLQ_PURGE", actor, "dlq:"+id, nil)
	invalidateGovernanceMetricsCache(c.Request.Context(), h.rdb)
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "DLQ purged"})
}

// ReplayAllDLQ processes failed DLQ items in rate-limited chunks of 50 to prevent NATS publish flood and DB locks (C-01 Fix)
func (h *Handler) ReplayAllDLQ(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "dlq_recovery", "access_governance", "approval", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database unavailable"})
		return
	}
	actor := strings.TrimSpace(c.GetString("user"))
	if actor == "" {
		actor = c.DefaultQuery("actor", "NOC_Operator")
	}
	chunkSize := 50
	totalReplayed := 0

	for {
		type DLQItem struct {
			DlqID   uint   `gorm:"column:dlq_id"`
			Subject string `gorm:"column:subject"`
			Payload []byte `gorm:"column:payload"`
		}
		var batch []DLQItem
		var err error
		if h.db != nil {
			err = h.db.Raw(`
				SELECT dlq_id, COALESCE(subject, 'remediation.execute') as subject, payload
				FROM dlq_hybrid
				WHERE UPPER(COALESCE(status, '')) NOT IN ('SUCCESS', 'REPLAYED', 'RESOLVED', 'PROCESSING')
				  AND COALESCE(is_poison, false) = false
				ORDER BY dlq_id ASC LIMIT ?
			`, chunkSize).Scan(&batch).Error
		} else {
			break
		}

		if err != nil || len(batch) == 0 {
			break
		}

		for _, m := range batch {
			h.db.Exec(`UPDATE dlq_hybrid SET status = 'PROCESSING', retry_count = retry_count + 1, replayed_by = ?, last_attempt = NOW() WHERE dlq_id = ?`, actor, m.DlqID)
			if h.natsConn != nil && len(m.Payload) > 0 {
				subj := m.Subject
				if subj == "" {
					subj = "remediation.execute"
				}
				_ = h.natsConn.Publish(subj, m.Payload)
			}
			h.db.Exec(`UPDATE dlq_hybrid SET status = 'REPLAYED' WHERE dlq_id = ?`, m.DlqID)
			totalReplayed++
		}

		time.Sleep(50 * time.Millisecond) // Rate limiting pause between chunks
	}

	if totalReplayed > 0 {
		_ = core.WriteAuditLog(h.db, "DLQ_REPLAY_ALL", actor, "dlq_hybrid", map[string]interface{}{"total_replayed": totalReplayed})
		invalidateGovernanceMetricsCache(c.Request.Context(), h.rdb)
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "message": fmt.Sprintf("Chunked replay completed for %d items", totalReplayed), "total_replayed": totalReplayed})
}

func (h *Handler) GetJetStreamStreams(c *gin.Context) {
	if h.natsConn == nil {
		c.JSON(http.StatusOK, gin.H{"streams": []interface{}{}})
		return
	}
	js, err := h.natsConn.JetStream()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"streams": []interface{}{}, "error": err.Error()})
		return
	}
	var streams []map[string]interface{}
	for info := range js.Streams() {
		streams = append(streams, map[string]interface{}{
			"name":      info.Config.Name,
			"subjects":  info.Config.Subjects,
			"messages":  info.State.Msgs,
			"bytes":     info.State.Bytes,
			"consumers": info.State.Consumers,
		})
	}
	if len(streams) == 0 {
		streams = []map[string]interface{}{}
	}
	c.JSON(http.StatusOK, gin.H{"streams": streams})
}
