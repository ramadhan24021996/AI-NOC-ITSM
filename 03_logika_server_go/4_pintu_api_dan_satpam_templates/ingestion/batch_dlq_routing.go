package ingestion

import (
	"encoding/json"
	"fmt"
	"github.com/go-redis/redis/v8"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"strings"
	"time"
)

func flushLogsBatch(buffer []TelemetryItem, workerID int) {
	if len(buffer) == 0 {
		return
	}
	startTime := time.Now()

	query := "INSERT INTO telemetry_logs (device_name, metric_type, metric_value, metadata, tenant_id) VALUES "
	vals := []interface{}{}
	rowCount := 0

	for _, item := range buffer {
		tenantID := "MEGA KREASI TEACH"
		if t, ok := item.Metadata["tenant_id"].(string); ok && t != "" {
			tenantID = t
		}

		for k, v := range item.Metadata {
			if strVal, ok := v.(string); ok && k != "tenant_id" {
				logMeta := map[string]interface{}{
					"log_content":       strVal,
					"original_metadata": item.Metadata,
				}
				metaBytes, _ := json.Marshal(logMeta)
				query += "(?, ?, ?, ?, ?),"
				vals = append(vals, item.Agent, "log:"+k, 1.0, string(metaBytes), tenantID)
				rowCount++
			}
		}
	}

	if rowCount > 0 {
		query = query[:len(query)-1] // trim trailing comma
		err := database.DB.Exec(query, vals...).Error
		if err != nil {
			fmt.Printf(" [INGESTOR LOG WORKER %d ERROR] Batch insert failed: %v\n", workerID, err)
			for _, item := range buffer {
				routeToDLQ(item, "BATCH_LOG_WRITE_ERROR: "+err.Error())
			}
			incrementInternalMetrics(0, 1, len(buffer), 0)
			return
		}

		latencyMs := time.Since(startTime).Seconds() * 1000.0
		incrementInternalMetrics(len(buffer), 0, 0, latencyMs)
		fmt.Printf(" [INGESTOR LOG WORKER %d] Successfully flushed batch of %d payloads (%d rows).\n", workerID, len(buffer), rowCount)
	}
}

func routeToDLQ(item interface{}, reason string) {
	incrementInternalMetrics(0, 0, 1, 0)
	rawText := ""
	if str, ok := item.(string); ok {
		rawText = str
	} else if tItem, ok := item.(TelemetryItem); ok {
		bytes, _ := json.Marshal(tItem)
		rawText = string(bytes)
	} else {
		bytes, _ := json.Marshal(item)
		rawText = string(bytes)
	}

	siteID := "global"
	if tItem, ok := item.(TelemetryItem); ok && tItem.SiteID != "" {
		siteID = tItem.SiteID
	} else {
		// Attempt to extract from rawText json
		var temp map[string]interface{}
		if err := json.Unmarshal([]byte(rawText), &temp); err == nil {
			if s, ok := temp["site_id"].(string); ok && s != "" {
				siteID = s
			} else if msgPart, ok := temp["message"].(map[string]interface{}); ok {
				if s2, ok := msgPart["site_id"].(string); ok && s2 != "" {
					siteID = s2
				}
			}
		}
	}
	siteID = strings.ToLower(strings.TrimSpace(siteID))
	siteID = strings.ReplaceAll(siteID, ".", "_")
	siteID = strings.ReplaceAll(siteID, " ", "_")
	if siteID == "" {
		siteID = "global"
	}

	// 1. Redis DLQ
	if redisClient != nil {
		_, err := redisClient.XAdd(ctx, &redis.XAddArgs{
			Stream: "dlq_stream",
			Values: map[string]interface{}{
				"payload":   rawText,
				"reason":    reason,
				"timestamp": time.Now().Format(time.RFC3339),
			},
		}).Result()
		if err != nil {
			fmt.Printf(" [INGESTOR DLQ ERROR] Failed to write to Redis DLQ: %v\n", err)
		} else {
			fmt.Printf(" [INGESTOR DLQ] Routed invalid payload to DLQ (Redis): %s\n", reason)
		}
	}

	// 2. Publish to NATS DLQ subject
	if natsConn != nil {
		natsSubject := fmt.Sprintf("dlq.site.%s", siteID)
		dlqPayload := map[string]interface{}{
			"payload":   rawText,
			"reason":    reason,
			"timestamp": time.Now().Format(time.RFC3339),
		}
		dlqPayloadBytes, _ := json.Marshal(dlqPayload)
		_, _ = natsJS.Publish(natsSubject, dlqPayloadBytes)
		fmt.Printf(" [INGESTOR DLQ NATS] Published to NATS DLQ subject: %s\n", natsSubject)
	}

	// 3. Postgres DLQ
	var payloadJSON interface{}
	err := json.Unmarshal([]byte(rawText), &payloadJSON)
	if err != nil {
		payloadJSON = map[string]string{"raw_payload": rawText}
	}

	if database.DB != nil {
		payloadBytes, _ := json.Marshal(payloadJSON)
		err = database.DB.Exec("INSERT INTO dlq_hybrid (payload, reason) VALUES (?, ?)", string(payloadBytes), reason).Error
		if err != nil {
			fmt.Printf(" [INGESTOR DLQ ERROR] Failed to write to Postgres DLQ: %v\n", err)
		} else {
			fmt.Println(" [INGESTOR DLQ] Saved to Postgres DLQ (Hybrid)")
		}
	}
}

func checkLoadSheddingLevel() int {
	var maxPct float64

	p1 := float64(len(metricQueue)) / float64(cap(metricQueue))
	p2 := float64(len(logQueue)) / float64(cap(logQueue))
	p3 := float64(len(eventQueue)) / float64(cap(eventQueue))
	if p1 > maxPct {
		maxPct = p1
	}
	if p2 > maxPct {
		maxPct = p2
	}
	if p3 > maxPct {
		maxPct = p3
	}

	siteQueuesMu.RLock()
	for _, sq := range siteQueues {
		mPct := float64(len(sq.metricQueue)) / float64(cap(sq.metricQueue))
		lPct := float64(len(sq.logQueue)) / float64(cap(sq.logQueue))
		ePct := float64(len(sq.eventQueue)) / float64(cap(sq.eventQueue))
		if mPct > maxPct {
			maxPct = mPct
		}
		if lPct > maxPct {
			maxPct = lPct
		}
		if ePct > maxPct {
			maxPct = ePct
		}
	}
	siteQueuesMu.RUnlock()

	if maxPct >= 0.95 {
		return 3
	} else if maxPct >= 0.90 {
		return 2
	} else if maxPct >= 0.80 {
		return 1
	}
	return 0
}

func isVersionAllowed(item TelemetryItem) bool {
	agentVersion := ""
	if item.Data != nil {
		if av, ok := item.Data["agent_version"].(string); ok {
			agentVersion = av
		}
	}
	if agentVersion == "" && item.Metadata != nil {
		if av, ok := item.Metadata["agent_version"].(string); ok {
			agentVersion = av
		}
	}

	schemaVersion := item.SchemaVersion

	allowed := false
	for _, v := range []string{"2.1.0-Go", "2.1.0", "2.0.0-Go", "05_SIAP_DISTRIBUSI", "1.0.0"} {
		if strings.Contains(agentVersion, v) || strings.Contains(schemaVersion, v) {
			allowed = true
			break
		}
	}
	return allowed
}

func getAgentVersionString(item TelemetryItem) string {
	if item.Data != nil {
		if av, ok := item.Data["agent_version"].(string); ok {
			return av
		}
	}
	if item.Metadata != nil {
		if av, ok := item.Metadata["agent_version"].(string); ok {
			return av
		}
	}
	return ""
}
