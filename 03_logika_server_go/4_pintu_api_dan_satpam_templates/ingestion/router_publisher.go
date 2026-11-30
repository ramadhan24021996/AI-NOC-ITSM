package ingestion

import (
	"encoding/json"
	"fmt"
	"github.com/go-redis/redis/v8"
	"strings"
	"time"
)

func routeAndPublish(item TelemetryItem, loadLevel int, isCritical, isNormal bool) {
	hasMetrics := false
	hasLogs := false

	for k, v := range item.Metadata {
		if k == "latency_ms" || k == "tenant_id" {
			continue
		}
		switch v.(type) {
		case float64, int, int64:
			hasMetrics = true
		case string:
			hasLogs = true
		}
	}

	if _, ok := item.Metadata["latency_ms"]; ok {
		hasMetrics = true
	}

	sq := getOrCreateSiteQueue(item.SiteID)

	// 1. Route to worker channels
	select {
	case sq.eventQueue <- item:
	default:
		routeToDLQ(item, "EVENT_QUEUE_FULL")
	}

	if hasMetrics {
		if loadLevel >= 3 {
			routeToDLQ(item, "LOAD_SHEDDING_LEVEL_3_METRIC")
		} else if loadLevel >= 2 && !isCritical {
			// Dropped
		} else {
			select {
			case sq.metricQueue <- item:
			default:
				routeToDLQ(item, "METRIC_QUEUE_FULL")
			}
		}
	}

	if hasLogs || strings.ToUpper(item.Status) == "LOG" {
		if loadLevel >= 3 {
			routeToDLQ(item, "LOAD_SHEDDING_LEVEL_3_LOG")
		} else if loadLevel >= 1 && !strings.Contains("ERROR CRITICAL FATAL FAULTY", strings.ToUpper(item.Status)) {
			// Dropped
		} else {
			select {
			case sq.logQueue <- item:
			default:
				routeToDLQ(item, "LOG_QUEUE_FULL")
			}
		}
	}

	// 2. Publish to redis streams / NATS with site partitioning
	site := strings.TrimSpace(item.SiteID)
	if site == "" {
		site = "global"
	}
	site = strings.ToLower(site)
	site = strings.ReplaceAll(site, ".", "_")
	site = strings.ReplaceAll(site, " ", "_")

	priority := "low"
	streamName := "telemetry_stream:low"

	if isCritical {
		priority = "critical"
		streamName = "telemetry_stream:critical"
	} else if isNormal {
		priority = "warning"
		streamName = "telemetry_stream:normal"
	} else {
		priority = "normal"
		streamName = "telemetry_stream:low"
	}

	subject := fmt.Sprintf("telemetry.site.%s.%s", site, priority)

	item.Priority = priority
	payload := map[string]interface{}{
		"message":    item,
		"ip_address": item.IPAddress,
		"timestamp":  item.Timestamp,
	}

	// ── Deduplication Gate ────────────────────────────────────────────────────
	// Hanya terapkan dedup pada event critical/warning untuk mencegah alert storm.
	// Event "low" priority tetap diteruskan apa adanya (untuk telemetri normal).
	// Ini melindungi AI Supervisor dari banjir alert MikroTik yang flapping
	// atau Grafana yang mengirim notifikasi yang sama setiap 30 detik.
	if priority == "critical" || priority == "warning" {
		fp := buildFingerprint(site, item.PCName, item.EventType, priority)
		if globalDedupFilter.IsDuplicate(fp) {
			active, suppressed := globalDedupFilter.Stats()
			fmt.Printf(
				" [DEDUP] Suppressed duplicate %s event | site=%s pc=%s type=%s | active_fps=%d total_suppressed=%d\n",
				priority, site, item.PCName, item.EventType, active, suppressed,
			)
			return // Jangan publish ke NATS — event identik sudah diproses
		}
		if globalDedupFilter.IsSiteStormBurst(site, item.PCName, item.EventType) {
			active, suppressed := globalDedupFilter.Stats()
			fmt.Printf(
				" [STORM-GATE] Suppressed multi-host site burst %s event | site=%s pc=%s type=%s | active_fps=%d total_suppressed=%d\n",
				priority, site, item.PCName, item.EventType, active, suppressed,
			)
			return // Tahan badai hilir lintas-PC pada site yang sama
		}
	}

	publishToBroker(streamName, subject, payload)
}

func publishToBroker(streamName string, subject string, payload map[string]interface{}) {
	// 1. Inject Event Idempotency ID (V7 Blueprint)
	if _, exists := payload["event_id"]; !exists {
		timestamp := time.Now().UnixNano()
		payload["event_id"] = fmt.Sprintf("evt-%d-%x", timestamp, timestamp%1000000)
	}

	payloadBytes, _ := json.Marshal(payload)
	natsSuccess := false

	// 2. NATS JetStream as Primary Event Bus (V7 Blueprint)
	if natsJS != nil {
		_, err := natsJS.Publish(subject, payloadBytes)
		if err == nil {
			natsSuccess = true
		} else {
			fmt.Printf(" [INGESTOR NATS ERROR] Failed to publish payload to %s: %v\n", subject, err)
		}
	}

	// 3. Fallback to Redis
	if !natsSuccess {
		redisSuccess := false
		if redisClient != nil {
			_, err := redisClient.XAdd(ctx, &redis.XAddArgs{
				Stream: streamName,
				Values: map[string]interface{}{"payload": string(payloadBytes)},
			}).Result()
			if err == nil {
				redisSuccess = true
				fmt.Printf(" [INGESTOR FAILOVER] Enqueued telemetry payload to Redis stream: %s\n", streamName)
			}
		}

		if !redisSuccess {
			fmt.Println(" [INGESTOR CRITICAL] Both NATS and Redis failed. Falling back to local/DLQ storage.")
			if redisClient != nil {
				_ = redisClient.RPush(ctx, "telemetry_queue", string(payloadBytes)).Err()
			} else {
				routeToDLQ(payload, "BROKER_OUTAGE")
			}
		}
	}
}

func shardedMetricWorker(sq *SiteQueue, id int) {
	fmt.Printf(" [INGESTOR METRIC WORKER %d - SITE %s] Active and listening for batch metrics writes.\n", id, sq.siteID)
	buffer := make([]TelemetryItem, 0, 200)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case item, ok := <-sq.metricQueue:
			if !ok {
				flushMetricsBatch(buffer, id)
				return
			}
			buffer = append(buffer, item)
			if len(buffer) >= 200 {
				flushMetricsBatch(buffer, id)
				buffer = buffer[:0]
				ticker.Reset(2 * time.Second)
			}
		case <-ticker.C:
			if len(buffer) > 0 {
				flushMetricsBatch(buffer, id)
				buffer = buffer[:0]
			}
		}
	}
}

func shardedLogWorker(sq *SiteQueue, id int) {
	fmt.Printf(" [INGESTOR LOG WORKER %d - SITE %s] Active and listening for batch log writes.\n", id, sq.siteID)
	buffer := make([]TelemetryItem, 0, 200)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case item, ok := <-sq.logQueue:
			if !ok {
				flushLogsBatch(buffer, id)
				return
			}
			buffer = append(buffer, item)
			if len(buffer) >= 200 {
				flushLogsBatch(buffer, id)
				buffer = buffer[:0]
				ticker.Reset(2 * time.Second)
			}
		case <-ticker.C:
			if len(buffer) > 0 {
				flushLogsBatch(buffer, id)
				buffer = buffer[:0]
			}
		}
	}
}

func shardedEventWorker(sq *SiteQueue, id int) {
	fmt.Printf(" [INGESTOR EVENT WORKER %d - SITE %s] Active and listening for event updates.\n", id, sq.siteID)
	for item := range sq.eventQueue {
		processEventItem(item)
	}
}

// Workers
func metricProcessorWorker(id int) {
	fmt.Printf(" [INGESTOR METRIC WORKER %d] Active and listening for batch metrics writes.\n", id)
	buffer := make([]TelemetryItem, 0, 200)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case item, ok := <-metricQueue:
			if !ok {
				flushMetricsBatch(buffer, id)
				return
			}
			buffer = append(buffer, item)
			if len(buffer) >= 200 {
				flushMetricsBatch(buffer, id)
				buffer = buffer[:0]
				ticker.Reset(2 * time.Second) // Reset idle timer
			}
		case <-ticker.C:
			if len(buffer) > 0 {
				flushMetricsBatch(buffer, id)
				buffer = buffer[:0]
			}
		}
	}
}

func logProcessorWorker(id int) {
	fmt.Printf(" [INGESTOR LOG WORKER %d] Active and listening for batch log writes.\n", id)
	buffer := make([]TelemetryItem, 0, 200)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case item, ok := <-logQueue:
			if !ok {
				flushLogsBatch(buffer, id)
				return
			}
			buffer = append(buffer, item)
			if len(buffer) >= 200 {
				flushLogsBatch(buffer, id)
				buffer = buffer[:0]
				ticker.Reset(2 * time.Second) // Reset idle timer
			}
		case <-ticker.C:
			if len(buffer) > 0 {
				flushLogsBatch(buffer, id)
				buffer = buffer[:0]
			}
		}
	}
}

func eventProcessorWorker(id int) {
	fmt.Printf(" [INGESTOR EVENT WORKER %d] Active and listening for event updates.\n", id)
	for item := range eventQueue {
		processEventItem(item)
	}
}
