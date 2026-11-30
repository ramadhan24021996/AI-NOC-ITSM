//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/nats-io/nats.go"
	"log"
	"sync"
	"time"
)

// AgentRemediationSubscriber listens for HITL-approved remediation commands over NATS (< 10ms)
type AgentRemediationSubscriber struct {
	mu          sync.Mutex
	nc          *nats.Conn
	sub         *nats.Subscription
	siteID      string
	agentID     string
	natsURL     string
	idempotency *AgentIdempotencyManager
}

// NewAgentRemediationSubscriber creates a new subscription listener for action execution
func NewAgentRemediationSubscriber(natsURL, siteID, agentID string) *AgentRemediationSubscriber {
	sub := &AgentRemediationSubscriber{
		natsURL:     natsURL,
		siteID:      siteID,
		agentID:     agentID,
		idempotency: NewAgentIdempotencyManager(5 * time.Minute), // 5 Menit Idempotency Cache TTL
	}

	sub.startSubscription()
	return sub
}

func (s *AgentRemediationSubscriber) startSubscription() {
	nc, err := nats.Connect(s.natsURL,
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
		nats.ReconnectHandler(func(c *nats.Conn) {
			log.Println("[REMEDIATION-SUBSCRIBER] NATS reconnected! Syncing offline autonomous remediation evidence...")
			s.SyncOfflineEvidence()
		}),
	)
	if err != nil {
		log.Printf("[REMEDIATION-SUBSCRIBER] Warning: NATS connection failed: %v", err)
		return
	}

	s.nc = nc
	subject := fmt.Sprintf("remediation.site.%s.%s", s.siteID, s.agentID)
	sub, err := nc.Subscribe(subject, func(m *nats.Msg) {
		s.handleCommand(m)
	})

	if err != nil {
		log.Printf("[REMEDIATION-SUBSCRIBER] Failed to subscribe to %s: %v", subject, err)
		return
	}

	// Also subscribe to wildcard site remediation & read-only diagnostic probe channel
	_, _ = nc.Subscribe(fmt.Sprintf("remediation.site.*.%s", s.agentID), func(m *nats.Msg) {
		if m.Subject != subject {
			s.handleCommand(m)
		}
	})
	_, _ = nc.Subscribe(fmt.Sprintf("agent.diagnostic.%s", s.agentID), func(m *nats.Msg) {
		diagRes := executeAgentCommand("DEEP_DIAGNOSTICS", map[string]interface{}{"readonly": true})
		respBytes, _ := json.Marshal(map[string]interface{}{
			"agent_id":    s.agentID,
			"status":      "ONLINE",
			"summary":     fmt.Sprintf("Live diagnostic probe OK on %s", s.agentID),
			"diagnostics": diagRes,
		})
		if m.Reply != "" {
			_ = nc.Publish(m.Reply, respBytes)
		}
	})

	s.sub = sub
	log.Printf("[REMEDIATION-SUBSCRIBER] Successfully subscribed to action channel: %s", subject)
}

func generateUUID() string {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		return fmt.Sprintf("cmd-%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("cmd-%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	)
}

func (s *AgentRemediationSubscriber) sendACK(cmdID, status, message string, replySubject ...string) {
	if s.nc == nil {
		return
	}
	ackTopic := fmt.Sprintf("remediation.ack.%s.%s", s.siteID, s.agentID)
	ack := CommandAckResponse{
		CommandID: cmdID,
		Status:    status,
		Message:   message,
		Timestamp: time.Now().Format(time.RFC3339),
		AgentID:   s.agentID,
		SiteID:    s.siteID,
	}

	payload, err := json.Marshal(ack)
	if err == nil {
		_ = s.nc.Publish(ackTopic, payload)
		if len(replySubject) > 0 && replySubject[0] != "" {
			_ = s.nc.Publish(replySubject[0], payload)
		}
		log.Printf("[IDEMPOTENCY] Sent %s for Command %s to NATS topic %s", status, cmdID, ackTopic)
	}
}

func (s *AgentRemediationSubscriber) handleCommand(msg *nats.Msg) {
	start := time.Now()
	var cmd RemediationCommand
	if err := json.Unmarshal(msg.Data, &cmd); err != nil {
		log.Printf("[REMEDIATION-SUBSCRIBER] Invalid action payload: %v", err)
		return
	}

	if cmd.CommandID == "" {
		cmd.CommandID = generateUUID()
	}

	// 🛡️ IDEMPOTENCY GATEKEEPER CHECK:
	// Mencegah Retry Storm jika ACK NATS hilang di jaringan!
	if s.idempotency.IsDuplicate(cmd.CommandID) {
		log.Printf("[IDEMPOTENCY] ⚠️ DUPLICATE COMMAND DETECTED: %s (%s on %s). Skipping execution!",
			cmd.CommandID, cmd.ActionType, cmd.Target)

		// Mengembalikan ACK_DUPLICATE langsung ke NATS tanpa mengeksekusi ulang!
		s.sendACK(cmd.CommandID, "ACK_DUPLICATE", "Duplicate Command ID within 5-min TTL window ignored", msg.Reply)
		return
	}

	// Catat Command ID ke Cache Idempotensi sebelum mengeksekusi
	s.idempotency.RecordExecution(cmd.CommandID, cmd.ActionType, cmd.Target)

	log.Printf("[REMEDIATION-SUBSCRIBER] [HITL APPROVED] Executing Action Command: %s (Target: %s, Incident: %s, CmdID: %s)",
		cmd.ActionType, cmd.Target, cmd.IncidentID, cmd.CommandID)

	if cmd.Params == nil {
		cmd.Params = make(map[string]interface{})
	}
	if cmd.Target != "" {
		if _, exists := cmd.Params["target"]; !exists {
			cmd.Params["target"] = cmd.Target
		}
	}

	// Execute real OS command via executeAgentCommand (Axiom Rule #6: no fake ACK without real execution)
	execRes := executeAgentCommand(cmd.ActionType, cmd.Params)
	statusStr, _ := execRes["status"].(string)
	msgStr, _ := execRes["message"].(string)

	latency := time.Since(start).Milliseconds()
	if statusStr == "success" {
		log.Printf("[REMEDIATION-SUBSCRIBER] Action %s executed with status: SUCCESS (Latency: %d ms)",
			cmd.CommandID, latency)
		s.sendACK(cmd.CommandID, "ACK_SUCCESS", fmt.Sprintf("Action executed cleanly in %d ms: %s", latency, msgStr), msg.Reply)
	} else {
		log.Printf("[REMEDIATION-SUBSCRIBER] Action %s FAILED (Latency: %d ms): %s",
			cmd.CommandID, latency, msgStr)
		s.sendACK(cmd.CommandID, "ACK_FAILED", fmt.Sprintf("Action failed in %d ms: %s", latency, msgStr), msg.Reply)
	}
}

// RecordOfflineEvidence records local autonomous self-healing evidence into SQLite during WAN disconnection (Pillar 5)
func (s *AgentRemediationSubscriber) RecordOfflineEvidence(incidentID, actionName, targetDevice string, exitCode int, output string, healthy bool) {
	if s.idempotency == nil || s.idempotency.sqliteDB == nil {
		return
	}
	_, err := s.idempotency.sqliteDB.Exec(`
		INSERT INTO offline_remediation_evidence 
		(incident_id, action_name, target_device, execution_timestamp, exit_code, stdout_output, verified_healthy, synced_to_server)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0)
	`, incidentID, actionName, targetDevice, time.Now(), exitCode, output, healthy)
	if err != nil {
		log.Printf("[OFFLINE EVIDENCE] Failed to record offline evidence: %v", err)
	} else {
		log.Printf("[OFFLINE EVIDENCE] Recorded autonomous remediation '%s' for '%s' in local SQLite (synced=0)", actionName, targetDevice)
	}
}

// SyncOfflineEvidence replays unsynced autonomous execution evidence to NATS telemetry.offline_sync upon reconnection
func (s *AgentRemediationSubscriber) SyncOfflineEvidence() int {
	if s.nc == nil || !s.nc.IsConnected() || s.idempotency == nil || s.idempotency.sqliteDB == nil {
		return 0
	}
	rows, err := s.idempotency.sqliteDB.Query(`
		SELECT id, incident_id, action_name, target_device, execution_timestamp, exit_code, stdout_output, verified_healthy
		FROM offline_remediation_evidence
		WHERE synced_to_server = 0
		LIMIT 50
	`)
	if err != nil {
		log.Printf("[OFFLINE SYNC] Query error: %v", err)
		return 0
	}
	defer rows.Close()

	syncedCount := 0
	var syncedIDs []int64

	for rows.Next() {
		var id int64
		var incID, actionName, targetDevice, stdout string
		var execTime time.Time
		var exitCode int
		var healthy bool
		if err := rows.Scan(&id, &incID, &actionName, &targetDevice, &execTime, &exitCode, &stdout, &healthy); err == nil {
			payload := map[string]interface{}{
				"sync_type":           "OFFLINE_AUTONOMOUS_EVIDENCE",
				"record_id":           id,
				"incident_id":         incID,
				"action_name":         actionName,
				"target_device":       targetDevice,
				"execution_timestamp": execTime.Format(time.RFC3339),
				"exit_code":           exitCode,
				"stdout":              stdout,
				"verified_healthy":    healthy,
				"replayed_at":         time.Now().Format(time.RFC3339),
			}
			data, _ := json.Marshal(payload)
			if err := s.nc.Publish("telemetry.offline_sync", data); err == nil {
				syncedIDs = append(syncedIDs, id)
				syncedCount++
			}
		}
	}

	for _, sid := range syncedIDs {
		_, _ = s.idempotency.sqliteDB.Exec("UPDATE offline_remediation_evidence SET synced_to_server = 1 WHERE id = ?", sid)
	}
	if syncedCount > 0 {
		log.Printf("[OFFLINE SYNC] Successfully replayed %d offline autonomous evidence records to NATS telemetry.offline_sync", syncedCount)
	}
	return syncedCount
}

// Close gracefully closes the subscription and connection
func (s *AgentRemediationSubscriber) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sub != nil {
		_ = s.sub.Unsubscribe()
	}
	if s.nc != nil {
		s.nc.Close()
	}
}
