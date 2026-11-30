package ingestion

import (
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/hardening"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

func getTotalQueueSizes() (int, int, int) {
	siteQueuesMu.RLock()
	defer siteQueuesMu.RUnlock()

	mSize := len(metricQueue)
	lSize := len(logQueue)
	eSize := len(eventQueue)

	for _, sq := range siteQueues {
		mSize += len(sq.metricQueue)
		lSize += len(sq.logQueue)
		eSize += len(sq.eventQueue)
	}
	return mSize, lSize, eSize
}

func startQueueMonitorLoop() {
	if redisClient == nil {
		return
	}
	fmt.Println(" [INGESTOR MONITOR] Starting queue size and performance monitoring loop...")

	ticker := time.NewTicker(5 * time.Second)
	hardening.GoSafe(func() {
		for range ticker.C {
			mSize, lSize, eSize := getTotalQueueSizes()
			loadLevel := checkLoadSheddingLevel()

			metricsMu.Lock()
			proc := metricsProcessedCount
			errs := metricsErrorsCount
			dlqs := metricsDLQCount
			lat := metricsLatencySum

			// Reset counters
			metricsProcessedCount = 0
			metricsErrorsCount = 0
			metricsDLQCount = 0
			metricsLatencySum = 0.0
			metricsMu.Unlock()

			avgLatency := 0.0
			if proc > 0 {
				avgLatency = lat / float64(proc)
			}

			redisClient.HSet(ctx, "metrics:ingestor_queues", map[string]interface{}{
				"metrics_queue_size":        mSize,
				"logs_queue_size":           lSize,
				"events_queue_size":         eSize,
				"load_shedding_level":       loadLevel,
				"processed_throughput_5s":   proc,
				"avg_processing_latency_ms": fmt.Sprintf("%.2f", avgLatency),
				"error_rate_5s":             errs,
				"dlq_rate_5s":               dlqs,
				"last_updated":              time.Now().Format("2006-01-02 15:04:05"),
			})
		}
	}, func(cat, msg string) {
		fmt.Printf("[%s] Queue monitor panic: %s\n", cat, msg)
	})
}

func startDeadManSwitch() {
	ticker := time.NewTicker(10 * time.Second)
	hardening.GoSafe(func() {
		for range ticker.C {
			now := time.Now()
			deviceLastSeenMu.Lock()
			for name, lastSeen := range deviceLastSeen {
				if now.Sub(lastSeen) > 120*time.Second {
					deviceStatusCacheMu.Lock()
					status := deviceStatusCache[name]
					if status != "OFFLINE" {
						database.DB.Exec("UPDATE devices SET status = 'OFFLINE' WHERE name = ? AND status != 'OFFLINE'", name)
						deviceStatusCache[name] = "OFFLINE"
						fmt.Printf(" [INGESTOR DB] Set device status to OFFLINE for: %s (Check-in timeout)\n", name)
					}
					deviceStatusCacheMu.Unlock()
				}
			}
			deviceLastSeenMu.Unlock()
		}
	}, func(cat, msg string) {
		fmt.Printf("[%s] Dead man switch checker panic: %s\n", cat, msg)
	})
}

// startFlatLineDetector — Phase 2 Item 5
// Detects when a critical metric (cpu/ram/disk) stays at an identical value for
// >= 10 minutes, indicating a frozen or crashed probe / zombie agent.
func startFlatLineDetector() {
	const (
		flatLineDuration = 10 * time.Minute
		cooldownDuration = 30 * time.Minute // suppress repeat alerts
		checkInterval    = 2 * time.Minute
	)
	criticalMetrics := map[string]bool{"cpu": true, "ram": true, "disk": true, "cpu_percent": true, "mem_percent": true}

	hardening.GoSafe(func() {
		ticker := time.NewTicker(checkInterval)
		for range ticker.C {
			now := time.Now()
			deviceMetricHistoryMu.Lock()
			for key, snap := range deviceMetricHistory {
				// key format: "deviceName::metric_type"
				parts := strings.SplitN(key, "::", 2)
				if len(parts) != 2 {
					continue
				}
				deviceName, metricType := parts[0], parts[1]
				if !criticalMetrics[metricType] {
					continue
				}
				// Check if value has been frozen longer than threshold
				if now.Sub(snap.LastAt) >= flatLineDuration {
					// Apply cooldown to avoid alert spam
					if now.Sub(snap.AlertedAt) < cooldownDuration {
						continue
					}
					snap.AlertedAt = now
					deviceMetricHistory[key] = snap

					fmt.Printf(" [FLATLINE DETECTOR] Device=%s metric=%s value=%.4f frozen for %.1f min\n",
						deviceName, metricType, snap.Value, now.Sub(snap.LastAt).Minutes())

					// Write to incidents table
					desc := fmt.Sprintf("FLAT_LINE: metric '%s' on device '%s' unchanged at %.4f for %.0f minutes. Probe may be frozen.",
						metricType, deviceName, snap.Value, now.Sub(snap.LastAt).Minutes())
					if err := database.DB.Exec(
						`INSERT INTO incidents (device_name, flag, evidence, raw_data, confidence)
						 VALUES (?, 'FLAT_LINE', ?, ?::jsonb, 0.80)`,
						deviceName, desc,
						fmt.Sprintf(`{"metric":"%s","value":%f,"frozen_minutes":%d,"detector":"flat_line"}`,
							metricType, snap.Value, int(now.Sub(snap.LastAt).Minutes())),
					).Error; err != nil {
						fmt.Printf(" [FLATLINE DETECTOR] DB write failed for %s: %v\n", deviceName, err)
					}

					// Publish to NATS for AI Supervisor processing
					if natsConn != nil {
						payload := fmt.Sprintf(
							`{"agent":"%s","flag":"FLAT_LINE","metric":"%s","value":%f,"frozen_minutes":%d,"site_id":"unknown","status":"FLAT_LINE","layer":3,"evidence":"%s"}`,
							deviceName, metricType, snap.Value, int(now.Sub(snap.LastAt).Minutes()), desc,
						)
						_, _ = natsJS.Publish(fmt.Sprintf("incident.site.unknown.%s", deviceName), []byte(payload))
					}
				}
			}
			deviceMetricHistoryMu.Unlock()
		}
	}, func(cat, msg string) {
		fmt.Printf("[%s] Flat-line detector panic: %s\n", cat, msg)
	})
}

// startStaleTelemetryDetector — Phase 2 Item 6
// Detects devices that went completely silent (no metric/telemetry packets) for
// >= 5 minutes while still reported ONLINE in the DB. More precise than the
// dead man switch (which fires at 2 min for ANY packet including heartbeats).
// Fires a STALE_TELEMETRY incident and publishes to NATS for triage.
func startStaleTelemetryDetector() {
	const (
		stalenessThreshold = 5 * time.Minute
		cooldownDuration   = 20 * time.Minute
		checkInterval      = 90 * time.Second
	)
	staleAlertedAt := make(map[string]time.Time)
	var staleAlertMu sync.Mutex

	hardening.GoSafe(func() {
		ticker := time.NewTicker(checkInterval)
		for range ticker.C {
			now := time.Now()
			deviceLastTelemetryMu.Lock()
			for deviceName, lastTel := range deviceLastTelemetry {
				silenceDuration := now.Sub(lastTel)
				if silenceDuration < stalenessThreshold {
					continue
				}

				// Only alert if device is still ONLINE in DB
				var dbStatus string
				deviceStatusCacheMu.RLock()
				dbStatus = deviceStatusCache[deviceName]
				deviceStatusCacheMu.RUnlock()
				if strings.ToUpper(dbStatus) != "ONLINE" {
					continue // Already OFFLINE — dead man switch handles it
				}

				// Apply cooldown
				staleAlertMu.Lock()
				lastAlert := staleAlertedAt[deviceName]
				if now.Sub(lastAlert) < cooldownDuration {
					staleAlertMu.Unlock()
					continue
				}
				staleAlertedAt[deviceName] = now
				staleAlertMu.Unlock()

				fmt.Printf(" [STALE TELEMETRY] Device=%s silent for %.1f min (still ONLINE in DB)\n",
					deviceName, silenceDuration.Minutes())

				// Write stale telemetry incident
				desc := fmt.Sprintf("STALE_TELEMETRY: device '%s' sent no metrics for %.0f minutes but is marked ONLINE. Agent may be hung or network dropped.",
					deviceName, silenceDuration.Minutes())
				if err := database.DB.Exec(
					`INSERT INTO incidents (device_name, flag, evidence, raw_data, confidence)
					 VALUES (?, 'STALE_TELEMETRY', ?, ?::jsonb, 0.85)`,
					deviceName, desc,
					fmt.Sprintf(`{"silent_minutes":%d,"last_seen":"%s","detector":"stale_telemetry"}`,
						int(silenceDuration.Minutes()), lastTel.UTC().Format(time.RFC3339)),
				).Error; err != nil {
					fmt.Printf(" [STALE TELEMETRY] DB write failed for %s: %v\n", deviceName, err)
				}

				// Publish to NATS
				if natsConn != nil {
					payload := fmt.Sprintf(
						`{"agent":"%s","flag":"STALE_TELEMETRY","silent_minutes":%d,"last_seen":"%s","site_id":"unknown","status":"STALE_TELEMETRY","layer":3,"evidence":"%s"}`,
						deviceName, int(silenceDuration.Minutes()), lastTel.UTC().Format(time.RFC3339), desc,
					)
					_, _ = natsJS.Publish(fmt.Sprintf("incident.site.unknown.%s", deviceName), []byte(payload))
				}
			}
			deviceLastTelemetryMu.Unlock()
		}
	}, func(cat, msg string) {
		fmt.Printf("[%s] Stale telemetry detector panic: %s\n", cat, msg)
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Phase 3 — Item 8: Telemetry Integrity Scoring
// ─────────────────────────────────────────────────────────────────────────────

// scoreTelemetryIntegrity returns a 0.0–1.0 integrity score for an incoming
// telemetry item and a short reason string explaining deductions.
// Score breakdown:
//
//	+0.40  HMAC token present and valid (from verifyToken call)
//	+0.30  Timestamp freshness  (< 30s = full, < 120s = half, older = zero)
//	+0.30  Value plausibility   (all metrics in expected 0–100 range for cpu/ram)
//
// The score is written to item.Metadata["integrity_score"] and stored in DB
// metadata JSONB so AI Supervisor can downweight low-integrity readings.
func scoreTelemetryIntegrity(item *TelemetryItem, tokenValid bool) float64 {
	score := 0.0
	reasons := []string{}

	// (1) HMAC token component
	if tokenValid {
		score += 0.40
	} else {
		reasons = append(reasons, "no_valid_token")
	}

	// (2) Timestamp freshness
	var msgTimeSec float64
	if ts := item.Timestamp; ts != "" {
		if strings.Contains(ts, "T") {
			if t, err := time.Parse(time.RFC3339, ts); err == nil {
				msgTimeSec = float64(t.Unix())
			}
		} else {
			msgTimeSec, _ = strconv.ParseFloat(ts, 64)
		}
	}
	if msgTimeSec > 0 {
		ageSec := math.Abs(float64(time.Now().Unix()) - msgTimeSec)
		switch {
		case ageSec < 30:
			score += 0.30
		case ageSec < 120:
			score += 0.15
			reasons = append(reasons, "slightly_stale")
		default:
			reasons = append(reasons, "stale_timestamp")
		}
	} else {
		reasons = append(reasons, "missing_timestamp")
	}

	// (3) Value plausibility — check cpu/ram/disk metrics are in [0,100]
	plausible := true
	for k, v := range item.Metadata {
		kl := strings.ToLower(k)
		if fv, ok := v.(float64); ok {
			if strings.Contains(kl, "cpu") || strings.Contains(kl, "ram") ||
				strings.Contains(kl, "mem") || strings.Contains(kl, "disk") {
				if fv < 0 || fv > 100 {
					plausible = false
					reasons = append(reasons, fmt.Sprintf("out_of_range:%s=%.1f", k, fv))
				}
			}
		}
	}
	if plausible {
		score += 0.30
	}

	// Attach score and reasons to metadata for downstream consumers
	if item.Metadata == nil {
		item.Metadata = make(map[string]interface{})
	}
	item.Metadata["integrity_score"] = score
	if len(reasons) > 0 {
		item.Metadata["integrity_deductions"] = strings.Join(reasons, ",")
	}

	return score
}
