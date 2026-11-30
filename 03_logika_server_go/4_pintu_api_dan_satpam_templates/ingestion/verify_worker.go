package ingestion

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

func processVerifyTask(conn net.Conn, text string, ipAddr string) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf(" [INGESTOR PANIC] processVerifyTask panic: %v\n", r)
			conn.Close()
		}
	}()

	const maxVerifyPayloadBytes = 1 << 20
	if len(text) > maxVerifyPayloadBytes {
		fmt.Printf(" [INGESTOR SECURITY] Rejected oversized payload in verify worker from %s (%d bytes)\n", ipAddr, len(text))
		routeToDLQ("OVERSIZED_PAYLOAD", "BAD_REQUEST: Payload exceeds maximum allowed size")
		resp, _ := json.Marshal(map[string]interface{}{"status": "BAD_REQUEST", "message": "Payload exceeds maximum allowed size"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	// Parse telemetry item
	var item TelemetryItem
	if err := json.Unmarshal([]byte(text), &item); err != nil {
		routeToDLQ(text, "JSON_DECODE_ERROR: "+err.Error())
		resp, _ := json.Marshal(map[string]interface{}{"status": "BAD_REQUEST", "message": "Invalid JSON"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	if item.IPAddress == "" {
		item.IPAddress = ipAddr
	}

	// OTel End-to-End Traceability (Sprint)
	InjectOTelContext(&item)

	// Intercept and correct fake incident reports that are actually periodic telemetry
	if item.EventType == "incident_report" && item.Type == "incident_report" && (item.Description == "Periodic Telemetry Check" || item.Description == "") {
		item.EventType = "telemetry"
		item.Type = "telemetry"
	}

	// Reject direct command dispatch bypasses unconditionally on public ingestion port (case-insensitive).
	reqType := strings.ToUpper(strings.TrimSpace(item.Type))
	switch reqType {
	case "EXECUTE_COMMAND", "EXECUTE_PROBE", "BYPASS_COMMAND", "RUN_COMMAND", "EXEC_SHELL":
		fmt.Printf(" [INGESTOR SECURITY] Blocked unauthorized %s bypass attempt from %s (agent=%s)\n", reqType, ipAddr, item.Agent)
		routeToDLQ(item, fmt.Sprintf("FORBIDDEN: %s is disabled on ingestion port", reqType))
		resp, _ := json.Marshal(map[string]interface{}{"status": "FORBIDDEN", "message": "Command dispatch is disabled on ingestion port"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	// Enforce Agent 05 version checks uniformly for ALL packets (zero identity-based bypasses)
	if !isVersionAllowed(item) {
		fmt.Printf(" [INGESTOR BLOCKED] Rejected telemetry/alert from %s — unsupported agent version (agent_version: %s, schema: %s)\n",
			item.Agent, getAgentVersionString(item), item.SchemaVersion)
		resp, _ := json.Marshal(map[string]interface{}{"status": "BLOCKED", "message": "Unsupported agent version"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	// Authenticated KB sync requires a valid agent HMAC signature (fail-closed before reading KB).
	if reqType == "SYNC_KB" {
		if !verifyToken(item.Agent, item.Timestamp, item.Token) {
			fmt.Printf(" [INGESTOR AUTH] Unauthorized SYNC_KB request from %s (agent=%s)\n", ipAddr, item.Agent)
			routeToDLQ(item, "UNAUTHORIZED: Invalid token signature for SYNC_KB")
			resp, _ := json.Marshal(map[string]interface{}{"status": "UNAUTHORIZED"})
			_, _ = conn.Write(append(resp, '\n'))
			conn.Close()
			return
		}
		kb := loadKBSync()
		respBytes, _ := json.Marshal(kb)
		_, _ = conn.Write(append(respBytes, '\n'))
		conn.Close()
		return
	}

	// Standard Telemetry/Alert Flow: enforce schema, token validation, and idempotency
	if !validateTelemetrySchema(item) {
		fmt.Printf(" [INGESTOR REJECTED] Schema validation failed from %s\n", ipAddr)
		routeToDLQ(item, "SCHEMA_VALIDATION_FAILED: Schema conforms not to specs")
		resp, _ := json.Marshal(map[string]interface{}{"status": "BAD_REQUEST", "message": "Schema validation failed"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	tokenValid := verifyToken(item.Agent, item.Timestamp, item.Token)
	if !tokenValid {
		fmt.Printf(" [INGESTOR AUTH] Unauthorized request from %s (agent=%s): invalid signature\n", ipAddr, item.Agent)
		routeToDLQ(item, "UNAUTHORIZED: Invalid token signature")
		resp, _ := json.Marshal(map[string]interface{}{"status": "UNAUTHORIZED"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	// Phase 3 — Item 8: Telemetry Integrity Scoring + Enforcement Gate
	integrityScore := scoreTelemetryIntegrity(&item, tokenValid)

	switch {
	case integrityScore < 0.40:
		// Hard reject: integrity too low to trust — route to DLQ, do not process
		fmt.Printf(" [INTEGRITY GATE] HARD REJECT score=%.2f agent=%s deductions=%v\n",
			integrityScore, item.Agent, item.Metadata["integrity_deductions"])
		routeToDLQ(item, fmt.Sprintf("INTEGRITY_REJECTED: score=%.2f below minimum 0.40", integrityScore))
		resp, _ := json.Marshal(map[string]interface{}{"status": "INTEGRITY_REJECTED",
			"message": "Telemetry integrity score too low — packet rejected"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	case integrityScore < 0.60:
		// Soft flag: integrity below threshold — mark packet, autonomous action blocked downstream
		fmt.Printf(" [INTEGRITY GATE] SOFT FLAG score=%.2f agent=%s — marking requires_hitl\n",
			integrityScore, item.Agent)
		if item.Metadata == nil {
			item.Metadata = make(map[string]interface{})
		}
		item.Metadata["requires_hitl"] = true
	default:
		if integrityScore < 0.80 {
			fmt.Printf(" [INGESTOR SCORER] LOW integrity score=%.2f from agent=%s deductions=%v\n",
				integrityScore, item.Agent, item.Metadata["integrity_deductions"])
		}
	}

	if checkAndSetIdempotency(&item) {
		resp, _ := json.Marshal(map[string]interface{}{"status": "DUPLICATE_IGNORED"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	// Process raw alert categories AFTER validation and idempotency checks
	if item.EventType == "usb_hardware_alert" {
		_, _ = conn.Write([]byte(`{"status":"RECEIVED"}` + "\n"))
		conn.Close()
		ensureDeviceRegistered(item)
		handleUSBHardwareAlert(item)
		return
	}

	alertTypes := map[string]bool{
		"service_alert":   true,
		"process_alert":   true,
		"network_alert":   true,
		"incident_report": true,
		"evidence_upload": true,
	}

	if alertTypes[item.EventType] {
		_, _ = conn.Write([]byte(`{"status":"RECEIVED"}` + "\n"))
		conn.Close()
		ensureDeviceRegistered(item)
		handlePhase1Alert(item)
		return
	}

	loadLevel := checkLoadSheddingLevel()
	loadSheddingActive := false
	safeModeActive := false

	if redisClient != nil {
		if val, err := redisClient.Get(ctx, "system:safe_mode").Result(); err == nil && val == "1" {
			safeModeActive = true
		}
		if val, err := redisClient.Get(ctx, "backpressure:load_shedding").Result(); err == nil && val == "1" {
			loadSheddingActive = true
		}
	}

	statusUpper := strings.ToUpper(item.Status)
	agentUpper := strings.ToUpper(item.Agent)
	layerInt := 0
	if lFloat, ok := item.Layer.(float64); ok {
		layerInt = int(lFloat)
	} else if lStr, ok := item.Layer.(string); ok {
		layerInt, _ = strconv.Atoi(lStr)
	}

	isCritical := (layerInt == 3 && (statusUpper == "PORT_DOWN" || statusUpper == "BGP_DOWN")) ||
		statusUpper == "GATEWAY_DOWN" || statusUpper == "DATABASE_TIMEOUT" || statusUpper == "SYSTEM_OFFLINE" ||
		statusUpper == "OUTAGE" || statusUpper == "CRITICAL" ||
		strings.Contains(agentUpper, "ROUTER") || strings.Contains(agentUpper, "GATEWAY") || strings.Contains(agentUpper, "POS")

	isNormal := statusUpper == "DEGRADED" || statusUpper == "HIGH_LATENCY" || statusUpper == "PACKET_LOSS" ||
		statusUpper == "BRANCH_DOWN" || statusUpper == "WARNING"

	if safeModeActive && !isCritical {
		fmt.Printf(" [INGESTOR SAFE_MODE] Dropping non-critical payload from %s\n", item.Agent)
		resp, _ := json.Marshal(map[string]interface{}{"status": "DROPPED", "message": "Safe mode: only critical allowed"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	if loadSheddingActive || loadLevel >= 2 {
		if !isCritical && !isNormal {
			resp, _ := json.Marshal(map[string]interface{}{"status": "DROPPED", "message": "Load shedding: dropped"})
			_, _ = conn.Write(append(resp, '\n'))
			conn.Close()
			return
		}

		// Perform aggregation check
		if redisClient != nil {
			metaHashable := []string{}
			for k, v := range item.Metadata {
				if fv, ok := v.(float64); ok {
					metaHashable = append(metaHashable, fmt.Sprintf("%s:%.1f", k, fv))
				}
			}
			metaStr := strings.Join(metaHashable, ",")
			hashInput := fmt.Sprintf("%s:%s:%s", item.Agent, item.Status, metaStr)
			aggHash := hex.EncodeToString(sha256.New().Sum([]byte(hashInput)))
			aggKey := fmt.Sprintf("agg_window:%s", aggHash)

			setOk, _ := redisClient.SetNX(ctx, aggKey, "1", 10*time.Second).Result()
			if !setOk {
				resp, _ := json.Marshal(map[string]interface{}{"status": "RECEIVED", "message": "Aggregated"})
				_, _ = conn.Write(append(resp, '\n'))
				conn.Close()
				return
			}
		}
	}

	// Write standard confirmation
	resp, _ := json.Marshal(map[string]interface{}{"status": "RECEIVED"})
	_, _ = conn.Write(append(resp, '\n'))
	conn.Close()

	// Normalize payload
	payloadMap := make(map[string]interface{})
	payloadMap["agent"] = item.Agent
	payloadMap["timestamp"] = item.Timestamp
	payloadMap["metadata"] = item.Metadata
	payloadMap["data"] = item.Data
	payloadMap["layer"] = item.Layer
	payloadMap["status"] = item.Status
	payloadMap["schema_version"] = item.SchemaVersion

	normMap := normalizer.Process(payloadMap)
	if normMap == nil {
		fmt.Printf(" [INGESTOR DEBUG] Normalization failed for agent: %s\n", item.Agent)
		routeToDLQ(item, "NORMALIZATION_FAILED")
		return
	}

	// Update item fields from normalization output
	if tNorm, ok := normMap["timestamp"].(string); ok {
		item.Timestamp = tNorm
	}
	if mNorm, ok := normMap["metadata"].(map[string]interface{}); ok {
		item.Metadata = mNorm
	}

	routeAndPublish(item, loadLevel, isCritical, isNormal)
}
